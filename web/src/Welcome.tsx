// 첫 실행 안내(W49). 배포판 메뉴바 앱이 처음 켤 때 전용 창을 /?welcome=1로 연다. 개발판(?welcome 없음)은 그대로.
// 한 장에 네 단계: ① 서버 확인 ② Claude·Codex CLI 확인 ③ 휴대폰 짝 맺기 QR(건너뛰기) ④ 알림(메뉴바 앱의 Mac 알림)
// - 서버: GET /api/setup(S37, 로그인 셸 확인 때문에 최대 3초쯤)
// - QR: 설정 휴대폰 연결(rtc.ts)과 같은 /api/rtc/pairing + qrcode-generator. base는 pairBase()(Mac 안이면 비워 서버 기본, W47)
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { AlertTriangle, Bell, CheckCircle2, Loader2, Server, Smartphone, Terminal } from 'lucide-react'
import { api } from './live'
import type { SetupInfo } from './model'
import { useAppNotify } from './appWindow'
import { openPairWindow } from './appBridge'
import { t } from './i18n/core'
import { openSetupHelp } from './setupHelp.ts'

type Tone = 'ok' | 'warn' | 'wait' | 'skip' | 'opt'

/** 주소에 ?welcome=1이 있나 */
export const wantsWelcome = () => new URLSearchParams(location.search).get('welcome') === '1'

/** 안내를 닫으면 주소에서 welcome을 지워, 새로 고쳐도 다시 뜨지 않게 */
function dropParam() {
  const u = new URL(location.href)
  u.searchParams.delete('welcome')
  history.replaceState(history.state, '', u.pathname + (u.search ? u.search : '') + u.hash)
}

const INSTALL: Record<'claude' | 'codex', string> = {
  claude: 'npm install -g @anthropic-ai/claude-code',
  codex: 'npm install -g @openai/codex',
}

export function Welcome({ liveToken, onDone }: { liveToken: string; onDone: () => void }) {
  const [setup, setSetup] = useState<SetupInfo | null>(null)
  const [setupErr, setSetupErr] = useState('')
  const [skipPhone, setSkipPhone] = useState(false)
  // 이미 짝 맺은 휴대폰 수(T1b): 둘러보기 ⑥에서 이었으면 ③이 ✓. 짝 맺기 창은 따로라 이 창으로 돌아올 때 다시 센다
  const [paired, setPaired] = useState(0)
  const notify = useAppNotify()

  useEffect(() => { api.setup(liveToken).then(setSetup, (e) => setSetupErr((e as Error).message)) }, [liveToken])

  useEffect(() => {
    const load = () => api.rtcDevices(liveToken).then((r) => setPaired((r.devices ?? []).filter((d) => !d.pending).length), () => {})
    load()
    window.addEventListener('focus', load)
    return () => window.removeEventListener('focus', load)
  }, [liveToken])

  const done = () => { dropParam(); onDone() }

  const serverTone: Tone = setupErr ? 'warn' : !setup ? 'wait' : setup.envFile === 'unsafe' || setup.envFile === 'bad' ? 'warn' : 'ok'
  const cliOk = (k: 'claude' | 'codex') => !!setup?.cli?.[k]?.found
  // 둘 중 하나만 있어도 세션을 열 수 있다: 하나라도 찾으면 확인됨, 둘 다 없을 때만 확인 필요(디자인 W49 ②)
  const cliTone: Tone = !setup ? (setupErr ? 'warn' : 'wait') : cliOk('claude') || cliOk('codex') ? 'ok' : 'warn'
  // 확인됨은 앱 알림이 켜졌을 때만. 브라우저는 확인한 것이 없으니 「선택」(①)
  const notifyTone: Tone = notify === 'on' ? 'ok' : notify === 'off' ? 'warn' : 'opt'
  // 카드가 창보다 길면 끝 버튼 줄을 아래에 붙이고 위 선을 긋는다(⑦)
  const box = useRef<HTMLDivElement>(null)
  const [long, setLong] = useState(false)
  useEffect(() => {
    const el = box.current
    if (!el) return
    const check = () => setLong(el.scrollHeight > el.clientHeight + 1)
    const ro = new ResizeObserver(check)
    ro.observe(el)
    if (el.firstElementChild) ro.observe(el.firstElementChild)
    return () => ro.disconnect()
  }, [])

  return (
    <div className={`welcome${long ? ' welcome--long' : ''}`} ref={box} role="dialog" aria-modal="true" aria-labelledby="welcome-title">
      <div className="welcome__card">
        <h1 className="welcome__title" id="welcome-title">{t('welcome.title')}</h1>
        <p className="welcome__lead">{t('welcome.lead')}</p>
        <ol className="welcome__steps">
          <Step n={1} icon={<Server size={18} aria-hidden />} title={t('welcome.server')} tone={serverTone}>
            {setupErr ? <p className="welcome__warn">{t('welcome.serverErr', { msg: setupErr })}</p>
              : !setup ? <p>{t('welcome.checking')}</p>
              : <>
                <p>{t('welcome.serverOk', { edition: setup.edition === 'release' ? t('welcome.release') : t('welcome.dev') })}</p>
                {setup.envFile === 'unsafe' && <p className="welcome__warn">{t('welcome.envUnsafe')}</p>}
                {setup.envFile === 'bad' && <p className="welcome__warn">{t('welcome.envBad')}</p>}
              </>}
          </Step>
          <Step n={2} icon={<Terminal size={18} aria-hidden />} title={t('welcome.cli')} tone={cliTone}>
            {!setup ? <p>{setupErr ? t('welcome.cliUnknown') : t('welcome.checking')}</p> : (
              <ul className="welcome__cli">
                {(['claude', 'codex'] as const).map((k) => {
                  const c = setup.cli?.[k]
                  return (
                    <li key={k}>
                      <b>{k === 'claude' ? 'Claude Code' : 'Codex'}</b>{' '}
                      {c?.found
                        ? <span className="welcome__path" title={c.path}>{c.path}</span>
                        : <span>{t('welcome.cliMissing')} <code>{INSTALL[k]}</code>{' '}
                          <button type="button" className="shelp__link" onClick={() => { done(); openSetupHelp() }}>{t('setupHelp.openLink')}</button></span>}
                    </li>
                  )
                })}
              </ul>
            )}
          </Step>
          {/* 짝 맺기 정리(1.2.0): 첫 실행 안내는 「휴대폰 연결」 창을 여는 문만. 여기서 짝 번호를 받지 않는다(받는 곳이 둘이면 한쪽 번호가 죽음) */}
          <Step n={3} icon={<Smartphone size={18} aria-hidden />} title={t('welcome.phone')} tone={paired ? 'ok' : skipPhone ? 'skip' : 'opt'}>
            {paired ? (
              <p>{t('welcome.phonePaired', { n: paired })} <button type="button" className="btn btn--ghost btn--sm" onClick={openPairWindow}>{t('pairWindow.open')}</button></p>
            ) : skipPhone ? (
              <p>{t('welcome.phoneSkipped')} <button type="button" className="btn btn--ghost btn--sm" onClick={() => setSkipPhone(false)}>{t('welcome.phoneShow')}</button></p>
            ) : (
              <p>{t('welcome.phoneWindowHint')} <button type="button" className="btn btn--primary btn--sm" onClick={openPairWindow}>{t('pairWindow.open')}</button>{' '}
                <button type="button" className="btn btn--ghost btn--sm" onClick={() => setSkipPhone(true)}>{t('welcome.phoneSkip')}</button></p>
            )}
          </Step>
          <Step n={4} icon={<Bell size={18} aria-hidden />} title={t('welcome.notify')} tone={notifyTone}>
            <p>{notify === 'off' ? t('pushButton.appOff') : notify === 'on' ? t('pushButton.appOn') : t('welcome.notifyBrowser')}</p>
          </Step>
        </ol>
        <div className="welcome__foot">
          <button type="button" className="btn btn--primary" onClick={done}>{t('welcome.done')}</button>
        </div>
      </div>
    </div>
  )
}

function Step({ n, icon, title, tone, children }: { n: number; icon: ReactNode; title: string; tone: Tone; children: ReactNode }) {
  const mark = tone === 'ok' ? <CheckCircle2 size={18} aria-label={t('welcome.ok')} />
    : tone === 'warn' ? <AlertTriangle size={18} aria-label={t('welcome.needsLook')} />
    : tone === 'wait' ? <Loader2 size={18} className="welcome__spin" aria-label={t('welcome.checking')} />
    : <span className="welcome__skip">{tone === 'opt' ? t('welcome.optional') : t('welcome.skipped')}</span>
  return (
    <li className={`welcome__step welcome__step--${tone}`}>
      <div className="welcome__head">
        <span className="welcome__n" aria-hidden>{n}</span>
        {icon}
        <h2>{title}</h2>
        <span className="welcome__mark">{mark}</span>
      </div>
      <div className="welcome__body">{children}</div>
    </li>
  )
}
