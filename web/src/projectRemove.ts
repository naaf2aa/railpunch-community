// 프로젝트 목록에서 빼기(1.2.0, DESIGN 「프로젝트 목록에서 빼기」, 서버 DELETE /api/projects/{id}). 판정만 모은 순수 파일(node 시험).
import type { Ticket } from './model'

/** 막는 세션: 이 Mac의 이 프로젝트 세션 가운데 끝나지 않은 것 + 서버가 409로 알려 준 번호(목록에서 끝난 것으로 보이면 뺀다) */
export function blockers(projectId: string, tickets: Pick<Ticket, 'id' | 'projectId' | 'status' | 'mac'>[], server: readonly string[] = []): string[] {
  const live = tickets.filter((t) => !t.mac && t.projectId === projectId && t.status !== 'done').map((t) => t.id)
  const ended = new Set(tickets.filter((t) => t.status === 'done').map((t) => t.id))
  const out = [...live]
  for (const id of server) if (!out.includes(id) && !ended.has(id)) out.push(id)
  return out
}

/** 7개가 넘으면 앞 6개 + 「외 N개」 */
export function shortList(ids: readonly string[]): { shown: string[]; more: number } {
  return ids.length > 7 ? { shown: ids.slice(0, 6), more: ids.length - 6 } : { shown: [...ids], more: 0 }
}

/** DELETE 실패: 409면 막힘(세션 번호), 그 밖은 서버 글 */
export function removeFail(data: Record<string, unknown> | undefined): { blocked: string[] } | null {
  if (data?.code !== 'has-sessions') return null
  return { blocked: Array.isArray(data.sessions) ? data.sessions.filter((x): x is string => typeof x === 'string') : [] }
}

/** 보관함 [다시 열기]를 끌지: 뺀 프로젝트로 알려졌거나, 목록을 받았는데 그 프로젝트가 없음 */
export function reopenGone(projectId: string, listed: readonly { id: string }[], gone: (id: string) => unknown): boolean {
  if (!projectId) return false
  if (gone(projectId)) return true
  return listed.length > 1 && !listed.some((p) => p.id === projectId) // 처음 「기본」 하나만 있을 때는 아직 못 받은 것
}
