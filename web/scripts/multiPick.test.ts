// node --test scripts/multiPick.test.ts : 세션 여러 개 고르기(1.3.0 다음 판, DESIGN 「### 세션 여러 개 고르기」)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { Ticket } from '../src/model.ts'
import { bulkPlan, owedCount, pickAll, pickPrune, pickRange, pickToggle, pickUnblock, runPool, skipCount } from '../src/multiPick.ts'

const tk = (id: string, x: Partial<Ticket> = {}) => ({ id, liveId: `s-${id}`, status: 'idle', agent: 'claude', output: [], ...x }) as unknown as Ticket

test('⌘+클릭: 더하거나 빼고, 보고 있는 세션은 더하지 않는다(열어 둔 세션을 함께 넣지 않음)', () => {
  const view = new Set(['a'])
  assert.deepEqual(pickToggle([], 'b', view), ['b'])
  assert.deepEqual(pickToggle([], 'a', view), [])
  assert.deepEqual(pickToggle([], 'b'), ['b'])
  assert.deepEqual(pickToggle(['b', 'c'], 'b', view), ['c'])
  assert.deepEqual(pickToggle(['b'], 'c', view), ['b', 'c'])
  assert.deepEqual(pickToggle(['a', 'b'], 'a', view), ['b']) // 이미 들어 있으면 뺄 수는 있다
})

test('⇧+클릭: 기준 줄부터 그 줄까지 목록 차례로 더하고(위로도), 보고 있는 세션은 건너뛴다', () => {
  const order = ['a', 'b', 'c', 'd', 'e']
  assert.deepEqual(pickRange(order, ['b'], 'b', 'd'), ['b', 'c', 'd'])
  assert.deepEqual(pickRange(order, ['d'], 'd', 'b'), ['d', 'c', 'b'])
  assert.deepEqual(pickRange(order, [], null, 'c'), ['c'])
  assert.deepEqual(pickRange(order, ['a'], 'zz', 'c'), ['a', 'c']) // 기준이 사라졌으면 그 줄만
  const view = new Set(['c'])
  assert.deepEqual(pickRange(order, [], 'c', 'e', view), ['d', 'e']) // 보고 있는 줄을 기준으로 써도 그 줄은 들지 않음
  assert.deepEqual(pickRange(order, ['a'], 'a', 'd', view), ['a', 'b', 'd'])
  assert.deepEqual(pickRange(order, [], null, 'c', view), [])
})

test('⌘A·「모두」는 보고 있는 세션을 빼고, 고르는 동안 보게 된 세션은 고름에서 빠진다', () => {
  assert.deepEqual(pickAll(['a', 'b', 'c'], new Set(['b'])), ['a', 'c'])
  assert.deepEqual(pickAll(['a', 'b'], new Set()), ['a', 'b'])
  const p = ['a', 'b']
  assert.equal(pickUnblock(p, new Set(['z'])), p)
  assert.deepEqual(pickUnblock(p, new Set(['a'])), ['b'])
})

test('지워진 세션은 고름에서 빠지고, 그대로면 같은 배열', () => {
  const p = ['a', 'b']
  assert.equal(pickPrune(p, new Set(['a', 'b', 'c'])), p)
  assert.deepEqual(pickPrune(p, new Set(['b'])), ['b'])
})

test('같은 글 보내기: 셸(스위치 끔)·결정 대기·끝남·끊김이 빠지고, 휴대폰은 원격·관문 프로젝트도 빠진다', () => {
  const ts = [tk('a'), tk('sh', { agent: 'zsh' }), tk('dc', { need: { kind: 'decide' } as Ticket['need'] }), tk('dn', { status: 'done' }), tk('off', { liveId: undefined }), tk('rm', { remote: 'r1' }), tk('pg', { projectId: 'p' })]
  const gated = (t: Ticket) => t.projectId === 'p'
  const mac = bulkPlan('send', ts, { phone: false, gated })
  assert.deepEqual(mac.go.map((t) => t.id), ['a', 'rm', 'pg'])
  assert.deepEqual([mac.skip.shell.length, mac.skip.decide.length, mac.skip.done.length, mac.skip.cant.length, mac.skip.gate.length], [1, 1, 1, 1, 0])
  const phone = bulkPlan('send', ts, { phone: true, gated, shellOn: true })
  assert.deepEqual(phone.go.map((t) => t.id), ['a', 'sh'])
  assert.deepEqual(phone.skip.gate.map((t) => t.id), ['rm', 'pg'])
  assert.equal(skipCount(phone), 5)
})

test('끝내기는 끝난 것만 빼고(관문 없음, 휴대폰 원격·다른 Mac도 듦), 보관·지우기는 휴대폰의 다른 Mac 세션이 via로 빠진다', () => {
  const ts = [tk('a'), tk('dn', { status: 'done' }), tk('rm', { remote: 'r1' }), tk('m2', { mac: { id: 'm2', short: 'M2', name: 'Air' } as Ticket['mac'] })]
  assert.deepEqual(bulkPlan('end', ts, { phone: true }).go.map((t) => t.id), ['a', 'rm', 'm2']) // 서버 endSession에 관문 없음, 다른 Mac은 VIA_KEPT
  assert.deepEqual(bulkPlan('end', ts, { phone: true }).skip.gate, [])
  assert.deepEqual(bulkPlan('end', ts, { phone: true }).skip.done.map((t) => t.id), ['dn'])
  const ar = bulkPlan('archive', ts, { phone: true })
  assert.deepEqual(ar.go.map((t) => t.id), ['a', 'dn', 'rm'])
  assert.deepEqual(ar.skip.via.map((t) => t.id), ['m2'])
  assert.deepEqual(bulkPlan('trash', ts, { phone: false }).go.length, 4)
})

test('runPool: 동시에 limit개까지, 실패는 그 자리에 err', async () => {
  let live = 0, peak = 0
  const seen: number[] = []
  const out = await runPool([1, 2, 3, 4, 5, 6], 4, async (x) => {
    live++; peak = Math.max(peak, live)
    await new Promise((r) => setTimeout(r, 5))
    live--
    if (x % 3 === 0) throw new Error(`bad ${x}`)
  }, (n) => seen.push(n))
  assert.equal(peak, 4)
  assert.deepEqual(out.filter((x) => x.err).map((x) => x.item), [3, 6])
  assert.deepEqual(seen, [1, 2, 3, 4, 5, 6])
})

test('맡긴 일 경고: replyTo가 있고 아직 답하지 않은 세션만 센다', () => {
  assert.equal(owedCount([tk('a', { replyTo: 'R-1' }), tk('b', { replyTo: 'R-1', replied: true }), tk('c')]), 1)
})
