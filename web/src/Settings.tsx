import { Usage } from './Usage'
import { BriefSetting } from './EasyBrief'
import { ModeSeg } from './Easy'
import { modeOf, type SummonMode } from './summonRules'
import { EASY_ENABLED } from './features'
import { useEffect, useState } from 'react'
import { MACHINE, countText, pairCount } from './pairRules.ts'
import { Bell, Gauge, Info, Lock, Monitor, Moon, ShieldCheck, SlidersVertical, Smartphone, Sun } from 'lucide-react'
import { SetTabs, type TabDef } from './SetTabs'
import { useMinWidth } from './useMinWidth'
import { WIDE_MIN, narrowPage, saveTab, savedTab, tabsFor, wideTab, type SetTab } from './settingsTabs'
import { PiiPanel } from './Pii'
import { SoundPrefs } from './SoundPrefs'
import { LicensePrefs } from './LicensePrefs'
import { openPairWindow } from './appBridge'
import { RTC, api } from './live'
import { NotifyPrefs } from './NotifyPrefs'
import { SystemPrefs } from './SystemPrefs'
import { MacSettings } from './MacSettings'
import { DecideSwitch, useDecideOn } from './gate/DecideSwitch'
import { GateSettings } from './gate/GateSettings'
import { refreshGateStatus, type GateStatus } from './gate/gate'
import { TierSettings } from './TierSettings'
import { TERM_FONTS, setTermFont, setThemePref, termFont, themePref, type ThemePref } from './theme'
import { ShellThemeRow } from './ShellThemePicker'
import { link, loadPaired, spkiFp } from './rtcLink'
import { fpTail } from './devInfo'
import { bundleVersion } from './update'
import { NotesView } from './NotesView'
import { LANGS, LANG_NAMES, deviceLang, savedLang, setLang, t as tr, type Lang } from './i18n/core'
import { againWikiTour } from './WikiTour'
import { addHomeKind, canInstall, isStandalone } from './addHome'
import { narrow } from './inboxRoute'
import { useNameMode } from './useStateName'
import type { NameMode } from './stateNames'
import type { Key } from './i18n/core'

const NAME_MODES: [NameMode, Key][] = [['first5', 'settings.stateNamesFirst5'], ['always', 'settings.stateNamesAlways'], ['never', 'settings.stateNamesNever']]

const THEMES: { id: ThemePref; label: string; icon: typeof Sun; hint: string }[] = [
  { id: 'system', label: tr('settings.system'), icon: Monitor, hint: tr('settings.followsYourDeviceSettings') },
  { id: 'light', label: tr('settings.light'), icon: Sun, hint: '' },
  { id: 'dark', label: tr('settings.dark'), icon: Moon, hint: '' },
]
const FONT_LABEL: Record<number, string> = { 12.5: tr('settings.small'), 14.5: tr('settings.medium'), 16.5: tr('settings.large') }

/** 설정 화면: 이 기기의 화면 설정(테마·터미널 글자 크기), 알림, 민감도 등급 표시. */
/** focus: 열자마자 그 칸(id set-<focus>)으로 스크롤하고 잠깐 강조(W57). 칸이 늦게 그려질 수 있어(라이선스는 서버 답 뒤) 5초까지 기다린다 */
function useFocusSection(focus?: string) {
  useEffect(() => {
    if (!focus) return
    let n = 0
    const id = window.setInterval(() => {
      const head = document.getElementById(`set-${focus}`)
      const sec = head?.closest('section') ?? head
      if (sec) {
        clearInterval(id)
        sec.scrollIntoView({ behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth', block: 'start' })
        sec.classList.add('set--focus')
        window.setTimeout(() => sec.classList.remove('set--focus'), 2400)
      } else if (++n > 50) clearInterval(id)
    }, 100)
    return () => clearInterval(id)
  }, [focus])
}

export function Settings({ onClose, liveToken, focus, toast, onLanding }: { onClose: () => void; liveToken?: string | null; focus?: string; toast?: (msg: string) => void; /** 「첫 화면 다시 보기」(Mac 앱 창만, App이 넘김) */ onLanding?: () => void }) {
  // 메뉴바 「도움말 → 업데이트 내용」(/?settings=notes)과 업데이트 카드 [전체 보기]는 「업데이트 내용」 화면을 바로 연다(뒤로 가면 「정보」 탭)
  const [notes, setNotes] = useState(focus === 'notes')
  useFocusSection(notes ? undefined : focus)
  const [theme, setTheme] = useState(themePref)
  const [nameMode, setNameMode] = useNameMode()
  const [font, setFont] = useState(termFont)
  // 탭(DESIGN 「설정 탭과 원격지 화면 탭」): 넓은 폭은 마지막 탭을 기억, 좁은 폭은 늘 첫 쪽. ?settings=<칸>은 그 칸이 든 탭
  const phone = liveToken === RTC
  const wide = useMinWidth(WIDE_MIN) && !phone
  const [tab, setTab] = useState<SetTab>(() => wideTab({ focus, saved: savedTab(), phone }))
  const [page, setPage] = useState<SetTab | null>(() => narrowPage({ focus, phone }))
  // 「에이전트」 탭 이름 뒤 6px stamp 점: 중대 결정 확인이 꺼졌을 때만(Mac 화면, 12/12 DESIGN). 읽기 이름·툴팁 「에이전트 · 중대 결정 확인 꺼짐」
  const [decideOn] = useDecideOn(liveToken && !phone ? liveToken : null)
  // 「모드」 줄(이지 | 일반, 검토 12/12): 모든 폭(12/13 휴대폰 웹 이지를 당겨 옴 — 휴대폰은 이지 「오늘」 머리 설정 단추로 여기 온다). App은 storage 알림으로 따라간다
  const [mode, setModeS] = useState(() => modeOf(localStorage.getItem('rp.mode')))
  const pickMode = (m: SummonMode) => {
    try { localStorage.setItem('rp.mode', m) } catch { /* 무시 */ }
    setModeS(m)
    window.dispatchEvent(new StorageEvent('storage', { key: 'rp.mode' }))
  }
  if (notes) return <NotesView onBack={() => setNotes(false)} />
  const tabs: TabDef<SetTab>[] = ([
    { key: 'general', label: tr('settings.tabGeneral'), icon: SlidersVertical },
    { key: 'notify', label: tr('notify.title'), icon: Bell },
    { key: 'devices', label: tr('settings.tabDevices'), icon: Smartphone },
    { key: 'agents', label: tr('settings.tabAgents'), icon: Gauge, dot: decideOn === false ? tr('gate.switchOffDot') : undefined },
    { key: 'privacy', label: tr('settings.personalData'), icon: Lock },
    { key: 'about', label: tr('settings.tabAbout'), icon: Info },
  ] satisfies TabDef<SetTab>[]).filter((x) => tabsFor(phone).includes(x.key) && (liveToken || (x.key !== 'notify' && x.key !== 'privacy' && x.key !== 'devices' && x.key !== 'agents')))
  const body = (k: SetTab) => {
    switch (k) {
      case 'general': return (
        <>
          {/* 중대 결정 확인 꺼짐 띠(12/12 DESIGN): 휴대폰 웹과 760px 미만 Mac 창은 첫 쪽 맨 위(화면 칸 앞). 꺼짐은 고칠 설정이 아니라 알아야 할 상태라서.
              휴대폰은 바꾸지 못하고(「에이전트」 탭 없음) 좁은 Mac 창의 스위치는 「에이전트」 쪽에 그대로 */}
          {liveToken && (phone || !wide) && <DecideSwitch liveToken={liveToken} band />}
          <section className="set" aria-labelledby="set-screen">
            <h2 className="set__head" id="set-screen">{tr('settings.display')}</h2>
            <p className="set__note">{tr('settings.savedOnThisDevice')}</p>
            {/* 이지 스위치(features.ts)가 꺼진 판(1.4.0)에는 「모드」 줄과 아침 브리핑 줄을 그리지 않는다 */}
            {EASY_ENABLED && (
              <div className="set__row">
                <div className="set__label">
                  <strong>{tr('easy.modeLabel')}</strong>
                  <span>{mode === 'easy' ? tr('easy.modeEasyHint', { name: tr('easy.name') }) : tr('easy.modeStandardHint')}</span>
                </div>
                <ModeSeg mode={mode} onMode={pickMode} big />
              </div>
            )}
            {/* 아침 브리핑(E5, 이지 모드 설정 아래): 서버 값이라 기기마다 같다. 이지 화면에는 설정 단추가 없어 모드와 상관없이 여기 둔다 */}
            {EASY_ENABLED && liveToken && <BriefSetting liveToken={liveToken} />}
            <div className="set__row">
              <div className="set__label">
                <strong>{tr('settings.theme')}</strong>
                <span>{THEMES.find((t) => t.id === theme)?.hint || (theme === 'dark' ? tr('settings.easierOnTheEyes') : tr('settings.justLikeAPaper'))}</span>
              </div>
              <div className="seg" role="radiogroup" aria-label={tr('settings.theme')}>
                {THEMES.map(({ id, label, icon: Icon }) => (
                  <button key={id} role="radio" aria-checked={theme === id} className={`seg__opt${theme === id ? ' seg__opt--on' : ''}`}
                    onClick={() => { setTheme(id); setThemePref(id) }}>
                    <Icon size={16} aria-hidden /> {label}
                  </button>
                ))}
              </div>
            </div>
            <div className="set__row">
              <div className="set__label">
                <strong id="set-lang">{tr('settings.language')}</strong>
                <span>{tr('settings.languageHint')}</span>
              </div>
              <select className="set__select" aria-labelledby="set-lang" value={savedLang()} onChange={(e) => setLang(e.target.value as Lang | 'auto')}>
                <option value="auto">{tr('settings.languageAuto', { name: LANG_NAMES[deviceLang()] })}</option>
                {LANGS.map((l) => <option key={l} value={l} lang={l}>{LANG_NAMES[l]}</option>)}
              </select>
            </div>
            <div className="set__row">
              <div className="set__label">
                <strong>{tr('settings.terminalFontSize')}</strong>
                <span>{tr('settings.textInTheShell')}</span>
              </div>
              <div className="seg" role="radiogroup" aria-label={tr('settings.terminalFontSize')}>
                {TERM_FONTS.map((px) => (
                  <button key={px} role="radio" aria-checked={font === px} className={`seg__opt${font === px ? ' seg__opt--on' : ''}`}
                    onClick={() => { setFont(px); setTermFont(px) }}>
                    <span style={{ fontSize: px - 1 }}>{tr('settings.a')}</span> {FONT_LABEL[px]}
                  </button>
                ))}
              </div>
            </div>
            {/* 처음 다섯 번 상태 이름(⑦): 이 기기에만. 「처음 다섯 번」을 다시 고르면 셈을 0으로 */}
            <div className="set__row">
              <div className="set__label">
                <strong id="set-stnames">{tr('settings.stateNames')}</strong>
                <span>{tr('settings.stateNamesHint')}</span>
              </div>
              <div className="seg" role="radiogroup" aria-labelledby="set-stnames">
                {NAME_MODES.map(([id, label]) => (
                  <button key={id} role="radio" aria-checked={nameMode === id} className={`seg__opt${nameMode === id ? ' seg__opt--on' : ''}`}
                    onClick={() => setNameMode(id)}>{tr(label)}</button>
                ))}
              </div>
            </div>
            <ShellThemeRow liveToken={liveToken} />
          </section>
          {/* 효과음(W48): 이 기기에만 저장, 서버 없이도 보인다 */}
          <section className="set" aria-labelledby="set-sound">
            <h2 className="set__head" id="set-sound">{tr('sound.title')}</h2>
            <p className="set__note">{tr('sound.intro')}</p>
            <SoundPrefs />
          </section>
          {/* 「일반」 맨 아래 작은 줄(DESIGN-ld2): 첫 실행 랜딩 다시 보기, Mac 앱 창만. 모드 변경 아이콘과 묶지 않음 */}
          {EASY_ENABLED && onLanding && <p className="set__again"><button type="button" className="set__againBtn" onClick={onLanding}>{tr('landing.replay')}</button></p>}
        </>
      )
      case 'notify': return (
        <>
          {liveToken && (
            <section className="set" aria-labelledby="set-notify">
              <h2 className="set__head sr" id="set-notify">{tr('notify.title')}</h2>
              <p className="set__note">{tr('notify.note')}</p>
              <NotifyPrefs liveToken={liveToken} />
            </section>
          )}
        </>
      )
      case 'devices': return (
        <>
          {/* 휴대폰 연결(W55): Mac 화면에서만. 전용 창이면 앱 창, 브라우저면 /?pair=1 새 탭. 기기 목록·끊기는 그 창 안에 */}
          {liveToken && liveToken !== RTC && (
            <section className="set" aria-labelledby="set-phone">
              <h2 className="set__head" id="set-phone">{tr('pairWindow.title')}</h2>
              <div className="set__row">
                {/* 칸 제목이 이미 「휴대폰 연결」이라 줄 제목은 두지 않는다(R-58): 설명 한 줄 + 문 */}
                <div className="set__label">
                  <span>{tr('pairWindow.settingsHint')}<PhoneCount liveToken={liveToken} /></span>
                </div>
                <button type="button" className="btn btn--ghost btn--sm" onClick={openPairWindow}>{tr('pairWindow.open')}</button>
              </div>
            </section>
          )}
          {/* 본인 확인(ui22, 칸 id gate): 「휴대폰 연결」 칸 바로 아래. 패스키·PIN 등록 시작·지우기·풀기는 Mac 화면에서만(서버 gate-mac-only) */}
          {liveToken && liveToken !== RTC && <GateSettings liveToken={liveToken} toast={toast} />}
          {/* 여러 Mac(1.2.0): 감춤 스위치가 켜졌을 때만 칸이 생긴다(MacSettings 안에서 확인). Mac 화면만 */}
          {liveToken && liveToken !== RTC && <MacSettings liveToken={liveToken} />}
          {/* 휴대폰 쪽 지문(DESIGN 「짝 기기 줄」): 휴대폰 웹은 「기기」 탭에 이 한 칸 */}
          {liveToken === RTC && <SelfFp />}
          {/* 이 기기의 본인 확인(ui22): 「이 기기 지문」 아래. 읽기만(등록·풀기 단추 없음), 관문이 꺼진 판이면 숨김 */}
          {liveToken === RTC && <SelfGate />}
        </>
      )
      case 'agents': return (
        <>
          {/* 중대 결정 확인 켜고 끄기(12/11, v1.3.0): Mac 화면은 스위치. 에이전트 도구 실행을 붙잡는 설정이라 「에이전트」 탭 */}
          {liveToken && liveToken !== RTC && <DecideSwitch liveToken={liveToken} />}
          {/* 공들이기(M1 고급 1.1.0): 세 칸이 어느 모델·강도인지. 옛 서버면 칸이 없다. Mac 화면만 */}
          {liveToken && <Usage token={liveToken} />}
          {liveToken && liveToken !== RTC && <TierSettings liveToken={liveToken} />}
        </>
      )
      case 'privacy': return (
        <>
          {liveToken && (
            <section className="set" aria-labelledby="set-pii">
              <h2 className="set__head sr" id="set-pii">{tr('settings.personalData')}</h2>
              <p className="set__note">{tr('settings.notesAndFilesMarked')}.</p>
              <PiiPanel liveToken={liveToken} />
            </section>
          )}
        </>
      )
      case 'about': return (
        <>
          {/* Mac 상태와 기준(W37). 서버에 측정이 없으면 칸이 숨는다 */}
          {liveToken && <SystemPrefs liveToken={liveToken} />}
          {/* 라이선스(W52): 배포판에서만 보인다 */}
          {liveToken && <LicensePrefs liveToken={liveToken} />}
          {/* 도움말(1.1.4, DESIGN 「업데이트 노트」 ②, 설정 맨 아래 칸): 업데이트 내용(휴대폰도), 둘러보기 다시 보기(Mac 화면만, 휴대폰 연결 칸에서 옮김). id set-notes = /?settings=notes */}
          <section className="set" aria-labelledby="set-notes">
            <h2 className="set__head" id="set-notes">{tr('notes.help')}</h2>
            <div className="set__row">
              <div className="set__label"><strong>{tr('notes.title')}</strong></div>
              <button type="button" className="btn btn--ghost btn--sm" onClick={() => setNotes(true)}>{tr('notes.view')}</button>
            </div>
            {/* 첫 실행 둘러보기 다시 보기(T1): 메뉴바 「도움말 → 둘러보기 다시 보기」와 같은 /?tour=1 */}
            {liveToken && liveToken !== RTC && (
              <div className="set__row">
                <div className="set__label"><strong>{tr('tour.again')}</strong></div>
                <button type="button" className="btn btn--ghost btn--sm" onClick={() => location.assign('/?tour=1')}>{tr('notes.view')}</button>
              </div>
            )}
            {/* 홈 화면에 추가 다시 보기(1.2.1): 휴대폰 웹이고 홈 화면 앱이 아닐 때만. 같은 카드를 다시 띄운다 */}
            {liveToken === RTC && !isStandalone() && addHomeKind(navigator.userAgent, canInstall()) && (
              <div className="set__row">
                <div className="set__label"><strong>{tr('addHome.again')}</strong></div>
                <button type="button" className="btn btn--ghost btn--sm" onClick={() => window.dispatchEvent(new Event('rp:addhome'))}>{tr('notes.view')}</button>
              </div>
            )}
            {/* 위키 둘러보기 다시 보기(1.2.0): 기록을 지우고 보관함 위키 칸으로. Mac 화면만 */}
            {liveToken && liveToken !== RTC && !narrow() && (
              <div className="set__row">
                <div className="set__label"><strong>{tr('wikiTour.again')}</strong></div>
                <button type="button" className="btn btn--ghost btn--sm" onClick={againWikiTour}>{tr('notes.view')}</button>
              </div>
            )}
          </section>
          {/* 사용자가 확인할 때 보는 곳: 지금 번들 버전과 휴대폰 연결 방식(W24) */}
          <p className="set__ver num">{tr('settings.version', { v: bundleVersion() })}{link.state.status === 'open' ? ` · ${link.state.pq ? tr('app.pqLink') : tr('app.plainLink')}` : ''}</p>
          <LicenseLine />
          {/* 처리방침·지원은 사이트 railpun.ch에 둔다(W54). 파일 이름 .html 그대로(사이트 배포 전후 모두 살아 있는 주소) */}
          <p className="set__ver"><a href="https://railpun.ch/privacy.html" target="_blank" rel="noopener noreferrer">{tr('settings.privacy')}</a> · <a href="https://railpun.ch/support.html" target="_blank" rel="noopener noreferrer">{tr('settings.support')}</a> · <a href="/licenses.html" target="_blank" rel="noopener noreferrer">{tr('settings.licenses')}</a></p>
        </>
      )
    }
  }
  return (
    <SetTabs title={tr('settings.settings')} idp="settab" tabs={tabs} wide={wide} tab={tabs.some((x) => x.key === tab) ? tab : 'general'} onTab={(k) => { setTab(k); saveTab(k) }}
      page={page} onPage={setPage} onClose={onClose} render={body} />
  )
}

/** 설정 「휴대폰 연결」 설명 뒤 「 · 4 / 5」(1.3.0 짝 5대 제한, Mac 화면만) */
function PhoneCount({ liveToken }: { liveToken: string }) {
  const [n, setN] = useState<number | null>(null)
  useEffect(() => { api.rtcDevices(liveToken).then((r) => setN(pairCount(r.devices ?? [])), () => {}) }, [liveToken])
  return n == null ? null : <span className="num"> · {countText(n)}</span>
}

/** 정보: 개인 라이선스 줄(1.3.0 DESIGN, R-15 글). 짧은 판 + 같은 줄 「자세히」, 누르면 그 자리에서 펼침 */
function LicenseLine() {
  const [open, setOpen] = useState(false)
  return (
    <p className="set__ver set__license">
      {tr('license.personalShort')}{' '}
      {open && <>{tr('license.personalLong', { machine: MACHINE })}{' '}</>}
      <button type="button" className="set__more" aria-expanded={open} onClick={() => setOpen((v) => !v)}>{open ? tr('license.less') : tr('license.more')}</button>
    </p>
  )
}

/** 휴대폰 쪽 지문(DESIGN 「짝 기기 줄」): 「이 기기 지문 …EF01」, Mac 「짝 맺은 휴대폰」 줄 끝 4자리와 맞춰 본다. 툴팁·누르기(길게 누르기 포함)에 전부 */
function SelfFp() {
  const [fp, setFp] = useState('')
  const [full, setFull] = useState(false)
  useEffect(() => {
    void loadPaired().then(async (p) => { if (p) setFp(await spkiFp(await crypto.subtle.exportKey('spki', p.keys.publicKey))) }).catch(() => {})
  }, [])
  if (!fp) return null
  return (
    <p className="set__fp">{tr('pairRow.selfFp')}{' '}
      <span className="mono" title={fp} role="button" tabIndex={0} onClick={() => setFull((v) => !v)} onContextMenu={(e) => { e.preventDefault(); setFull(true) }}
        onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); setFull((v) => !v) } }}>{full ? fp : `…${fpTail(fp)}`}</span>
    </p>
  )
}

/** 휴대폰 「이 기기의 본인 확인」(DESIGN ui22): 관문 op:"status"의 passkey·pin·locked 한 줄 + 안내. 패스키 수는 보이지 않는다(status에 없고 중복 가리기는 Mac에서) */
function SelfGate() {
  const [st, setSt] = useState<GateStatus | null>(null)
  useEffect(() => {
    let stop = false
    const get = () => { if (document.visibilityState === 'visible') refreshGateStatus().then((x) => { if (!stop && x) setSt(x) }, () => {}) }
    get()
    const id = window.setInterval(get, 15000)
    return () => { stop = true; clearInterval(id) }
  }, [])
  if (!st?.enabled) return null
  const how = [st.passkey && tr('gate.passkey'), st.pin && 'PIN'].filter(Boolean).join(' · ')
  return (
    <section className="set" aria-labelledby="set-gate">
      <h2 className="set__head" id="set-gate">{tr('gate.phoneHead')}</h2>
      <p className="gself__line">
        <ShieldCheck size={18} aria-hidden />
        <span>{how || <span className="gset__none">{tr('gate.notSet')}</span>}{st.locked && <> · <span className="gset__locked">{tr('gate.lockedShort')}</span></>}</span>
      </p>
      <p className="set__note">{st.locked ? tr('gate.locked') : tr('gate.phoneNote')}</p>
    </section>
  )
}
