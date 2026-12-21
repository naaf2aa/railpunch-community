// 업데이트 노트(1.1.4): 저장소 notes/*.md를 웹 묶음에 넣는다(오프라인에서도 보이게). 판단은 notesPlan.ts
import { collect } from './notesFormat.ts'
import { cardPlan, currentVersion, type NoteSet } from './notesPlan.ts'

/** vite.config.ts define: 빌드 때 RAILPUNCH_VERSION(release-mac.sh가 넘김), 없으면 '' */
declare const __RP_VERSION__: string

const RAW = import.meta.glob('../../notes/*.md', { query: '?raw', import: 'default', eager: true }) as Record<string, string>
export const NOTES: NoteSet = collect(Object.entries(RAW).map(([path, text]) => ({ name: path.split('/').pop() ?? '', text })))
/** 지금 판(빌드 때 RAILPUNCH_VERSION, 없으면 가장 높은 노트 판) */
export const APP_VERSION = currentVersion(__RP_VERSION__, NOTES)

const KEY = 'rp.notes.seen'
/** 앱을 열 때 한 번: 카드를 띄울지. 처음 설치면 지금 판만 적고 띄우지 않는다 */
export function startPlan(): { version: string; skipped: number } | null {
  let seen: string | null = null
  try { seen = localStorage.getItem(KEY) } catch { return null }
  const p = cardPlan(seen, APP_VERSION, NOTES)
  if (p.remember) try { localStorage.setItem(KEY, p.remember) } catch { /* 저장 못 하면 다음에 다시 판단 */ }
  return p.show ? { version: APP_VERSION, skipped: p.skipped } : null
}
/** 닫거나 [전체 보기]를 누르면 그 판은 다시 띄우지 않는다 */
export function markSeen(version: string) { try { localStorage.setItem(KEY, version) } catch { /* 무시 */ } }
