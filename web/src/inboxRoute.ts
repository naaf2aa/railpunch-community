// 휴대폰(760px 이하) 메시지함 경로(W32, 디자인 휴대폰 메시지함 기준 ④).
// 화면은 상대 목록 → 두 세션 대화로 앞으로 밀어 넣고, 뒤로 가기는 브라우저 뒤로(history)다.
import { useEffect, useState } from 'react'

export interface InboxScreen { session: string; peer?: string }

const KEY = 'rpInbox'
export const narrow = () => matchMedia('(max-width: 760px)').matches

let cur: InboxScreen | null = (history.state as Record<string, unknown> | null)?.[KEY] as InboxScreen ?? null
const subs = new Set<(s: InboxScreen | null) => void>()
const set = (s: InboxScreen | null) => { cur = s; for (const f of subs) f(s) }

window.addEventListener('popstate', (e) => set((e.state as Record<string, unknown> | null)?.[KEY] as InboxScreen ?? null))

/** 메시지함 화면을 하나 앞으로 연다(상대 목록, peer가 있으면 대화) */
export function openInbox(session: string, peer?: string) {
  const s: InboxScreen = peer ? { session, peer } : { session }
  history.pushState({ ...(history.state ?? {}), [KEY]: s }, '')
  set(s)
}

/** 뒤로(브라우저 뒤로와 같다) */
export function inboxBack() {
  if (cur) history.back()
}

/** 메시지함을 모두 닫는다(세션 열기 등). 쌓인 화면 수만큼 뒤로 */
export function closeInbox() {
  if (!cur) return
  const n = cur.peer ? 2 : 1
  history.go(-n)
}

export function useInboxRoute() {
  const [s, setS] = useState(cur)
  useEffect(() => { subs.add(setS); setS(cur); return () => { subs.delete(setS) } }, [])
  return s
}
