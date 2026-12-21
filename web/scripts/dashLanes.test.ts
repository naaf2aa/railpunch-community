import { test } from 'node:test'
import assert from 'node:assert/strict'
import { routeTalks, roundPath, type LaneBox } from '../src/dashLanes.ts'

const W = 232, H = 50, GX = 64, GY = 12, PAD = 24, M = 12
const box = (id: string, col: number, row: number): LaneBox => ({ id, x: PAD + col * (W + GX), y: 40 + row * (H + GY) })
const map = (...bs: LaneBox[]) => new Map(bs.map((b) => [b.id, b]))

/** 선의 모든 토막이 (양 끝 칸이 아닌) 칸의 둘레 12px 안으로 들어가지 않는지 */
function clear(boxes: Map<string, LaneBox>, pts: [number, number][], ends: string[]) {
  for (let i = 1; i < pts.length; i++) {
    const [x0, y0] = pts[i - 1], [x1, y1] = pts[i]
    for (const b of boxes.values()) {
      if (ends.includes(b.id)) continue
      const l = b.x - M, r = b.x + W + M, t = b.y - M, btm = b.y + H + M
      const hit = Math.max(x0, x1) > l && Math.min(x0, x1) < r && Math.max(y0, y1) > t && Math.min(y0, y1) < btm
      if (hit) return `${b.id} 칸에 닿음: (${x0},${y0})→(${x1},${y1})`
    }
  }
  return ''
}

test('같은 단: 겹치는 호는 12·32·52 레인으로 벌어진다(마지막 단 아님)', () => {
  const bs = map(box('a', 0, 0), box('b', 0, 1), box('c', 0, 2), box('d', 0, 3), box('z', 1, 0))
  const { routes } = routeTalks(bs, [{ a: 'a', b: 'b' }, { a: 'a', b: 'c' }, { a: 'a', b: 'd' }], { W, H })
  const xs = routes.map((r) => r!.pts[1][0] - (PAD + W))
  assert.deepEqual(xs, [12, 32, 52])
})
test('마지막 단 바깥은 24부터 20 간격', () => {
  const bs = map(box('a', 0, 0), box('b', 0, 1), box('c', 0, 2))
  const { routes, maxX } = routeTalks(bs, [{ a: 'a', b: 'b' }, { a: 'a', b: 'c' }], { W, H })
  assert.deepEqual(routes.map((r) => r!.pts[1][0] - (PAD + W)), [24, 44])
  assert.equal(maxX, PAD + W + 44)
})
test('이웃 단: 세로 토막은 통로 안(12~52), 칸을 지나지 않음', () => {
  const bs = map(box('a', 0, 0), box('b', 1, 3), box('x', 0, 1), box('y', 1, 1))
  const { routes } = routeTalks(bs, [{ a: 'a', b: 'b' }], { W, H })
  const off = routes[0]!.pts[1][0] - (PAD + W)
  assert.ok(off >= 12 && off <= 52)
  assert.equal(clear(bs, routes[0]!.pts, ['a', 'b']), '')
})
test('단을 건너뛰면 사이 단의 칸을 피해 비어 있는 높이로 건넌다', () => {
  const bs = map(box('a', 0, 0), box('m0', 1, 0), box('m1', 1, 1), box('m2', 1, 2), box('b', 2, 1))
  const { routes } = routeTalks(bs, [{ a: 'a', b: 'b' }], { W, H })
  assert.equal(clear(bs, routes[0]!.pts, ['a', 'b']), '')
  // 위쪽 빈 곳(칸 둘레 밖)이 더 가까우면 그리로. 머리줄 높이를 막으면 아래로 돈다
  assert.ok(routes[0]!.pts[2][1] <= 40 - M)
  const r2 = routeTalks(bs, [{ a: 'a', b: 'b' }], { W, H, blocked: [[0, 40]] }).routes[0]!
  assert.equal(clear(bs, r2.pts, ['a', 'b']), '')
  assert.ok(r2.pts[2][1] >= box('m2', 1, 2).y + H + M, `건널 높이 ${r2.pts[2][1]}`)
})
test('여러 선이 섞여도 어느 선도 다른 칸을 지나지 않는다', () => {
  const list = [box('a', 0, 0), box('b', 1, 0), box('c', 1, 1), box('d', 2, 0), box('e', 2, 2), box('f', 0, 3), box('g', 3, 1), box('h', 1, 4)]
  const bs = map(...list)
  const talks = [{ a: 'a', b: 'd' }, { a: 'f', b: 'g' }, { a: 'h', b: 'a' }, { a: 'e', b: 'b' }, { a: 'c', b: 'g' }, { a: 'a', b: 'f' }]
  const { routes } = routeTalks(bs, talks, { W, H })
  routes.forEach((r, i) => assert.equal(clear(bs, r!.pts, [talks[i].a, talks[i].b]), '', `선 ${i}`))
})
test('끝점은 칸 가장자리에서 3px, 둥근 모서리 경로', () => {
  const bs = map(box('a', 0, 0), box('b', 1, 0))
  const r = routeTalks(bs, [{ a: 'b', b: 'a' }], { W, H }).routes[0]!
  assert.equal(r.pts[0][0], box('b', 1, 0).x - 3)
  assert.equal(r.pts.at(-1)![0], PAD + W + 3)
  assert.match(roundPath([[0, 0], [10, 0], [10, 10]]), /^M0,0 L5,0 Q10,0 10,5 L10,10$/)
})
test('끝점: 가운데는 비우고 -12·+12·-20·+20, 끝점끼리 12px 이상', () => {
  const a = box('a', 0, 0)
  const bs = map(a, box('b', 1, 0), box('c', 1, 1), box('d', 1, 2), box('e', 1, 3))
  const { routes } = routeTalks(bs, ['b', 'c', 'd', 'e'].map((x) => ({ a: 'a', b: x })), { W, H })
  const ys = routes.map((r) => r!.pts[0][1] - (a.y + H / 2))
  assert.deepEqual(ys, [-12, 12, -20, 20])
})
test('오른쪽에 서브에이전트 가지가 있으면 +20만, 둘째부터 왼쪽 가장자리로(칸을 지나지 않음)', () => {
  const a = box('a', 1, 1)
  const bs = map(box('p', 0, 1), a, box('b', 2, 0), box('c', 2, 2), box('n', 1, 0), box('s', 1, 2))
  const talks = [{ a: 'a', b: 'b' }, { a: 'a', b: 'c' }]
  const { routes } = routeTalks(bs, talks, { W, H, stubs: (id) => id === 'a' })
  assert.equal(routes[0]!.pts[0][0], a.x + W + 3)
  assert.equal(routes[0]!.pts[0][1] - (a.y + H / 2), 20)
  assert.equal(routes[1]!.pts[0][0], a.x - 3) // 왼쪽 가장자리
  routes.forEach((r, i) => assert.equal(clear(bs, r!.pts, [talks[i].a, talks[i].b]), '', `선 ${i}`))
})
test('칸 사이 큰 틈은 가운데로 건넌다', () => {
  // 사이 단에 0줄과 3줄 칸: 틈(빈 높이) = 3줄 위 - 0줄 아래, 그 가운데
  const bs = map(box('a', 0, 1), box('m0', 1, 0), box('m3', 1, 3), box('b', 2, 1), box('x', 1, 1), box('y', 1, 2))
  bs.delete('x'); bs.delete('y')
  const { routes } = routeTalks(bs, [{ a: 'a', b: 'b' }], { W, H, blocked: [[0, 40]] })
  const top = box('m0', 1, 0).y + H, bottom = box('m3', 1, 3).y
  assert.equal(routes[0]!.pts[2][1], (top + bottom) / 2)
})
test('같은 열: 한쪽 오른쪽이 차면(가지) 두 끝점 모두 왼쪽, 왼쪽 통로는 32 먼저', () => {
  const a = box('a', 1, 0), c = box('c', 1, 2)
  const bs = map(box('p', 0, 0), a, box('m', 1, 1), c, box('x', 2, 0))
  // a→x가 a 오른쪽 +20(가지 칸의 하나뿐인 자리)을 먼저 쓴다
  const { routes } = routeTalks(bs, [{ a: 'a', b: 'x' }, { a: 'c', b: 'a' }], { W, H, stubs: (id) => id === 'a' })
  const r = routes[1]!
  assert.equal(r.pts[0][0], c.x - 3) // 상대 c도 왼쪽 가장자리
  assert.equal(r.pts.at(-1)![0], a.x - 3)
  assert.equal(r.pts[1][0], box('p', 0, 0).x + W + 32)
})
test('열을 건너는 선은 구역 밖·열 위로 가지 않고, 자리가 없으면 열 아래로(below)', () => {
  // 사이 단(1)에 칸이 줄 0~2 빽빽: 칸 사이 틈 없음 → 열 아래
  const bs = map(box('a', 0, 0), box('m0', 1, 0), box('m1', 1, 1), box('m2', 1, 2), box('b', 2, 0))
  const top = 0, bottom = box('m2', 1, 2).y + H + 12
  const { routes, below } = routeTalks(bs, [{ a: 'a', b: 'b' }], { W, H, within: () => [top, bottom] })
  const yc = routes[0]!.pts[2][1]
  assert.ok(yc >= box('m2', 1, 2).y + H + 12, `열 아래로: ${yc}`)
  assert.equal(below.get(String(top)), 1)
})
