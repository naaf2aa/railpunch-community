// Mac 설정 「기기」 탭 「본인 확인」 칸(DESIGN ui22 「본인 확인은 설정 「기기」 탭에」, 칸 id gate). 정하기·약하게 하기·풀기는 Mac 화면에서만.
// 짝 맺은 휴대폰·브라우저마다 한 줄: 짝 기기 줄(PairDevice) / 셋째 줄 정한 것(패스키 n개 · PIN / 정하지 않음) · 잠김 + [풀기] · 확인됨 + [지금 끝내기].
// 줄 오른쪽 [패스키 등록…] [PIN 정하기…](늘 보임, 폭이 모자라면 셋째 줄 아래로) + ⋯(지우기… 하나). 그 아래 패스키마다 한 줄(만든 때·마지막 사용·[지우기]).
import { useCallback, useEffect, useState } from 'react'
import { KeyRound, MoreHorizontal, ShieldCheck } from 'lucide-react'
import { ActionMenu } from '../ActionMenu'
import { api, call, type RtcDevice } from '../live'
import { ApiError } from '../rtcLink'
import { devName } from '../devInfo'
import { PairDevice } from '../PairDevice'
import { locale, t as tr } from '../i18n/core'
import { agoText } from '../remote/text'
import { credRows, howParts, lastMethod, type GateCred } from './gateRules'
import '../remote/remote.css'
import './gate.css'

interface GateDev { id: string; name: string; paired: boolean; creds: GateCred[]; pin: boolean; noPin: boolean; fails: number; locked: boolean; holds: Record<string, number> }
interface GateList { enabled: boolean; broken: boolean; devices: GateDev[] }
const dev = (id: string) => `/api/gate/devices/${encodeURIComponent(id)}`

/** 셋째 줄 정한 것 글: 「패스키 n개 · PIN」 · 「패스키 n개」 · 「PIN」 · 없으면 null(「정하지 않음」은 ink-2로 따로) */
function howText(g: GateDev): string | null {
  const h = howParts(g)
  const pk = h.passkeys ? (h.passkeys === 1 ? tr('gate.passkeyOne') : tr('gate.passkeyN', { n: h.passkeys })) : ''
  return [pk, h.pin && 'PIN'].filter(Boolean).join(' · ') || null
}

/** 만든 때: 짝 기기 줄과 같은 날짜 꼴(월 일), 같은 날 둘 이상이면 시각까지 */
const createdText = (ms: number, time: boolean) =>
  new Date(ms).toLocaleString(locale(), time ? { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' } : { month: 'short', day: 'numeric' })

export function GateSettings({ liveToken, toast }: { liveToken: string; toast?: (msg: string) => void }) {
  const [d, setD] = useState<GateList | null>(null)
  // 짝 기기 정보(같은 id): 이름·어디서·짝 맺은 날·마지막 연결. 서버 조작권 이름은 브라우저가 모두 「Web」이라 가리지 못한다(DESIGN 304)
  const [devs, setDevs] = useState<Record<string, RtcDevice>>({})
  const [online, setOnline] = useState<Record<string, boolean>>({}) // 지금 연결된 기기: 「지금 연결됨」·오래 안 씀 아님
  const [seenAt, setSeenAt] = useState(0) // 오래 안 씀·마지막 사용을 잰 시각: 5초마다 목록을 읽을 때 같이
  const [menu, setMenu] = useState<{ g: GateDev; x: number; y: number } | null>(null)
  const [ask, setAsk] = useState<GateDev | null>(null)
  const [askPk, setAskPk] = useState<{ g: GateDev; c: GateCred } | null>(null)
  const [note, setNote] = useState('')
  const [err, setErr] = useState('')
  const load = useCallback(() => {
    call<GateList>(liveToken, '/api/gate').then((x) => setD({ ...x, devices: x.devices ?? [] }), () => setD(null))
    api.rtcDevicesFull(liveToken).then((r) => { setDevs(Object.fromEntries((r.devices ?? []).map((x: RtcDevice) => [x.id, x]))); setOnline(r.online ?? {}); setSeenAt(Date.now()) }, () => {})
  }, [liveToken])
  useEffect(() => {
    load()
    const id = window.setInterval(() => { if (document.visibilityState === 'visible') load() }, 5000)
    return () => clearInterval(id)
  }, [load])
  const run = async (fn: () => Promise<unknown>, okNote = '', okToast = '') => {
    setErr(''); setNote('')
    try { await fn(); if (okNote) setNote(okNote); if (okToast) { if (toast) toast(okToast); else setNote(okToast) } load() } catch (e) {
      const code = e instanceof ApiError ? e.reason : undefined
      setErr(code === 'gate-offline' ? tr('gate.setOffline') : code === 'gate-full' ? tr('gate.setFull') : (e as Error).message)
    }
  }
  const enroll = (g: GateDev, method: 'passkey' | 'pin') =>
    void run(() => call(liveToken, `${dev(g.id)}/enroll`, { method: 'POST', body: JSON.stringify({ method }) }), tr('gate.enrollSent', { name: nameOf(g) }))
  // 줄·⋯ 메뉴·토스트·지우기 확인이 같은 이름을 쓴다: 짝 기기 이름(서버 조작권 이름은 브라우저가 모두 「Web」)
  const nameOf = (g: GateDev) => (devs[g.id] ? devName(devs[g.id]) : g.name || g.id)
  if (!d) return null
  const phones = d.devices.filter((g) => g.paired && devs[g.id]?.kind !== 'mac')
  const now = seenAt || Date.now()
  return (
    <section className="set" aria-labelledby="set-gate">
      <h2 className="set__head" id="set-gate">{tr('gate.devHead')}</h2>
      <p className="set__note">{tr('gate.devIntro')}</p>
      {!d.enabled && <p className="set__note">{tr('gate.setDisabled')}</p>}
      {d.broken && (
        <p className="life__err">{tr('gate.setBroken')} <button type="button" className="shelp__link" onClick={() => void run(() => call(liveToken, '/api/gate', { method: 'DELETE' }))}>{tr('gate.setReset')}</button></p>
      )}
      {d.enabled && phones.length === 0 && <p className="set__note">{tr('macset.phonesNone')}</p>}
      {d.enabled && phones.map((g) => {
        const how = howText(g)
        const held = g.holds?.['ssh-open']
        const holding = !!held && held > Date.now()
        const info = devs[g.id]
        const third = (
          <span className="gset__how">
            {how ?? <span className="gset__none">{tr('gate.notSet')}</span>}
            {g.locked && <> · <span className="gset__locked">{tr('gate.lockedShort')}</span>{' '}
              <button type="button" className="btn btn--ghost btn--sm" onClick={() => void run(() => call(liveToken, `${dev(g.id)}/unlock`, { method: 'POST', body: '{}' }))}>{tr('gate.unlock')}</button></>}
            {holding && <> · <ShieldCheck size={12} aria-hidden /> {tr('gate.heldShort')}{' '}
              <button type="button" className="btn btn--ghost btn--sm" onClick={() => void run(() => call(liveToken, `${dev(g.id)}/end`, { method: 'POST', body: '{}' }))}>{tr('gate.endNow')}</button></>}
          </span>
        )
        const rows = credRows(g.creds)
        return (
          <div key={g.id} className="gset__row" role="group" aria-label={nameOf(g)}>
            <div className="gset__dev">
              {/* 짝 기기 줄(DESIGN 「짝 기기 줄」, 이름 바꾸기 단추는 「짝 맺은 휴대폰」 목록에만). 짝 기기 정보가 아직 없으면 조작권 이름만 */}
              {info ? <PairDevice d={info} online={!!online[g.id]} now={seenAt || undefined}>{third}</PairDevice> : <div className="gset__main"><strong>{nameOf(g)}</strong>{third}</div>}
            </div>
            {/* 등록 단추는 늘 보인다(⋯ 안에 숨기지 않음). 폭이 모자라면 flex-wrap으로 셋째 줄 아래 왼쪽에 */}
            <div className="gset__btns">
              <button type="button" className="btn btn--ghost btn--sm" onClick={() => enroll(g, 'passkey')}>{tr('gate.enrollPasskey')}</button>
              <button type="button" className="btn btn--ghost btn--sm" onClick={() => enroll(g, 'pin')}>{tr('gate.enrollPin')}</button>
              {/* ⋯는 패스키나 PIN이 있을 때만. 없으면 자리만 비워(visibility hidden: 보이지 않고 Tab·화면 읽기에서도 빠짐) 다른 줄 단추와 세로로 맞춘다(R-959) */}
              <button type="button" className={`btn btn--ghost btn--sm btn--icon${g.pin || g.creds.length > 0 ? '' : ' gset__menu--none'}`} aria-label={tr('gate.menu', { name: nameOf(g) })} aria-haspopup="menu"
                disabled={!g.pin && !g.creds.length}
                onClick={(e) => { const b = (e.currentTarget as HTMLElement).getBoundingClientRect(); setMenu({ g, x: b.right, y: b.bottom + 4 }) }}>
                <MoreHorizontal size={16} aria-hidden />
              </button>
            </div>
            {rows.length > 0 && (
              <ul className="gset__pks">
                {rows.map(({ c, created, lastUsed, time }) => {
                  const lineId = `gset-pk-${g.id}-${c.id}`
                  return (
                    <li key={c.id} className="gset__pk">
                      <KeyRound size={14} className="gset__pkIc" aria-hidden />
                      <span className="gset__pkText" id={lineId}>
                        <span className="gset__pkMade">{created ? tr('gate.createdOn', { date: createdText(created, time) }) : tr('gate.passkey')}</span>
                        <span className="gset__pkUse"> · {lastUsed ? tr('gate.lastUsed', { ago: agoText(new Date(lastUsed).toISOString(), now) }) : tr('gate.neverUsed')}</span>
                        {!c.usable && <> <span className="tk__tag">{tr('gate.notHere')}</span> {c.rpId && <span className="gset__rp">{c.rpId}</span>}</>}
                        {c.cloned && <> <span className="gset__locked">{tr('gate.cloned')}</span></>}
                      </span>
                      <button type="button" className="btn btn--ghost btn--sm" aria-describedby={lineId} onClick={() => setAskPk({ g, c })}>{tr('remote.delete')}</button>
                    </li>
                  )
                })}
              </ul>
            )}
          </div>
        )
      })}
      {note && <p className="set__note" role="status">{note}</p>}
      {err && <p className="life__err" role="alert">{err}</p>}
      {menu && (
        <ActionMenu x={menu.x} y={menu.y} align="right" label={tr('gate.menu', { name: nameOf(menu.g) })} onClose={() => setMenu(null)} groups={[[
          { key: 'del', label: tr('gate.forget'), danger: true, onSelect: () => setAsk(menu.g) },
        ]]} />
      )}
      {ask && (
        <div className="scrim wedit__scrim" onKeyDown={(e) => { if (e.key === 'Escape') setAsk(null) }} onClick={(e) => { if (e.target === e.currentTarget) setAsk(null) }}>
          <div className="rask" role="alertdialog" aria-modal="true" aria-labelledby="gdel">
            <p id="gdel">{tr('gate.forgetAsk', { name: nameOf(ask) })}</p>
            <div className="rask__foot">
              <button type="button" className="btn btn--ghost btn--sm" autoFocus onClick={() => setAsk(null)}>{tr('remote.cancel')}</button>
              <button type="button" className="btn btn--danger btn--sm" onClick={() => { const g = ask; setAsk(null); void run(() => call(liveToken, dev(g.id), { method: 'DELETE' })) }}>{tr('remote.delete')}</button>
            </div>
          </div>
        </div>
      )}
      {askPk && (
        <div className="scrim wedit__scrim" onKeyDown={(e) => { if (e.key === 'Escape') setAskPk(null) }} onClick={(e) => { if (e.target === e.currentTarget) setAskPk(null) }}>
          <div className="rask" role="alertdialog" aria-modal="true" aria-labelledby="gdelpk">
            <p id="gdelpk">{tr('gate.delPasskeyAsk', { name: nameOf(askPk.g) })}{lastMethod(askPk.g, askPk.c.id) ? `${/^(ja|zh)/.test(locale()) ? '' : ' '}${tr('gate.delPasskeyLast')}` : ''}</p>
            <div className="rask__foot">
              <button type="button" className="btn btn--ghost btn--sm" autoFocus onClick={() => setAskPk(null)}>{tr('remote.cancel')}</button>
              <button type="button" className="btn btn--danger btn--sm" onClick={() => {
                const { g, c } = askPk; setAskPk(null)
                void run(() => call(liveToken, `${dev(g.id)}/passkeys/${encodeURIComponent(c.id)}`, { method: 'DELETE' }), '', tr('gate.passkeyRemoved'))
              }}>{tr('remote.delete')}</button>
            </div>
          </div>
        </div>
      )}
    </section>
  )
}
