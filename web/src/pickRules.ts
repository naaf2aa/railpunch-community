// 「있는 세션에 보내기」(1.2.0, DESIGN 「있는 세션에 보내기」) 판단: 목록에 넣을 세션, 순서, 고를 수 있는지, 고른 뒤 안내.
// 사람이 직접 고르는 목록이라 셸도 넣는다(「알아서」는 셸을 고르지 않는다 — reuseTicket). 브라우저 API를 쓰지 않아 node 시험이 그대로 읽는다.
import type { Ticket } from './model'
import type { Key } from './i18n/core'
import { shellAgent, waiting } from './reuseTicket.ts'

/** 목록 묶음 순서: 쉬는 중 → 확인 필요 → 일하는 중 → 대기 → 셸 */
export type PickGroup = 'idle' | 'needs' | 'running' | 'queued' | 'shell'
const ORDER: PickGroup[] = ['idle', 'needs', 'running', 'queued', 'shell']

export const groupOf = (t: Ticket): PickGroup =>
  shellAgent(t.agent) ? 'shell' : waiting(t) ? 'needs' : t.status === 'running' ? 'running' : t.status === 'queued' ? 'queued' : 'idle'

/** 목록에 보이는 세션: 「어느 Mac에서」로 고른 Mac의 세션만(macId 없으면 이 Mac, 있으면 그 일꾼 — 끊긴 일꾼 세션은 뺌, 1.2.0 ⑧).
 *  끝남·나누는 중·프로젝트 없는 것은 뺀다 */
export const listable = (t: Ticket, macId: string | null = null) =>
  (macId ? t.mac?.id === macId && !t.mac.off : !t.mac) && !!t.projectId && t.status !== 'done' && t.status !== 'dispatching'

/** 고를 수 있나. 1.2.0부터 확인 필요도 고른다: 서버가 줄에 세우고 창이 풀린 뒤 넣는다(검토, 키가 권한 메뉴로 들어가지 않음).
 *  「알아서」(reuseTicket.reusable)는 그대로 확인 필요를 뺀다 */
export const pickable = (t: Ticket, macId: string | null = null) => listable(t, macId) && !t.gateDead // 중대 결정 확인 꺼짐은 꺼짐(DESIGN)

const moved = (t: Ticket) => t.stateAt ?? t.idleAt ?? t.createdAt

/** 목록 순서: 묶음 차례, 같은 묶음 안에서는 최근 움직임 순 */
export function pickList(tickets: Ticket[], macId: string | null = null): Ticket[] {
  return tickets.filter((t) => listable(t, macId)).sort((a, b) => ORDER.indexOf(groupOf(a)) - ORDER.indexOf(groupOf(b)) || moved(b) - moved(a))
}

/** 찾기(세션이 8개를 넘을 때만 입력이 보인다): 번호·제목·세션 이름·프로젝트 이름에 들어 있으면 */
export const SEARCH_FROM = 8
export function pickFilter(list: Ticket[], q: string, projectName: (id: string | null) => string): Ticket[] {
  const s = q.trim().toLowerCase()
  if (!s) return list
  return list.filter((t) => [t.id, t.text, t.sessionName ?? '', projectName(t.projectId)].some((x) => x.toLowerCase().includes(s)))
}

/** 고른 줄 아래 안내(i18n 키와 값). 쉬는 중은 바로 보내니 없다 */
export function pickHint(t: Ticket): { key: Key; id: string } | null {
  const g = groupOf(t)
  if (g === 'idle') return null
  return { key: `quickRequest.pickHint_${g}` as Key, id: t.id }
}
