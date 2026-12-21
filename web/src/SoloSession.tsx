// 세션 하나만 보는 새 창(W61, /?session=<티켓 id>). 사이드바·거르기 없이 세션 머리줄 + 작업 칸(터미널·파일·변경) + 이어 보내기.
// 인증·연결·목록은 본 화면(App)과 같고, 화면만 Detail 하나. 창 제목은 세션 이름(앱이 창 제목으로 씀).
import { useEffect, useState, type ReactNode } from 'react'
import type { Ticket } from './model'
import { t as tr } from './i18n/core'
import { api, stateToPatch, toTicket } from './live'

export const soloSessionId = (): string | null => {
  const v = new URLSearchParams(location.search).get('session')
  return v && /^[\w.:-]{1,80}$/.test(v) ? v : null
}

/** ticket이 없으면(아직 목록 전·없는 세션) 잠깐 기다렸다가 안내. 끝난 세션도 안내 */
export function SoloSession({ id, ticket, ready, children }: { id: string; ticket: Ticket | undefined; ready: boolean; children: ReactNode }) {
  const [waited, setWaited] = useState(false)
  useEffect(() => { const h = window.setTimeout(() => setWaited(true), 4000); return () => clearTimeout(h) }, [])
  useEffect(() => { document.title = ticket ? `${ticket.text || id} · Railpunch` : 'Railpunch' }, [ticket, id])
  const gone = !ticket ? (ready && waited) : ticket.status === 'done' && !ticket.liveId
  // 휴대폰 폭에서는 상세가 app--detail 아래에서만 보이므로(styles.css 휴대폰 규칙) 같은 이름을 붙여 같은 배치로 그린다(W65 확인 중 발견)
  if (ticket && !gone) return <div className="solo app--detail">{children}</div>
  return (
    <main className="solo solo--msg">
      <p className="solo__msg" role="status">{!ticket && !gone ? tr('solo.loading') : tr('solo.gone')}</p>
      {gone && <a className="btn btn--ghost btn--sm" href="/">{tr('solo.openApp')}</a>}
    </main>
  )
}

/** 이지 비서 세션(kind assistant)은 보통 목록에서 빠진다(서버 listSessions). 목록에 없으면 ?assistant=1로 그 비서 세션만 찾아 2초마다 다시 읽는다.
 *  12/13 첫 이지 실기: 비서가 Claude 폴더 신뢰 화면에 멈췄는데 이지 「답하기」·세션 창이 「없어짐」으로 끝나 사람이 터미널에서 답할 길이 없었다.
 *  신뢰 화면에는 대신 답하지 않는다: 이 화면이 그 터미널을 열고 사람이 직접 답한다. looked: 한 번이라도 찾아봤나(없어짐 안내를 그때부터) */
export function useAssistantTicket(id: string, found: Ticket | undefined, tk: string | null): { ticket: Ticket | undefined; looked: boolean } {
  const [t, setT] = useState<Ticket | undefined>()
  const [looked, setLooked] = useState(false)
  const has = !!found
  useEffect(() => {
    if (has || !tk) return
    let stop = false
    const load = async () => {
      try {
        const s = (await api.sessionsAll(tk)).find((x) => x.id === id && x.kind === 'assistant')
        if (stop) return
        if (s) { const b = toTicket(s); setT({ ...b, ...(stateToPatch(s, b) ?? {}) }) } else setT(undefined)
      } catch { /* 다음 차례에 다시 */ }
      if (!stop) setLooked(true)
    }
    void load()
    const h = window.setInterval(() => void load(), 2000)
    return () => { stop = true; clearInterval(h) }
  }, [id, has, tk])
  return { ticket: has ? undefined : t, looked }
}

/** 세션 창·이지 자세히 보기: 보통 목록에서 찾고, 없으면 비서 세션까지 찾아 본다 */
export function SoloFind({ id, tickets, liveToken, fallback, children }: { id: string; tickets: Ticket[]; liveToken: string | null; fallback?: Ticket; children: (t: Ticket) => ReactNode }) {
  const found = tickets.find(x => !x.mac && x.taskLife?.history?.includes(id)) ?? tickets.find((x) => x.id === id || x.liveId === id)
  const extra = useAssistantTicket(id, found, liveToken)
  const st = found ?? extra.ticket ?? fallback
  return <SoloSession id={id} ticket={st} ready={!!liveToken && (!!found || extra.looked)}>{st && children(st)}</SoloSession>
}
