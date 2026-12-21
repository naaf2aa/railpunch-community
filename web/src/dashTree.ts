// 대시보드 나무(1.2.0, 12/10 사용자 요청, DESIGN 「대시보드 나무」 검토): 세션이 만든 세션은 만든 세션 밑 가지로,
// 아무도 만들지 않은 세션은 맨 위 칸(1단)에 나란히(뿌리 여럿). 깊이는 4단까지(뿌리=1단).
// 5단 이하는 새 열을 두지 않고 4단 조상 칸 바로 아래 같은 4단 열에 나무 순서로 잇는다(tail, 실선 없음, 칸에 진짜 부모 번호).
// 예전 규칙(부모 없으면 처음 연 세션 밑, 부모가 나보다 늦게 생겼으면 무시) 때문에, 다시 열려 번호가 바뀐 R-09(→R-09-r432)의
// 자식들이 부모를 잃고 한 세션 밑에 일렬로 섰다. 판단은 여기 하나로 두고 iOS Dashboard.swift가 같은 규칙을 따른다.
/** reopenOf: 보관함에서 다시 연 세션의 옛 번호(서버 meta.reopenOf). 없으면 번호 꼴 「<옛 번호>-r<숫자>」로 찾는다 */
export interface TreeItem { id: string; taskLife?: { history?: string[] }; parentId?: string; reopenOf?: string; reopenAncestors?: string[]; createdAt: number }
export interface TreeNode<T extends TreeItem> {
  t: T
  kids: TreeNode<T>[]
  /** 0 = 1단(뿌리). 3(4단)을 넘지 않는다 */
  depth: number
  /** 4단 칸 바로 아래 같은 열에 잇는 5단 이하 자손(나무 순서). 4단 칸에만 */
  tail?: TreeNode<T>[]
  /** tail 칸의 진짜 부모 번호(칸에 표시) */
  from?: string
  /** 부모가 목록에 없음(지워짐·다른 프로젝트·다른 Mac): 뿌리로 두고 툴팁·aria에만 남길 부모 번호 */
  lost?: string
}

/** 깊이 한도(뿌리=1단) */
export const MAX_DEPTH = 4

const esc = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

/** 목록에 있는 부모 번호. 부모로 치는 세션은 같은 목록(같은 Mac·같은 프로젝트)에 있고 나보다 먼저(같은 시각 포함) 생긴 것.
 *  부모가 목록에 없으면 다시 연 세션을 찾는다(여럿이면 가장 늦게 연 것): 재개 이력에 그 번호가 있는 세션을 우선한다.
 *  옛 -r 번호는 이력에 남은 번호에도 적용한다. 새 네 자리 코드는 모양으로 관계를 추측하지 않는다.
 *  다시 연 세션은 createdAt이 다시 연 시각이라 시각을 보지 않는다(고리는 parentsOf가 막음) */
export function findParent<T extends TreeItem>(t: T, byId: Map<string, T>): string | undefined {
  const p = t.parentId
  if (!p || p === t.id) return undefined
  const direct = byId.get(p)
  if (direct) return direct.createdAt <= t.createdAt ? p : undefined
  const latest = (ok: (x: T) => boolean) => {
    let best: T | undefined
    for (const x of byId.values()) if (x.id !== t.id && ok(x) && (!best || x.createdAt > best.createdAt || (x.createdAt === best.createdAt && x.id > best.id))) best = x // 같은 시각이면 번호가 큰 것(iOS DashTree와 같게)
    return best?.id
  }
  const re = new RegExp(`^${esc(p)}(?:-r\\d+)+$`)
  return latest((x) => x.taskLife?.history?.includes(p) === true)
    ?? latest((x) => x.reopenOf === p || !!x.reopenAncestors?.includes(p))
    ?? latest((x) => re.test(x.id) || re.test(x.reopenOf ?? '') || !!x.reopenAncestors?.some((id) => re.test(id)))
}

/** 세션 → 나무 위 부모(목록에 있고 고리가 없는 것만). 만든 순서로 하나씩 정하고, 부모를 거슬러 올라가 자기에게 돌아오면 버린다 */
export function parentsOf<T extends TreeItem>(ts: T[]): Map<string, string> {
  const byId = new Map(ts.map((t) => [t.id, t]))
  const up = new Map<string, string>()
  for (const t of [...ts].sort((a, b) => a.createdAt - b.createdAt || (a.id < b.id ? -1 : 1))) {
    const p = findParent(t, byId)
    if (!p) continue
    let c: string | undefined = p
    let loop = false
    for (let i = 0; c && i <= ts.length; i++) { if (c === t.id) { loop = true; break } c = up.get(c) }
    if (!loop) up.set(t.id, p)
  }
  return up
}

/** 끝남 접기(W21): 끝난 세션은 살아 있는 세션의 조상일 때만 남긴다(조상은 parentsOf와 같은 규칙) */
export function keepForLive<T extends TreeItem>(ts: T[], done: (t: T) => boolean): Set<string> {
  const up = parentsOf(ts)
  const keep = new Set<string>()
  for (const t of ts) {
    if (done(t)) continue
    let c: string | undefined = t.id
    for (let i = 0; c && !keep.has(c) && i <= ts.length; i++) { keep.add(c); c = up.get(c) }
  }
  return keep
}

/** 나무들(뿌리 여럿). 뿌리 사이와 같은 부모 아래는 cmp(확인 필요 → 일하는 중 → 대기 → 쉬는 중 → 끝남, 같으면 먼저 연 세션) */
export function forest<T extends TreeItem>(ts: T[], cmp: (a: T, b: T) => number): TreeNode<T>[] {
  const up = parentsOf(ts)
  const nodes = new Map(ts.map((t) => [t.id, { t, kids: [], depth: 0 } as TreeNode<T>]))
  const roots: TreeNode<T>[] = []
  for (const t of ts) {
    const n = nodes.get(t.id)!
    const p = up.get(t.id)
    if (p) nodes.get(p)!.kids.push(n)
    else { if (t.parentId && t.parentId !== t.id) n.lost = t.parentId; roots.push(n) }
  }
  const sort = (xs: TreeNode<T>[]) => xs.sort((a, b) => cmp(a.t, b.t))
  // 4단 칸 아래 자손을 나무 순서(깊이 먼저, 같은 부모 안은 cmp)로 펴서 tail에 둔다
  const spread = (n: TreeNode<T>, out: TreeNode<T>[]) => {
    for (const k of sort(n.kids)) { k.depth = MAX_DEPTH - 1; k.from = n.t.id; out.push(k); spread(k, out) }
    n.kids = []
  }
  const order = (n: TreeNode<T>, d: number) => {
    n.depth = d
    if (d === MAX_DEPTH - 1) {
      const tail: TreeNode<T>[] = []
      spread(n, tail)
      if (tail.length) n.tail = tail
      return
    }
    sort(n.kids).forEach((k) => order(k, d + 1))
  }
  sort(roots).forEach((r) => order(r, 0))
  return roots
}

/** 위에서 아래로 편 줄(휴대폰 들여쓴 목록·iOS와 같은 순서): 칸, 그 자식들, 4단 칸 뒤에는 tail */
export function rowsOf<T extends TreeItem>(roots: TreeNode<T>[], out: TreeNode<T>[] = []): TreeNode<T>[] {
  for (const n of roots) { out.push(n); rowsOf(n.kids, out); if (n.tail) out.push(...n.tail) }
  return out
}
