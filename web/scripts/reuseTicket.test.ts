// node --test scripts/reuseTicket.test.ts : 쉬는 세션 다시 쓰기(1.1.4). 기준은 「사용자가 세션을 고르지 않아도 틀린 세션에 보내지 않는다」.
// 디스패처(서버)가 reuse를 잘못 줘도 웹이 한 번 더 걸러 새 세션으로 떨어지는지, 다시 쓰면 번호가 그대로인지 본다.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { arrivalStatus, canContinue, continuePatch, reusable, waiting } from '../src/reuseTicket.ts'
import type { Ticket } from '../src/model.ts'

const tk = (o: Partial<Ticket> & { id: string }): Ticket => ({
  projectId: 'default', text: o.id, createdAt: 0, status: 'idle', agent: 'claude', permission: 'ask', attachments: [], dispatched: true, output: [], liveId: o.id, ...o,
})
const follow = (reuse = '') => ({ reuse, sameTask: true, clear: false })
const R01 = tk({ id: 'R-01', projectId: 'rail' })
const Z01 = tk({ id: 'Z-01', agent: 'zsh', shellUnknown: true }) // top을 보던 셸
const pool = [R01, Z01,
  tk({ id: 'R-02', projectId: 'rail', status: 'done' }),
  tk({ id: 'R-03', projectId: 'rail', status: 'running' }),
  tk({ id: 'R-04', projectId: 'rail', status: 'needs' }),
  tk({ id: 'R-05', projectId: 'rail', agent: 'codex' }),
  tk({ id: 'R-06', projectId: 'rail', mac: 'm1' } as Partial<Ticket> & { id: string }),
  tk({ id: 'R-07', projectId: 'rail', liveId: undefined }),
]

/** 디스패처 흉내: reusable이 고르면 그 번호에 이어 붙이고(티켓 수 그대로), 아니면 새 번호를 단다 */
function place(tickets: Ticket[], ref: string | undefined, projectId: string, agent: string, text: string) {
  const old = reusable(tickets, follow(ref), projectId, agent, true)
  if (old) return { tickets: tickets.map((t) => (t.id === old.id ? { ...t, ...continuePatch(t, [text], true) } : t)), id: old.id, input: old.liveId }
  const id = `${projectId[0].toUpperCase()}-${String(tickets.length + 1).padStart(2, '0')}`
  return { tickets: [tk({ id, projectId, agent, status: 'running', liveId: undefined }), ...tickets], id, input: undefined }
}

test('쉬는 Claude R-01에 「알아서」로 이어지는 일 → R-01에 그대로, 새 티켓 없음, liveId 같음', () => {
  const r = place(pool, 'R-01', 'rail', 'claude', '이어서')
  assert.equal(r.id, 'R-01')
  assert.equal(r.tickets.length, pool.length)
  assert.equal(r.input, 'R-01')
  const now = r.tickets.find((t) => t.id === 'R-01')!
  assert.equal(now.status, 'running')
  assert.deepEqual(now.output, ['이어서'])
  assert.equal(now.liveId, 'R-01')
  assert.equal(now.parentId, undefined)
})

test('서버 세션 id로도 같은 티켓을 찾되 이미 배정했으면 재사용하지 않는다', () => {
  const p = [tk({ id: 'R-01', projectId: 'rail', liveId: 'sess-abc' })]
  assert.equal(reusable(p, follow('sess-abc'), 'rail', 'claude', true)?.id, 'R-01')
  assert.equal(reusable([tk({ id: 'R-01', status: 'running' }), ...p], follow('sess-abc'), 'rail', 'claude', true), undefined)
})

test('셸 Z-01을 연 채 「알아서」 → Z-01은 그대로, 새 세션', () => {
  for (const agent of ['claude', 'codex', 'zsh']) {
    const r = place(pool, 'Z-01', 'default', agent, '할 일')
    assert.notEqual(r.id, 'Z-01', agent)
    assert.equal(r.tickets.length, pool.length + 1)
    assert.equal(r.input, undefined, '옛 셸에 아무것도 보내지 않는다')
    assert.deepEqual(r.tickets.find((t) => t.id === 'Z-01'), Z01)
  }
})

test('reuse가 틀린 곳을 가리키면 새 세션으로 떨어진다', () => {
  const cases: [string, string | undefined, string, string][] = [
    ['끝난 세션', 'R-02', 'rail', 'claude'],
    ['일하는 중', 'R-03', 'rail', 'claude'],
    ['확인 필요', 'R-04', 'rail', 'claude'],
    ['다른 에이전트(Codex 세션에 Claude 일)', 'R-05', 'rail', 'claude'],
    ['다른 Mac 세션', 'R-06', 'rail', 'claude'],
    ['서버 세션 id 없음', 'R-07', 'rail', 'claude'],
    ['없는 번호', 'R-99', 'rail', 'claude'],
    ['지금 화면에 없는 liveId', 'sess-gone', 'rail', 'claude'],
    ['다른 프로젝트', 'R-01', 'default', 'claude'],
    ['빈 reuse', undefined, 'rail', 'claude'],
    ['빈 문자열', '', 'rail', 'claude'],
  ]
  for (const [name, ref, project, agent] of cases) assert.equal(reusable(pool, follow(ref), project, agent, true), undefined, name)
})

test('확인 필요 세션(권한·질문)에는 알아서·이어서 모두 보내지 않는다(Enter가 권한 메뉴를 고를 수 있음)', () => {
  const need = { kind: 'permission', question: 'Bash?', options: [] } as unknown as Ticket['need']
  const asks = [
    tk({ id: 'R-11', projectId: 'rail', status: 'needs' }),
    tk({ id: 'R-12', projectId: 'rail', status: 'idle', need }), // 상태는 쉬는 중이지만 질문이 떠 있음
    tk({ id: 'R-13', projectId: 'rail', status: 'running', need }),
  ]
  for (const t of asks) {
    assert.ok(waiting(t), t.id)
    assert.equal(reusable(asks, follow(t.id), 'rail', 'claude', true), undefined, `reuse ${t.id}`)
    assert.equal(canContinue(t, 'claude'), false, `이어서 ${t.id}`)
    const r = place(asks, t.id, 'rail', 'claude', '이어서')
    assert.equal(r.input, undefined, `${t.id}의 liveId에 입력이 가지 않는다`)
    assert.notEqual(r.id, t.id)
  }
  assert.equal(waiting(R01), false)
})

test('서버 없이(흉내) 돌 때는 liveId가 없어도 다시 쓴다', () => {
  assert.equal(reusable(pool, follow('R-07'), 'rail', 'claude', false)?.id, 'R-07')
})

test('「이 티켓에 이어서」: 에이전트 요청은 셸에, 셸 명령은 에이전트 대화에 안 들어간다', () => {
  assert.equal(canContinue(Z01, 'auto'), false)
  assert.equal(canContinue(Z01, 'claude'), false)
  assert.equal(canContinue(Z01, 'codex'), false)
  assert.equal(canContinue(Z01, 'zsh'), true)
  assert.equal(canContinue(R01, 'zsh'), false)
  assert.equal(canContinue(R01, 'auto'), true)
  assert.equal(canContinue(R01, 'codex'), true, '사용자가 고른 세션이라 에이전트 이름은 따지지 않는다')
  assert.equal(canContinue(pool[2], 'claude'), false, '끝난 세션')
  assert.equal(canContinue(pool[6], 'claude'), false, '다른 Mac')
  assert.equal(canContinue(undefined, 'claude'), false, '없는 번호')
})

test('continuePatch: 번호·liveId는 건드리지 않고 글만 덧붙인다', () => {
  const p = continuePatch(tk({ id: 'R-01', output: ['a'], status: 'idle', doneAt: 5 }), ['b'], true)
  assert.deepEqual(p, { status: 'running', need: undefined, doneAt: undefined, output: ['a', 'b'] })
  assert.ok(!('id' in p) && !('liveId' in p) && !('parentId' in p))
})

test('명시적인 같은 과제 후속만 재사용하고 한 세션에 중복 배정하지 않는다', () => {
  const hint = follow('R-01')
  for (const h of [undefined, { reuse: 'R-01', clear: false }, { ...hint, sameTask: false }, { ...hint, clear: true }]) {
    assert.equal(reusable(pool, h, 'rail', 'claude', true), undefined)
  }
  assert.equal(reusable([{ ...R01, status: 'running' }, ...pool], hint, 'rail', 'claude', true), undefined)
  for (const t of [{ ...R01, subOnly: true }, { ...R01, replyTo: 'P-01' }]) {
    assert.equal(reusable([t], hint, 'rail', 'claude', true), undefined)
    assert.equal(canContinue(t, 'claude', true), true)
  }
})

// 1.2.0 기-06: 일하는 세션이 4개를 넘으면 새 요청이 「대기」에 멈춘 채 시작되지 않았다(흉내 값 MAX_RUNNING, 꺼내 여는 코드 없음).
// 동시 실행 한도는 없다: 일하는 세션 5개 상태에서도 새 요청·이어 보내기는 바로 일하는 중. 대기는 오프라인 보관만
test('동시 실행 한도 없음: 일하는 세션 5개여도 새 요청은 일하는 중, 대기는 오프라인만', () => {
  const busy = ['R-11', 'R-12', 'R-13', 'R-14', 'R-15'].map((id) => tk({ id, projectId: 'rail', status: 'running' }))
  assert.equal(busy.filter((t) => t.status === 'running').length, 5)
  assert.equal(arrivalStatus(true), 'running')
  assert.equal(arrivalStatus(false), 'queued')
  assert.equal(continuePatch(R01, ['x'], true).status, 'running')
  assert.equal(continuePatch(R01, ['x'], false).status, 'queued')
  // 일하는 세션이 많아도 쉬는 세션 다시 쓰기 판단은 그대로
  assert.equal(reusable([...busy, R01], follow('R-01'), 'rail', 'claude', true), R01)
})
