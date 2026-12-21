// 객실 「QR 카드」(1.4.1, DESIGN 「QR 카드」): 대화의 system code:"pair" 줄 자리와 「객실 설정」 휴대폰 연결 줄이 같이 쓴다.
//  - QR·6자리 짝 번호는 화면이 GET /api/rtc/pairing으로 직접 받는다(대화 기록·비서 세션에는 번호가 없음, 서버 검토)
//  - 5분: 보이는 동안 끝나면 새 번호로 저절로(「새 번호로 바뀌었습니다」 4초). stale(같은 대화의 앞 카드·다시 연 대화)이면 흐리게 덮고 「시간이 지났습니다」 + [새 QR]
//  - 승인 기다리는 휴대폰이 오면 QR 자리가 「휴대폰 승인」(지문 두 줄 표·경고·[거절][허락], 휴대폰 연결 창과 같은 값)
//  - 끝: 이 카드를 띄운 뒤 짝 맺은 휴대폰이 붙거나, paired가 false→true로 바뀌면 한 줄 「연결됐습니다」로 접힌다
import { useCallback, useEffect, useRef, useState } from 'react'
import qrcode from 'qrcode-generator'
import { CheckCircle2, RefreshCw, ShieldAlert } from 'lucide-react'
import { api, type RtcDevice } from './live'
import { MACHINE, codeLeft, codeTimes, fpBoth, fpText, pairCount, pairFull, shortCode } from './pairRules.ts'
import { pairBase } from './rtcLink'
import { t as tr } from './i18n/core'

type Qr = { svg: string; short: string; fp: string; at: number; exp: number }
const reduceMotion = () => typeof window !== 'undefined' && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches

export function EasyPairCard({ liveToken, paired, stale: staleAtStart = false, onDone }: { liveToken: string; /** 서버 assistant·today paired */ paired?: boolean; /** 같은 대화의 앞 카드거나 다시 연 대화: 번호를 받지 않고 「시간이 지났습니다」로 시작 */ stale?: boolean; onDone?: () => void }) {
  const [qr, setQr] = useState<Qr | null>(null)
  const [stale, setStale] = useState(staleAtStart)
  const [err, setErr] = useState('')
  const [devices, setDevices] = useState<RtcDevice[] | null>(null)
  const [selfFp, setSelfFp] = useState('')
  const [busy, setBusy] = useState('')
  const [done, setDone] = useState(false)
  const [renewed, setRenewed] = useState(false)
  const [now, setNow] = useState(() => Date.now())
  const opened = useRef(Date.now())
  const firstPaired = useRef(paired)
  const qrRef = useRef<Qr | null>(null)
  qrRef.current = qr

  useEffect(() => { if (staleAtStart) setStale(true) }, [staleAtStart]) // 뒤에 새 카드가 오면 이 카드는 끝(서버 한 번호 규칙)
  const newQr = useCallback((force = false) => {
    setErr('')
    api.pairing(liveToken, pairBase(), force).then((p) => {
      const q = qrcode(0, 'M')
      q.addData(p.url)
      q.make()
      const v: Qr = { svg: q.createSvgTag({ cellSize: 5, margin: 2, scalable: true }), short: shortCode(p.short), fp: p.fingerprint, ...codeTimes(p, Date.now()) }
      const prev = qrRef.current
      if (prev && prev.short !== v.short) setRenewed(true)
      setQr(v)
    }, (e) => setErr((e as Error).message))
  }, [liveToken])
  const load = useCallback(() => api.rtcDevicesFull(liveToken).then((r) => { setDevices(r.devices ?? []); setSelfFp(r.selfFp ?? '') }, () => {}), [liveToken])
  useEffect(() => { if (!stale && !done) newQr() }, [stale, done, newQr])
  useEffect(() => {
    if (stale || done) return
    void load()
    const id = window.setInterval(() => { setNow(Date.now()); if (document.visibilityState === 'visible') void load() }, 2000)
    return () => clearInterval(id)
  }, [stale, done, load])
  useEffect(() => { if (!renewed) return; const h = window.setTimeout(() => setRenewed(false), 4000); return () => window.clearTimeout(h) }, [renewed])
  // 화면에서 벗어났다 돌아오면(창 가림·탭 바꿈) 그 사이 끝났을 수 있다: 끝났으면 덮개
  useEffect(() => {
    const back = () => { if (document.visibilityState === 'visible' && qrRef.current && codeLeft(qrRef.current.exp, Date.now()).over) setStale(true) }
    document.addEventListener('visibilitychange', back)
    return () => document.removeEventListener('visibilitychange', back)
  }, [])
  const left = qr ? codeLeft(qr.exp, now, reduceMotion()) : null
  const overAt = useRef(0)
  useEffect(() => { if (qr && left?.over && !stale && overAt.current !== qr.at) { overAt.current = qr.at; newQr() } }, [qr, left?.over, stale, newQr]) // 보이는 동안 끝나면 새 번호
  // 끝: 이 카드 뒤에 짝 맺은 휴대폰이 붙음, 또는 paired false→true
  const fresh = devices?.some((d) => d.kind !== 'mac' && !d.pending && (d.pairedAt ? Date.parse(d.pairedAt) : 0) > opened.current - 5_000)
  useEffect(() => { if (!done && (fresh || (firstPaired.current === false && paired === true))) { setDone(true); onDone?.() } }, [fresh, paired, done, onDone])

  const act = async (id: string, fn: () => Promise<unknown>) => {
    setBusy(id); setErr('')
    try { await fn(); await load() } catch (e) { setErr((e as Error).message) } finally { setBusy('') }
  }
  if (done) return <p className="epair__done" role="status"><CheckCircle2 size={14} aria-hidden />{tr('easyPair.done')}</p>
  const pending = devices?.filter((d) => d.kind !== 'mac' && d.pending) ?? []
  const full = !!devices && pairFull(pairCount(devices)) && pending.length === 0
  const ask = pending[0]
  const macFp = selfFp || qr?.fp
  return (
    <section className="epair" aria-labelledby="epair-title">
      <h3 className="epair__title" id="epair-title">{tr('easyPair.title')}</h3>
      {ask ? (
        <div className="epair__ask">
          <p className="epair__dev">{ask.name}</p>
          <p className="epair__hint">{tr('easyPair.approveHint')}</p>
          <dl className="macset__fpbox pairw__fpbox">
            <div><dt>{tr('pairWindow.fpPhone')}</dt><dd className="mono">{fpText(ask.fp)}</dd></div>
            <div><dt>{tr('pairWindow.fpMac')}</dt><dd className="mono">{fpText(macFp)}</dd></div>
          </dl>
          <p className="pairw__warn"><ShieldAlert size={14} aria-hidden />{tr('pairWindow.approveWarn', { machine: MACHINE })}</p>
          <span className="pairw__btns">
            <button type="button" className="btn btn--ghost btn--sm" disabled={busy === ask.id} onClick={() => void act(ask.id, () => api.rtcForget(liveToken, ask.id))}>{tr('pairWindow.reject')}</button>
            <button type="button" className="btn btn--primary btn--sm" disabled={busy === ask.id || !fpBoth(ask.fp, macFp)} onClick={() => void act(ask.id, () => api.rtcApprove(liveToken, ask.id))}>{tr('pairWindow.approve')}</button>
          </span>
        </div>
      ) : full ? (
        <p className="epair__hint" role="status">{tr('pairWindow.fullTitle')}</p>
      ) : (
        <div className="epair__body">
          <div className={`epair__qrBox${stale ? ' epair__qrBox--stale' : ''}`}>
            {qr && !stale ? <div className="epair__qr" role="img" aria-label={tr('welcome.qrLabel')} dangerouslySetInnerHTML={{ __html: qr.svg }} /> : <div className="epair__qr" aria-hidden />}
            {stale && (
              <div className="epair__over">
                <p>{tr('easyPair.expired')}</p>
                <button type="button" className="btn btn--primary btn--sm" onClick={() => { opened.current = Date.now(); setStale(false) }}>{tr('pairWindow.newQr')}</button>
              </div>
            )}
          </div>
          <div className="epair__side">
            <ol className="epair__steps">
              <li>{tr('easyPair.step1')}</li>
              <li>{tr('easyPair.step2')}</li>
              <li>{tr('easyPair.step3')}</li>
            </ol>
            {qr && !stale && (
              <>
                <p className="epair__short mono" aria-label={tr('pairWindow.codeAria', { code: qr.short })}>{qr.short}</p>
                {left && (
                  <div className="pairw__left">
                    <span className="pairw__bar" aria-hidden><span style={{ transform: `scaleX(${left.frac})` }} /></span>
                    <span className="pairw__time mono" aria-label={tr('pairWindow.leftAria', { v: left.label })}>{left.label}</span>
                  </div>
                )}
                <p className="pairw__renewed" aria-live="polite">{renewed ? tr('pairWindow.renewed') : ''}</p>
                <button type="button" className="shelp__link" onClick={() => newQr(true)}><RefreshCw size={12} aria-hidden /> {tr('pairWindow.newQr')}</button>
              </>
            )}
            {!qr && !stale && !err && <p className="epair__hint">{tr('welcome.checking')}</p>}
          </div>
        </div>
      )}
      {err && <p className="pairw__err" role="alert">{tr('welcome.qrErr', { msg: err })}</p>}
    </section>
  )
}
