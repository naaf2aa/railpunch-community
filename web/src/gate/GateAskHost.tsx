// 휴대폰 입력 관문(⑦ phoneGate) 시트를 띄우는 곳. live.ts의 gated()가 403 gate-required를 받으면 여기로 묻는다.
// 통과하면 true(부른 쪽이 한 번 다시 보낸다), 닫으면 false. 문구는 Mac이 준 display(「R-xx 세션에 글 넣기」 등)를 그대로 보인다.
import { useEffect, useRef, useState } from 'react'
import { setGateAsker } from '../live'
import { refreshGateStatus } from './gate'
import { link } from '../rtcLink'
import { t as tr } from '../i18n/core'
import { GateSheet } from './GateSheet'
import { DecideReqs } from './DecideReqs'

/** ticketOf: 세션 id → 화면 번호(R-xx). 시트 요약 「R-xx 세션에 글 넣기」 / 「R-xx 세션 허용 답하기」(DESIGN) */
export function GateAskHost({ ticketOf }: { ticketOf?: (sid: string) => string | undefined } = {}) {
  const [ask, setAsk] = useState<{ kind: 'input' | 'answer'; ref: string } | null>(null)
  const done = useRef<((ok: boolean) => void) | null>(null)
  useEffect(() => {
    setGateAsker((kind, ref) => new Promise<boolean>((res) => {
      done.current?.(false)
      done.current = res
      setAsk({ kind, ref })
    }))
    // 터미널 원시 입력(rtc in)이 막히면 HTTP 응답이 없어 서버가 {t:"gate",op:"need",kind,ref}를 보낸다. 막힌 키는 버려졌으니 통과 뒤 다시 친다
    const off = link.onGate((m) => {
      if (m.op !== 'need' || done.current) return
      const kind = m.kind === 'answer' ? 'answer' : 'input'
      const ref = String(m.ref ?? m.s ?? '')
      if (!ref) return
      done.current = () => {}
      setAsk({ kind, ref })
    })
    return () => { setGateAsker(null); off() }
  }, [])
  const end = (ok: boolean) => { const f = done.current; done.current = null; setAsk(null); f?.(ok); if (ok) void refreshGateStatus().catch(() => {}) }
  const tk = ask ? ticketOf?.(ask.ref) : undefined
  const label = !ask ? '' : tk ? tr(ask.kind === 'input' ? 'gate.inputTitleFor' : 'gate.answerTitleFor', { t: tk }) : tr(ask.kind === 'input' ? 'gate.inputTitle' : 'gate.answerTitle')
  return (
    <>
      <DecideReqs />
      {ask && <GateSheet kind={ask.kind} remoteId={ask.ref} name={label} onPassed={() => end(true)} onClose={() => end(false)} />}
    </>
  )
}
