// ④ 본인 확인 시트(휴대폰 웹, DESIGN 「④ 본인 확인」). 원격지를 골라 [보내기] → 서버가 403 gate-required → 이 시트.
// begin{kind:"ssh-open", ref} → chal(display = Mac이 서명한 값에서 만든 문장) → 패스키 또는 PIN → ok → 부른 쪽이 open을 다시 부른다.
// 요약은 Mac이 준 display를 그대로 보인다(사람이 보는 값과 서명하는 값이 같게, ② 결정).
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { t as tr } from '../i18n/core'
import { gateErrText } from './text'
import { passkeyErrNode } from './passkeyErrText'
import { decideDisplay } from './decideText.ts'
import { ruleName } from './ruleName.ts'
import { useBackLayer } from '../backStack'
import { RemoteDot } from '../remote/RemoteDot'
import { canPasskey, gateAsk, markGateOff, passkeyAnswer, type GateChal, type GateReply } from './gate'
import { showLeft } from '../remote/rules'
import '../remote/remote.css'
import './gate.css'


export function GateSheet({ remoteId, name, title, color, kind = 'ssh-open', pinOnly = false, onPassed, onClose }: {
  /** ③ 관문 종류: ssh-open(원격지 열기)·input·answer(⑦ 휴대폰 입력)·decide(⑦ 중대 결정) */
  kind?: 'ssh-open' | 'ssh-open-group' | 'input' | 'answer' | 'decide'
  /** 관문 ref: 원격지 id, 에이전트를 바꿔 열면 「<id>/agent=<a>」(② C) */
  remoteId: string
  name: string
  /** 그룹 모두 접속이면 첫 줄 「<그룹> · 원격지 N곳」(DESIGN ⑧), 그 아래 첫 원격지 요약 */
  title?: string
  color?: string
  /** iOS처럼 PIN만(웹은 패스키가 없을 때) */
  pinOnly?: boolean
  onPassed: () => void
  onClose: () => void
}) {
  const [ch, setCh] = useState<GateChal | null>(null)
  const [mode, setMode] = useState<'pick' | 'pin'>('pick')
  const [pin, setPin] = useState('')
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState<ReactNode>('')
  const [left, setLeft] = useState<number | undefined>()
  const [locked, setLocked] = useState(false)
  const [fatal, setFatal] = useState('')
  const pinRef = useRef<HTMLInputElement>(null)
  // 취소·닫힘·unmount 뒤에는 늦게 온 ok·패스키 완료가 onPassed를 부르지 않는다(감사 r3 높음 1)
  const live = useRef(true)
  useEffect(() => () => { live.current = false }, [])
  const close = () => { live.current = false; onClose() }
  useBackLayer(true, close)

  const handle = (r: GateReply): boolean => {
    if (!live.current) return true
    if (r.op === 'ok') { live.current = false; onPassed(); return true }
    if (r.op === 'chal') {
      const c = r as GateChal
      setCh(c)
      const noPass = pinOnly || !canPasskey() || c.allow.length === 0
      if (noPass && c.pin) setMode('pin')
      if (noPass && !c.pin) setFatal(tr('gate.errNoMethod'))
      return true
    }
    const code = String((r as { code?: string }).code ?? '')
    if (code === 'gate-off' || code === 'gate-none') markGateOff(true)
    if (code === 'gate-locked') { setLocked(true); setMsg(''); return false }
    if (code === 'gate-bad') { const l = (r as { left?: number }).left; setLeft(l); setMsg(tr('gate.pinWrong')); return false }
    if (code === 'gate-expired' || code === 'gate-replay') { setMsg(tr('gate.errExpired')); return false }
    // 답을 검사하는 동안 Mac에서 끝내기·정책·등록이 바뀌었거나 다시 붙음(③ 감사 반영): begin부터 다시
    if (code === 'gate-ended') { setMsg(tr('gate.errEnded')); return false }
    // 화면이 숨겨져 lock을 보냈다(감사 ④-2): 이 확인은 끝. 시트를 닫아 늦은 답으로 열기를 잇지 않는다
    if (code === 'gate-hidden') { close(); return false }
    setFatal(gateErrText(code))
    return false
  }
  const begin = async () => {
    setBusy(true)
    try { const r = await gateAsk({ op: 'begin', kind, ref: remoteId }); handle(r) } finally { if (live.current) setBusy(false) }
  }
  useEffect(() => { void begin() }, []) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (mode === 'pin') pinRef.current?.focus() }, [mode, ch])

  // 도전값은 한 번만 쓰인다: 틀리거나 시간이 지나면 새로 받는다
  const answer = async (body: Record<string, unknown>) => {
    if (!ch || !live.current) return
    setBusy(true); setMsg('')
    try {
      const r = await gateAsk({ op: 'answer', cid: ch.cid, ...body })
      if (!handle(r) && r.op === 'err' && live.current) {
        const code = String((r as { code?: string }).code)
        if (code === 'gate-bad' || code === 'gate-expired' || code === 'gate-replay' || code === 'gate-ended') { setPin(''); setCh(null); handle(await gateAsk({ op: 'begin', kind, ref: remoteId })) }
      }
    } finally { if (live.current) setBusy(false) }
  }
  const askPasskey = async () => {
    if (!ch) return
    setMsg('')
    try { const pk = await passkeyAnswer(ch); if (live.current) await answer({ passkey: pk }) } catch (e) { if (live.current) setMsg(passkeyErrNode(e, { where: 'sheet', rpId: ch.allow[0]?.rpId, pin: !!ch.pin })) }
  }
  const onPin = (v: string) => {
    const d = v.replace(/\D/g, '').slice(0, 6)
    setPin(d)
    if (d.length === 6 && !busy) void answer({ pin: d })
  }

  return (
    <div className="scrim gate__scrim" onClick={(e) => { if (e.target === e.currentTarget) close() }} onKeyDown={(e) => { if (e.key === 'Escape') close() }}>
      <div className="gate" role="dialog" aria-modal="true" aria-labelledby="gate-title">
        <h2 id="gate-title">{tr('gate.title')}</h2>
        <div className="gate__sum">
          {kind.startsWith('ssh-open') && <RemoteDot color={color} />}
          <div>
            {title && <strong className="gate__group">{title}</strong>}
            {/* 원격 열기 요약(실기 B3, R-58): 서명된 display 한 덩이(이름·주소·포트·경유·명령이 다 들어 있다, 쪼개거나 고쳐 쓰지 않음). 오기 전에는 이름만 ink-2 */}
            {kind.startsWith('ssh-open') ? (ch ? <p className="gate__open">{ch.display}</p> : <p className="gate__open gate__open--wait">{name}</p>) : <strong>{name}</strong>}
            {ch && !kind.startsWith('ssh-open') && (kind === 'decide' ? (() => {
              // ⑦ 결정 display: 「중대 결정 · del,force ⏎ 1줄 ⏎ 2줄 ⏎ 3줄」 → 첫 줄은 규칙 이름으로, 명령 줄은 Mono(서명 값 글자는 그대로)
              const d = decideDisplay(ch.display, ruleName)
              return <><p className="gate__display">{d.head}</p>{d.lines.length > 0 && <pre className="gate__cmd mono">{d.lines.join('\n')}</pre>}</>
            })() : <p className="gate__display">{ch.display}</p>)}
          </div>
        </div>
        {fatal ? <p className="gate__err" role="alert">{fatal}</p> : locked ? <p className="gate__err" role="alert">{tr('gate.locked')}</p> : (
          <>
            {mode === 'pick' && (
              <>
                <button type="button" className="btn btn--primary gate__main" disabled={!ch || busy} onClick={() => void askPasskey()}>{tr('gate.withPasskey')}</button>
                {ch?.pin && <button type="button" className="shelp__link gate__alt" onClick={() => setMode('pin')}>{tr('gate.withPin')}</button>}
              </>
            )}
            {mode === 'pin' && (
              <label className="gate__pinWrap">
                <span className="sr">{tr('gate.pinLabel')}</span>
                <input ref={pinRef} className="gate__pin mono" inputMode="numeric" autoComplete="one-time-code" maxLength={6} value={pin} disabled={!ch || busy || locked}
                  placeholder="······" onChange={(e) => onPin(e.target.value)} aria-describedby="gate-msg" />
              </label>
            )}
            {msg && <p id="gate-msg" className="gate__err" role="alert">{msg}{showLeft(left) ? ` · ${tr('gate.left', { n: left! })}` : ''}</p>}
          </>
        )}
        <div className="gate__foot">
          <button type="button" className="btn btn--ghost btn--sm" onClick={close}>{tr('remote.cancel')}</button>
        </div>
      </div>
    </div>
  )
}
