// node --test scripts/stableOrder.test.ts : 목록 재정렬 규칙(W21)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { nextOrder } from '../src/stableOrder.ts'
import type { Ticket } from '../src/model.ts'

const tk = (id: string, status: Ticket['status']) => ({ id, status }) as Ticket
const empty = () => ({ ids: [] as string[], eff: new Map() })

test('상태 묶음은 새 상태가 3초 이어진 뒤 옮긴다(확인 필요는 바로)', () => {
  let s = empty()
  let r = nextOrder([tk('a', 'running'), tk('b', 'idle')], s, 0, false)
  s = { ids: r.list.map((x) => x.t.id), eff: r.eff }
  r = nextOrder([tk('b', 'running'), tk('a', 'idle')], s, 1000, false) // a가 쉬는 중, b가 일하는 중으로
  assert.deepEqual(r.list.map((x) => `${x.t.id}:${x.status}`), ['a:running', 'b:idle']) // 아직 그대로
  assert.equal(r.wake, 4000)
  s = { ids: r.list.map((x) => x.t.id), eff: r.eff }
  r = nextOrder([tk('b', 'running'), tk('a', 'idle')], s, 4000, false)
  assert.deepEqual(r.list.map((x) => `${x.t.id}:${x.status}`), ['b:running', 'a:idle'])
  s = { ids: r.list.map((x) => x.t.id), eff: r.eff }
  r = nextOrder([tk('a', 'needs'), tk('b', 'running')], s, 4100, false)
  assert.deepEqual(r.list.map((x) => `${x.t.id}:${x.status}`), ['a:needs', 'b:running'])
})

test('얼린 동안은 예전 순서, 빠진 것도 자리에 남기고, 새것은 끝에(W21b)', () => {
  let s: Parameters<typeof nextOrder>[1] = empty()
  let r = nextOrder([tk('a', 'needs'), tk('b', 'running'), tk('c', 'idle')], s, 0, false)
  s = { ids: r.list.map((x) => x.t.id), eff: r.eff, last: new Map(r.list.map((x) => [x.t.id, x])) }
  r = nextOrder([tk('d', 'needs'), tk('c', 'needs'), tk('a', 'running')], s, 5000, true)
  assert.deepEqual(r.list.map((x) => x.t.id), ['a', 'b', 'c', 'd'])
  r = nextOrder([tk('d', 'needs'), tk('c', 'needs'), tk('a', 'running')], s, 5000, false) // 풀리면 뺀다
  assert.deepEqual(r.list.map((x) => x.t.id), ['d', 'c', 'a'])
})

test('끝에 새로 붙는 것은 움직임이 아니다, 빠지거나 순서가 바뀌면 움직임', async () => {
  const { moved } = await import('../src/stableOrder.ts')
  assert.equal(moved(['a', 'b'], ['a', 'b', 'c']), false)
  assert.equal(moved(['a', 'b'], ['b', 'a']), true)
  assert.equal(moved(['a', 'b', 'c'], ['a', 'c']), true)
  assert.equal(moved([], ['a']), false)
})

// W41 ①: 사용자 보고 「같은 세션이 두 묶음에 두 번」
const groupsOf = (list: { t: Ticket; status: Ticket['status'] }[]) => {
  const g: { status: string; ids: string[] }[] = []
  for (const x of list) { const l = g[g.length - 1]; if (l && l.status === x.status) l.ids.push(x.t.id); else g.push({ status: x.status, ids: [x.t.id] }) }
  return g
}

test('상태가 바뀐 카드가 두 묶음에 동시에 나오지 않음(얼린 동안 옛 자리·옛 묶음, 풀리면 새 묶음)', () => {
  let s: Parameters<typeof nextOrder>[1] = empty()
  const idle = ['a', 'b', 'c', 'd'].map((k) => tk(k, 'idle'))
  let r = nextOrder(idle, s, 0, false)
  s = { ids: r.list.map((x) => x.t.id), eff: r.eff, last: new Map(r.list.map((x) => [x.t.id, x])) }
  // b가 일하는 중으로, 3초 넘게 지나 자리 잡았지만 손이 목록 위에 있어 얼림
  r = nextOrder([tk('a', 'idle'), tk('b', 'running'), tk('c', 'idle'), tk('d', 'idle')], s, 0, true)
  s = { ids: r.list.map((x) => x.t.id), eff: r.eff, last: new Map(r.list.map((x) => [x.t.id, x])) }
  r = nextOrder([tk('a', 'idle'), tk('b', 'running'), tk('c', 'idle'), tk('d', 'idle')], s, 5000, true)
  const ids = r.list.map((x) => x.t.id)
  assert.equal(new Set(ids).size, ids.length) // 같은 id 한 번만
  assert.deepEqual(groupsOf(r.list), [{ status: 'idle', ids: ['a', 'b', 'c', 'd'] }]) // 묶음이 갈라지지 않음
  s = { ids, eff: r.eff, last: new Map(r.list.map((x) => [x.t.id, x])) }
  r = nextOrder([tk('a', 'idle'), tk('b', 'running'), tk('c', 'idle'), tk('d', 'idle')], s, 6000, false) // 풀림
  assert.deepEqual(groupsOf(r.list), [{ status: 'running', ids: ['b'] }, { status: 'idle', ids: ['a', 'c', 'd'] }])
})

test('묶음 개수 = 그 묶음에 보이는 카드 수(같은 상태 묶음은 하나, 합은 카드 수)', () => {
  let s: Parameters<typeof nextOrder>[1] = empty()
  const start = [tk('a', 'running'), tk('b', 'idle'), tk('c', 'idle'), tk('d', 'running')]
  let r = nextOrder(start, s, 0, false)
  s = { ids: r.list.map((x) => x.t.id), eff: r.eff, last: new Map(r.list.map((x) => [x.t.id, x])) }
  // 여럿이 오가고, 하나는 빠지고, 새것이 붙는 동안 얼림
  r = nextOrder([tk('a', 'idle'), tk('c', 'running'), tk('d', 'idle'), tk('e', 'idle')], s, 9000, true)
  const g = groupsOf(r.list)
  const total = g.reduce((n, x) => n + x.ids.length, 0)
  assert.equal(total, r.list.length)
  assert.equal(new Set(r.list.map((x) => x.t.id)).size, r.list.length)
  for (const st of ['running', 'idle']) assert.ok(g.filter((x) => x.status === st).length <= 1, `${st} 묶음이 갈라짐`)
  assert.deepEqual(g.filter((x) => x.status === 'running').map((x) => x.ids), [['a', 'd']]) // 옛 묶음 그대로
})

test('상태를 알 수 없는 셸은 끝나지 않은 묶음 맨 끝, 끝남 앞(12/8 「셸」 묶음)', () => {
  const sh = { ...tk('s', 'idle'), shellUnknown: true } as Ticket
  const r = nextOrder([tk('d', 'done'), sh, tk('i', 'idle'), tk('n', 'needs')], empty(), 0, false)
  assert.deepEqual(r.list.map((x) => x.t.id), ['n', 'i', 's', 'd'])
})
