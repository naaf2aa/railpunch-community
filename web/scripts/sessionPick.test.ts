// node --test scripts/sessionPick.test.ts : 「있는 세션에 보내기」(1.2.0) 목록 판단.
// 기준: 이 Mac의 살아 있는 세션만 보이고, 확인 필요는 고를 수 없고(검토 줄 세우기 전), 셸은 사람이 고르니 보인다.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { groupOf, listable, pickable, pickFilter, pickHint, pickList } from '../src/pickRules.ts'
import { canContinue, reusable } from '../src/reuseTicket.ts'
import type { Ticket } from '../src/model'

let n = 0
const tk = (o: Partial<Ticket>): Ticket => ({ id: `T-${++n}`, projectId: 'p', text: '할 일', createdAt: n, status: 'idle', agent: 'claude', permission: 'ask', attachments: [], output: [], dispatched: false, ...o }) as Ticket

test('이 Mac의 끝나지 않은 세션만 목록에 든다', () => {
  assert.equal(listable(tk({})), true)
  assert.equal(listable(tk({ status: 'done' })), false)
  assert.equal(listable(tk({ status: 'dispatching' })), false)
  assert.equal(listable(tk({ projectId: null })), false)
  assert.equal(listable(tk({ mac: { id: 'm2', name: 'M2' } as Ticket['mac'] })), false)
  assert.equal(listable(tk({ agent: 'zsh', shellUnknown: true })), true)
})

test('확인 필요(needs·need)도 고른다 — 서버가 줄에 세운다(1.2.0 R-36)', () => {
  assert.equal(pickable(tk({ status: 'needs' })), true)
  assert.equal(pickable(tk({ status: 'running', need: { kind: 'permission' } as Ticket['need'] })), true)
  assert.equal(pickable(tk({ status: 'done' })), false)
  assert.equal(listable(tk({ status: 'needs' })), true)
  assert.equal(pickable(tk({ status: 'running' })), true)
  assert.equal(pickable(tk({ status: 'queued' })), true)
})

test('순서: 쉬는 중 → 확인 필요 → 일하는 중 → 대기 → 셸, 같은 묶음은 최근 움직임 순', () => {
  const sh = tk({ id: 'S', agent: 'zsh', stateAt: 999 })
  const q = tk({ id: 'Q', status: 'queued' })
  const r = tk({ id: 'R', status: 'running' })
  const nd = tk({ id: 'N', status: 'needs' })
  const i1 = tk({ id: 'I1', stateAt: 10 })
  const i2 = tk({ id: 'I2', stateAt: 20 })
  assert.deepEqual(pickList([sh, q, r, nd, i1, i2, tk({ status: 'done' })]).map((t) => t.id), ['I2', 'I1', 'N', 'R', 'Q', 'S'])
  assert.equal(groupOf(tk({ agent: 'bash', status: 'running' })), 'shell')
})

test('찾기: 번호·제목·프로젝트 이름', () => {
  const list = [tk({ id: 'R-03', text: '로그인 고치기', projectId: 'web' }), tk({ id: 'D-01', text: '배포', projectId: 'srv' })]
  const name = (id: string | null) => (id === 'web' ? '웹앱' : '서버')
  assert.deepEqual(pickFilter(list, 'r-03', name).map((t) => t.id), ['R-03'])
  assert.deepEqual(pickFilter(list, '배포', name).map((t) => t.id), ['D-01'])
  assert.deepEqual(pickFilter(list, '웹앱', name).map((t) => t.id), ['R-03'])
  assert.equal(pickFilter(list, '  ', name).length, 2)
})

test('안내: 쉬는 중은 없고, 일하는 중·대기·셸은 있다', () => {
  assert.equal(pickHint(tk({})), null)
  assert.equal(pickHint(tk({ status: 'running' }))?.key, 'quickRequest.pickHint_running')
  assert.equal(pickHint(tk({ status: 'queued' }))?.key, 'quickRequest.pickHint_queued')
  assert.equal(pickHint(tk({ agent: 'zsh' }))?.key, 'quickRequest.pickHint_shell')
})

test('이어 보내기: 확인 필요는 사람이 고른 경우(queue)만, 「알아서」 재사용은 그대로 뺀다', () => {
  const nd = tk({ id: 'N', status: 'needs', liveId: 'n' })
  assert.equal(canContinue(nd, 'claude'), false)
  assert.equal(canContinue(nd, 'claude', true), true)
  assert.equal(canContinue(tk({ status: 'done' }), 'claude', true), false)
  assert.equal(reusable([{ ...nd, status: 'idle', need: { kind: 'permission' } as Ticket['need'] }], { reuse: 'N', sameTask: true, clear: false }, nd.projectId!, 'claude', true), undefined)
})


test('stateUnknown: 훅 없는 셸만, 끝남·나누는 중은 아님', async () => {
  const { stateUnknown } = await import('../src/reuseTicket.ts')
  assert.equal(stateUnknown({ shellUnknown: true, status: 'idle' }), true)
  assert.equal(stateUnknown({ shellUnknown: true, status: 'done' }), false)
  assert.equal(stateUnknown({ shellUnknown: undefined, status: 'idle' }), false)
})
