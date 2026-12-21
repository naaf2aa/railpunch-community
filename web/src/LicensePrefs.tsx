// 설정 「라이선스」(W52, 서버 license.go, 설계 문서). 배포판에만 보인다(개발판 state dev면 숨김).
//  - 상태: 체험 N일 남음 / 라이선스 · 업데이트 ~까지 / 마지막 확인 N일 전(다시 받기가 밀림, S56부터 막지 않음) / 만료 / 업데이트 기간 뒤의 판
//  - 키 넣기(RP-XXXXX-…, 소문자·공백·하이픈 섞여도 서버가 고쳐 읽는다), 이 Mac 활성화 해제(확인 창), 업데이트 갱신(결제 주소를 바깥 브라우저로)
//  - 구매 링크는 Mac 화면에서만, 서버가 buyUrl을 줄 때만. 휴대폰 웹은 상태와 「Mac에서 확인하세요」만
//  - 남은 날은 여기서만 조용히 보인다(3일 전 알림은 메뉴바 앱 몫)
import { useEffect, useState } from 'react'
import { api, ApiError, RTC } from './live'
import { edgeFailText, withReconnect } from './reconnect'
import type { LicenseInfo } from './model'
import { locale, t } from './i18n/core'
import { relayStatus } from './relayStatus'
import { relayUsage } from './RelayNote'

const day = (ms?: number) => (ms ? new Date(ms).toLocaleDateString(locale(), { year: 'numeric', month: 'long', day: 'numeric' }) : '')

/** 라이선스 상태 한 줄 */
export function licenseLine(l: LicenseInfo): string {
  if (l.problem) return l.problem
  if (l.direct) {
    const status = relayStatus(l.relay)
    if (status) return 'until' in status ? t(status.key, { date: day(status.until) }) : t(status.key)
    return t('license.direct')
  }
  switch (l.state) {
    case 'trial': return l.trialEnd ? t('license.trialLeft', { n: l.daysLeft ?? 0, date: day(l.trialEnd) }) : t('license.trialNotStarted', { n: l.daysLeft ?? 14 })
    case 'licensed':
      // updatesUntil이 없는 라이선스(서버는 0이면 칸을 빼고, 0이면 업데이트 기간을 보지 않는다)는 날짜 없이 「라이선스」만
      return l.updatesUntil ? t('license.licensed', { date: day(l.updatesUntil) }) : t('license.title')
    case 'expired': return t('license.expired')
    case 'update-expired': return t('license.updateExpired', { date: day(l.updatesUntil) })
    default: return ''
  }
}

export function LicensePrefs({ liveToken }: { liveToken: string }) {
  const [l, setL] = useState<LicenseInfo | null>(null)
  const [key, setKey] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [wait, setWait] = useState<number | null>(null) // 안내 서버에 다시 연결하는 중(1.0.5): 남은 초
  const phone = liveToken === RTC
  useEffect(() => { api.license(liveToken).then(setL, () => setL(null)) }, [liveToken])
  if (!l || l.edition !== 'release' || l.state === 'dev') return null

  const run = async (fn: () => Promise<LicenseInfo | { url?: string }>, after?: (r: LicenseInfo | { url?: string }) => void) => {
    setBusy(true); setErr('')
    try {
      const r = await withReconnect(fn, setWait)
      if (after) after(r)
      else setL(r as LicenseInfo)
    } catch (e) {
      const m = edgeFailText(e)
      // 2대 넘음(code mac-limit): 서버 문장에 해제 방법이 있으니 지원 주소만 덧붙인다
      setErr(e instanceof ApiError && e.reason === 'mac-limit' ? `${m} ${t('license.supportHint')}` : m)
    } finally { setBusy(false) }
  }
  const licensed = l.state === 'licensed' || l.state === 'update-expired'
  const canBuyRelay = !licensed && !!l.relay?.checkout
  const subscribed = !!relayStatus(l.relay)
  const bad = l.blocked || !!l.problem

  return (
    <section className="set" aria-labelledby="set-license">
      <h2 className="set__head" id="set-license">{l.direct ? t('license.relayTitle') : t('license.title')}</h2>
      <div className={`lic${bad ? ' lic--bad' : ''}`} role={bad ? 'alert' : undefined}>
        <p className="lic__state">{licenseLine(l)}</p>
        {l.blocked && l.msg && <p className="lic__msg">{l.msg}</p>}
        {/* 안내 서버에 다시 확인하지 못한 날이 있으면 둘째 줄에 사실만(S56: 막지 않음, 기간 약속 없음, 디자인 W88 ③). 확인 줄이 위, 중계 줄이 아래 */}
        {l.state === 'licensed' && !!l.uncheckedDays && l.uncheckedDays > 0 && <p className="lic__relay">{t('license.unchecked', { n: l.uncheckedDays })}</p>}
        {l.relay && l.relay.tier !== 'free' && <p className="lic__relay">{relayUsage(l.relay)}</p>}
        {l.relay?.tier === 'complimentary' && l.relay.complimentaryUntil && <p className="lic__relayNote">{t('license.complimentary', { date: day(l.relay.complimentaryUntil) })}</p>}
        {/* 여러 Mac(1.2.0): 짝 흐름 중계 바이트는 두 Mac이 각자 자기 한도에 센다(계산은 그대로, 12/12 실측 뒤 1.2.x에서 볼 수 있음) */}
        {l.relay?.tier === 'licensed' && <p className="lic__relayNote">{t('relay.twoMacs')}</p>}
      </div>
      {phone ? (
        <p className="set__note">{t('license.checkOnMac')}</p>
      ) : (
        <>
          {l.direct && l.relay && (canBuyRelay || ['free','paid','exhausted','unavailable','complimentary'].includes(l.relay.tier ?? '')) && <>
            {canBuyRelay && <p className="set__note">{t('license.relayOffer')}</p>}
            {canBuyRelay && <p className="set__note">{t('license.payHere')}</p>}
            <div className="lic__btns">
              {canBuyRelay && <button type="button" className="btn btn--primary btn--sm" disabled={busy}
                onClick={() => void run(() => api.relayCheckout(liveToken), r => {
                  if ('edition' in r) setL(r)
                  else if ('url' in r && r.url) window.open(r.url, '_blank', 'noopener,noreferrer')
                })}>{t('license.subscribe')}</button>}
              <button type="button" className="btn btn--ghost btn--sm" disabled={busy}
                onClick={() => void run(() => api.relaySync(liveToken))}>{t('license.sync')}</button>
            </div>
            {!licensed && subscribed && <p className="set__note">{t('license.manage')}</p>}
          </>}
          {l.direct && licensed && <p className="set__note">{t('license.separateRelay')}</p>}
          {!licensed && (
            <details open={!l.direct}><summary>{t('license.existing')}</summary>
            <form className="lic__key" onSubmit={(e) => { e.preventDefault(); if (key.trim()) void run(() => api.licenseActivate(liveToken, key.trim()), (r) => { setL(r as LicenseInfo); setKey('') }) }}>
              <label className="field" htmlFor="lic-key">
                <span>{t('license.keyLabel')}</span>
                <input id="lic-key" className="lic__input" value={key} onChange={(e) => setKey(e.target.value)} placeholder="RP-XXXXX-XXXXX-XXXXX-XXXXX"
                  autoComplete="off" autoCapitalize="characters" spellCheck={false} maxLength={40} />
              </label>
              <button type="submit" className="btn btn--primary btn--sm" disabled={busy || !key.trim()}>{t('license.activate')}</button>
            </form></details>
          )}
          <div className="lic__btns">
            {!licensed && l.buyUrl && <a className="btn btn--ghost btn--sm" href={l.buyUrl} target="_blank" rel="noopener noreferrer">{t('license.buy')}</a>}
            {licensed && !l.direct && (
              <button type="button" className="btn btn--ghost btn--sm" disabled={busy}
                onClick={() => void run(() => api.licenseRenew(liveToken), (r) => { const u = (r as { url?: string }).url; if (u) window.open(u, '_blank', 'noopener,noreferrer') })}>
                {t('license.renew')}
              </button>
            )}
            {licensed && (
              <button type="button" className="btn btn--ghost btn--sm" disabled={busy}
                onClick={() => { if (window.confirm(l.direct ? t('license.deactivateDirect') : t('license.deactivateConfirm'))) void run(() => api.licenseDeactivate(liveToken)) }}>
                {t('license.deactivate')}
              </button>
            )}
          </div>
          {!l.direct && <p className="set__note">{licensed ? t('license.noteLicensed') : t('license.noteTrial')}</p>}
        </>
      )}
      {wait !== null && <p className="lic__wait" role="status">{t('edgeLink.reconnecting', { n: wait })}</p>}
      {err && <p className="lic__err" role="alert">{err}</p>}
    </section>
  )
}
