// 서브에이전트만 일하는 중(1.2.0, DESIGN 「서브에이전트만 일하는 중」, 서버 검토 subOnly·subRunning).
// 상태는 일하는 중(running) 그대로이고, 아이콘·이름만 「두 줄」로 다르다. 판정은 순수 함수(scripts/subOnly.test.ts).

type T = { status: string; subOnly?: boolean; subagents?: { running: number } }

/** 서브에이전트만 일하는 중이면 도는 서브에이전트 수, 아니면 0 */
export const subOnlyN = (t: T) => (t.status === 'running' && t.subOnly ? Math.max(0, t.subagents?.running ?? 0) : 0)

/** 글을 보낸 세션의 안내 줄 N: 보낸 표시가 있고 서브에이전트가 아직 돌면 그 수(살아서 줄고 0이면 사라짐). 처음 값은 보낼 때의 N(디스패처 subRunning) */
export function subLineN(sent: number | undefined, t: { subagents?: { running: number } } | undefined): number {
  if (!sent) return 0
  const live = t?.subagents?.running
  return typeof live === 'number' ? Math.max(0, live) : sent
}

// 보낸 세션 표시(세션 id·liveId → 보낼 때의 N). 0이 되면 지운다
const sentMap = new Map<string, number>()
const fns = new Set<() => void>()
export function markSubSent(id: string | undefined, n: number) {
  if (!id || !(n > 0)) return
  sentMap.set(id, n); fns.forEach((f) => f())
}
export const subSent = (t: { id: string; liveId?: string }) => sentMap.get(t.id) ?? (t.liveId ? sentMap.get(t.liveId) : undefined)
export function clearSubSent(t: { id: string; liveId?: string }) {
  if (sentMap.delete(t.id) || (t.liveId && sentMap.delete(t.liveId))) fns.forEach((f) => f())
}
export const onSubSent = (f: () => void) => { fns.add(f); return () => { fns.delete(f) } }
