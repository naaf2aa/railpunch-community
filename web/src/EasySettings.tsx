// 「객실 설정」 한 장(1.4.1, DESIGN 이지 「설정」): 객실 머리 톱니가 연다. 엔진룸 설정은 「자세한 설정」으로.
//  Mac: 가운데 시트 440(Esc·바깥 누름 닫힘). 휴대폰 웹: 전체 화면(머리 왼쪽 「닫기」).
//  줄: 휴대폰 연결(Mac만, 누르면 같은 시트 안 QR 카드) · 다른 Mac 연결(Mac만·여러 Mac 켜짐, 쉬운 낱말 둘 중 하나) · 알림 받기 · {name}의 에이전트 · 언어 · 테마
import { useCallback, useEffect, useRef, useState } from 'react'
import { ChevronDown, ChevronRight, Monitor, Moon, Sun, X } from 'lucide-react'
import { askEdits, saveAskEdits } from './cabinPolicy'
import { api, call, type RtcDevice } from './live'
import { EasyPairCard } from './EasyPairCard'
import { WorkerDevices, useMultiMac } from './MacSettings'
import { appNotify, useAppNotify } from './appWindow'
import { openPairWindow, openSettingsWindow, postApp } from './appBridge'
import { disablePush, enablePush, pushState, type PushState } from './push'
import { setThemePref, themePref, type ThemePref } from './theme'
import { LANGS, LANG_NAMES, deviceLang, savedLang, setLang, t as tr, type Lang } from './i18n/core'

type Dev = { devices: RtcDevice[]; online: Record<string, boolean>; activity: Record<string, { viewing: number; typingAt: number }>; selfFp?: string }

export function EasySettings({ liveToken, mac, phone, onClose, onMore }: { liveToken: string | null; /** Mac 화면(휴대폰 웹이 아님) */ mac: boolean; /** 전체 화면 꼴 */ phone: boolean; onClose: () => void; /** 옛 앱·휴대폰: 지금 창에서 엔진룸 설정 */ onMore: () => void }) {
  const [open, setOpen] = useState<'' | 'phone' | 'mac'>('')
  const [dev, setDev] = useState<Dev | null>(null)
  const load = useCallback(() => { if (liveToken && mac) api.rtcDevicesFull(liveToken).then((r) => setDev({ devices: r.devices ?? [], online: r.online ?? {}, activity: r.activity ?? {}, selfFp: r.selfFp ?? '' }), () => {}) }, [liveToken, mac])
  useEffect(() => { load() }, [load])
  const multi = useMultiMac(mac ? liveToken : null)
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const f = (e: KeyboardEvent) => { if (e.key === 'Escape') { e.stopPropagation(); onClose() } }
    window.addEventListener('keydown', f, true)
    box.current?.focus()
    return () => window.removeEventListener('keydown', f, true)
  }, [onClose])
  const phones = dev?.devices.filter((d) => d.kind !== 'mac' && !d.pending).length ?? 0
  const name = tr('easy.name')
  const more = () => { if (!openSettingsWindow()) onMore(); else onClose() }
  const [ask, setAsk] = useState(askEdits)
  const [saveFailed, setSaveFailed] = useState(false)
  const body = (
    <div ref={box} className={`eset${phone ? ' eset--phone' : ''}`} role="dialog" aria-modal="true" aria-labelledby="eset-title" tabIndex={-1} onClick={(e) => e.stopPropagation()}>
      <header className="eset__head">
        {phone && <button type="button" className="btn btn--ghost btn--sm" onClick={onClose}>{tr('filterSheet.close')}</button>}
        <h2 id="eset-title" className="eset__title">{tr('easySet.title')}</h2>
        {!phone && <button type="button" className="btn btn--ghost btn--icon" onClick={onClose} aria-label={tr('filterSheet.close')}><X size={18} aria-hidden /></button>}
      </header>
      <div className="eset__list">
        {mac && liveToken && (
          <>
            <button type="button" className="eset__row eset__row--btn" aria-expanded={open === 'phone'} onClick={() => setOpen(open === 'phone' ? '' : 'phone')}>
              <span className="eset__label"><strong>{tr('easySet.phone')}</strong><span>{tr('easySet.phoneHint', { name })}</span></span>
              {phones > 0 && <span className="eset__val">{tr('easySet.phoneCount', { n: phones })}</span>}
              {open === 'phone' ? <ChevronDown size={16} aria-hidden /> : <ChevronRight size={16} aria-hidden />}
            </button>
            {open === 'phone' && (
              <div className="eset__open">
                <EasyPairCard liveToken={liveToken} onDone={load} />
                <button type="button" className="shelp__link eset__link" onClick={openPairWindow}>{tr('easySet.phoneList')}</button>
              </div>
            )}
            {multi && (
              <>
                <button type="button" className="eset__row eset__row--btn" aria-expanded={open === 'mac'} onClick={() => setOpen(open === 'mac' ? '' : 'mac')}>
                  <span className="eset__label"><strong>{tr('easySet.mac')}</strong><span>{tr('easySet.macHint')}</span></span>
                  {open === 'mac' ? <ChevronDown size={16} aria-hidden /> : <ChevronRight size={16} aria-hidden />}
                </button>
                {open === 'mac' && <div className="eset__open"><MacLink liveToken={liveToken} /></div>}
              </>
            )}
          </>
        )}
        <NotifyRow liveToken={liveToken} />
        {liveToken && <AgentRow liveToken={liveToken} name={name} />}
        <div className="eset__row">
          <span className="eset__label"><strong id="eset-lang">{tr('easySet.language')}</strong></span>
          <select className="set__select" aria-labelledby="eset-lang" value={savedLang()} onChange={(e) => setLang(e.target.value as Lang | 'auto')}>
            <option value="auto">{tr('settings.languageAuto', { name: LANG_NAMES[deviceLang()] })}</option>
            {LANGS.map((l) => <option key={l} value={l} lang={l}>{LANG_NAMES[l]}</option>)}
          </select>
        </div>
        <ThemeRow />
        <div className="eset__row cabinPolicy">
          <label className="eset__label"><strong>{tr('cabin.approvals')}</strong>
            <select value={ask ? 'edits' : 'required'} onChange={e => {
              const next = e.target.value === 'edits'
              const saved = saveAskEdits(next)
              if (saved) setAsk(next)
              setSaveFailed(!saved)
            }}>
              <option value="required">{tr('cabin.required')}</option>
              <option value="edits">{tr('cabin.edits')}</option>
            </select>
            <span>{tr('cabin.policy')}</span>
            <span>{tr('cabin.instruction')}</span>
            {saveFailed && <span role="alert">{tr('cabin.saveError')}</span>}
          </label>
        </div>
      </div>
      <p className="eset__foot"><button type="button" className="eset__more" onClick={more}>{tr('easySet.more')}</button></p>
    </div>
  )
  return phone ? <div className="eset__page">{body}</div> : <div className="eset__back" onClick={onClose}>{body}</div>
}

function ThemeRow() {
  const [theme, setTheme] = useState(themePref)
  const opts: { id: ThemePref; label: string; icon: typeof Sun }[] = [
    { id: 'system', label: tr('settings.system'), icon: Monitor }, { id: 'light', label: tr('settings.light'), icon: Sun }, { id: 'dark', label: tr('settings.dark'), icon: Moon },
  ]
  return (
    <div className="eset__row">
      <span className="eset__label"><strong>{tr('settings.theme')}</strong></span>
      <div className="seg seg--sm" role="radiogroup" aria-label={tr('settings.theme')}>
        {opts.map(({ id, label, icon: Icon }) => (
          <button key={id} type="button" role="radio" aria-checked={theme === id} className={`seg__opt${theme === id ? ' seg__opt--on' : ''}`} onClick={() => { setTheme(id); setThemePref(id) }}>
            <Icon size={14} aria-hidden /> {label}
          </button>
        ))}
      </div>
    </div>
  )
}

/** 비서 에이전트: Mac마다 하나(서버 /api/easy/prefs agent). 바꾸면 서버가 비서를 새로 시작한다 */
function AgentRow({ liveToken, name }: { liveToken: string; name: string }) {
  const [agent, setAgent] = useState<string | null>(null)
  useEffect(() => { call<{ agent?: string }>(liveToken, '/api/easy/prefs').then((d) => setAgent(d.agent === 'codex' ? 'codex' : 'claude'), () => {}) }, [liveToken])
  const pick = (a: string) => {
    if (a === agent) return
    const was = agent
    setAgent(a)
    call(liveToken, '/api/easy/prefs', { method: 'PATCH', body: JSON.stringify({ agent: a }) }).catch(() => setAgent(was))
  }
  return (
    <div className="eset__row">
      <span className="eset__label"><strong>{tr('easySet.agent', { name })}</strong></span>
      <div className="seg seg--sm" role="radiogroup" aria-label={tr('easySet.agent', { name })}>
        {(['claude', 'codex'] as const).map((a) => (
          <button key={a} type="button" role="radio" aria-checked={agent === a} disabled={agent === null} className={`seg__opt${agent === a ? ' seg__opt--on' : ''}`} onClick={() => pick(a)}>{a === 'claude' ? 'Claude' : 'Codex'}</button>
        ))}
      </div>
    </div>
  )
}

/** 알림 받기(이 기기만). Mac 앱 창은 시스템 알림 권한이 곧 켜짐(끄기는 시스템 설정), 브라우저·휴대폰 웹은 웹 푸시 */
function NotifyRow({ liveToken }: { liveToken: string | null }) {
  const app = useAppNotify()
  const [st, setSt] = useState<PushState | null>(null)
  const [busy, setBusy] = useState(false)
  useEffect(() => { if (!appNotify()) void pushState().then(setSt) }, [])
  const on = app ? app === 'on' : st === 'on'
  const flip = async () => {
    if (!liveToken || busy) return
    setBusy(true)
    try { setSt(on ? await disablePush(liveToken) : await enablePush(liveToken)) } catch { /* 그대로 */ } finally { setBusy(false) }
  }
  const sysOff = app ? app === 'off' : st === 'denied'
  const canOpenSys = !!app && !!(window as unknown as { railpunchApp?: { settingsWin?: boolean } }).railpunchApp?.settingsWin // 1.4.1 앱만 시스템 설정을 열어 준다
  return (
    <div className="eset__row">
      <span className="eset__label"><strong id="eset-notify">{tr('easySet.notify')}</strong><span>{on ? tr('easySet.notifyOn') : tr('easySet.notifyOff')}</span></span>
      {sysOff ? (canOpenSys && <button type="button" className="shelp__link" onClick={() => postApp({ type: 'notifySettings' })}>{tr('easySet.notifySystem')}</button>)
        : !app && <input type="checkbox" role="switch" className="eset__switch" aria-labelledby="eset-notify" checked={on} disabled={busy || !liveToken || st === 'unsupported' || st === 'needs-install' || st === null} onChange={() => void flip()} />}
    </div>
  )
}

/** 다른 Mac 연결(쉬운 낱말): 「이 Mac에서 다른 Mac 쓰기」(번호 넣기 → 두 화면 번호 맞추기) · 「다른 Mac에서 이 Mac 쓰기」(번호 띄우기 → 그 Mac 허락) */
function MacLink({ liveToken }: { liveToken: string }) {
  const [way, setWay] = useState<'' | 'other' | 'this'>('')
  const [code, setCode] = useState('')
  const [pairing, setPairing] = useState<{ id: string; name: string; workerFp: string; selfFp: string } | null>(null)
  const [sent, setSent] = useState('')
  const [mine, setMine] = useState<{ short: string; fp: string } | null>(null)
  const [dev, setDev] = useState<Dev | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const run = async (fn: () => Promise<unknown>) => { setBusy(true); setErr(''); try { await fn() } catch (e) { setErr((e as Error).message) } finally { setBusy(false) } }
  const loadDev = useCallback(() => api.rtcDevicesFull(liveToken).then((r) => setDev({ devices: r.devices ?? [], online: r.online ?? {}, activity: r.activity ?? {}, selfFp: r.selfFp ?? '' }), () => {}), [liveToken])
  useEffect(() => {
    if (way !== 'this') return
    void loadDev()
    const id = window.setInterval(() => { if (document.visibilityState === 'visible') void loadDev() }, 3000)
    return () => clearInterval(id)
  }, [way, loadDev])
  const digits = code.replace(/\D/g, '')
  return (
    <div className="emac">
      <div className="seg seg--sm emac__ways" role="radiogroup" aria-label={tr('easySet.mac')}>
        {(['other', 'this'] as const).map((w) => (
          <button key={w} type="button" role="radio" aria-checked={way === w} className={`seg__opt${way === w ? ' seg__opt--on' : ''}`} onClick={() => { setWay(w); setErr('') }}>{tr(w === 'other' ? 'easySet.macUseOther' : 'easySet.macUseThis')}</button>
        ))}
      </div>
      {way === 'other' && (sent ? <p className="epair__done" role="status">{tr('macset.stPending', { name: sent })}</p> : pairing ? (
        <div className="emac__step">
          <p className="epair__hint">{tr('easySet.macMatch')}</p>
          <dl className="macset__fpbox">
            <div><dt>{pairing.name || tr('easySet.otherComputer')}</dt><dd className="mono">{pairing.workerFp}</dd></div>
            <div><dt>{tr('macset.cardSelf')}</dt><dd className="mono">{pairing.selfFp}</dd></div>
          </dl>
          <button type="button" className="btn btn--primary btn--sm" disabled={busy} onClick={() => void run(async () => { await api.macConfirm(liveToken, pairing.id); setSent(pairing.name) })}>{tr('macset.fpSame')}</button>
        </div>
      ) : (
        <form className="emac__step" onSubmit={(e) => { e.preventDefault(); if (digits.length === 6) void run(async () => { setPairing(await api.macPair(liveToken, digits)); setCode('') }) }}>
          <label className="epair__hint" htmlFor="emac-code">{tr('easySet.macEnter')}</label>
          <span className="macset__add">
            <input id="emac-code" className="set__input mono" inputMode="numeric" autoComplete="off" maxLength={7} placeholder="000 000" value={code} onChange={(e) => setCode(e.target.value)} />
            <button type="submit" className="btn btn--ghost btn--sm" disabled={busy || digits.length !== 6}>{tr('easySet.macGo')}</button>
          </span>
        </form>
      ))}
      {way === 'this' && (
        <div className="emac__step">
          <p className="epair__hint">{tr('macset.workerHint')}</p>
          {mine && (
            <span className="macset__code">
              <b className="mono welcome__short">{mine.short}</b>
              <span>{tr('macset.cardSelf')} <b className="mono">{mine.fp}</b></span>
            </span>
          )}
          <button type="button" className="btn btn--ghost btn--sm" onClick={() => void run(async () => { const p = await api.workerPairing(liveToken); setMine({ short: p.short.replace(/(\d{3})(\d{3})/, '$1 $2'), fp: p.fingerprint }) })}>{mine ? tr('macset.newCode') : tr('easySet.macShow')}</button>
          {dev && <WorkerDevices liveToken={liveToken} dev={dev} reload={() => void loadDev()} />}
        </div>
      )}
      {err && <p className="life__err" role="alert">{err}</p>}
    </div>
  )
}
