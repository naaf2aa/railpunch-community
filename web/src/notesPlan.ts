// 업데이트 노트(1.1.4) 판단: 카드를 띄울지, 건너뛴 판 수, 카드에 넣을 항목. 브라우저 API를 쓰지 않아 node 시험에서 그대로 읽는다.
// 형식·고르기는 edge/src/notesFormat.ts(railpun.ch/notes와 같은 원본·같은 규칙)
import { byNewest, pick, versions, VERSION_RE, type Note, type NoteSet } from './notesFormat.ts'

export { pick, versions }
export type { Note, NoteSet }

/** 지금 판: 넷째 숫자까지 포함한 릴리스 번호 RAILPUNCH_VERSION, 없으면(개발판·edge 배포) 묶인 노트 중 가장 높은 판 */
export const currentVersion = (built: string, set: NoteSet): string => (VERSION_RE.test(built) ? built : versions(set)[0] ?? '')

/** 카드를 띄울지. seen = 마지막으로 본 판(null이면 처음 설치: 띄우지 않고 지금 판만 적는다).
 *  지금 판이 본 판보다 높고 그 판 노트가 있을 때만. skipped = 그 사이에 건너뛴 판 수(노트가 있는 판만 센다) */
export function cardPlan(seen: string | null, current: string, set: NoteSet): { show: boolean; skipped: number; remember: string | null } {
  if (!VERSION_RE.test(current)) return { show: false, skipped: 0, remember: null }
  if (seen === null || !VERSION_RE.test(seen)) return { show: false, skipped: 0, remember: current }
  if (byNewest(seen, current) <= 0) return { show: false, skipped: 0, remember: null } // 같은 판이거나 더 낮은 판(되돌림)
  if (!set[current]) return { show: false, skipped: 0, remember: current }
  const skipped = versions(set).filter((v) => byNewest(v, current) > 0 && byNewest(seen, v) > 0).length
  return { show: true, skipped, remember: null }
}

/** 카드에 넣을 항목: 새로 먼저, 합쳐 max개까지. more = 못 넣은 개수 */
export function cardItems(note: Note, max: number): { added: string[]; fixed: string[]; more: number } {
  const added = note.added.slice(0, max)
  const fixed = note.fixed.slice(0, Math.max(0, max - added.length))
  return { added, fixed, more: note.added.length + note.fixed.length - added.length - fixed.length }
}
