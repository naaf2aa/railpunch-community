// 휴대폰 웹: Mac 화면이 시작한 본인 확인 등록 안내(op:"enroll"). 패스키는 버튼을 눌러야 만든다(사용자 동작 필요),
// PIN은 6자리를 두 번 넣어 맞으면 {op:"pin-set"}. 등록표는 2분·한 번(③). DESIGN 「④ 본인 확인」 Mac 설정 「패스키 등록…」·「PIN 정하기…」.
import { passkeyErrNode } from './passkeyErrText'
import { useEffect, useState, type ReactNode } from 'react'
import { t as tr } from '../i18n/core'
import { canPasskey, gateAsk, markGateOff, onEnroll, passkeyCreate, type GateEnrollFrame } from './gate'
import { gateErrText } from './text'
import './gate.css'

export function GateEnroll({ toast }: { toast: (msg: string) => void }) {
  const [f, setF] = useState<GateEnrollFrame | null>(null)
  const [pin, setPin] = useState('')
  const [pin2, setPin2] = useState('')
  const [err, setErr] = useState<ReactNode>('')
  const [busy, setBusy] = useState(false)
  useEffect(() => onEnroll((x) => { setF(x); setPin(''); setPin2(''); setErr('') }), [])
  if (!f) return null
  const close = () => setF(null)
  const finish = async (body: Record<string, unknown>) => {
    setBusy(true); setErr('')
    try {
      const r = await gateAsk(body)
      if (r.op === 'enroll-ok') { markGateOff(false); toast(tr(f.method === 'pin' ? 'gate.pinSetDone' : 'gate.passkeyDone')); close(); return }
      const code = String((r as { code?: string }).code ?? '')
      if (code === 'gate-hidden') { close(); return } // 화면이 숨겨져 lock을 보냈다. Mac에서 다시 시작
      // gate-ended: 등록 중 Mac에서 바뀜. 이 요청은 끝났으니 Mac에서 등록을 다시 시작해야 한다
      setErr(code === 'gate-ended' ? tr('gate.errEndedEnroll') : gateErrText(code))
    } finally { setBusy(false) }
  }
  const makePasskey = async () => {
    if (!f.options) return
    setErr('') // 다시 누르면 지난 글을 지운다(취소는 새 글을 띄우지 않음)
    try { const a = await passkeyCreate(f.options); await finish({ op: 'enrolled', eid: f.eid, ...a }) } catch (e) { setErr(passkeyErrNode(e, { where: 'enroll', rpId: f.options.rp?.id })) }
  }
  const pinOk = /^\d{6}$/.test(pin) && pin === pin2
  return (
    <div className="scrim gate__scrim" onKeyDown={(e) => { if (e.key === 'Escape') close() }}>
      <div className="gate" role="dialog" aria-modal="true" aria-labelledby="genr-title">
        <h2 id="genr-title">{f.method === 'pin' ? tr('gate.enrollPinTitle') : tr('gate.enrollPasskeyTitle')}</h2>
        <p className="gate__note">{tr('gate.enrollFromMac')}</p>
        {f.method === 'passkey' ? (
          canPasskey()
            ? <button type="button" className="btn btn--primary gate__main" disabled={busy} onClick={() => void makePasskey()}>{tr('gate.makePasskey')}</button>
            : <p className="gate__err">{tr('gate.noPasskeyHere')}</p>
        ) : (
          <form onSubmit={(e) => { e.preventDefault(); if (pinOk) void finish({ op: 'pin-set', eid: f.eid, pin }) }} className="gate__pinForm">
            <label className="gate__pinWrap"><span className="sr">{tr('gate.pinNew')}</span>
              <input className="gate__pin mono" inputMode="numeric" autoComplete="off" maxLength={6} placeholder="······" autoFocus value={pin} onChange={(e) => setPin(e.target.value.replace(/\D/g, '').slice(0, 6))} /></label>
            <p className="gate__note">{tr('gate.pinAgain')}</p>
            <label className="gate__pinWrap"><span className="sr">{tr('gate.pinAgain')}</span>
              <input className="gate__pin mono" inputMode="numeric" autoComplete="off" maxLength={6} placeholder="······" value={pin2} onChange={(e) => setPin2(e.target.value.replace(/\D/g, '').slice(0, 6))} /></label>
            {pin2.length === 6 && pin !== pin2 && <p className="gate__err">{tr('gate.pinMismatch')}</p>}
            <button type="submit" className="btn btn--primary gate__main" disabled={busy || !pinOk}>{tr('gate.pinSave')}</button>
          </form>
        )}
        {err && <p className="gate__err" role="alert">{err}</p>}
        <div className="gate__foot"><button type="button" className="btn btn--ghost btn--sm" onClick={close}>{tr('remote.cancel')}</button></div>
      </div>
    </div>
  )
}
