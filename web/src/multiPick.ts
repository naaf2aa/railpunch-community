import type { Ticket } from './model.ts'

// model.ts isShell과 같은 셋(시험이 model.ts를 런타임으로 읽지 않게 여기 둔다)
const isShell = (a: string) => a === 'zsh' || a === 'bash' || a === 'shell'

// 세션 여러 개 고르기(DESIGN 「### 세션 여러 개 고르기」, 1.3.0 다음 판). 화면을 모르는 규칙만.
// 고름은 고른 차례대로 둔다(나란히 보기: 먼저 고른 세션이 위 칸).

/** 지금 보고 있는 세션(Mac 화면에서 열린 세션·아래 칸)은 고르지 않는다(12/12 사용자 결정: 고르고 끝내다 보던 세션까지 끝냄, 검토·검토).
 *  전에는 ⌘+클릭이 열어 둔 세션도 함께 넣었다(파인더 흉내) — 그 규칙을 뺐다 */
const NONE: ReadonlySet<string> = new Set()

/** ⌘+클릭: 더하거나 뺀다. 보고 있는 세션(blocked)은 더하지 않는다 */
export function pickToggle(picked: readonly string[], id: string, blocked: ReadonlySet<string> = NONE): string[] {
  if (picked.includes(id)) return picked.filter((x) => x !== id)
  if (blocked.has(id)) return [...picked]
  return [...picked, id]
}

/** ⇧+클릭·⇧+↑↓: 마지막으로 고른 줄(anchor)부터 id까지 지금 목록 차례대로 더한다. anchor가 목록에 없으면 id 하나.
 *  보고 있는 세션(blocked)은 범위 안에 있어도 건너뛴다(기준 줄로는 쓸 수 있다) */
export function pickRange(order: readonly string[], picked: readonly string[], anchor: string | null, id: string, blocked: ReadonlySet<string> = NONE): string[] {
  const a = anchor && order.includes(anchor) ? anchor : null
  const ok = (x: string) => !picked.includes(x) && !blocked.has(x)
  if (!a) return ok(id) ? [...picked, id] : [...picked]
  const i = order.indexOf(a)
  const j = order.indexOf(id)
  if (j < 0) return [...picked]
  const span = (i <= j ? order.slice(i, j + 1) : order.slice(j, i + 1).reverse())
  return [...picked, ...span.filter(ok)]
}

/** ⌘A·「모두 고르기」: 보이는 줄 차례에서 보고 있는 세션을 뺀다 */
export function pickAll(order: readonly string[], blocked: ReadonlySet<string> = NONE): string[] {
  return order.filter((x) => !blocked.has(x))
}

/** 고르는 동안 보고 있는 세션이 바뀌면(알림·키보드로 열기 등) 그 세션은 고름에서 뺀다. 그대로면 같은 배열 */
export function pickUnblock(picked: readonly string[], blocked: ReadonlySet<string>): readonly string[] {
  return picked.some((x) => blocked.has(x)) ? picked.filter((x) => !blocked.has(x)) : picked
}

/** 목록에서 사라진(지워진) 세션은 고름에서 뺀다. 그대로면 같은 배열 */
export function pickPrune(picked: readonly string[], alive: ReadonlySet<string>): readonly string[] {
  return picked.every((x) => alive.has(x)) ? picked : picked.filter((x) => alive.has(x))
}

export type BulkKind = 'send' | 'archive' | 'end' | 'trash'
export type SkipWhy = 'shell' | 'decide' | 'done' | 'gate' | 'via' | 'cant'
export interface BulkPlan {
  go: Ticket[]
  skip: Record<SkipWhy, Ticket[]>
}

/**
 * 일괄 동작 대상 나누기. 빠지는 까닭:
 * - shell: 같은 글 보내기에서 셸·원격 셸(「셸에도 보내기」를 켜면 듦)
 * - decide: 중대 결정을 기다리는 세션(허락·결정은 일괄로 만들지 않는다)
 * - done: 끝난 세션(보내기·끝내기)
 * - gate: 휴대폰에서 본인 확인이 걸리는 보내기(원격 세션·관문 켠 프로젝트, input 관문). 세션 하나에 확인 하나라 1차에서 뺀다.
 *   끝내기는 서버 endSession에 관문이 없어 빼지 않는다(단건과 같음)
 * - via: 휴대폰의 다른 Mac(위성) 세션 보관·지우기(viaHide.ts VIA_HIDDEN, 서버가 403). 끝내기는 VIA_KEPT라 든다
 * - cant: 이 기기에서 할 수 없는 것(연결 없음·끊긴 다른 Mac)
 */
export function bulkPlan(kind: BulkKind, ts: readonly Ticket[], o: { phone: boolean; shellOn?: boolean; gated?: (t: Ticket) => boolean }): BulkPlan {
  const skip: BulkPlan['skip'] = { shell: [], decide: [], done: [], gate: [], via: [], cant: [] }
  const go: Ticket[] = []
  for (const t of ts) {
    const why = skipWhy(kind, t, o)
    if (why) skip[why].push(t)
    else go.push(t)
  }
  return { go, skip }
}

function skipWhy(kind: BulkKind, t: Ticket, o: { phone: boolean; shellOn?: boolean; gated?: (t: Ticket) => boolean }): SkipWhy | null {
  const live = !!t.liveId && !t.mac?.off
  if (kind === 'send') {
    if (t.status === 'done') return 'done'
    if (!live) return 'cant'
    if (t.need?.kind === 'decide') return 'decide'
    if (isShell(t.agent) && !o.shellOn) return 'shell'
    if (o.phone && (!!t.remote || !!o.gated?.(t))) return 'gate'
    return null
  }
  if (kind === 'end') {
    if (t.status === 'done') return 'done'
    if (!live) return 'cant'
    return null
  }
  // 보관·지우기: 휴대폰 + 다른 Mac 세션은 서버가 막는다(viaHide.ts VIA_HIDDEN)
  if (o.phone && t.mac) return 'via'
  if (!live) return 'cant'
  return null
}

/** 맡긴 일이 아직 끝나지 않은 세션 수(보관·끝내기·지우기 경고 한 줄, 빼지 않는다. Life owed와 같은 판정) */
export const owedCount = (ts: readonly Pick<Ticket, 'replyTo' | 'replied'>[]) => ts.filter((t) => !!t.replyTo && !t.replied).length

export const skipCount = (p: BulkPlan) => Object.values(p.skip).reduce((n, x) => n + x.length, 0)

/** 차례로 부르되 동시에 limit개까지. 결과는 들어온 차례대로 */
export async function runPool<T>(items: readonly T[], limit: number, fn: (x: T) => Promise<void>, onDone?: (n: number) => void): Promise<{ item: T; err?: string }[]> {
  const out: { item: T; err?: string }[] = items.map((item) => ({ item }))
  let next = 0
  let done = 0
  const worker = async () => {
    while (next < items.length) {
      const i = next++
      try { await fn(items[i]) } catch (e) { out[i].err = (e as Error)?.message || String(e) }
      onDone?.(++done)
    }
  }
  await Promise.all(Array.from({ length: Math.min(limit, items.length) }, worker))
  return out
}
