// 대시보드 메시지 선 길 찾기(W83, 사용자 12/7 「살짝 돌아가도 좋으니 선택하기 좋게 더 벌려줘. 대신 티켓을 통과하지만 마」).
// 값은 DESIGN.md(디자인 검토 판정): 칸 둘레 여유 12px, 레인 20px(누름 영역 16 + 틈 4),
// 단 사이 통로 레인은 왼쪽 칸 가장자리에서 12·32·52px(상한 52, 다음 단까지 12 남김), 줄 사이(GY)로는 가로선이 지나지 않는다.
// 가장 오른쪽 단 바깥은 24px부터 20px 간격 여섯 줄. 끝점·화살촉은 칸 가장자리에서 3px.
// 선은 가로·세로 토막을 둥근 모서리로 잇는다. 세로 토막은 늘 단 사이 통로나 오른쪽 바깥에만 둔다.
// 단을 건너뛰는 선은 사이 단들에 칸이 없는 높이(칸 둘레 12px 밖)를 찾아 가로로 건넌다.

export interface LaneBox { id: string; x: number; y: number }
export interface LaneTalk { a: string; b: string }
export interface LaneOpts { W: number; H: number; M?: number; LANE?: number; FIRST?: number; INNER?: number; OUTER_FIRST?: number; OUTER?: number; TIP?: number; R?: number
  /** 가로로 건너지 않을 높이(프로젝트 머리줄 등, 모든 단에 적용) */
  blocked?: [number, number][]
  /** 두 칸이 속한 구역(프로젝트) 높이. 가로로 건널 곳은 되도록 이 안에서 찾는다 */
  within?: (a: string, b: string) => [number, number] | null
  /** 오른쪽 가장자리에 서브에이전트 가지(-16·-8·+8)가 있는 칸. 그 자리를 비우고 메시지 끝점을 옮긴다(W82 가지가 우선) */
  stubs?: (id: string) => boolean }
export type Pt = [number, number]
export interface LaneRoute { pts: Pt[]; d: string }

interface Seg { talk: number; gap: number; y0: number; y1: number; lane: number; /** 같은 단 선이 왼쪽 통로로 넘어간 토막: 부모-자식 곡선과 붙어 가지 않게 32를 먼저 */ mid?: boolean }

/** 꺾은선을 둥근 모서리 경로로(모서리 반지름은 토막 길이의 절반을 넘지 않는다) */
export function roundPath(pts: Pt[], r = 6): string {
  const p = pts.filter((q, i) => i === 0 || q[0] !== pts[i - 1][0] || q[1] !== pts[i - 1][1])
  if (p.length < 2) return ''
  let d = `M${p[0][0]},${p[0][1]}`
  for (let i = 1; i < p.length - 1; i++) {
    const [x0, y0] = p[i - 1], [x1, y1] = p[i], [x2, y2] = p[i + 1]
    const l1 = Math.hypot(x1 - x0, y1 - y0), l2 = Math.hypot(x2 - x1, y2 - y1)
    const k = Math.min(r, l1 / 2, l2 / 2)
    const ax = x1 - ((x1 - x0) / (l1 || 1)) * k, ay = y1 - ((y1 - y0) / (l1 || 1)) * k
    const bx = x1 + ((x2 - x1) / (l2 || 1)) * k, by = y1 + ((y2 - y1) / (l2 || 1)) * k
    d += ` L${ax},${ay} Q${x1},${y1} ${bx},${by}`
  }
  const z = p[p.length - 1]
  return `${d} L${z[0]},${z[1]}`
}

export function routeTalks(boxes: Map<string, LaneBox>, talks: LaneTalk[], o: LaneOpts): { routes: (LaneRoute | null)[]; maxX: number; /** 구역 머리줄 아래 y(문자열) → 열 아래로 건넌 선 수 */ below: Map<string, number> } {
  const { W, H } = o
  const M = o.M ?? 12, LANE = o.LANE ?? 20, FIRST = o.FIRST ?? 12, INNER = o.INNER ?? 3
  const OUTER_FIRST = o.OUTER_FIRST ?? 24, OUTER = o.OUTER ?? 6, TIP = o.TIP ?? 3, R = o.R ?? 6
  const cols = [...new Set([...boxes.values()].map((b) => b.x))].sort((p, q) => p - q)
  const colOf = (x: number) => cols.indexOf(x)
  const last = cols.length - 1
  // 단마다 칸이 차지하는 높이(둘레 여유 포함)
  const busy = cols.map((x) => [...boxes.values()].filter((b) => b.x === x).map((b) => [b.y - M, b.y + H + M] as const).sort((p, q) => p[0] - q[0]))
  const laneX = (gap: number, k: number) => gap >= last
    ? cols[last] + W + OUTER_FIRST + Math.min(k, OUTER - 1) * LANE
    : cols[gap] + W + FIRST + Math.min(k, INNER - 1) * LANE
  // 출발·도착점(DESIGN.md W83): 세로 가운데(부모-자식 실선 자리)는 늘 비우고 -12·+12·-20·+20 순서, 끝점끼리 중심 12px 이상.
  // 오른쪽에 서브에이전트 가지(-16·-8·+8)가 있으면 12px 넘게 떨어진 +20만 쓰고, 모자라면 왼쪽 가장자리로 보낸다(가지가 우선).
  // 모든 자리를 다 쓰면 처음부터 다시 쓴다(칸 하나에 선이 아주 많을 때만)
  const SLOTS = [-12, 12, -20, 20], STUB_SLOTS = [20]
  const port = new Map<string, number>()
  const slotsOf = (b: LaneBox, side: 'l' | 'r') => (side === 'r' && o.stubs?.(b.id) ? STUB_SLOTS : SLOTS)
  const used = (b: LaneBox, side: 'l' | 'r') => port.get(`${b.id}:${side}`) ?? 0
  const room = (b: LaneBox, side: 'l' | 'r') => used(b, side) < slotsOf(b, side).length && !(side === 'l' && colOf(b.x) === 0)
  const take = (b: LaneBox, want: 'l' | 'r', force = false): { side: 'l' | 'r'; y: number } => {
    let side = want
    const other: 'l' | 'r' = want === 'r' ? 'l' : 'r'
    // 원하는 쪽이 찼고 다른 쪽에 빈 자리가 있으면 그쪽으로(첫 단의 왼쪽은 통로가 없어 쓰지 않는다)
    if (!force && !room(b, want) && room(b, other)) side = other
    const n = used(b, side); port.set(`${b.id}:${side}`, n + 1)
    const sl = slotsOf(b, side)
    return { side, y: b.y + H / 2 + sl[n % sl.length] }
  }
  // 끝점 쪽 통로: 오른쪽이면 그 단 오른쪽 통로, 왼쪽이면 왼쪽 단의 통로
  const gapOf = (b: LaneBox, side: 'l' | 'r') => (side === 'r' ? colOf(b.x) : colOf(b.x) - 1)
  // 사이 단(c0 < c < c1)을 가로로 건널 높이: 칸 둘레 밖, 이미 쓴 건널 높이와 LANE 넘게 떨어진 곳 가운데 want에 가장 가까운 곳
  const crossUsed: number[] = []
  const below = new Map<string, number>() // 구역(머리줄 아래 y) → 열 아래로 건넌 선 수
  const crossY = (c0: number, c1: number, want: number, range: [number, number] | null) => {
    const iv = [...busy.slice(c0 + 1, c1).flat(), ...(o.blocked ?? [])].sort((p, q) => p[0] - q[0])
    const free: [number, number][] = []
    let at = 0
    for (const [s, e] of iv) { if (s > at) free.push([at, s]); at = Math.max(at, e) }
    free.push([at, Infinity])
    // 칸 사이 틈(DESIGN.md W83): 빈 높이 24px 이상이면 그 가운데로 한 줄, 44px 이상이면 20px 간격으로 더(free는 이미 양쪽 12px을 뺀 값).
    // want에 가까운 틈부터, 한 틈 안에서는 가운데에서 바깥으로
    const dist = ([s0, e0]: [number, number]) => (want < s0 ? s0 - want : want > e0 ? want - e0 : 0)
    const cands: number[] = []
    for (const [s0, e0] of [...free].sort((p, q) => dist(p) - dist(q))) {
      const base = Number.isFinite(e0) ? (s0 + e0) / 2 : Math.max(want, s0)
      for (let k = 0; k < 40; k++) for (const v of k ? [base - k * LANE / 2, base + k * LANE / 2] : [base]) if (v >= s0 && v <= e0) cands.push(v)
    }
    // 자기 프로젝트 묶음 안에서만(DESIGN.md W83 검토 12/7): 머리줄 아래 ~ 「끝남 보기」 줄 위, 열 위(첫 칸보다 위)로는 돌지 않는다.
    // 열 아래 틈이 모자라면 그 묶음 아래를 늘려 달라고 알린다(below, Dashboard가 20px씩 늘림)
    let ok = cands
    let lastBottom = -Infinity
    if (range) {
      const inCols = busy.slice(c0 + 1, c1).flat().filter(([s0, e0]) => e0 > range[0] && s0 < range[1])
      const firstTop = inCols.length ? Math.min(...inCols.map(([s0]) => s0)) : range[0]
      lastBottom = inCols.length ? Math.max(...inCols.map(([, e0]) => e0)) : range[0]
      ok = cands.filter((v) => v >= firstTop && v <= range[1] - M)
    }
    const best = ok.find((v) => crossUsed.every((u) => Math.abs(u - v) >= LANE))
    if (range) {
      const k = String(range[0])
      if (best == null || best >= lastBottom) below.set(k, (below.get(k) ?? 0) + 1)
      if (best == null) { const y = Math.max(lastBottom, ...crossUsed.filter((u) => u >= lastBottom).map((u) => u + LANE)); crossUsed.push(y); return y }
    }
    const y = best ?? Math.max(at, want) + crossUsed.length * LANE
    crossUsed.push(y)
    return y
  }

  // 1) 토막 뼈대: 끝점마다 가장자리·통로를 정하고, 두 통로가 같으면 세로 한 토막, 다르면 그 사이 단들을 가로로 건너는 두 토막.
  //    세로 토막은 (통로, 위, 아래)만 정하고 x는 나중에 레인으로
  type End = { box: LaneBox; side: 'l' | 'r'; y: number; gap: number }
  type Plan = { a: End; b: End; seg: number } | { a: End; b: End; yc: number; sa: number; sb: number }
  const segs: Seg[] = []
  const addSeg = (talk: number, gap: number, y0: number, y1: number) => { segs.push({ talk, gap, y0: Math.min(y0, y1), y1: Math.max(y0, y1), lane: 0 }); return segs.length - 1 }
  const end = (box: LaneBox, want: 'l' | 'r', force = false): End => { const { side, y } = take(box, want, force); return { box, side, y, gap: gapOf(box, side) } }
  const plans: (Plan | null)[] = talks.map((t, i) => {
    const A = boxes.get(t.a), B = boxes.get(t.b)
    if (!A || !B || A === B) return null
    const ca = colOf(A.x), cb = colOf(B.x)
    // 같은 단이면 두 끝점을 같은 쪽 가장자리에(DESIGN.md W83): 둘 다 오른쪽에 자리가 있으면 오른쪽, 아니면 왼쪽. 한 통로 안 세로 한 토막으로 끝난다
    const same = ca === cb
    const sameSide: 'l' | 'r' = !same || (room(A, 'r') && room(B, 'r')) || !(room(A, 'l') && room(B, 'l')) ? 'r' : 'l'
    const a = same ? end(A, sameSide, true) : end(A, ca < cb ? 'r' : 'l')
    const b = same ? end(B, sameSide, true) : end(B, ca < cb ? 'l' : 'r')
    if (same && a.gap === b.gap) { const k = addSeg(i, a.gap, a.y, b.y); segs[k].mid = sameSide === 'l'; return { a, b, seg: k } }
    if (a.gap === b.gap) return { a, b, seg: addSeg(i, a.gap, a.y, b.y) }
    const [g0, g1] = a.gap < b.gap ? [a.gap, b.gap] : [b.gap, a.gap]
    const [y0, y1] = a.gap < b.gap ? [a.y, b.y] : [b.y, a.y]
    // 통로 g0과 g1 사이의 단(g0+1 … g1)을 건넌다
    const yc = crossY(g0, g1 + 1, (y0 + y1) / 2, o.within?.(t.a, t.b) ?? null)
    return { a, b, yc, sa: addSeg(i, a.gap, a.y, yc), sb: addSeg(i, b.gap, yc, b.y) }
  })

  // 2) 레인: 통로마다 짧은 토막부터 안쪽 레인, 세로로 겹치는(LANE 안쪽까지) 토막이 쓴 레인은 피한다
  const order = segs.map((_, i) => i).sort((p, q) => (segs[p].y1 - segs[p].y0) - (segs[q].y1 - segs[q].y0))
  const placed: number[] = []
  for (const i of order) {
    const s = segs[i]
    const max = s.gap >= last ? OUTER : INNER
    const used = new Set(placed.filter((j) => segs[j].gap === s.gap && segs[j].y0 - LANE / 2 <= s.y1 && s.y0 <= segs[j].y1 + LANE / 2).map((j) => segs[j].lane))
    const pref = s.mid && max >= 3 ? [1, 0, 2] : [...Array(max).keys()]
    s.lane = pref.find((k) => !used.has(k)) ?? max - 1
    placed.push(i)
  }

  // 3) 꺾은선(늘 a → b)
  let maxX = 0
  const routes = plans.map((p) => {
    if (!p) return null
    const edge = (e: End) => (e.side === 'r' ? e.box.x + W + TIP : e.box.x - TIP)
    let pts: Pt[]
    if ('seg' in p) {
      const x = laneX(segs[p.seg].gap, segs[p.seg].lane)
      pts = [[edge(p.a), p.a.y], [x, p.a.y], [x, p.b.y], [edge(p.b), p.b.y]]
    } else {
      const xa = laneX(segs[p.sa].gap, segs[p.sa].lane), xb = laneX(segs[p.sb].gap, segs[p.sb].lane)
      pts = [[edge(p.a), p.a.y], [xa, p.a.y], [xa, p.yc], [xb, p.yc], [xb, p.b.y], [edge(p.b), p.b.y]]
    }
    for (const [x] of pts) maxX = Math.max(maxX, x)
    return { pts, d: roundPath(pts, R) }
  })
  return { routes, maxX, below }
}
