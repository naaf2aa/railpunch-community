import { useState, useSyncExternalStore } from 'react'
import { Share } from 'lucide-react'
import { RpIcon } from './RpIcon'
import { dropPaired, link, pairWithCode } from './rtcLink'
import { getLang, onLangChange, t } from './i18n/core'
import { rich } from './i18n/rich'
import { homeFirst } from './pairRules.ts'
import { isStandalone } from './addHome.ts'
import { LangPick } from './LangPick'

/** iPhone 브라우저(홈 화면 앱 아님): 짝을 맺지 않고 먼저 홈 화면에 추가(DESIGN 짝 맺기 정리 ②). 주 버튼 없음 */
function HomeFirst({ kind, onAnyway }: { kind: 'ios-safari' | 'ios-other'; onAnyway: () => void }) {
  const steps = [
    kind === 'ios-other' ? t('pairHome.s1other') : rich(t('pairHome.s1', { icon: '{icon}' }), { icon: <Share size={14} aria-label={t('pairHome.shareIcon')} className="pair__shareIc" /> }),
    t('pairHome.s2'), t('pairHome.s3'), t('pairHome.s4'),
  ]
  return (
    <>
      <h1 className="pair__homeTitle">{t('pairHome.title')}</h1>
      <p className="pair__homeText">{t('pairHome.body')}</p>
      <ol className="pair__steps">{steps.map((x, i) => <li key={i} className="pair__step"><span>{x}</span></li>)}</ol>
      <p className="pair__homeLast">{t('pairHome.last')}</p>
      <button type="button" className="shelp__link pair__anyway" onClick={onAnyway}>{t('pairHome.anyway')}</button>
    </>
  )
}

/** 짝 맺은 적 없는 휴대폰(특히 홈 화면 앱)에서 Mac 화면의 6자리 번호로 짝을 맺는다.
    forgotten: Mac이 이 기기를 모른다는 거절을 받았다. 그 응답은 서명이 없어 저절로 지우지 않고, 사용자가 누를 때 지운다. */
export function PairScreen({ waiting = false, forgotten: forgottenAtStart = false }: { waiting?: boolean; forgotten?: boolean }) {
  const [forgotten, setForgotten] = useState(forgottenAtStart)
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [fp, setFp] = useState<{ mac: string; dev: string } | null>(null)
  const [anyway, setAnyway] = useState(false)
  useSyncExternalStore(onLangChange, getLang) // 언어를 그 자리에서 바꾸면 다시 그린다(입력하던 번호는 남는다)
  const gate = anyway ? null : homeFirst(navigator.userAgent, isStandalone())

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (code.length !== 6 || busy) return
    setBusy(true)
    setErr('')
    try {
      const out = await pairWithCode(code)
      setFp({ mac: out.fingerprint, dev: out.deviceFp })
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <main className="pair">
      <div className="pair__card">
        <span className="pair__icon"><RpIcon name="pair" size={22} aria-hidden /></span>
        {forgotten ? (
          <>
            <h1 className="pair__title">{t('pairScreen.macDoesntKnow', { mac: link.mac })}</h1>
            <p className="pair__text">{t('pairScreen.macDoesntKnowText', { mac: link.mac })}</p>
            {err && <p className="pair__err" role="alert">{err}</p>}
            <button className="btn btn--primary" disabled={busy} onClick={() => {
              setBusy(true)
              void dropPaired().then(() => setForgotten(false), (e: Error) => setErr(e.message)).finally(() => setBusy(false))
            }}>{t('pairScreen.pairAgain')}</button>
            <button className="btn btn--ghost" onClick={() => location.reload()}>{t('pairScreen.reopen')}</button>
          </>
        ) : waiting ? (
          <>
            <h1 className="pair__title">{t('pairScreen.waitingForApprovalOn')}</h1>
            <p className="pair__text">{t('pairScreen.aNewDeviceMust', { b: t('pairScreen.newDevices') })}</p>
            <button className="btn btn--primary" onClick={() => location.reload()}>{t('pairScreen.reopen')}</button>
          </>
        ) : fp ? (
          <>
            <h1 className="pair__title">{t('pairScreen.paired')}</h1>
            <p className="pair__text">{t('pairScreen.checkThatTheFingerprint')}</p>
            {/* Mac 「휴대폰 연결」 창 승인 줄과 같은 순서(이 휴대폰 → 이 Mac)·같은 크기 */}
            <dl className="macset__fpbox pair__fpbox">
              <div><dt>{t('pairWindow.fpPhone')}</dt><dd className="mono">{fp.dev}</dd></div>
              <div><dt>{t('pairWindow.fpMac')}</dt><dd className="mono">{fp.mac}</dd></div>
            </dl>
            <p className="pair__text">{t('pairScreen.ifItMatchesApprove', { b: t('pairScreen.newDevices') })}</p>
            <button className="btn btn--primary" onClick={() => location.reload()}>{t('pairScreen.openRailpunch')}</button>
            {/* 지문이 다르면(iOS 시트와 같음): 짝 정보를 지우고 짝 화면으로, 입력칸 아래 멈춤 문장 */}
            <button type="button" className="shelp__link pair__differs" disabled={busy} onClick={() => {
              setBusy(true)
              void dropPaired().then(() => { setFp(null); setCode(''); setErr(t('pairScreen.stopped')) }, (e: Error) => setErr(e.message)).finally(() => setBusy(false))
            }}>{t('pairScreen.fpDiffers')}</button>
          </>
        ) : gate ? (
          <HomeFirst kind={gate} onAnyway={() => setAnyway(true)} />
        ) : (
          <form onSubmit={submit}>
            <h1 className="pair__title">{t('pairScreen.pairThisPhoneWith')}</h1>
            <p className="pair__text">{t('pairScreen.inTheMacMenu', { b: t('pairScreen.connectPhoneShowPairing') })}</p>
            <input
              className="pair__code" inputMode="numeric" autoComplete="one-time-code" maxLength={6} pattern="[0-9]*"
              aria-label={t('pairScreen.n6DigitPairingCode')} placeholder="000000" value={code}
              onChange={(e) => setCode(e.target.value.replace(/\D/g, '').slice(0, 6))}
            />
            {err && <p className="pair__err" role="alert">{err}</p>}
            <button className="btn btn--primary" disabled={code.length !== 6 || busy}>{busy ? t('pairScreen.pairing') : t('pairScreen.pair')}</button>
          </form>
        )}
      </div>
      {/* 짝 맺기 전 언어 고르기(DESIGN): 카드 아래 바깥. 모든 상태와 HomeFirst 안내(홈 화면 앱은 브라우저와 저장소가 따로)에 둔다 */}
      <LangPick />
    </main>
  )
}
