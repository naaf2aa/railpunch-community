// 설정 「Mac」 칸(여러 Mac 1.2.0, 설계 문서 3·4절, DESIGN.md 「여러 Mac」).
// 감춤 스위치(GET /api/system features.multiMac)가 켜졌을 때만 그린다. 한 Mac은 주인이거나 일꾼이거나 하나(서버가 409로 막음).
//  - 주인 쪽: 「다른 Mac 붙이기」(일꾼 화면의 6자리 → 지문 둘 맞대기 → [번호가 같습니다]) + 붙인 Mac 목록(상태 문구·[빼기])
//  - 일꾼 쪽: 「이 Mac을 다른 Mac에서 다루게 하기」(6자리·이 Mac 지문) + 승인 카드(WorkerDevices) + 「이 Mac을 다루는 Mac」
import { Fragment, useCallback, useEffect, useState } from 'react'
import { Eye, Keyboard, Laptop, ShieldAlert } from 'lucide-react'
import { api, keyFP, type RtcDevice } from './live'
import { macsChanged } from './macs'
import { openPairWindow } from './appBridge'
import type { MacInfo } from './model'
import { t as tr } from './i18n/core'

const visibleNow = () => document.visibilityState === 'visible'
const ago = (iso?: string) => {
  const ms = iso ? Date.parse(iso) : 0
  if (!ms || ms < 0 || new Date(ms).getFullYear() < 2000) return ''
  const m = Math.max(0, Math.round((Date.now() - ms) / 60_000))
  return m < 1 ? tr('macset.justNow') : m < 60 ? tr('macset.minAgo', { n: m }) : tr('macset.hourAgo', { n: Math.round(m / 60) })
}

/** features.multiMac(없거나 실패면 false) */
export function useMultiMac(liveToken: string | null | undefined) {
  const [on, setOn] = useState(false)
  useEffect(() => {
    if (!liveToken) return
    let stop = false
    api.system(liveToken).then((s) => { if (!stop) setOn(s.features?.multiMac === true) }, () => {})
    return () => { stop = true }
  }, [liveToken])
  return on
}

export function MacSettings({ liveToken }: { liveToken: string }) {
  const on = useMultiMac(liveToken)
  const [macs, setMacs] = useState<MacInfo[] | null>(null)
  const [dev, setDev] = useState<DevState | null>(null)
  const loadMacs = useCallback(() => api.macs(liveToken).then((m) => setMacs(Array.isArray(m) ? m : []), () => setMacs([])), [liveToken])
  const loadDevs = useCallback(() => api.rtcDevicesFull(liveToken).then((r) => setDev({ devices: r.devices ?? [], online: r.online ?? {}, activity: r.activity ?? {}, selfFp: r.selfFp ?? '' }), () => {}), [liveToken])
  useEffect(() => {
    if (!on) return
    void loadMacs(); void loadDevs()
    const id = window.setInterval(() => { if (visibleNow()) { void loadMacs(); void loadDevs() } }, 3000)
    return () => clearInterval(id)
  }, [on, loadMacs, loadDevs])
  if (!on) return null
  const controller = dev?.devices.some((d) => d.kind === 'mac') ?? false // 이 Mac이 이미 일꾼
  const owner = (macs?.length ?? 0) > 0 // 이 Mac이 이미 주인
  return (
    <section className="set" aria-labelledby="set-macs">
      <h2 className="set__head" id="set-macs">{tr('macset.title')}</h2>
      {/* 소개 줄(R-15, 일꾼이 없어도 보인다) */}
      <p className="set__note">{tr('macset.intro')}</p>
      <p className="set__note">{tr('macset.note')}</p>
      {!controller && <OwnerSide liveToken={liveToken} macs={macs ?? []} reload={() => { void loadMacs(); macsChanged() }} />}
      {!controller && owner && <PhoneVia liveToken={liveToken} devices={dev?.devices ?? []} reload={() => void loadDevs()} />}
      {!owner && <WorkerSide liveToken={liveToken} dev={dev} reload={() => void loadDevs()} />}
    </section>
  )
}

const STATE_KEY = { confirm: 'macset.stConfirm', pending: 'macset.stPending', online: 'macset.stOnline', offline: 'macset.stOffline', revoked: 'macset.stRevoked', license: 'macset.stLicense' } as const

function OwnerSide({ liveToken, macs, reload }: { liveToken: string; macs: MacInfo[]; reload: () => void }) {
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const run = async (fn: () => Promise<unknown>) => {
    setBusy(true); setErr('')
    try { await fn(); reload() } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  const pair = () => run(async () => { await api.macPair(liveToken, code.replace(/\D/g, '')); setCode('') })
  return (
    <>
      {macs.map((m) => (
        <div key={m.id} className="set__row macset__row">
          <div className="set__label">
            <strong><Laptop size={14} aria-hidden /> {m.name} <span className="macchip__s mono">{m.short || 'M2'}</span></strong>
            <span className={m.state === 'revoked' || m.state === 'license' || m.state === 'offline' ? 'macset__bad' : undefined}>
              {tr(STATE_KEY[m.state] ?? 'macset.stOffline', { name: m.name })}{m.state === 'online' && m.relay ? ` · ${tr('macset.relay')}` : ''}
            </span>
            {/* 확인 전: 두 화면 지문 맞대기(설계 3절 3·5). 같을 때만 [번호가 같습니다] */}
            {m.state === 'confirm' && (
              <>
                {/* 두 줄 표(R-58): 그 Mac 이름(없으면 「다뤄지는 Mac」) → 이 Mac. 일꾼 승인 카드와 같은 순서라 줄끼리 맞대 본다 */}
                <dl className="macset__fpbox">
                  <div><dt>{m.name || tr('macset.workerFp')}</dt><dd className="mono">{m.workerFp}</dd></div>
                  <div><dt>{tr('macset.cardSelf')}</dt><dd className="mono">{m.selfFp}</dd></div>
                </dl>
                <span>{tr('macset.fpHint')}</span>
              </>
            )}
          </div>
          <div className="macset__btns">
            {m.state === 'confirm' && <button type="button" className="btn btn--primary btn--sm" disabled={busy} onClick={() => void run(() => api.macConfirm(liveToken, m.id))}>{tr('macset.fpSame')}</button>}
            <button type="button" className="btn btn--ghost btn--sm" disabled={busy}
              onClick={() => { if (window.confirm(tr('macset.removeConfirm', { name: m.name }))) void run(() => api.macRemove(liveToken, m.id)) }}>{tr('macset.remove')}</button>
          </div>
        </div>
      ))}
      {macs.length === 0 && <div className="set__row">
        <div className="set__label">
          <strong id="macset-add">{tr('macset.addTitle')}</strong>
          <span>{tr('macset.addHint')}</span>
        </div>
        <form className="macset__add" onSubmit={(e) => { e.preventDefault(); if (code.replace(/\D/g, '').length === 6) void pair() }}>
          <input className="set__input mono" inputMode="numeric" autoComplete="off" maxLength={7} placeholder="000 000" aria-labelledby="macset-add"
            value={code} onChange={(e) => setCode(e.target.value)} />
          <button type="submit" className="btn btn--ghost btn--sm" disabled={busy || code.replace(/\D/g, '').length !== 6}>{tr('macset.add')}</button>
        </form>
      </div>}
      {err && <p className="life__err" role="alert">{err}</p>}
    </>
  )
}

interface DevState { devices: RtcDevice[]; online: Record<string, boolean>; activity: Record<string, { viewing: number; typingAt: number }>; /** 이 Mac 지문(서버). 비면 허락할 수 없다 */ selfFp?: string }

function WorkerSide({ liveToken, dev, reload }: { liveToken: string; dev: DevState | null; reload: () => void }) {
  const [code, setCode] = useState<{ short: string; fp: string } | null>(null)
  const [err, setErr] = useState('')
  const make = () => {
    setErr('')
    api.workerPairing(liveToken).then((p) => { setCode({ short: p.short.replace(/(\d{3})(\d{3})/, '$1 $2'), fp: p.fingerprint }) }, (e) => setErr((e as Error).message))
  }
  const hasMac = dev?.devices.some((d) => d.kind === 'mac') ?? false
  return (
    <>
      {!hasMac && (
        <div className="set__row">
          <div className="set__label">
            <strong>{tr('macset.workerTitle')}</strong>
            <span>{tr('macset.workerHint')}</span>
            {code && (
              <span className="macset__code">
                <b className="mono welcome__short">{code.short}</b>
                <span>{tr('macset.selfFp')} <b className="mono">{code.fp}</b></span>
                <span>{tr('macset.codeHint')}</span>
              </span>
            )}
          </div>
          <button type="button" className="btn btn--ghost btn--sm" onClick={make}>{code ? tr('macset.newCode') : tr('macset.makeCode')}</button>
        </div>
      )}
      {dev && <WorkerDevices liveToken={liveToken} dev={dev} reload={reload} via />}
      {err && <p className="life__err" role="alert">{err}</p>}
    </>
  )
}

/** 일꾼 쪽 승인 카드(DESIGN 「일꾼 Mac 메뉴바」와 같은 문구)와 「이 Mac을 다루는 Mac」. 휴대폰 연결 창(PairWindow)에서도 쓴다 */
/** via: 「다루는 Mac을 거친 휴대폰도 받기」 스위치를 둔다(설정 「Mac」만, 휴대폰 연결 창에서는 뺌) */
export function WorkerDevices({ liveToken, dev, reload, via = false }: { liveToken: string; dev: DevState; reload: () => void; via?: boolean }) {
  const [busy, setBusy] = useState('')
  const [err, setErr] = useState('')
  const [fps, setFps] = useState<Record<string, string>>({})
  const macs = dev.devices.filter((d) => d.kind === 'mac')
  useEffect(() => {
    for (const d of macs) if (d.pub && !fps[d.id]) void keyFP(d.pub).then((f) => setFps((x) => ({ ...x, [d.id]: f })), () => {})
  }, [macs.map((d) => d.id).join(',')]) // eslint-disable-line react-hooks/exhaustive-deps
  const act = async (id: string, fn: () => Promise<unknown>) => {
    setBusy(id); setErr('')
    try { await fn(); reload() } catch (e) { setErr((e as Error).message) } finally { setBusy('') }
  }
  if (!macs.length) return null
  const mine = dev.selfFp ?? ''
  return (
    <>
      {macs.map((d) => d.pending ? (
        <div key={d.id} className="macset__card" role="group" aria-labelledby={`wk-${d.id}`}>
          <h3 id={`wk-${d.id}`}>{d.name ? tr('named.macset_cardTitle', { name: d.name }) : tr('macset.cardTitle')}</h3>
          <p>{tr('macset.cardBody', { name: d.name })}</p>
          <dl className="macset__fpbox">
            <div><dt>{tr('macset.cardSelf')}</dt><dd className="mono">{mine || '…'}</dd></div>
            <div><dt>{tr('macset.cardOther')}</dt><dd className="mono">{fps[d.id] ?? '…'}</dd></div>
          </dl>
          {/* 지문 둘 맞대기가 이 짝의 방어: 한쪽이라도 모르면 허락을 끈다 */}
          {(!mine || !fps[d.id]) && <p className="macset__wait" role="status">{tr('macset.fpLoading')}</p>}
          {/* 허락 경고(1.3.0 DESIGN): 지문 표 아래, 단추 바로 위. 빨강 없음, 아이콘만 stamp-ink */}
          <p className="pairw__warn"><ShieldAlert size={14} aria-hidden />{tr('macset.allowWarn', { machine: tr('mac.title') })}</p>
          {/* [거절] 왼쪽 · [허락] 오른쪽(주 버튼). 폼이 아니라 Return 기본 단추 없음(실수로 허락 금지) */}
          <div className="macset__btns">
            <button type="button" className="btn btn--ghost btn--sm" disabled={busy === d.id} onClick={() => void act(d.id, () => api.rtcForget(liveToken, d.id))}>{tr('macset.reject')}</button>
            <button type="button" className="btn btn--primary btn--sm" disabled={busy === d.id || !mine || !fps[d.id]} onClick={() => void act(d.id, () => api.rtcApprove(liveToken, d.id))}>{tr('macset.allow')}</button>
          </div>
        </div>
      ) : (
        <Fragment key={d.id}>
        <div className="set__row macset__row">
          <div className="set__label">
            <strong>{tr('macset.controller')}: {d.name}</strong>
            <span>{dev.online[d.id] ? tr('macset.stOnline') : `${tr('macset.stOffline')}${ago(d.lastSeen) ? ` · ${tr('macset.lastSeen', { v: ago(d.lastSeen) })}` : ''}`}</span>
            {(() => {
              const a = dev.activity[d.id]
              if (!a || !dev.online[d.id]) return null
              const typing = a.typingAt > 0 && Date.now() - a.typingAt < 10_000
              return (
                <span className="macset__act">
                  {a.viewing > 0 && <span><Eye size={14} aria-hidden /> {tr('macset.viewing', { n: a.viewing })}</span>}
                  {typing && <span><Keyboard size={14} aria-hidden /> {tr('macset.typing')}</span>}
                </span>
              )
            })()}
          </div>
          <button type="button" className="btn btn--sm btn--danger" disabled={busy === d.id}
            onClick={() => { if (window.confirm(tr('macset.cutConfirm', { name: d.name }))) void act(d.id, () => api.rtcForget(liveToken, d.id)) }}>{tr('macset.cut')}</button>
        </div>
        {/* via-off(1.2.0, R-58): 다루는 Mac과 짝 맺은 휴대폰이 그 Mac을 거쳐 이 Mac 세션을 보는지. 값은 devices의 noVia */}
        {via && (
          <div className="set__row">
            <div className="set__label">
              <strong id={`via-${d.id}`}>{tr('macset.viaTitle')}</strong>
              <span>{tr('macset.viaHint')}</span>
            </div>
            <label className="switch">
              <input type="checkbox" checked={!d.noVia} disabled={busy === d.id} onChange={(e) => { const on = e.target.checked; void act(d.id, () => api.peerVia(liveToken, on)) }} aria-labelledby={`via-${d.id}`} />
              <span />
            </label>
          </div>
        )}
        </Fragment>
      ))}
      {err && <p className="life__err" role="alert">{err}</p>}
    </>
  )
}

/** ⑦ 휴대폰마다 「다른 Mac 세션도 보기」(위키 설계 8-4·8-9): 이 Mac 화면에서만 켠다. 옛 짝·새 짝 모두 꺼진 채 시작.
 *  켠 휴대폰은 이 Mac을 거쳐 붙인 Mac의 세션을 보고·답하고·입력하고·끝내고·새로 연다(기기·위키 열쇠·파일·git push는 넘기지 않음) */
function PhoneVia({ liveToken, devices, reload }: { liveToken: string; devices: RtcDevice[]; reload: () => void }) {
  const phones = devices.filter((d) => !d.pending && (d.kind === 'web' || d.kind === 'app'))
  const [busy, setBusy] = useState('')
  const [err, setErr] = useState('')
  const flip = async (d: RtcDevice, on: boolean) => {
    setBusy(d.id); setErr('')
    try { await api.setDeviceVia(liveToken, d.id, on); reload() } catch (e) { setErr((e as Error).message) } finally { setBusy('') }
  }
  return (
    <>
      <div className="set__row set__row--top">
        <div className="set__label">
          <strong>{tr('macset.phonesTitle')}</strong>
          <span>{tr('macset.phonesHint')}</span>
        </div>
      </div>
      {!phones.length && (
        <p className="set__note">{tr('macset.phonesNone')}{' '}
          <button type="button" className="shelp__link" onClick={openPairWindow}>{tr('pairWindow.open')}</button></p>
      )}
      {phones.map((d) => (
        <div key={d.id} className="set__row">
          {/* 종류와 마지막 연결(R-58): 「Safari」처럼 브라우저 이름이 기기 이름일 때도 갈리게 */}
          <div className="set__label"><strong>{d.name}</strong>
            <span>{d.kind === 'app' ? tr('pairWindow.fromIosApp') : tr('macset.kindWeb')} · {ago(d.lastSeen) ? tr('pairWindow.lastSeen', { v: ago(d.lastSeen) }) : tr('pairWindow.never')}</span></div>
          <label className="switch">
            <input type="checkbox" checked={!!d.viaMacs} disabled={busy === d.id} onChange={(e) => void flip(d, e.target.checked)} aria-label={tr('macset.phoneAria', { name: d.name })} />
            <span />
          </label>
        </div>
      ))}
      {err && <p className="life__err" role="alert">{err}</p>}
    </>
  )
}
