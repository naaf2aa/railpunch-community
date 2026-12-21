// node --test scripts/dashTree.test.ts : 대시보드 나무(1.2.0, 12/10 사용자 요청, DESIGN 「대시보드 나무」).
// 세션이 만든 세션은 그 밑 가지, 아무도 만들지 않은 세션은 맨 위 칸에 나란히, 4단까지(5단 이하는 4단 열에 이어 놓기).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { findParent, forest, keepForLive, parentsOf, rowsOf, type TreeItem } from '../src/dashTree.ts'

type T = TreeItem & { rank?: number; done?: boolean }
const tk = (id: string, createdAt: number, parentId?: string, o: Partial<T> = {}): T => ({ id, createdAt, parentId, ...o })
const cmp = (a: T, b: T) => (a.rank ?? 0) - (b.rank ?? 0) || a.createdAt - b.createdAt
const show = (ts: T[]) => rowsOf(forest(ts, cmp)).map((n) => `${'  '.repeat(n.depth)}${n.t.id}${n.from ? ` ←${n.from}` : ''}${n.lost ? ` ?${n.lost}` : ''}`)

test('사용자 예: A ─ A-1…A-5, A-3 ─ A-3-1…A-3-5. 부모 없는 B는 A와 나란히 뿌리', () => {
  const ts = [tk('A', 1), tk('B', 2), ...[1, 2, 3, 4, 5].map((i) => tk(`A-${i}`, 10 + i, 'A')), ...[1, 2, 3, 4, 5].map((i) => tk(`A-3-${i}`, 20 + i, 'A-3'))]
  assert.deepEqual(show(ts), ['A', '  A-1', '  A-2', '  A-3', '    A-3-1', '    A-3-2', '    A-3-3', '    A-3-4', '    A-3-5', '  A-4', '  A-5', 'B'])
})

test('뿌리 사이 순서도 상태 순서(확인 필요가 위), 같으면 먼저 연 세션', () => {
  const ts = [tk('A', 1, undefined, { rank: 3 }), tk('B', 2, undefined, { rank: 0 }), tk('C', 3, undefined, { rank: 3 })]
  assert.deepEqual(show(ts), ['B', 'A', 'C'])
})

test('4단을 넘으면 4단 칸 바로 아래 같은 열에 나무 순서로 잇고 진짜 부모 번호를 남긴다', () => {
  const ts = [tk('a', 1), tk('b', 2, 'a'), tk('c', 3, 'b'), tk('d', 4, 'c'), tk('e', 5, 'd'), tk('f', 6, 'e'), tk('e2', 7, 'd'), tk('x', 8, 'c')]
  assert.deepEqual(show(ts), ['a', '  b', '    c', '      d', '      e ←d', '      f ←e', '      e2 ←d', '      x'])
  const d = forest(ts, cmp)[0].kids[0].kids[0].kids[0]
  assert.equal(d.kids.length, 0) // 4단 칸 아래는 실선 자식이 없다(tail만)
  assert.deepEqual(d.tail?.map((n) => n.depth), [3, 3, 3])
})

test('부모가 목록에 없으면(지워짐·다른 프로젝트) 뿌리, 부모 번호는 lost로만', () => {
  assert.deepEqual(show([tk('R-01', 1), tk('R-05', 2, 'Q-02')]), ['R-01', 'R-05 ?Q-02'])
})

test('부모가 나보다 늦게 생겼으면 부모로 치지 않는다(뿌리)', () => {
  assert.equal(findParent(tk('k', 1, 'p'), new Map([['p', tk('p', 5)]])), undefined)
})

test('다시 열어 번호가 바뀐 부모(R-09 → R-09-r432): 늦게 생겼어도 이어 붙인다, 또 다시 열면 가장 늦은 것', () => {
  const ts = [tk('R-09-R25', 10, 'R-09'), tk('R-09-R43', 11, 'R-09'), tk('R-09-R43-R7', 12, 'R-09-R43'), tk('R-09-r432', 50), tk('R-01', 1)]
  assert.deepEqual(show(ts), ['R-01', 'R-09-r432', '  R-09-R25', '  R-09-R43', '    R-09-R43-R7'])
  const again = [tk('R-09-R25', 10, 'R-09'), tk('R-09-r432-r7', 60), tk('R-09-r1', 40)]
  assert.equal(parentsOf(again).get('R-09-R25'), 'R-09-r432-r7')
  // 비슷한 번호(D-01-R25·D-01)는 다시 연 번호가 아니다
  assert.equal(parentsOf([tk('k', 10, 'R-09'), tk('R-09-R25', 1), tk('R-090', 2)]).get('k'), undefined)
})

test('서버가 meta.reopenOf를 남겼으면 그것을 먼저 쓴다(번호 꼴과 달라도), 없으면 -r 꼴', () => {
  const ts = [tk('R-09-R25', 10, 'R-09'), tk('X-07', 50, undefined, { reopenOf: 'R-09' }), tk('R-09-r999', 60)]
  assert.equal(parentsOf(ts).get('R-09-R25'), 'X-07') // reopenOf가 -r 꼴(더 늦게 생김)보다 먼저
  assert.equal(parentsOf(ts.filter((t) => t.id !== 'X-07')).get('R-09-R25'), 'R-09-r999') // reopenOf가 없으면 꼴로(지금의 R-09-r432)
  // reopenOf가 둘이면 가장 늦게 연 것
  assert.equal(parentsOf([tk('k', 1, 'P'), tk('Q1', 5, undefined, { reopenOf: 'P' }), tk('Q2', 9, undefined, { reopenOf: 'P' })]).get('k'), 'Q2')
})

test('짧은 주소는 재개 이력으로 연결하고 옛 -r 이력도 따른다', () => {
  const current = tk('R-20-AB12', 5, undefined, { reopenOf: 'R-20-9Z8Y', reopenAncestors: ['R-20-r12', 'R-20-0000'] })
  const ts = [current, tk('a', 1, 'R-20'), tk('b', 2, 'R-20-0000'), tk('c', 3, 'R-20-9Z8Y')]
  assert.deepEqual(show(ts), ['R-20-AB12', '  a', '  b', '  c'])
  assert.equal(parentsOf([tk('a', 1, 'R-20'), tk('R-20-AB12', 2)]).get('a'), undefined)
  assert.equal(parentsOf([ts[2], current, tk('R-20-0000-r7', 6)]).get('b'), current.id)
})

test('다시 연 후보가 같은 시각이면 번호가 큰 것(iOS와 같게)', () => {
  assert.equal(parentsOf([tk('k', 1, 'P'), tk('P-r2', 9), tk('P-r10', 9)]).get('k'), 'P-r2') // 문자열 비교: 'P-r2' > 'P-r10'
  assert.equal(parentsOf([tk('k', 1, 'P'), tk('B', 9, undefined, { reopenOf: 'P' }), tk('A', 9, undefined, { reopenOf: 'P' })]).get('k'), 'B')
})

test('고리는 끊는다(먼저 정한 쪽이 이김)', () => {
  const ts = [tk('a', 1, 'b-r1'), tk('b-r1', 2, 'a'), tk('b', 0, 'a')]
  const up = parentsOf(ts)
  assert.ok(!(up.get('a') === 'b-r1' && up.get('b-r1') === 'a'))
  assert.equal(show(ts).length, 3) // 하나도 사라지지 않는다
})

test('끝남 접기: 끝난 조상은 살아 있는 자손을 위해 남는다(다시 연 부모를 거쳐도)', () => {
  const ts = [tk('R-09-r432', 50, undefined, { done: true }), tk('R-09-R25', 10, 'R-09'), tk('Z', 1, undefined, { done: true })]
  const keep = keepForLive(ts, (t) => !!t.done)
  assert.deepEqual([...keep].sort(), ['R-09-R25', 'R-09-r432'])
})

test('인계된 부모는 현재 실행 시각이 자식보다 늦어도 이전 세대의 자식을 유지한다', () => {
  const parent = tk('X-01-ZZZZ', 50, undefined, { taskLife: { history: ['X-01', 'X-01-XPHG'] } })
  const all = new Map([[parent.id, parent]])
  assert.equal(findParent(tk('X-04', 12, 'X-01'), all), parent.id)
  assert.equal(findParent(tk('X-05', 31, 'X-01-XPHG'), all), parent.id)
  assert.equal(findParent(tk('X-06', 31, 'X-01-AAAA'), all), undefined)
})
