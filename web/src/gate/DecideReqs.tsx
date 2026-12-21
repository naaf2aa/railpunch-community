// 휴대폰: Mac에서 낸 신청(⑦ phonegate-off·mackey)을 보고 [취소]·[본인 확인 뒤 승인](감사 a5-3, 「사람이 끼어들 틈」).
// GET /api/decide/requests를 처음·화면이 다시 보일 때·20초마다 읽는다. 승인은 begin{kind:"decide", ref}
import { useCallback, useEffect, useState } from 'react'
import { api, RTC, type DecideReq } from '../live'
import { t as tr } from '../i18n/core'
import { ShieldAlert } from 'lucide-react'
import { GateSheet } from './GateSheet'
import { fp16 } from './decideText.ts'

export function DecideReqs() {
  const [list, setList] = useState<DecideReq[]>([])
  const [gate, setGate] = useState<DecideReq | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const load = useCallback(async () => {
    if (document.visibilityState === 'hidden') return
    try { setList(await api.decideRequests(RTC)) } catch { /* 옛 서버(404)·연결 없음: 보이지 않는다 */ }
  }, [])
  useEffect(() => {
    void load()
    const vis = () => { if (document.visibilityState === 'visible') void load() }
    document.addEventListener('visibilitychange', vis)
    const h = window.setInterval(() => void load(), 20_000)
    return () => { document.removeEventListener('visibilitychange', vis); window.clearInterval(h) }
  }, [load])
  const cancel = async (q: DecideReq) => {
    setBusy(true); setErr('')
    try {
      if (q.kind === 'mackey') await api.macKeyCancel(RTC)
      else await api.phoneGateCancel(RTC, q.ref.slice('phonegate-off:'.length))
      await load()
    } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  if (!list.length) return null
  return (
    <>
      <div className="dreqs" role="region" aria-label={tr('gate.reqTitle')}>
        {list.map((q) => (
          <div key={q.ref} className="dreq">
            <div className="decide__head">
              <ShieldAlert size={16} aria-hidden className="decide__icon" />
              <strong className="ask__kind">{q.kind === 'mackey' ? tr('gate.reqMacKeyHead') : tr('gate.reqPgOffHead')}</strong>
              {q.until && Date.parse(q.until) > Date.UTC(2000, 0, 1) && <span className="decide__left mono">{tr('gate.reqMin', { n: Math.max(1, Math.ceil((Date.parse(q.until) - Date.now()) / 60_000)) })}</span>}
            </div>
            <p className="dreq__body">{q.kind === 'mackey' ? tr('gate.reqMacKeyBody', { mac: q.mac || 'Mac' }) : tr('gate.reqPgOffBody', { mac: q.mac || 'Mac', project: q.name })}</p>
            {q.kind === 'mackey' && <p className="dreq__fp"><span>{tr('gate.reqFpLabel')}</span><span className="mono">{fp16(q.fp ? `mackey:${q.fp}` : q.ref)}</span></p>}
            <div className="dreq__go">
              <button type="button" className="btn btn--ghost btn--sm" disabled={busy} onClick={() => void cancel(q)}>{tr('gate.reqCancel')}</button>
              <button type="button" className="btn btn--primary btn--sm" disabled={busy} onClick={() => setGate(q)}>{tr('gate.reqApprove')}</button>
            </div>
          </div>
        ))}
        {err && <p className="life__err" role="alert">{err}</p>}
      </div>
      {gate && <GateSheet kind="decide" remoteId={gate.ref} name={gate.kind === 'mackey' ? tr('gate.reqMacKeySheet', { fp: fp16(gate.fp ? `mackey:${gate.fp}` : gate.ref).slice(0, 9) }) : tr('gate.reqPgOffSheet', { project: gate.name })}
        onClose={() => setGate(null)} onPassed={() => { setGate(null); void load() }} />}
    </>
  )
}
