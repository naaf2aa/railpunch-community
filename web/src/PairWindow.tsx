// 휴대폰 짝 맺기 작은 창(W55, 앱 M11과 짝). 주소 /?pair=1, 420×640 기준.
//  - 전용 창에서는 메뉴바 앱이 따로 연 창, 브라우저에서는 새 탭으로 열린다(appBridge openPairWindow)
//  - QR·6자리 번호·지문(같은 /api/rtc/pairing, base는 pairBase), 승인 기다리는 기기 승인·거절, 짝 맺은 기기 끊기
//  - 기기 목록은 2초마다 /api/rtc/devices로 새로 본다(QR은 「새 QR」을 누를 때만 바뀜: 보이던 번호가 바뀌지 않게)
//  - 이 창에서 새로 짝 맺은 기기(pairedAt이 시작 시각 뒤)가 승인되고 붙으면 「연결됨 · 이 창은 닫아도 됩니다」
//  - 앱 창은 하나라 다시 열면 앞으로만 온다(W55c): 창이 다시 보이면 「연결됨」을 거두고 새 QR, 「다른 기기 짝 맺기」 버튼도.
//  - 짝 맺기 정리(1.2.0, DESIGN): 번호 5분이 끝나면 창이 열린 동안 저절로 새 번호(남은 시간 막대), 승인 줄에 지문 두 줄 표,
//    「다른 Mac 세션도 보기」(기본 꺼짐, 주인이고 일꾼이 있을 때만). 새 번호를 받으면 옛 번호가 바로 무효라,
//    같은 Mac의 다른 탭에서 열린 창끼리는 BroadcastChannel로 받은 번호를 나눠 보인다(한 탭이 받으면 나머지는 그 번호를 그대로)
import { useCallback, useEffect, useRef, useState } from 'react'
import qrcode from 'qrcode-generator'
import { CheckCircle2, Pencil, RefreshCw, ShieldAlert } from 'lucide-react'
import { api, type RtcDevice } from './live'
import { WorkerDevices, useMultiMac } from './MacSettings'
import { MACHINE, codeLeft, codeTimes, countText, fpBoth, fpText, pairCount, pairFull, shortCode, staleDevice, viaKind } from './pairRules.ts'
import { EdgeWait } from './reconnect'
import { pairBase } from './rtcLink'
import { postApp } from './appBridge'
import { t } from './i18n/core'
import { autoDesc, badLabel, devName, seenAt, whereFrom } from './devInfo'
import { PairDevice } from './PairDevice'

export const wantsPair = () => new URLSearchParams(location.search).get('pair') === '1'

const PHONE_ADDR = 'https://app.railpun.ch' // 휴대폰 화면 주소(메뉴바 「휴대폰 주소 복사」와 같은 값)
type Qr = { svg: string; short: string; fp: string; at: number; exp: number } // at·exp: 서버 issuedAt·expiresAt(ms)
const reduceMotion = () => typeof window !== 'undefined' && window.matchMedia('(prefers-reduced-motion: reduce)').matches

export function PairWindow({ liveToken }: { liveToken: string }) {
  const [qr, setQr] = useState<Qr | null>(null)
  const [qrErr, setQrErr] = useState('')
  const [devices, setDevices] = useState<RtcDevice[] | null>(null)
  // 여러 Mac: 이 Mac을 다루려는 Mac(kind mac)은 휴대폰 목록에서 빼고 승인 카드로(감춤 스위치가 꺼진 판은 서버가 kind mac을 받지 않는다)
  const [full, setFull] = useState<{ online: Record<string, boolean>; activity: Record<string, { viewing: number; typingAt: number }>; selfFp?: string }>({ online: {}, activity: {} })
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState('')
  const opened = useRef(Date.now()) // 이 판(QR 한 장)의 시작
  const qrRef = useRef<Qr | null>(null)
  qrRef.current = qr
  const [done, setDone] = useState<string | null>(null) // 붙은 기기 이름
  const said = useRef(false)
  const [now, setNow] = useState(() => Date.now())
  const [renewed, setRenewed] = useState(false) // 「새 번호로 바뀌었습니다」 4초
  const [copied, setCopied] = useState(false)
  // 승인 줄 「다른 Mac 세션도 보기」: 주인이고 일꾼이 있을 때만(⑦, 기본 꺼짐)
  const multi = useMultiMac(liveToken)
  const [hasWorker, setHasWorker] = useState(false)
  useEffect(() => { if (multi) api.macs(liveToken).then((m) => setHasWorker(Array.isArray(m) && m.length > 0), () => {}) }, [multi, liveToken])
  const [viaPick, setViaPick] = useState<Record<string, boolean>>({})

  // 같은 Mac의 다른 탭에 열린 창과 번호를 나눈다(새 번호는 옛 번호를 죽이므로 받는 곳이 둘이면 안 된다)
  const chan = useRef<BroadcastChannel | null>(null)
  const fullRef = useRef(false)
  // 다른 탭이 받은 번호: issuedAt이 같거나 더 새것일 때만 받는다(번호가 바뀌었으면 같은 한 줄)
  const show = useCallback((q: Qr) => {
    const prev = qrRef.current
    if (prev && q.at < prev.at) return
    if (prev && prev.short !== q.short) setRenewed(true)
    setQr(q)
  }, [])
  /** force: [새 QR] 손 단추만(새 번호, 옛 번호 무효). 자동(끝남·새 짝 뒤)은 force 없이 부른다: 살아 있으면 서버가 같은 번호를 준다 */
  const newQr = useCallback((force = false) => {
    if (fullRef.current && !force) return // 5대가 차면 번호를 받지 않는다(1.3.0 DESIGN). 하나를 끊으면 아래 효과가 다시 받는다
    setQrErr('')
    api.pairing(liveToken, pairBase(), force).then((p) => {
      const q = qrcode(0, 'M')
      q.addData(p.url)
      q.make()
      const v: Qr = { svg: q.createSvgTag({ cellSize: 5, margin: 2, scalable: true }), short: shortCode(p.short), fp: p.fingerprint, ...codeTimes(p, Date.now()) }
      const prev = qrRef.current
      if (prev && v.at < prev.at) return // 그사이 다른 탭이 더 새 번호를 받았다
      setQr(v)
      chan.current?.postMessage({ t: 'qr', q: v })
      if (prev && prev.short !== v.short) setRenewed(true) // 번호가 실제로 바뀌었을 때만
    }, (e) => setQrErr((e as Error).message))
  }, [liveToken])
  useEffect(() => {
    if (typeof BroadcastChannel === 'undefined') { newQr(); return }
    const c = new BroadcastChannel('rp-pair')
    chan.current = c
    let got = false
    c.onmessage = (e) => {
      const m = e.data as { t: string; q?: Qr }
      if (m.t === 'ask' && qrRef.current) c.postMessage({ t: 'qr', q: qrRef.current })
      if (m.t === 'qr' && m.q) { got = true; show(m.q) }
    }
    c.postMessage({ t: 'ask' }) // 이미 열린 창이 있으면 그 번호를 받는다(새로 받아 그 창 번호를 죽이지 않게)
    const h = window.setTimeout(() => { if (!got) newQr() }, 300)
    return () => { window.clearTimeout(h); c.close(); chan.current = null }
  }, [newQr, show])
  useEffect(() => { if (!renewed) return; const h = window.setTimeout(() => setRenewed(false), 4000); return () => window.clearTimeout(h) }, [renewed])
  useEffect(() => { if (!copied) return; const h = window.setTimeout(() => setCopied(false), 2000); return () => window.clearTimeout(h) }, [copied])

  /** 새 판: 「연결됨」을 거두고 새 QR(다른 기기 짝 맺기, 창을 다시 띄움) */
  const again = useCallback(() => {
    opened.current = Date.now()
    said.current = false
    setDone(null)
    newQr()
  }, [newQr])
  const load = useCallback(() => api.rtcDevicesFull(liveToken).then((r) => { setDevices(r.devices ?? []); setFull({ online: r.online ?? {}, activity: r.activity ?? {}, selfFp: r.selfFp ?? '' }) }, (e) => setErr((e as Error).message)), [liveToken])

  useEffect(() => { document.title = `Railpunch · ${t('pairWindow.title')}`; void load() }, [load])
  useEffect(() => {
    const id = window.setInterval(() => { if (document.visibilityState === 'visible') void load() }, 2000)
    return () => clearInterval(id)
  }, [load])
  // 남은 시간: 1초마다(줄인 움직임이면 막대는 10초 단위). 창이 열린 동안 번호가 끝나면 새 번호(옛 번호는 그 순간 무효)
  useEffect(() => { const id = window.setInterval(() => setNow(Date.now()), 1000); return () => clearInterval(id) }, [])
  const left = qr ? codeLeft(qr.exp, now, reduceMotion()) : null
  const overRef = useRef(0)
  useEffect(() => {
    if (!qr || done || !left?.over || overRef.current === qr.at) return
    overRef.current = qr.at
    // 다른 탭도 같은 순간 끝난다: 조금 기다렸다가 그 사이 더 새 번호가 오면 받지 않는다
    const at = qr.at
    const h = window.setTimeout(() => { if (qrRef.current?.at === at) newQr() }, Math.random() * 400)
    return () => window.clearTimeout(h)
  }, [qr, done, left?.over, newQr])
  // 창이 다시 보이면: 「연결됨」이었으면 새 판
  const doneRef = useRef(done)
  doneRef.current = done
  useEffect(() => {
    const back = () => { if (document.visibilityState !== 'visible') return; if (doneRef.current) again(); void load() }
    window.addEventListener('focus', back)
    document.addEventListener('visibilitychange', back)
    return () => { window.removeEventListener('focus', back); document.removeEventListener('visibilitychange', back) }
  }, [again, load])
  // 이 판에서 새로 짝 맺은 기기가 승인되고 붙으면 끝. 이미 붙어 있던 기기의 lastSeen으로는 판정하지 않는다
  useEffect(() => {
    const fresh = (x: RtcDevice) => (x.pairedAt ? Date.parse(x.pairedAt) : 0) > opened.current - 5_000
    const d = devices?.find((x) => x.kind !== 'mac' && fresh(x) && !x.pending && seenAt(x) > 0)
    if (d && !said.current) { said.current = true; setDone(d.name); postApp({ type: 'pairDone' }) }
    // 번호를 쓴 새 짝 요청이 왔으면 다음 기기를 위해 새 QR(「연결됨」 전이라도)
    const at = qrRef.current?.at ?? 0
    if (!d && at && devices?.some((x) => (x.pairedAt ? Date.parse(x.pairedAt) : 0) > at)) newQr()
  }, [devices, newQr])

  // 짝 기기 이름 바꾸기(DESIGN 「짝 기기 줄」): 그 자리 입력칸, Return 저장·Esc 그만두기, 비우면 자동 설명으로
  const [editing, setEditing] = useState('')
  const [draft, setDraft] = useState('')
  const [labelErr, setLabelErr] = useState('')
  const saveLabel = async (d: RtcDevice) => {
    const v = draft.trim()
    if (badLabel(v)) { setLabelErr(t('pairRow.badLabel')); return }
    setBusy(d.id)
    try { await api.rtcLabel(liveToken, d.id, v); setEditing(''); await load() } catch (e) {
      const code = (e as { reason?: string }).reason
      setLabelErr(code === 'bad-label' ? t('pairRow.badLabel') : (e as Error).message)
    } finally { setBusy('') }
  }
  const act = async (id: string, fn: () => Promise<unknown>) => {
    setBusy(id); setErr('')
    try { await fn(); await load() } catch (e) { setErr((e as Error).message) } finally { setBusy('') }
  }
  const copyAddr = () => { void navigator.clipboard?.writeText(PHONE_ADDR).then(() => setCopied(true), () => {}) }
  const phones = devices?.filter((d) => d.kind !== 'mac') ?? []
  const macDevs = devices?.filter((d) => d.kind === 'mac') ?? []
  const pending = phones.filter((d) => d.pending)
  const paired = phones.filter((d) => !d.pending)
  const macFp = full.selfFp || qr?.fp
  const count = devices ? pairCount(devices) : 0 // 짝 5대 제한(1.3.0): 승인 대기 포함, Mac끼리 짝 뺌
  const atLimit = !!devices && pairFull(count)
  // 5대가 찼을 때 오래 안 쓴 기기 수(DESIGN 「오래 안 쓴 짝 기기」): 상자 둘째 줄을 바꾼다. now는 1초마다 바뀌어 날이 바뀌어도 다시 잰다
  const staleN = paired.filter((d) => staleDevice(d, now, !!full.online[d.id])).length
  const viaRow = multi && hasWorker && macDevs.length === 0 // 주인(일꾼 있음)이고 이 Mac이 일꾼이 아닐 때만(설정 ⑦ 칸과 같은 조건)
  fullRef.current = atLimit
  const wasFull = useRef(false)
  useEffect(() => { if (wasFull.current && !atLimit && !done) newQr(); wasFull.current = atLimit }, [atLimit, done, newQr]) // 하나를 끊으면 바로 새 번호·QR

  return (
    <main className="pairw">
      <h1 className="pairw__title">{t('pairWindow.title')}</h1>
      {done ? (
        <div className="pairw__done" role="status">
          <CheckCircle2 size={22} aria-hidden />
          <p>{t('pairWindow.connected', { name: done })}</p>
          <button type="button" className="btn btn--ghost btn--sm pairw__again" onClick={again}>{t('pairWindow.another')}</button>
        </div>
      ) : (
        <section className="pairw__pair" aria-label={t('pairWindow.title')}>
          {atLimit ? (
            <div className="pairw__full" role="status">
              <p className="pairw__fullTitle">{t('pairWindow.fullTitle')}</p>
              <p className="pairw__fullHint">{staleN > 0 ? t('pairWindow.fullHintStale', { n: staleN }) : t('pairWindow.fullHint')}</p>
            </div>
          ) : qrErr ? <p className="pairw__err" role="alert">{t('welcome.qrErr', { msg: qrErr })}</p> : !qr ? <p className="pairw__muted">{t('welcome.checking')}</p> : (
            <>
              <div className="pairw__qr welcome__qr" role="img" aria-label={t('welcome.qrLabel')} dangerouslySetInnerHTML={{ __html: qr.svg }} />
              <p className="pairw__hint">{t('pairWindow.hint')}</p>
              <p className="pairw__short mono" aria-label={t('pairWindow.codeAria', { code: qr.short })}>{qr.short}</p>
              {left && (
                <div className="pairw__left">
                  <span className="pairw__bar" aria-hidden><span style={{ transform: `scaleX(${left.frac})` }} /></span>
                  <span className="pairw__time mono" aria-label={t('pairWindow.leftAria', { v: left.label })}>{left.label}</span>
                </div>
              )}
              <p className="pairw__renewed" aria-live="polite">{renewed ? t('pairWindow.renewed') : ''}</p>
              <EdgeWait liveToken={liveToken} className="pairw__edge" />
              <button type="button" className="btn btn--ghost btn--sm" onClick={() => newQr(true)}><RefreshCw size={14} aria-hidden /> {t('pairWindow.newQr')}</button>
              <button type="button" className="shelp__link pairw__copy" onClick={copyAddr}>{copied ? t('pairWindow.copied') : t('pairWindow.copyAddr')}</button>
            </>
          )}
        </section>
      )}

      {macDevs.length > 0 && (
        <section className="pairw__sec" aria-label={t('macset.title')}>
          <WorkerDevices liveToken={liveToken} dev={{ devices: macDevs, ...full }} reload={() => void load()} />
        </section>
      )}

      {pending.length > 0 && (
        <section className="pairw__sec" aria-labelledby="pairw-pending">
          <h2 id="pairw-pending">{t('pairWindow.pending')}</h2>
          <p className="pairw__muted">{t('pairWindow.pendingHint')}</p>
          <ul className="pairw__list">
            {pending.map((d) => {
              const ok = fpBoth(d.fp, macFp)
              return (
                <li key={d.id} className="pairw__dev pairw__dev--pending pairw__ask">
                  <span className="pairw__name">{d.name}<small><span className="pairw__from">{whereFrom(d)}</span></small></span>
                  <span className="pairw__fpHint">{t('pairWindow.fpHint')}</span>
                  {/* 휴대폰 짝 화면과 같은 순서(이 휴대폰 → 이 Mac)·같은 크기. 모르면 「…」, [승인] 꺼짐 */}
                  <dl className="macset__fpbox pairw__fpbox">
                    <div><dt>{t('pairWindow.fpPhone')}</dt><dd className="mono">{fpText(d.fp)}</dd></div>
                    <div><dt>{t('pairWindow.fpMac')}</dt><dd className="mono">{fpText(macFp)}</dd></div>
                  </dl>
                  {viaRow && viaKind(d.kind) && (
                    <label className="pairw__via"><input type="checkbox" checked={!!viaPick[d.id]} onChange={(e) => setViaPick((x) => ({ ...x, [d.id]: e.target.checked }))} /> {t('pairWindow.viaMacs')}</label>
                  )}
                  {/* 승인 경고(1.3.0 DESIGN): 지문 표·체크 아래, 단추 바로 위. 빨강 없음, 아이콘만 stamp-ink */}
                  <p className="pairw__warn"><ShieldAlert size={14} aria-hidden />{t('pairWindow.approveWarn', { machine: MACHINE })}</p>
                  <span className="pairw__btns">
                    <button type="button" className="btn btn--ghost btn--sm" disabled={busy === d.id} onClick={() => void act(d.id, () => api.rtcForget(liveToken, d.id))}>{t('pairWindow.reject')}</button>
                    <button type="button" className="btn btn--primary btn--sm" disabled={busy === d.id || !ok}
                      onClick={() => void act(d.id, async () => {
                        // via를 먼저 켜고 승인한다: 승인된 순간부터 다른 Mac 세션이 보이게(승인 뒤 켜면 그 사이 첫 목록에 빠짐)
                        if (viaRow && viaKind(d.kind) && viaPick[d.id]) await api.setDeviceVia(liveToken, d.id, true)
                        await api.rtcApprove(liveToken, d.id)
                      })}>{t('pairWindow.approve')}</button>
                  </span>
                </li>
              )
            })}
          </ul>
        </section>
      )}

      <section className="pairw__sec" aria-labelledby="pairw-paired">
        <h2 id="pairw-paired" className="pairw__pairedHead">{t('pairWindow.paired')}{devices && <span className="pairw__count mono" aria-label={t('pairWindow.countAria', { n: count, max: 5 })}>{countText(count)}</span>}</h2>
        {devices === null ? <p className="pairw__muted">{t('welcome.checking')}</p> : paired.length === 0 ? <p className="pairw__muted">{t('pairWindow.none')}</p> : (
          <ul className="pairw__list">
            {paired.map((d) => (
              <li key={d.id} className="pairw__dev">
                <PairDevice d={d} online={!!full.online[d.id]} now={now}
                  name={editing === d.id ? (
                    <input className="input pdev__edit" autoFocus value={draft} maxLength={40} placeholder={autoDesc(d) || d.name} aria-label={t('pairRow.rename')}
                      onChange={(e) => { setDraft(e.target.value); setLabelErr('') }}
                      onKeyDown={(e) => { if (e.key === 'Enter' && !e.nativeEvent.isComposing) void saveLabel(d) ; else if (e.key === 'Escape') { e.stopPropagation(); setEditing('') } }} />
                  ) : undefined}
                  after={editing === d.id ? undefined : (
                    <button type="button" className="btn btn--ghost btn--sm btn--icon" title={t('pairRow.rename')} aria-label={t('pairRow.rename')}
                      onClick={() => { setEditing(d.id); setDraft(d.label ?? ''); setLabelErr('') }}><Pencil size={14} aria-hidden /></button>
                  )}>
                  {editing === d.id && labelErr && <p className="pdev__err" role="alert">{labelErr}</p>}
                </PairDevice>
                <button type="button" className="btn btn--ghost btn--sm" disabled={busy === d.id}
                  onClick={() => { if (window.confirm(t('pairWindow.forgetConfirm', { name: devName(d) }))) void act(d.id, () => api.rtcForget(liveToken, d.id)) }}>{t('pairWindow.forget')}</button>
              </li>
            ))}
          </ul>
        )}
      </section>
      {err && <p className="pairw__err" role="alert">{err}</p>}
    </main>
  )
}
