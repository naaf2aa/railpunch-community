import { taskName, titlePatch } from './agentBadge'
import { useCallback, useEffect, useLayoutEffect, useMemo, useReducer, useRef, useState, useSyncExternalStore, type CSSProperties, type ReactNode, type WheelEvent } from 'react'
import { showBidi } from './remote/rules'
import { Archive, ChevronDown, CircleCheck, Power, ChevronRight, Eye, EyeOff, MoreHorizontal, Send, X, AppWindow, FlaskConical, Globe, GitCompareArrows, Info, Link2, Pencil, Rows2, Settings as Gear, FolderPlus, KeyRound, PanelLeftClose, PanelLeftOpen, Tag as TagIcon, Trash2, Wifi, WifiOff, ArrowUpToLine, PanelBottomClose, Laptop, SlidersHorizontal, Highlighter, Server, List } from 'lucide-react'
import { ActionMenu, type MenuGroup, type MenuItem } from './ActionMenu'
import { inAppWindow, openSessionWindow, postApp, wantsSettingsWin } from './appBridge'
import { EasySettings } from './EasySettings'
import { loadPaired, pairBase } from './rtcLink'
import { OutboxBox } from './Outbox'
import { cancelOut, fromStored, linked, listOut, macKeyOf, onOutbox, outboxRaw, OUTBOX_LIMIT, saveOut, storable, takeOut, type OutItem } from './outboxRules'
import { RpIcon } from './RpIcon'
import { hostName, SAMPLE, isShell, SAMPLE_PROJECTS, defaultProject, getMe, setMe, lineOf, setProjects, suggestPromotion, remoteId, splitRemote, type Project, type ShelfItem, type TagInfo, type Ticket, type TierMark, shortId, project as projectOf } from './model'
import { useMe, useProjects } from './useProjects'
import { loadLastView, saveLastView } from './lastView'
import { allShownCount, idleHidden, type IdleHide } from './idleHide'
import { pickAll, pickPrune, pickRange, pickToggle, pickUnblock, type BulkKind } from './multiPick'
import { BulkDialog, type BulkRun } from './BulkDialog'
import { onUpdateReady } from './update'
import { NewProject } from './NewProject'
import { PromoteCard } from './Promote'
import { UpdateCard } from './UpdateCard'
import { SummonTip } from './SummonTip'
import { SUMMON_TIP_SEEN, useRawHotkey, wantSummonTip } from './summonTipRules'
import { AddHomeCard } from './AddHomeCard'
import { addHomeKind, addHomeOff, canInstall, isStandalone, setAddHomeOff, shouldOffer } from './addHome'
import { markSeen, startPlan as notesPlan } from './notes'
import { Flap } from './Flap'
import { Line } from './Ticket'
import lockupUrl from '../../brand/logo/railpunch-lockup.svg?url' // PaperTickets 사이드바 로고(DESIGN: 승차권 로고를 ink 한 색으로, 원본 brand/)
const LOGO_VAR = { '--pt-logo': `url("${lockupUrl}")` } as CSSProperties
import { StatusIcon } from './StatusIcon'
import { openRemote, useRemoteOpen, useRemotes } from './remote/useRemoteOpen'
import { phoneOpenWhy, remoteMenu } from './remote/remoteMenu'
import { RemoteRailTab } from './remote/RemoteRailTab'
import { foldCare } from './remote/rules'
import { gateSeenOff, onHold, refreshGateStatus } from './gate/gate'
import type { RemoteAct } from './remote/RemoteSettings'
import { HostKeyWatch } from './remote/HostKeyWatch'
import { RemotesView } from './remote/RemotesView'
import { GateAskHost } from './gate/GateAskHost'
import { GateEnroll } from './gate/GateEnroll'
import { Board } from './Board'
import { ProjectStyle } from './ProjectStyle'
import { Settings } from './Settings'
import { Dashboard } from './Dashboard'
import { MobileInbox } from './MobileInbox'
import { Welcome, wantsWelcome } from './Welcome'
import { PairWindow, wantsPair } from './PairWindow'
import { Summon, sampleToday, SAMPLE_PREVIEW } from './Summon'
import { Easy, ModeSwitch } from './Easy'
import { ModeAsk } from './ModeAsk'
import { Landing } from './Landing'
import { wantLanding } from './landingRules'
import { sampleEasy } from './easySample'
import { EasyShelf } from './EasyShelf'
import { showEasy, wantModeAsk } from './easyRules'
import { modeOf, wantsSummon, type SummonMode } from './summonRules'
import { EASY_ENABLED } from './features'
import { SoloFind, soloSessionId } from './SoloSession'
import { Split, SplitEmpty, type SplitSide } from './Split'
import { hasTag, loadScope, sameTag, saveScope, tagsChanged, useTags } from './tags'
import { TagAdminMenu, TagMenu } from './TagPicker'
import { playSound, useSoundEvents } from './sounds'
import { useInboxRoute } from './inboxRoute'
import { Shelf } from './Shelf'
import { PushButton } from './PushButton'
import { Detail } from './Detail'
import { QuickRequest, type RequestInput } from './QuickRequest'
import { useDispatcher, type ToastAct } from './useDispatcher'
import { RelayNote } from './RelayNote'
import { FilterSheet } from './FilterSheet'
import { useBackLayer } from './backStack'
import { Tour } from './Tour'
import { SetupHelper } from './SetupHelper'
import { openSetupHelp } from './setupHelp.ts'
import { tourSaw } from './tourBus'
import { api, ApiError, attachNote, connect, linksOf, RTC, stateToPatch, ticketTitle, tierBody, toTicket, type Live, type LiveSession } from './live'
import { LIST_POLL_MS, nextV, readList, type SessList } from './sessList'
import { viaHidden } from './viaHide.ts'
import { edgeLineText, useEdgeLink } from './reconnect'
import { JUST_PAIRED, link, pathLabel, pathLabelMac, pathShort, type LinkState } from './rtcLink'
import { isDirect } from './linkPath'
import { PairScreen } from './PairScreen'
import { t as tr } from './i18n/core'
import { mtr, nameOfMac, setMultiMac } from './macName'
import { peerErrKey } from './peerSend'
import { chromeMenu } from './chromeRules.ts'
import { cellPick, dashLayout, foldOnEnter } from './dashList.ts'
import { guardLeave } from './leaveGuard'
import { askFail, parseAskOption, type AskBody } from './askRules'
import { PERM_MORE } from './permCard'
import type { AskResult } from './AskCard'
import { startPresence } from './NotifyPrefs'
import { macsChanged, useMacs } from './macs'
import { noteTicket } from './viaPhone.ts'
import { MacChip } from './MacChip'
import { stateUnknown } from './reuseTicket'
import { MARKS, isMark } from './marks'
import type { TermPoint } from './Terminal'

export type Filter = 'all' | 'needs' | 'running' | 'queued' | 'idle' | 'done'

type Action =
  | { type: 'add'; ticket: Ticket }
  | { type: 'patch'; id: string; patch: Partial<Ticket> }
  | { type: 'replace'; id: string; tickets: Ticket[] }
  | { type: 'load'; tickets: Ticket[] }
  | { type: 'remove'; id: string }

function reducer(state: Ticket[], a: Action): Ticket[] {
  switch (a.type) {
    case 'load':
      return a.tickets
    case 'remove':
      return state.filter((t) => t.id !== a.id)
    case 'add':
      return [a.ticket, ...state]
    case 'patch':
      return state.map((t) => (t.id === a.id ? { ...t, ...a.patch } : t))
    case 'replace': {
      const i = state.findIndex((t) => t.id === a.id)
      if (i < 0) return state
      return [...state.slice(0, i), ...a.tickets, ...state.slice(i + 1)]
    }
  }
}

const ORDER: Record<Ticket['status'], number> = { needs: 0, dispatching: 1, running: 2, queued: 3, idle: 4, done: 5 }

// 상태 칩: 상태를 알 수 없는 셸은 어느 칩에도 세지 않고 「전체」에만(DESIGN 「상태를 알 수 없는 세션」)
const FILTERS: { id: Filter; label: string; match: (t: Ticket) => boolean }[] = [
  { id: 'all', label: tr('app.all'), match: () => true },
  { id: 'needs', label: tr('app.needsAttention'), match: (t) => !stateUnknown(t) && (t.status === 'needs') },
  { id: 'running', label: tr('app.inProgress'), match: (t) => !stateUnknown(t) && (t.status === 'running' || t.status === 'dispatching') },
  { id: 'queued', label: tr('app.queued'), match: (t) => !stateUnknown(t) && (t.status === 'queued') },
  { id: 'idle', label: tr('app.idle'), match: (t) => !stateUnknown(t) && (t.status === 'idle') },
  { id: 'done', label: tr('app.done'), match: (t) => t.status === 'done' },
]

function useOnline() {
  const [online, setOnline] = useState(() => navigator.onLine)
  useEffect(() => {
    const on = () => setOnline(true)
    const off = () => setOnline(false)
    window.addEventListener('online', on)
    window.addEventListener('offline', off)
    return () => {
      window.removeEventListener('online', on)
      window.removeEventListener('offline', off)
    }
  }, [])
  return online
}

// 객실에서 돌아오면 App은 그대로지만 상태 줄은 새로 생긴다. 눈 자리의 수명에 맞춰 관찰한다.
function alignIdleEye(slot: HTMLSpanElement | null) {
  const tab = slot?.parentElement
  const row = tab?.parentElement
  if (!slot || !tab || !row) return
  const align = () => {
    row.style.setProperty('--eye-x', (slot.getBoundingClientRect().left - row.getBoundingClientRect().left) + 'px')
  }
  align()
  const observer = new ResizeObserver(align)
  observer.observe(tab)
  observer.observe(slot.previousElementSibling ?? slot)
  return () => observer.disconnect()
}

function useNarrow() {
  // 휴대폰: 세로(폭 760 이하) 또는 가로(높이 500 이하인 터치 화면). 가로로 돌려도 데스크톱 배치로 바뀌지 않게.
  const q = '(max-width: 760px), (max-height: 500px) and (pointer: coarse)'
  const [narrow, setNarrow] = useState(() => window.matchMedia(q).matches)
  useEffect(() => {
    const m = window.matchMedia(q)
    const fn = () => setNarrow(m.matches)
    m.addEventListener('change', fn)
    fn() // 첫 렌더와 구독 사이에 창 크기가 바뀌었을 수 있다.
    return () => m.removeEventListener('change', fn)
  }, [])
  return narrow
}

export default function App() {
  // 서버에 붙기 전에는 비워 둔다(예시 티켓이 잠깐 보였다 사라지지 않게). 서버가 없을 때만 예시를 보여 준다.
  const [localTickets, send] = useReducer(reducer, [])
  // 마지막으로 보던 화면(lastView.ts). 필터·보기는 바로, 티켓·프로젝트는 서버 목록을 받은 뒤 되살린다.
  const last = useMemo(loadLastView, [])
  const [restored, setRestored] = useState(false)
  const [filter, setFilter] = useState<Filter>(() => (FILTERS.some((f) => f.id === last.filter) ? last.filter as Filter : 'all'))
  // 쉬는 중 숨기기(DESIGN 「### 쉬는 중 숨기기」): 기기마다 기억(lastView hideIdle), 서버에 두지 않는다
  const [hideIdle, setHideIdle] = useState(() => last.hideIdle === true)
  // 세션 여러 개 고르기(DESIGN 「### 세션 여러 개 고르기」): 고른 차례대로. 데스크톱은 둘 이상이면 모드, 휴대폰은 길게 누르기로 들어가 [완료]로 나옴
  const [picked, setPicked] = useState<readonly string[]>([])
  const [phonePick, setPhonePick] = useState(false)
  const pickAnchor = useRef<string | null>(null)
  const [bulk, setBulk] = useState<BulkKind | null>(null)
  const [bulkMore, setBulkMore] = useState<{ x: number; y: number; right?: boolean } | null>(null)
  // 거르기 범위(W62): 고른 프로젝트(비면 모든 프로젝트, ⌘·길게 누르기로 여러 개), 태그 하나(고르면 프로젝트 고르기는 무시), 보관 포함
  const [projs, setProjs] = useState<string[]>([])
  const [tag, setTag] = useState<string | null>(null)
  const [withShelf, setWithShelf] = useState(false)
  // Mac 거르기(여러 Mac): 'here' = 이 Mac, 아니면 일꾼 Mac id. 프로젝트·태그 고르기와 함께 쓰지 않는다(하나를 고르면 다른 것은 풀림)
  const [macF, setMacF] = useState<string | null>(null)
  // 사이드바 「원격지」 칸(1.3.0): 고른 원격지의 원격 세션만. 프로젝트·태그·Mac 거르기와 같이 하나만
  const [remoteF, setRemoteF] = useState<string | null>(null)
  const proj = projs.length === 1 && !tag ? projs[0] : null // 하나만 골랐을 때(새 요청 기본 프로젝트·보관함 위키 범위 등)
  const setProj = useCallback((id: string | null) => { setProjs(id ? [id] : []); setTag(null); setMacF(null); setRemoteF(null) }, [])
  const [styleProj, setStyleProj] = useState<string | null>(null) // 아이콘 바꾸기 창
  const [styleFocus, setStyleFocus] = useState<number | undefined>(undefined) // 토스트 「프로젝트 설정」으로 열면 허용한 폴더 칸으로(누를 때마다 1씩)
  const lastByProj = useRef<Record<string, string>>({}) // 프로젝트마다 마지막으로 본 티켓
  const press = useRef(0)
  const projNav = useRef<HTMLElement>(null)
  const statusNav = useRef<HTMLElement>(null)
  const tagNav = useRef<HTMLElement>(null)
  const filtersBox = useRef<HTMLDivElement>(null) // 데스크톱 왼쪽 메뉴: 상태·프로젝트·태그가 함께 세로로 넘긴다
  // 마우스 휠을 세로로 굴려도 프로젝트 줄이 옆으로 움직이게
  const wheelSide = (e: WheelEvent<HTMLElement>) => {
    if (Math.abs(e.deltaY) > Math.abs(e.deltaX)) e.currentTarget.scrollLeft += e.deltaY
  }
  // 휴대폰의 가로 상태 탭·프로젝트 줄: 넘치면 오른쪽 끝을 흐리게 해 더 있다는 걸 보여 준다(데스크톱은 왼쪽 세로 목록이라 넘치지 않음).
  const markMore = (el: HTMLElement | null) => {
    if (!el) return
    if (el.classList.contains('filters')) { el.classList.toggle('filters--more', el.scrollTop + el.clientHeight < el.scrollHeight - 2); return }
    el.classList.toggle('tabs--more', el.scrollLeft + el.clientWidth < el.scrollWidth - 2)
  }
  const [selected, setSelected] = useState<string | null>(null)
  const [composing, setComposing] = useState(false)
  // ?settings=<칸>(W57): 메뉴바 앱이 설정의 그 칸을 열게 한다(예: 갱신 결제 주소를 못 받으면 /?settings=license). 한 번 읽고 주소에서 지운다
  const [settingsFocus] = useState<string | null>(() => {
    const u = new URL(location.href)
    const v = u.searchParams.get('settings')
    if (v === null) return null
    u.searchParams.delete('settings')
    history.replaceState(history.state, '', u.pathname + u.search + u.hash)
    return /^[a-z-]{1,20}$/.test(v) ? v : ''
  })
  // ?view=dash(⑤): 메뉴바 앱 ⌥Space 부르기 창의 ⌘K 「진행 보기」(일반 모드)가 전용 창을 대시보드로 연다. 한 번 읽고 주소에서 지운다
  const [viewFocus] = useState<'dash' | null>(() => {
    const u = new URL(location.href)
    const v = u.searchParams.get('view')
    if (v === null) return null
    u.searchParams.delete('view')
    history.replaceState(history.state, '', u.pathname + u.search + u.hash)
    return v === 'dash' ? 'dash' : null
  })
  const [view, setView0] = useState<'work' | 'dash' | 'shelf' | 'settings' | 'remotes'>(() => (settingsFocus !== null ? 'settings' : viewFocus ?? (last.view === 'dash' || last.view === 'shelf' ? last.view : 'work')))
  // 보기를 바꾸기 전에 위키가 물을 수 있게(등급 노트를 고치는 중, ① leaveGuard)
  type View = 'work' | 'dash' | 'shelf' | 'settings' | 'remotes'
  const setView = useCallback((v: View | ((x: View) => View)) => {
    guardLeave(() => setView0(v))
  }, [])
  // 설정을 열 때 가 볼 칸(처음엔 주소 ?settings=, 업데이트 카드 [전체 보기]는 notes). 설정을 닫으면 비운다
  const [setFocus, setSetFocus] = useState<string | null>(settingsFocus)
  // 업데이트 노트 카드(1.1.4): 판이 바뀐 뒤 처음 열 때 한 번. 처음 설치면 판만 적고 띄우지 않는다(notes.ts)
  const [upd, setUpd] = useState(notesPlan)
  const closeUpd = () => { if (upd) markSeen(upd.version); setUpd(null) }
  const [mobileDetail, setMobileDetail] = useState(false)
  // 설정 「위키 둘러보기」(1.2.0): 보관함 위키 칸으로(Shelf가 같은 신호로 위키 칸을 열고 둘러보기를 띄운다)
  useEffect(() => { const go = () => setView('shelf'); window.addEventListener('rp:wikitour', go); return () => window.removeEventListener('rp:wikitour', go) }, [])
  // 「홈 화면에 추가」 카드(1.2.1): 'auto' = 목록에 처음 돌아왔을 때 한 번, 'again' = 설정 도움말에서 다시 보기
  const [addHome, setAddHome] = useState<'auto' | 'again' | null>(null)
  // ⌥Space 처음 안내(DESIGN ui34): 새 요청을 보내 세션이 생기면 tipSent, 끝냄은 서버 prefs summonTip(아래 효과에서 읽음)
  const [tipSent, setTipSent] = useState(false)
  const [updFirst] = useState(() => !!upd) // 업데이트 카드가 뜬 번에는 띄우지 않고 다음 열 때
  useEffect(() => { const go = () => setAddHome('again'); window.addEventListener('rp:addhome', go); return () => window.removeEventListener('rp:addhome', go) }, [])
  const closeAddHome = () => { if (addHome === 'auto') setAddHomeOff(); setAddHome(null) }
  const [focusAsk, setFocusAsk] = useState<{ id: string | null; n: number }>({ id: null, n: 0 }) // 카드를 눌러 연 세션(누르면 바로 입력)
  // 휴대폰 위쪽 줄(1.2.0, DESIGN 「휴대폰 위쪽 줄과 보조 키」 ①): 목록 화면이면 머리줄은 같이 올라가고 상태 칩 줄만 위에 붙는다
  const [fsheet, setFsheet] = useState(false)
  const [stuck, setStuck] = useState(false)
  const topBox = useRef<HTMLDivElement>(null)
  // 데스크톱: 왼쪽 메뉴·티켓 목록을 각각 숨길 수 있다(기기에 기억). 휴대폰에서는 쓰지 않는다.
  const [railOff, setRailOff] = useState(() => localStorage.getItem('rp.hideRail') === '1')
  const [listOff, setListOff] = useState(() => localStorage.getItem('rp.hideList') === '1')
  const setHide = (key: string, set: (v: boolean) => void) => (v: boolean) => { localStorage.setItem(key, v ? '1' : '0'); set(v) }
  const hideRail = setHide('rp.hideRail', setRailOff)
  const hideList = setHide('rp.hideList', setListOff)
  // 대시보드와 목록 같이 보기(1.2.0, dashList.ts): 761–1100에서 대시보드를 열 때 접음(저장하지 않음), 목록 줄 hover, 칸 고름
  const [autoFold, setAutoFold] = useState(false)
  useEffect(() => { setAutoFold(foldOnEnter(view, window.innerWidth)) }, [view])
  const [listHot, setListHot] = useState<string | null>(null)
  const [dashMark, setDashMark] = useState<string | null>(null)
  useEffect(() => { if (view !== 'dash') { setDashMark(null); setListHot(null) } }, [view])
  const online = useOnline()
  const narrow = useNarrow()
  // 이지·일반(기기마다 rp.mode, DESIGN ⑤ 「모드는 기기마다」). 다른 창(⌥Space·설정)에서 바꾸면 storage로 따라감
  // 모드 전환 중에도 진행 중인 전송과 초안을 같은 수명으로 유지한다.
  const cabinDraft = useState('')
  const cabinSending = useState(false)
  const [mode, setModeS] = useState<SummonMode>(() => modeOf(localStorage.getItem('rp.mode')))
  useEffect(() => {
    const f = (e: StorageEvent) => { if (e.key === 'rp.mode' || e.key === null) setModeS(modeOf(localStorage.getItem('rp.mode'))) }
    window.addEventListener('storage', f)
    return () => window.removeEventListener('storage', f)
  }, [])
  const setMode = useCallback((m: SummonMode) => { try { localStorage.setItem('rp.mode', m) } catch { /* 무시 */ } setModeS(m) }, [])
  // Mac 전용 창이면 앱에 모드를 알린다(이지면 메뉴바 알림을 일 하나로, DESIGN 「이지 모드 알림은 일 하나에 하나」). 브라우저 탭은 아무것도 안 함
  useEffect(() => { postApp({ type: 'mode', mode }) }, [mode])
  const mlist = narrow && view === 'work' && !(mobileDetail && selected)
  const filterOn = projs.length + (tag ? 1 : 0) + (macF ? 1 : 0) + (remoteF ? 1 : 0) // 거르기 단추 숫자: 프로젝트 + 태그(+ Mac)
  // 고정 줄 자리: 상태 칩 줄이 .top 안에서 얼마나 아래 있는지(머리줄 높이). sticky top을 이만큼 올려 칩 줄만 남긴다
  const [navY, setNavY] = useState(0)
  useLayoutEffect(() => {
    if (!mlist) return
    const measure = () => { const n = statusNav.current, tb = topBox.current; if (n && tb) setNavY(Math.max(0, n.getBoundingClientRect().top - tb.getBoundingClientRect().top - 6)) }
    measure()
    window.addEventListener('resize', measure)
    return () => window.removeEventListener('resize', measure)
  }, [mlist])
  const [live, setLive] = useState<Live | null>(null)
  const liveToken = live?.ok ? live.token : null
  // 처음 묻는 화면(휴대폰 웹 새 짝, DESIGN 「처음 켜는 기준」): 이 브라우저에서 새로 짝을 맺은 뒤 첫 연결에서만 한 번(rtcLink markJustPaired → rp.justPaired, 그릴 때 읽고 효과에서 지움 · rp.modeAsked).
  // 짝 맺기 뒤에는 번호(「Railpunch 열기」 reload)·QR(location.replace)·승인 대기(「다시 열기」) 모두 새 페이지라 저장소로 넘긴다. 이미 짝이 있던 사람은 표시가 없어 일반 그대로
  const [askMode, setAskMode] = useState(false)
  const [seenLive, setSeenLive] = useState(live)
  if (live !== seenLive) { // 그리는 동안 고치는 꼴(효과 안 setState 없이)
    setSeenLive(live)
    if (live?.ok && live.token === RTC) {
      const read = (k: string) => { try { return localStorage.getItem(k) } catch { return null } }
      const justPaired = read(JUST_PAIRED) === '1' // 지우기는 아래 효과에서(그리는 중에 지우면 StrictMode 두 번째 그리기가 빈 값을 읽는다, 검토)
      if (wantModeAsk({ phone: true, justPaired, asked: !!read('rp.modeAsked'), mode: read('rp.mode') })) setAskMode(true)
    }
  }
  // 표시는 첫 RTC 연결이 화면에 들어간 뒤 지운다(묻든 안 묻든 한 번만 쓰임). 효과는 저장소만 만지고 setState하지 않는다
  useEffect(() => { if (live?.ok && live.token === RTC) { try { localStorage.removeItem(JUST_PAIRED) } catch { /* 무시 */ } } }, [live])
  const [landing, setLanding] = useState<'first' | 'replay' | null>(() => wantLanding({ enabled: EASY_ENABLED, macApp: inAppWindow() && !wantsSummon(location.hash) && !wantsPair() && !wantsSettingsWin() && !soloSessionId(), asked: (() => { try { return !!localStorage.getItem('rp.modeAsked') } catch { return true } })() }) ? 'first' : null)
  const answerModeAsk = (m: SummonMode) => {
    try { localStorage.setItem('rp.modeAsked', '1') } catch { /* 사생활 모드 */ }
    setMode(m); setAskMode(false)
  }
  // 휴대폰 이지 「오늘」 머리 설정 단추: 이지 화면 대신 설정 화면을 그리고, 설정을 떠나면 다시 이지
  const [easySettings, setEasySettings] = useState(false)
  // 「객실 설정」 한 장(1.4.1): 객실 머리 톱니. 휴대폰 「자세한 설정」은 전체 설정으로 들어갔다가 닫으면 객실 설정으로 돌아온다
  const [easySheet, setEasySheet] = useState(false)
  if (easySettings && view !== 'settings') { setEasySettings(false); setEasySheet(true) }
  // 여러 Mac(1.2.0): 감춤 스위치가 켜지고 일꾼이 있을 때만 일꾼 세션이 붙는다. 없으면 localTickets 그대로(화면은 지금과 같다)
  const mm = useMacs(liveToken)
  // ⑦ 알림으로 연 일꾼 세션(「<mac>/<sid>」): 목록이 올 때까지 기다린다
  const wantRemote = useRef<{ id: string; at: number } | null>(null)
  // Chrome 켜고 다시 열기 확인 창(아래 relaunchChrome). 이른 return(짝 화면) 앞에 둔다 — hook 수가 바뀌지 않게
  const [chromeAsk, setChromeAsk] = useState<string | null>(null)
  const [wantTick, setWantTick] = useState(0)
  setMultiMac(mm.macs.length > 0) // 문구 속 Mac 이름(1.2.0): 일꾼이 있을 때만 이름을 넣는다. 그리는 동안 바로 알린다
  const tickets = useMemo(() => (mm.tickets.length ? [...localTickets, ...mm.tickets] : localTickets), [localTickets, mm.tickets])
  // 첫 실행 안내(W49): 배포판 메뉴바 앱이 처음 켤 때 /?welcome=1로 연다
  const [welcome, setWelcome] = useState(wantsWelcome)
  // 첫 실행 순서(T1b): 연결되면 둘러보기가 먼저. ?welcome=1 안내는 둘러보기가 끝나거나 「나중에」 뒤에 연다(한 번 열면 닫을 때까지 그대로).
  // 둘러보기 안에서 「설치 안내 열기」를 누르면(install) 바로 연다
  const [tourWant, setTourWant] = useState<'wait' | 'on' | 'off'>('wait')
  const [welcomeNow, setWelcomeNow] = useState(false)
  const [install, setInstall] = useState(false)
  // 효과음(W48): 확인 필요·답을 마침·메시지·연결
  useSoundEvents(tickets, liveToken)
  const inboxRoute = useInboxRoute()
  const nameOfTicket = (id: string) => { const t = tickets.find((x) => x.id === id); return t ? taskName(t) : '' }

  // 서버가 있으면 진짜 세션 목록으로 바꾸고, 3초마다 끝난 세션을 확인한다.
  // 이 Mac 세션 목록(1.2.1 ②): ?lite=1&v=로 받아 판이 같으면 지난 목록을 그대로 쓴다(같은 비교 고리를 돌려 화면이 서버와 어긋나면 고치는 동작은 그대로).
  // same인데 지난 목록이 없으면 빈 v로 한 번 더, 그래도 모양을 모르면 예전 전체 목록으로 받는다
  const listRef = useRef<SessList | null>(null)
  const liveList = async (tk: string): Promise<LiveSession[]> => {
    const got = readList(await api.sessionsLite(tk, nextV(listRef.current)), listRef.current) ?? readList(await api.sessionsLite(tk, ''), null)
    listRef.current = got
    return got ? got.sessions : await api.sessions(tk)
  }
  useEffect(() => {
    let stop = false
    connect().then(async (l) => {
      if (stop) return
      setLive(l)
      if (!l.ok) {
        if (l.reason === 'no-server') { // 서버 없이 화면만 연 경우: 시연용 예시
          setProjects(SAMPLE_PROJECTS)
          send({ type: 'load', tickets: SAMPLE })
        }
        return
      }
      try {
        const ps = await api.projects(l.token)
        setProjects(ps)
        const sc = loadScope()
        if (sc) { setProjs(sc.projects.filter((id) => ps.some((p) => p.id === id))); setTag(sc.tag); setWithShelf(sc.withShelf) }
        else if (last.proj && ps.some((p) => p.id === last.proj)) setProj(last.proj)
      } catch { /* 기본만 */ }
      try { setMe(await api.me(l.token)) } catch { /* 예전 서버: 주인으로 본다 */ }
      const ss = await liveList(l.token)
      const ts = ss.map(toTicket)
      send({ type: 'load', tickets: ts })
      // 알림을 눌러 열었으면 그 티켓을 고른다.
      const want = new URLSearchParams(location.search).get('ticket')
      // ⑦ 일꾼 세션 알림(「<mac>/<sid>」): 그 Mac 목록은 늦게 오므로 아래 효과가 기다렸다가 고른다
      if (want && want.includes('/')) wantRemote.current = { id: want, at: Date.now() }
      if (want && ts.some((t) => t.id === want)) setSelected(want)
      else {
        // 새로 고침 전에 보던 티켓으로. 끝났거나 없어졌으면 조용히 목록으로.
        const back = last.ticket ? ts.find((t) => t.id === last.ticket && t.status !== 'done') : undefined
        setSelected(back?.id ?? ts[0]?.id ?? null)
        if (back && last.detail) setMobileDetail(true)
      }
      setRestored(true)
      if (want) history.replaceState(null, '', location.pathname)
    })
    return () => { stop = true }
  }, [])
  // 데스크톱에서 쓰는 중이면 휴대폰 알림을 쉬게 서버에 알린다(NotifyPrefs.tsx)
  useEffect(() => (liveToken ? startPresence(liveToken) : undefined), [liveToken])
  // 서버에 새로 생긴 세션(다시 열기, 교차 검토)을 바로 티켓으로 붙이고 연다
  const openLive = async (id: string) => {
    if (!liveToken) return
    const ss = await liveList(liveToken)
    const s = ss.find((x) => x.id === id)
    if (s && !ticketsRef.current.some((t) => t.liveId === id)) send({ type: 'add', ticket: toTicket(s) })
    setSelected(id); setMobileDetail(true); setView('work')
  }
  const ticketsRef = useRef(tickets)
  ticketsRef.current = tickets
  const missing = useRef(new Map<string, number>())
  const latestFor = (liveId: string) =>
    ticketsRef.current.filter((t) => t.liveId === liveId).sort((a, b) => b.createdAt - a.createdAt)[0]
  useEffect(() => {
    if (!liveToken) return
    // ③ 3초마다, 화면이 숨으면 건너뛰고 다시 보이면 바로 한 번. 앞 차례가 아직 안 끝났으면 겹쳐 부르지 않는다
    let busy = false
    const tick = async () => {
      if (busy || document.hidden) return
      busy = true
      try {
        const before = new Map(ticketsRef.current.map((t) => [t.id, t]))
        const ss = await liveList(liveToken)
        for (const s of ss) {
          // 화면 밖(스크립트, 다른 세션, 다른 기기)에서 생긴 세션은 티켓으로 붙인다.
          if (!s.exited && !ticketsRef.current.some((t) => t.liveId === s.id)) {
            send({ type: 'add', ticket: toTicket(s) })
            continue
          }
          if (s.exited) send({ type: 'patch', id: s.id, patch: { status: 'done', doneAt: Date.parse(s.lastOutput ?? '') || Date.now() } })
          // 아티팩트는 그 세션을 쓰는 가장 최근 티켓에 붙인다.
          const owner = latestFor(s.id)
          if (owner && s.artifacts && s.artifacts.join() !== (owner.artifacts ?? []).join()) send({ type: 'patch', id: owner.id, patch: { artifacts: s.artifacts } })
          // 산출물(W69): 같은 세션의 가장 최근 티켓에
          if (owner && JSON.stringify(s.outputs ?? []) !== JSON.stringify(owner.outputs ?? [])) send({ type: 'patch', id: owner.id, patch: { outputs: s.outputs?.length ? s.outputs : undefined } })
          // 다른 세션에 보낸 메시지(대시보드의 점선)
          if (owner && JSON.stringify(s.pending ?? []) !== JSON.stringify(owner.pending ?? [])) send({ type: 'patch', id: owner.id, patch: { pending: s.pending } })
          const ls = linksOf(s)
          if (owner && JSON.stringify(ls ?? []) !== JSON.stringify(owner.links ?? [])) send({ type: 'patch', id: owner.id, patch: { links: ls } }) // 2시간 지나 비면 선도 뺀다
          // 훅이 알려 준 상태: 답 기다림이면 확인 필요 도장, 일하는 중, 턴 끝.
          // 같은 세션을 가리키는 티켓(원래 티켓과 이어 보낸 티켓) 모두에 반영한다. 가장 최근 티켓에만 주면
          // 원래 카드가 '쉬는 중'에 멈춘다(12/4 검토이 일하는데 쉬는 중으로 보인 사고).
          for (const t of ticketsRef.current) {
            if (t.liveId !== s.id) continue
            const p = stateToPatch(s, t)
            const projectId = s.meta?.projectId ?? s.project
            const moved = !t.mac && projectId && projectId !== t.projectId && before.get(t.id)?.projectId === t.projectId
              ? { projectId } : null
            const title = !t.mac && typeof s.meta?.request === 'string'
              ? titlePatch(before.get(t.id), t, ticketTitle(s.meta, s.prompt)) : null
            // 세션 이름(/rename)과 세션 간 메시지 주소는 나중에 붙거나 바뀐다(claude를 셸에서 띄우거나 끄면)
            const names = (s.name || undefined) !== t.sessionName || (s.peer || undefined) !== t.peer ? { sessionName: s.name || undefined, peer: s.peer || undefined } : null
            // 태그(W62): 다른 기기·창에서 바꾼 것도 따라간다
            const tg = s.tags?.length ? s.tags : undefined
            const tagP = (tg ?? []).join('\u0000') !== (t.tags ?? []).join('\u0000') ? { tags: tg } : null
            // 강조(1.2.0): 다른 기기에서 바꾼 것도 따라간다
            const mk = s.mark || undefined
            const markP = mk !== t.mark ? { mark: mk } : null
            // 맡긴 일(W79): 결과를 돌려줬는지가 나중에 바뀐다
            const rp = (s.replyTo || undefined) !== t.replyTo || (s.replied || undefined) !== t.replied ? { replyTo: s.replyTo || undefined, replied: s.replied || undefined } : null
            // 서브에이전트(W82): 일하는 수·목록이 바뀌면 따라간다
            const sa = s.subagents?.total ? s.subagents : undefined
            const saP = JSON.stringify(sa ?? null) !== JSON.stringify(t.subagents ?? null) ? { subagents: sa } : null
            if (p || moved || title || names || tagP || markP || rp || saP) send({ type: 'patch', id: t.id, patch: { ...p, ...moved, ...title, ...names, ...tagP, ...markP, ...rp, ...saP } })
          }
        }
        // 서버에서 없어진 세션(다른 기기·API에서 지움, 보관·휴지통으로 감)의 티켓은 뺀다.
        // 막 만든 세션이 목록에 늦게 잡힐 수 있어 두 번 잇따라 없을 때만.
        const ids = new Set(ss.map((x) => x.id))
        const successors = new Map(ss.flatMap(x => (x.taskLife?.history ?? []).map(id => [id, x.id] as const)))
        if (successors.size) setSelected(cur => cur ? successors.get(cur) ?? cur : cur)
        for (const t of ticketsRef.current) {
          // 다른 Mac 세션은 이 Mac 목록에 없다(useMacs가 따로 맞춤). 여기서 빼면 고른 세션이 3초 뒤 풀린다
          if (t.mac || !t.liveId || ids.has(t.liveId)) { missing.current.delete(t.id); continue }
          const n = (missing.current.get(t.id) ?? 0) + 1
          missing.current.set(t.id, n)
          if (n >= 2) { missing.current.delete(t.id); send({ type: 'remove', id: t.id }); setSelected((cur) => (cur === t.id ? null : cur)) }
        }
      } catch { /* 다음에 다시 */ } finally { busy = false }
    }
    const iv = window.setInterval(() => void tick(), LIST_POLL_MS)
    const onVis = () => { if (!document.hidden) void tick() }
    document.addEventListener('visibilitychange', onVis)
    return () => { window.clearInterval(iv); document.removeEventListener('visibilitychange', onVis) }
  }, [liveToken])

  const registry = useProjects()
  // 기본 프로젝트에 비슷한 요청이 쌓이면 디스패처가 프로젝트로 올리자고 묻는다.
  const [never, setNever] = useState<string[]>(() => JSON.parse(localStorage.getItem('hatch.promote.never') ?? '[]'))
  const [later, setLater] = useState<Record<string, number>>({}) // 나중에: 그 수보다 더 쌓이면 다시 묻는다
  const promo = useMemo(() => {
    const p = suggestPromotion(tickets, never)
    return p && (later[p.word] ?? 0) < p.ticketIds.length ? p : null
  }, [tickets, never, later, registry])
  const [newProj, setNewProj] = useState<null | { initial?: { name: string; keywords: string[] }; move?: string[]; word?: string }>(null)

  const moveTickets = (ids: string[], p: Project) => {
    for (const id of ids) {
      const t = tickets.find((x) => x.id === id)
      if (!t) continue
      send({ type: 'patch', id, patch: { projectId: p.id } })
      if (liveToken && t.liveId) void api.moveTicket(liveToken, { ...t, projectId: p.id }).catch(() => {})
    }
  }
  const onProjectCreated = (p: Project) => {
    if (newProj?.move?.length) moveTickets(newProj.move, p)
    if (newProj?.word) neverAsk(newProj.word)
    setNewProj(null)
    setProj(p.id)
  }
  const neverAsk = (word: string) => setNever((n) => {
    const next = [...n, word]
    localStorage.setItem('hatch.promote.never', JSON.stringify(next))
    return next
  })

  // 토스트 글자 단추(③ 「프로젝트 설정」). 단추는 그 글의 토스트에만(다른 글로 바뀌면 단추도 사라진다)
  const [toastAct, setToastAct] = useState<(ToastAct & { msg: string }) | null>(null)
  const { submit, answer, followUp } = useDispatcher(tickets, send, online, (id) => {
    setSelected(id); setTipSent(true)
  }, liveToken, (msg, act) => { setToast(msg); setToastAct(act ? { ...act, msg } : null) })

  // ── 원격지(1.3.0 SSH) ── 목록(「어디서」·세션 줄 이름), 열기(Mac [접속]·휴대폰 본인 확인), 서버 키 감시(Mac 화면)
  const remoteList = useRemotes(liveToken)
  const remotes = remoteList?.remotes ?? []
  // ③ 원격지 메뉴(사이드바 줄): 고치기·복제·지우기는 원격지 화면으로 넘겨 그 창을 띄운다. 「새 요청…」은 요청 창을 이 원격지로
  const [rMenu, setRMenu] = useState<{ id: string; x: number; y: number; right?: boolean } | null>(null)
  // 휴대폰 메뉴를 열면 본인 확인 상태를 다시 읽는다(꺼졌으면 「새로 접속」을 끈다, 요청 창과 같음). 바뀌면 다시 그린다
  const [, setGateTick] = useState(0)
  const phoneMenu = !!rMenu && liveToken === RTC
  useEffect(() => {
    if (!phoneMenu) return
    void refreshGateStatus().catch(() => {})
    return onHold(() => setGateTick((n) => n + 1))
  }, [phoneMenu])
  const [rAct, setRAct] = useState<RemoteAct | null>(null)
  const [reqRemote, setReqRemote] = useState<string | null>(null)
  // 사이드바 「원격지」 칸 접기(DESIGN 「원격지 상태 점·…」): 기본 펼침, 기기마다 기억
  const [foldRemotes, setFoldRemotes] = useState(() => { try { return localStorage.getItem('rp.foldRemotes') === '1' } catch { return false } })
  const flipFoldRemotes = () => setFoldRemotes((v) => { try { localStorage.setItem('rp.foldRemotes', v ? '0' : '1') } catch { /* 무시 */ } return !v })
  // 상태·프로젝트 칸 접기(사용자 12/13 「상태, 프로젝트도 원격지처럼 숨기기 버튼」): 원격지와 같은 꼴, 같은 방식으로 기기마다 기억. 휴대폰 칩 줄에서는 접지 않는다
  const [foldStatus, setFoldStatus] = useState(() => { try { return localStorage.getItem('rp.foldStatus') === '1' } catch { return false } })
  const flipFoldStatus = () => setFoldStatus((v) => { try { localStorage.setItem('rp.foldStatus', v ? '0' : '1') } catch { /* 무시 */ } return !v })
  const [foldProjects, setFoldProjects] = useState(() => { try { return localStorage.getItem('rp.foldProjects') === '1' } catch { return false } })
  const flipFoldProjects = () => setFoldProjects((v) => { try { localStorage.setItem('rp.foldProjects', v ? '0' : '1') } catch { /* 무시 */ } return !v })
  // 사이드바 칸 머리(상태·프로젝트·원격지 같은 단계): 왼쪽 끝 접기 단추 + 칸 이름, 접히면 뒤에 합친 숫자(DESIGN 「사이드바 칸 머리와 접기」)
  const railHead = (label: ReactNode, folded: boolean, flip: () => void, foldTip: string, unfoldTip: string, sum: ReactNode) => (
    <div className="rail__head">
      <button type="button" className="rail__fold" aria-expanded={!folded} aria-label={folded ? unfoldTip : foldTip} title={folded ? unfoldTip : foldTip} onClick={flip}>
        {folded ? <ChevronRight size={12} aria-hidden /> : <ChevronDown size={12} aria-hidden />}
      </button>
      {label}
      {folded && <span className="rail__sum">{sum}</span>}
    </div>
  )
  // 접기는 넓은 화면에서만: 휴대폰 칩 줄에는 칸 머리(펼칠 단추)가 없으므로 접어 둔 값이 있어도 펼친 채 둔다
  const fs = foldStatus && !narrow, fp = foldProjects && !narrow, fr = foldRemotes && !narrow
  const flipRemoteF = (id: string) => { setProjs([]); setTag(null); setMacF(null); setRemoteF((cur) => (cur === id ? null : id)) }
  const newReqOn = (id: string) => { setReqRemote(id); setComposing(true) }
  const remoteSheet = useRemoteOpen(liveToken, remoteList, (sid) => { setSelected(sid); setMobileDetail(true); setView('work') }, (msg) => setToast(msg))

  // ── 세션 질문(railpunch_ask, 1.2.0) ──
  const [askFocus, setAskFocus] = useState<{ id: string | null; n: number }>({ id: null, n: 0 }) // 목록 「답하기」로 연 세션: 자유 답 칸 초점
  const answerAsk = useCallback(async (t: Ticket, askId: string, body: AskBody): Promise<AskResult> => {
    if (!liveToken || !t.liveId) { setToast(tr('ask.demo')); return 'fail' } // 예시 모드: 누르지만 보내지 않는다
    try {
      await api.askAnswer(liveToken, t.liveId, askId, body)
      // 바로 들어갔든 줄에 섰든(hold) 카드는 내린다. 줄에 선 답은 「줄에 섬」 상자에 보인다(서버 pending human)
      send({ type: 'patch', id: t.id, patch: { ask: undefined, status: t.need ? 'needs' : 'running' } })
      return 'ok'
    } catch (e) {
      const f = askFail(e instanceof ApiError ? e : { message: (e as Error).message })
      if (f.kind === 'stale') { send({ type: 'patch', id: t.id, patch: { ask: f.ask ?? undefined } }); return 'stale' }
      void playSound('err')
      if (f.kind === 'noAsk' || f.kind === 'ended') send({ type: 'patch', id: t.id, patch: { ask: undefined } })
      setToast(f.kind === 'noAsk' ? tr('ask.noAsk') : f.kind === 'ended' ? tr('ask.ended') : f.msg)
      return 'fail'
    }
  }, [liveToken, send])
  // 목록 카드 빠른 답 줄: 'ask:<n>'은 바로 답, 'ask:open'은 세션 화면 자유 답 칸으로. 나머지는 권한·질문 답 그대로
  const [permMore, setPermMore] = useState<{ id: string | null; n: number }>({ id: null, n: 0 }) // 목록 권한 「더 보기」로 연 세션: 띠의 더 보기 펼침
  const answerAll = useCallback((t: Ticket, o: string) => {
    if (o === PERM_MORE) { setSelected(t.id); setMobileDetail(true); setView('work'); setPermMore((f) => ({ id: t.id, n: f.n + 1 })); return }
    const a = parseAskOption(o)
    if (a === null) { answer(t, o); return }
    if (a === 'open' || !t.ask) { setSelected(t.id); setMobileDetail(true); setView('work'); setAskFocus((f) => ({ id: t.id, n: f.n + 1 })); return }
    void answerAsk(t, t.ask.id, { choice: a })
  }, [answer, answerAsk, setView])

  // ── 태그(W62) ──
  const { tags: allTags, setTags: setAllTags } = useTags(liveToken)
  const [tagMenu, setTagMenu] = useState<{ id: string; x: number; y: number } | null>(null) // 목록 줄 「태그…」
  const [tagAdmin, setTagAdmin] = useState<{ name: string; x: number; y: number } | null>(null) // 사이드바 태그 메뉴
  const [dragTag, setDragTag] = useState<string | null>(null)
  const tagPress = useRef(0)
  const [shelfRows, setShelfRows] = useState<ShelfItem[]>([])
  const [shelfOpen, setShelfOpen] = useState<string | null>(null)
  // 세션 오른쪽 클릭·길게 누르기 메뉴(W65)와, 메뉴에서 Detail로 보내는 요청(정보·이름 바꾸기·보관·지우기)
  const [sessMenu, setSessMenu] = useState<{ id: string; x: number; y: number; level?: 'mark' } | null>(null) // level: 「강조」 하위 메뉴(1.2.0)
  const [detailAsk, setDetailAsk] = useState<{ id: string; act: 'info' | 'rename' | 'archive' | 'trash'; n: number } | null>(null)
  useEffect(() => { if (!detailAsk) return; const h = window.setTimeout(() => setDetailAsk(null), 1500); return () => clearTimeout(h) }, [detailAsk])
  const [toast, setToast] = useState('')
  // 토스트 단추가 있으면 누를 틈을 주려고 조금 더 오래 둔다
  const actNow = toastAct && toastAct.msg === toast ? toastAct : null
  // 모드 변경 아이콘(DESIGN-mi): 바로 바꾸고 한 줄 알림. 휴대폰 웹은 일반 모드에 아이콘이 없어 엔진룸으로 바꾼 알림에만 「되돌리기」(5초). 처음 묻는 화면(rp.modeAsked)은 건드리지 않는다
  const [toastUndo, setToastUndo] = useState('')
  const undoNow = !!toast && toastUndo === toast
  const switchMode = useCallback((m: SummonMode) => {
    setMode(m)
    const msg = tr(m === 'easy' ? 'easy.switchedEasy' : 'easy.switchedNormal')
    setToast(msg); setToastUndo(narrow && m === 'normal' ? msg : '')
  }, [setMode, narrow])
  const undoEl = undoNow && <button type="button" className="toast__act" onClick={() => { setMode('easy'); setToast('') }}>{tr('easy.undoSwitch')}</button>
  useEffect(() => { if (!toast) return; const h = window.setTimeout(() => setToast(''), actNow || undoNow ? 5000 : 2500); return () => clearTimeout(h) }, [toast, actNow, undoNow])
  // 오프라인 요청 보관·재전송(PRODUCT 27번, outboxRules.ts): Mac에 연결되지 않은 때 낸 새 요청은 이 기기에 두었다가 다시 붙으면 차례로 보낸다
  const [rtcOpen, setRtcOpen] = useState(() => link.isOpen)
  useEffect(() => link.onState((s) => setRtcOpen(s.status === 'open')), [])
  const [pairKey, setPairKey] = useState<string | null>(null) // 휴대폰: 짝 Mac 키(IndexedDB 짝 정보에서, 비밀 열쇠는 쓰지 않음)
  useEffect(() => {
    if (liveToken !== RTC) return
    let stop = false
    void loadPaired().then((p) => { if (!stop) setPairKey(macKeyOf(p)) })
    return () => { stop = true }
  }, [liveToken])
  const macKey = !liveToken ? null : liveToken !== RTC ? 'here' : pairKey
  const outRaw = useSyncExternalStore(onOutbox, outboxRaw) // 같은 탭·다른 탭에서 바뀌면 다시 읽는다
  const outItems: OutItem[] = useMemo(() => (macKey && outRaw ? listOut(macKey) : []), [macKey, outRaw])
  const isLinked = linked(online, liveToken, liveToken === RTC, rtcOpen)
  const submitRef = useRef(submit)
  useLayoutEffect(() => { submitRef.current = submit })
  useEffect(() => {
    if (!isLinked || !macKey || !outItems.length) return
    // 붙자마자 다시 끊기는 경우를 거르려고 잠깐 기다린 뒤, 꺼낸 것(저장소에서 지움)을 하나씩 보낸다.
    // 사이를 두는 까닭: 같은 프로젝트 요청을 한 번에 넣으면 티켓 번호를 고르는 목록이 아직 바뀌기 전이라 번호가 겹칠 수 있다
    const h = window.setTimeout(() => {
      void takeOut(macKey).then(async ({ items, expired }) => {
        for (const [i, x] of items.entries()) {
          if (i) await new Promise((ok) => window.setTimeout(ok, 600))
          submitRef.current(fromStored(x.input))
        }
        const msg = [items.length ? tr('outbox.sent', { n: items.length }) : '', expired ? tr('outbox.expired', { n: expired }) : ''].filter(Boolean).join(' · ')
        if (msg) setToast(msg)
      })
    }, 1500)
    return () => clearTimeout(h)
  }, [isLinked, macKey, outItems.length])
  useEffect(() => { if (restored) saveScope({ projects: projs, tag, withShelf }) }, [restored, projs, tag, withShelf])
  // 고른 태그가 지워졌으면 풀기(목록을 받은 뒤에만)
  useEffect(() => { if (allTags && tag && !allTags.some((x) => sameTag(x.name, tag))) setTag(null) }, [allTags, tag])
  // 「보관 포함」: 고른 태그의 보관 세션(휴지통 빼고)을 흐린 줄로 섞는다
  useEffect(() => {
    if (!liveToken || !tag || !withShelf) { setShelfRows([]); return }
    let stop = false
    const load = () => api.shelf(liveToken).then((r) => { if (!stop) setShelfRows((r ?? []).filter((x) => x.status === 'archived' && hasTag(x.tags, tag))) }, () => {})
    void load()
    window.addEventListener('rp-tags', load)
    return () => { stop = true; window.removeEventListener('rp-tags', load) }
  }, [liveToken, tag, withShelf])
  const saveTags = useCallback(async (t: Ticket, next: string[]) => {
    if (!liveToken || !t.liveId) return
    const r = await api.sessionTags(liveToken, t.liveId, next)
    const tg = r.tags?.length ? r.tags : undefined
    for (const x of ticketsRef.current) if (x.liveId === t.liveId) send({ type: 'patch', id: x.id, patch: { tags: tg } })
    tagsChanged()
  }, [liveToken])
  const moveTag = (name: string, to: number) => {
    if (!liveToken || !allTags) return
    const names = allTags.map((x) => x.name).filter((n) => n !== name)
    names.splice(Math.max(0, Math.min(to, names.length)), 0, name)
    setAllTags(names.map((n, i) => ({ ...allTags.find((x) => x.name === n)!, order: i })))
    void api.tagOrder(liveToken, names).then(tagsChanged, tagsChanged)
  }
  const pickTag = (name: string) => {
    setMacF(null)
    setTag((cur) => (cur && sameTag(cur, name) ? null : name))
    setView((v) => (v === 'settings' ? 'work' : v))
  }

  // 이미 열린 Railpunch에서 알림을 누르면 서비스 워커가 알려 준다.
  useEffect(() => {
    if (!('serviceWorker' in navigator)) return
    const on = (e: MessageEvent) => {
      if (e.data?.type !== 'open-ticket' || !e.data.ticket) return
      const tk = String(e.data.ticket)
      if (tk.includes('/')) { wantRemote.current = { id: tk, at: Date.now() }; setView('work'); setWantTick((n) => n + 1); return }
      setSelected(tk); setMobileDetail(true); setView('work')
    }
    navigator.serviceWorker.addEventListener('message', on)
    return () => navigator.serviceWorker.removeEventListener('message', on)
  }, [])
  // ⑦ 일꾼 세션 알림: 입구가 켜져 있고 그 세션이 목록에 오면 연다(질문 카드는 상세 안). 꺼졌거나 15초 안에 안 오면 목록만
  useEffect(() => {
    const w = wantRemote.current
    if (!w) return
    const to = noteTicket(w.id, mm.enabled)
    if (to && tickets.some((t) => t.id === to.id)) { wantRemote.current = null; setSelected(to.id); setMobileDetail(true); return }
    const left = 15_000 - (Date.now() - w.at)
    if (left <= 0) { wantRemote.current = null; setMobileDetail(false); return }
    const h = window.setTimeout(() => setWantTick((n) => n + 1), Math.min(left, 1000))
    return () => window.clearTimeout(h)
  }, [tickets, mm.enabled, wantTick])
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.altKey && e.code === 'Space') {
        e.preventDefault()
        setComposing(true)
      }
    }
    window.addEventListener('keydown', onKey)
    // 메뉴바 앱 → 웹(1.4.0, 사용자 12/13): 전용 창이 앞일 때 부르기 창 단축키(⌥Space·⌃⌥Space·⇧⌥Space)를 누르면
    // 앱이 부르기 창 대신 이것을 부른다(Carbon 핫키가 키를 삼켜 위 keydown이 오지 않을 수 있음). 둘 다 와도 한 번만 열린다
    const w = window as unknown as { rpNewRequest?: () => boolean }
    w.rpNewRequest = () => { setComposing(true); return true }
    return () => { window.removeEventListener('keydown', onKey); delete w.rpNewRequest }
  }, [])

  const sorted = useMemo(
    () => [...tickets].sort((a, b) => ORDER[a.status] - ORDER[b.status] || b.createdAt - a.createdAt),
    [tickets],
  )
  const active = FILTERS.find((f) => f.id === filter)!
  const inMac = (t: Ticket) => !macF || (macF === 'here' ? !t.mac : t.mac?.id === macF)
  // 원격 세션에는 프로젝트가 없다(DESIGN): 프로젝트를 고르면 빠지고, 「원격지」 칸으로 거른다
  const inRemote = (t: Ticket) => !remoteF || t.remote === remoteF
  const inProj = (t: Ticket) => inMac(t) && inRemote(t) && (tag ? hasTag(t.tags, tag) : projs.length === 0 || (!t.remote && !!t.projectId && projs.includes(t.projectId)))
  // 사이드바 「Mac」 칸(DESIGN 「여러 Mac」): 일꾼이 하나라도 있을 때만, 「프로젝트」 위. 누르면 그 Mac만, 다시 누르면 풀기
  // 원격지 줄(사이드바·휴대폰 거르기 시트 같은 꼴)
  const remoteTab = (r: (typeof remotes)[number]) => (
    <RemoteRailTab key={r.id} r={r} on={remoteF === r.id} n={sorted.filter((t) => shown(t) && t.remote === r.id).length}
      onPick={() => { flipRemoteF(r.id); setView((v) => (v === 'settings' ? 'work' : v)) }}
      onMenu={(x, y, right) => setRMenu({ id: r.id, x, y, right })} />
  )
  const pickMac = (id: string) => {
    setProjs([]); setTag(null); setRemoteF(null)
    setMacF((cur) => (cur === id ? null : id))
    setView((v) => (v === 'settings' ? 'work' : v))
  }
  const macTab = (id: string, name: string, chip: ReactNode, off: boolean) => {
    const n = sorted.filter((t) => shown(t) && (id === 'here' ? !t.mac : t.mac?.id === id)).length
    return (
      <button key={id} className={`tab tab--mac${macF === id ? ' tab--on' : ''}`} aria-pressed={macF === id} onClick={() => pickMac(id)}>
        {/* 맨 앞 Laptop 14px(R-58): 글자 시작을 상태·프로젝트 줄과 맞춤. 끊겨도 아이콘은 그대로(끊김은 칩 고리·글자가 말함) */}
        <Laptop className="tab__ico" size={14} aria-hidden /><span className="tab__name" title={name}>{name}</span>{chip}
        {off ? <span className="tab__off">{tr('mac.offShort')}</span> : <Flap n={n} />}
      </button>
    )
  }
  const visible = sorted.filter((t) => active.match(t) && inProj(t))
  const canStyle = !!liveToken
  // 프로젝트를 고르면 그 프로젝트에서 마지막으로 보던 세션을 연다(없으면 가장 최근에 연 세션). 지금 거르기에 보이는 것을 먼저.
  const chooseProj = (id: string) => {
    setProj(id)
    setTag(null)
    setView((v) => (v === 'settings' ? 'work' : v))
    const all = sorted.filter((t) => t.projectId === id)
    const vis = all.filter(shown)
    const pool = vis.length ? vis : all
    if (!pool.length) return
    const last = pool.find((t) => t.id === lastByProj.current[id])
    const next = last ?? [...pool].sort((a, b) => b.createdAt - a.createdAt)[0]
    if (!vis.some((t) => t.id === next.id)) setFilter('all')
    setSelected(next.id)
  }
  // 등록된 프로젝트 전부(기본 프로젝트가 맨 앞).
  const projects = useMemo(() => registry.map((p) => p.id), [registry])
  const projTab = (id: string) => {
    const n = sorted.filter((t) => shown(t) && !t.remote && t.projectId === id).length
    return (
      <button key={id} data-proj={id} className={`tab${projs.includes(id) && !tag ? ' tab--on' : ''}${tag ? ' tab--dim' : ''}`} aria-pressed={projs.includes(id) && !tag}
        onClick={(e) => { if (press.current === -1) { press.current = 0; return } if (e.metaKey || e.ctrlKey) toggleProj(id); else chooseProj(id) }}
        title={`${lineOf(id).name}${narrow ? tr('app.longToMulti') : tr('app.cmdToMulti')}${canStyle && !narrow ? tr('app.rightClickIcon') : ''}`}
        onContextMenu={(e) => { if (!canStyle) return; e.preventDefault(); setStyleProj(id) }}
        // 휴대폰 길게 누르기 = 여러 개 고르기에 더하고 빼기(W62). 꾸미기는 대시보드의 프로젝트 편집에서
        onPointerDown={(e) => { if (e.pointerType === 'mouse') return; window.clearTimeout(press.current); press.current = window.setTimeout(() => { press.current = -1; toggleProj(id) }, 550) }}
        onPointerUp={() => { if (press.current > 0) { window.clearTimeout(press.current); press.current = 0 } }}
        onPointerCancel={() => { window.clearTimeout(press.current); press.current = 0 }}>
        <Line projectId={id} size="s" />
        <span className="tab__name">{lineOf(id).name}</span>
        <Flap n={n} />
      </button>
    )
  }
  // 여러 개 고르기: 더하고 빼기(⌘ 누르고 누르기, 휴대폰 길게 누르기). 태그를 골라 두었으면 풀고 프로젝트로
  const toggleProj = (id: string) => {
    setTag(null)
    setMacF(null)
    setView((v) => (v === 'settings' ? 'work' : v))
    setProjs((ps) => (ps.includes(id) ? ps.filter((x) => x !== id) : [...ps, id]))
  }
  // 사이드바 태그 하나: 누르면 고르기·다시 누르면 풀기, 끌어서 순서, 오른쪽 클릭·길게 누르기로 이름 바꾸기·지우기
  const tagTab = (x: TagInfo, i: number) => {
    const on = !!tag && sameTag(tag, x.name)
    // 태그 클라우드(사용자 12/13 「태그는 숫자를 없애고」): 개수 없이 줄바꿈되는 알약 칩
    return (
      <button key={x.name} className={`tab tab--tag${on ? ' tab--on' : ''}${dragTag === x.name ? ' tab--drag' : ''}`} aria-pressed={on}
        title={`#${x.name}${narrow ? tr('tags.tabTipTouch') : tr('tags.tabTip')}`}
        draggable={!narrow}
        onDragStart={(e) => { e.dataTransfer.setData('text/plain', x.name); e.dataTransfer.effectAllowed = 'move'; setDragTag(x.name) }}
        onDragOver={(e) => { if (dragTag) e.preventDefault() }}
        onDrop={(e) => { e.preventDefault(); if (dragTag && dragTag !== x.name) moveTag(dragTag, i); setDragTag(null) }}
        onDragEnd={() => setDragTag(null)}
        onClick={() => { if (tagPress.current === -1) { tagPress.current = 0; return } pickTag(x.name) }}
        onContextMenu={(e) => { e.preventDefault(); setTagAdmin({ name: x.name, x: e.clientX, y: e.clientY }) }}
        onPointerDown={(e) => { if (e.pointerType === 'mouse') return; const { clientX, clientY } = e; window.clearTimeout(tagPress.current); tagPress.current = window.setTimeout(() => { tagPress.current = -1; setTagAdmin({ name: x.name, x: clientX, y: clientY }) }, 550) }}
        onPointerUp={() => { if (tagPress.current > 0) { window.clearTimeout(tagPress.current); tagPress.current = 0 } }}
        onPointerCancel={() => { window.clearTimeout(tagPress.current); tagPress.current = 0 }}>
        <span className="tab__hash" aria-hidden>#</span>
        <span className="tab__name">{x.name}</span>
      </button>
    )
  }
  // 목록 위 한 줄: 태그를 골랐으면 「#이름 · 보관 포함 · 풀기」, 프로젝트를 여러 개 골랐으면 「프로젝트 N개 고름 · 모두 풀기」
  const scopeBar = tag ? (
    <div className="scopebar">
      <span className="scopebar__what">#{tag}</span>
      <label className="scopebar__sw">
        <span>{tr('tags.withShelf')}</span>
        <span className="switch switch--s"><input type="checkbox" checked={withShelf} onChange={(e) => setWithShelf(e.target.checked)} aria-label={tr('tags.withShelf')} /><span /></span>
      </label>
      <span className="scopebar__sp" />
      <button type="button" className="btn btn--ghost btn--sm" onClick={() => setTag(null)}>{tr('tags.clear')}</button>
    </div>
  ) : projs.length > 1 ? (
    <div className="scopebar">
      <span className="scopebar__what">{tr('tags.multi', { n: projs.length })}</span>
      <span className="scopebar__sp" />
      <button type="button" className="btn btn--ghost btn--sm" onClick={() => setProjs([])}>{tr('tags.clearAll')}</button>
    </div>
  ) : undefined
  const addTab = (
    <button key="+add" data-proj="+add" className="tab tab--add" onClick={() => setNewProj({})} title={tr('app.newProject')} aria-label={tr('app.newProject')}>
      <FolderPlus size={16} aria-hidden />
      <span className="tab__name">{tr('app.newProject')}</span>
    </button>
  )
  useEffect(() => { if (projects.length && projs.some((p) => !projects.includes(p))) setProjs((ps) => ps.filter((p) => projects.includes(p))) }, [projs, projects])
  // 탭 숫자가 바뀌면 폭도 바뀌니 그릴 때마다 잰다(같은 값이면 다시 그리지 않음).
  useEffect(() => { markMore(projNav.current); markMore(statusNav.current); markMore(tagNav.current); markMore(filtersBox.current) })
  useEffect(() => {
    const els = [projNav.current, statusNav.current, tagNav.current, filtersBox.current].filter((e): e is HTMLElement => !!e)
    els.forEach(markMore)
    const ro = new ResizeObserver((es) => es.forEach((e) => markMore(e.target as HTMLElement)))
    els.forEach((e) => ro.observe(e))
    return () => ro.disconnect()
  }, [projects])
  const current = tickets.find((t) => t.id === selected) ?? null
  // 시스템 뒤로 가기(⑤): 휴대폰에서 세션 상세와 설정·보관함 같은 다른 화면도 한 칸씩 닫는다. 시트·메뉴·요청 창은 각 컴포넌트가 맡는다
  useBackLayer(narrow && view !== 'work', () => setView('work'))
  useBackLayer(narrow && mobileDetail && !!current, () => setMobileDetail(false))
  // 보던 자리를 기억한다(서버 목록을 받기 전의 빈 선택은 덮어쓰지 않는다)
  useEffect(() => { if (restored) saveLastView({ ticket: selected, detail: mobileDetail, view: view === 'settings' || view === 'remotes' ? 'work' : view, filter, proj, hideIdle }) }, [restored, selected, mobileDetail, view, filter, proj, hideIdle])
  useEffect(() => { if (current?.projectId) lastByProj.current[current.projectId] = current.id }, [current?.id, current?.projectId])

  // 위아래 나눠 보기(W63): 데스크톱(폭 760 초과·정밀 포인터)만. 좁아지면 잠시 풀고 위 칸만, 넓어지면 되살린다
  const [splitOn, setSplitOn] = useState(() => localStorage.getItem('rp.split') === '1')
  const [splitB, setSplitB] = useState<string | null>(null)
  const [side, setSide] = useState<SplitSide>('a')
  const [fullSide, setFullSide] = useState<SplitSide | null>(null) // 한 칸 가득 채우기(W64). 기억하지 않는다(새로 고치면 나눔으로)
  const fine = useMemo(() => window.matchMedia('(pointer: fine)').matches, [])
  const tourHere = !!liveToken && liveToken !== RTC && !narrow && fine
  const tourGate = tourHere ? tourWant : 'off'
  useEffect(() => { if (liveToken && welcome && tourGate === 'off') setWelcomeNow(true) }, [liveToken, welcome, tourGate])
  // ⌥Space 처음 안내 카드(DESIGN ui34): Mac 앱 창 + 단축키 등록됨 + 새 서버가 아직 안 끝냄 + 새 요청을 보낸 뒤 + 다른 카드·안내가 없을 때 한 번
  const tipHotkey = useRawHotkey()
  const tipApp = inAppWindow() && !!liveToken && liveToken !== RTC && !wantsSummon(location.hash) // 부르기 창 웹뷰(#/summon)는 카드를 그리지 않으니 읽지도 않음
  const [tipDone, setTipDone] = useState<boolean | undefined>(undefined) // undefined = 못 읽음·옛 서버(칸 없음) → 띄우지 않음
  const [tipLeaving, setTipLeaving] = useState(false)
  const [setupOpen, setSetupOpen] = useState(false)
  const tipFade = useCallback(() => { setTipLeaving(true); window.setTimeout(() => setTipDone(true), 120) }, []) // 부르기 창이 열려 끝났으면 120ms 페이드 뒤 내림
  useEffect(() => {
    if (!tipApp) return
    let stop = false
    // 창이 앞으로 올 때마다 다시 읽는다(부르기 창이 그사이 끝냄을 적었을 수 있음). 이 창에서 닫았으면(PATCH 실패 포함) done:false가 와도 다시 띄우지 않는다
    const load = () => api.systemPrefs(liveToken!).then((p) => { if (stop) return; if (!p.summonTip) setTipDone(undefined); else if (p.summonTip.done) tipFade(); else setTipDone((d) => (d === true ? d : false)) }, () => {})
    void load()
    const seen = (e: StorageEvent) => { if (e.key === SUMMON_TIP_SEEN && e.newValue) tipFade() }
    window.addEventListener('focus', load); window.addEventListener('storage', seen)
    return () => { stop = true; window.removeEventListener('focus', load); window.removeEventListener('storage', seen) }
  }, [tipApp, liveToken, tipFade])
  const tipSample = !liveToken && location.hash.includes('summontip=1') // Mac 연결 전 예시(캡처·시험용, #modeask=1과 같은 꼴)
  const [tipSampleOff, setTipSampleOff] = useState(false)
  const tipOn = tipSample ? !tipSampleOff
    : wantSummonTip({ app: tipApp, hotkey: tipHotkey, done: tipDone, sent: tipSent, busy: !!upd || tourGate === 'on' || setupOpen || install || welcomeNow || composing })
  const closeTip = () => {
    if (tipSample) { setTipSampleOff(true); return }
    setTipDone(true)
    try { localStorage.setItem(SUMMON_TIP_SEEN, '1') } catch { /* 무시 */ }
    api.systemPrefs(liveToken!, { summonTip: { done: true } }).catch(() => {})
  }
  const splitActive = splitOn && !narrow && fine && view === 'work'
  // 쉬는 중 숨기기: 「쉬는 중」 칩이면 끔. 지금 연 세션(목록 tk--sel·아래 칸·휴대폰 세션 화면)은 남긴다
  const openKeep = narrow ? (mobileDetail ? selected : null) : selected
  // 세션 여러 개 고르기: 데스크톱은 하나라도 고르면 모드, 휴대폰은 길게 누르기 「고르기」로 들어가 [완료]로 나옴
  const selMode = narrow ? phonePick : picked.length >= 1
  // 지금 보고 있는 세션(열린 세션·아래 칸·휴대폰 세션 화면)은 고를 수 없다(12/12 사용자 결정, multiPick.ts pickToggle)
  const viewing = useMemo<ReadonlySet<string>>(() => new Set([openKeep, splitActive ? splitB : null].filter((x): x is string => !!x)), [openKeep, splitActive, splitB])
  // 모드 동안 고른 세션은 숨기지 않는다(쉬는 중이 되어도 남음, 모드를 끝내면 그때 숨음)
  const keepIds = useMemo(() => new Set([openKeep, splitActive ? splitB : null, ...(selMode ? picked : [])].filter((x): x is string => !!x)), [openKeep, splitActive, splitB, selMode, picked])
  const idleH: IdleHide | null = filter === 'idle' ? null : { on: hideIdle, keep: keepIds }
  /** 사이드바 숫자·대시보드가 쓰는 「지금 보이나」(목록은 Board가 같은 규칙을 자리 잡은 상태로) */
  const shown = (t: Ticket) => active.match(t) && !idleHidden(t, idleH)
  const bottomT = splitB ? tickets.find((x) => x.id === splitB) ?? null : null
  const prevSel = useRef<string | null>(null) // 직전에 보던 다른 세션(나누면 아래 칸에)
  const lastSel = useRef<string | null>(null)
  useEffect(() => { if (selected !== lastSel.current) { prevSel.current = lastSel.current; lastSel.current = selected } }, [selected])
  const toggleSplit = useCallback(() => {
    const next = !splitOn
    try { localStorage.setItem('rp.split', next ? '1' : '0') } catch { /* 무시 */ }
    if (next) {
      const p = prevSel.current
      const ok = !!p && p !== selected && ticketsRef.current.some((x) => x.id === p && !(x.status === 'done' && !x.liveId))
      setSplitB(ok ? p : null)
      setSide(ok ? 'a' : 'b') // 아래 칸이 비었으면 다음에 고르는 세션이 아래로
    }
    setSplitOn(next)
    setFullSide(null)
  }, [splitOn, selected])
  const toggleFill = useCallback((s: SplitSide) => { setFullSide((f) => (f === s ? null : s)); setSide(s) }, [])
  // ⌘⇧↩(Mac)·Ctrl+Shift+Enter: 지금 바뀔 칸을 가득·원래로. 나눔 상태일 때만, 터미널이 키를 먹기 전에(창 capture)
  const sideRef = useRef(side)
  sideRef.current = side
  useEffect(() => {
    if (!splitActive) return
    const mac = /Mac|iPhone|iPad/.test(navigator.platform)
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Enter' || !e.shiftKey || e.altKey || (mac ? !e.metaKey || e.ctrlKey : !e.ctrlKey || e.metaKey)) return
      e.preventDefault(); e.stopPropagation()
      toggleFill(sideRef.current)
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [splitActive, toggleFill])
  // 한 칸의 세션이 끝나거나 지워지면 그 칸만 안내로(목록에서 끝난 세션을 골라 보는 것은 그대로)
  const paneStat = useRef<Record<string, string>>({})
  useEffect(() => {
    if (!splitActive) { paneStat.current = {}; return }
    const look = (k: 'a' | 'b', tk: Ticket | null, id: string | null, clear: () => void) => {
      const was = paneStat.current[k]
      const now = !id ? '' : !tk ? 'gone' : tk.status === 'done' && !tk.liveId ? 'ended' : `live:${id}`
      if (was?.startsWith('live:') && was === `live:${id}` && (now === 'gone' || now === 'ended')) { clear(); paneStat.current[k] = ''; return }
      paneStat.current[k] = now
    }
    look('a', current, selected, () => setSelected(null))
    look('b', bottomT, splitB, () => setSplitB(null))
  }, [splitActive, current, bottomT, selected, splitB])

  const pick = useCallback((id: string) => {
    setFocusAsk((f) => ({ id, n: f.n + 1 })) // 누르면 바로 입력(데스크톱, Detail이 판단)
    if (splitActive) {
      // 같은 세션은 두 칸에 두지 않는다: 이미 있는 칸으로 초점만(가득 상태면 그 칸을 가득으로)
      if (id === selected) { setSide('a'); if (fullSide) setFullSide('a'); return }
      if (id === splitB) { setSide('b'); if (fullSide) setFullSide('b'); return }
      // 가득 상태에서는 보이는 칸의 세션을 바꾼다
      if ((fullSide ?? side) === 'b') { setSplitB(id); return }
    }
    setSelected(id)
    setMobileDetail(true)
  }, [splitActive, selected, splitB, side, fullSide])

  // ── 세션 가리키기(1.4.1, DESIGN 「### 세션 가리키기」): 터미널 글 속 세션 번호 → 작은 메뉴(목록에서 보기·새 창), 휴대폰은 바로 이동 ──
  // 보관 세션 번호(링크는 되지만 표시만): 목록 수가 바뀔 때 다시 읽는다(보관하면 목록에서 빠짐)
  const [archived, setArchived] = useState<ReadonlyMap<string, string>>(new Map())
  const archRef = useRef(archived)
  archRef.current = archived
  useEffect(() => {
    if (!liveToken) { setArchived(new Map()); return }
    let stop = false
    const h = window.setTimeout(() => {
      void api.shelf(liveToken).then((r) => { if (!stop) setArchived(new Map((r ?? []).filter((x) => x.status === 'archived').map((x) => [x.ticket, x.title]))) }, () => {})
    }, 800)
    return () => { stop = true; clearTimeout(h) }
  }, [liveToken, tickets.length])
  const [pointMenu, setPointMenu] = useState<{ id: string; x: number; top: number; bottom: number; back: () => void; solo?: boolean } | null>(null)
  // 휴대폰에서 가리킨 세션으로 간 뒤 「뒤로」는 원래 세션으로(개발총괄 12/13): 뒤로 가기 한 칸을 따로 쌓는다. 다른 세션을 고르거나 상세를 나가면 버린다
  const [pointBack, setPointBack] = useState<{ from: string; to: string } | null>(null)
  useBackLayer(narrow && !!pointBack, () => { const b = pointBack; setPointBack(null); if (b) setSelected(b.from) })
  useEffect(() => { if (pointBack && (!mobileDetail || selected !== pointBack.to)) setPointBack(null) }, [pointBack, mobileDetail, selected])
  // 목록에서 보기: 거르기를 풀어 그 줄(대시보드면 그 칸)이 보이게, 가운데로 스크롤, 1.2초 강조(.is-point, 200ms에 걸쳐 사라짐), 초점은 그 줄로
  const revealSession = (id: string) => {
    setFilter('all'); setProjs([]); setTag(null); setMacF(null); setRemoteF(null); setHideIdle(false)
    setAutoFold(false); hideList(false)
    const dash = view === 'dash'
    if (!dash && view !== 'work') setView('work')
    let tries = 0
    const go = () => {
      const scope = document.querySelector(dash ? '.dash' : '.board')
      const el = scope?.querySelector<HTMLElement>(`[data-key="${CSS.escape(id)}"]`)
      if (!el) { if (tries++ < 30) requestAnimationFrame(go); return }
      const calm = window.matchMedia('(prefers-reduced-motion: reduce)').matches
      el.scrollIntoView({ block: 'center', inline: 'center', behavior: calm ? 'auto' : 'smooth' })
      el.classList.remove('is-point'); void el.offsetWidth; el.classList.add('is-point')
      window.setTimeout(() => el.classList.remove('is-point'), 1400)
      ;(el.querySelector<HTMLElement>('.tk__hit, button') ?? el).focus({ preventScroll: true })
    }
    requestAnimationFrame(go)
  }
  // solo: 세션 창(?session=)은 목록이 없어 메뉴에 「새 창으로 띄우기」만, 휴대폰 바로 이동도 하지 않는다(개발총괄 12/13)
  const pointFor = (self: string, solo = false): TermPoint => ({
    look: (id) => {
      if (id === self) return null
      const t = ticketsRef.current.find((x) => x.id === id)
      if (t) return `${id} · ${t.text}`
      return archRef.current.has(id) ? `${id} · ${tr('menu.archivedSession')}` : null
    },
    open: (id, at, direct, back) => {
      const t = ticketsRef.current.find((x) => x.id === id)
      // 휴대폰 웹: 메뉴 없이 그 세션 화면으로(뒤로 가면 돌아옴). 보관이면 토스트
      if (narrow && !solo) { if (t) { setView('work'); setPointBack({ from: self, to: id }); pick(id) } else setToast(tr('menu.archivedSession')); return }
      // ⌘·Ctrl-클릭: 메뉴 없이 새 창(탭). 보관이면 메뉴(표시만)
      if (direct && t) { openSessionWindow(id); return }
      setPointMenu({ id, ...at, back, solo })
    },
  })
  const pointMenuEl = pointMenu ? (() => {
        const pt = tickets.find((x) => x.id === pointMenu.id)
        const title = pt?.text ?? archived.get(pointMenu.id) ?? ''
        const off = !pt
        const close = () => setPointMenu(null)
        return (
          <ActionMenu className="pmenu" x={pointMenu.x} y={pointMenu.bottom + 4} flipY={pointMenu.top - 4}
            label={off ? `${tr('menu.pointMenu', { id: pointMenu.id })} · ${tr('menu.archivedSession')}` : tr('menu.pointMenu', { id: pointMenu.id })}
            onClose={close} onEscape={() => { const back = pointMenu.back; close(); back() }}
            head={<>
              <div className="pmenu__head">
                {pt ? <StatusIcon status={pt.status} size={16} /> : <Archive size={16} className="pmenu__arch" aria-hidden />}
                <span className="pmenu__no">{pointMenu.id}</span>
                <span className="pmenu__title" title={title}>{title}</span>
              </div>
              {off && <p className="pmenu__note">{tr('menu.archivedSession')}</p>}
            </>}
            groups={[[
              { key: 'list', label: tr('menu.showInList'), icon: <List size={15} />, hidden: pointMenu.solo, disabled: off, onSelect: () => revealSession(pointMenu.id) },
              { key: 'win', label: tr(inAppWindow() ? 'menu.openWindow' : 'menu.openTab'), icon: <AppWindow size={15} />, disabled: off, onSelect: () => openSessionWindow(pointMenu.id) },
            ]]} />
        )
      })() : null

  // ── 세션 여러 개 고르기(DESIGN 「### 세션 여러 개 고르기」) ──
  // 차례는 화면에 그려진 목록 차례(상태 묶음·3초 규칙 뒤)라 DOM에서 읽는다. 숨긴 줄은 그려지지 않아 ⌘A·「모두」에 들지 않는다
  const pickOrder = () => [...document.querySelectorAll<HTMLElement>('.board .tk[data-key]')].map((el) => el.dataset.key ?? '').filter((id) => ticketsRef.current.some((t) => t.id === id))
  const endPick = useCallback(() => { setPicked([]); setPhonePick(false); pickAnchor.current = null }, [])
  const listPick = (id: string, e?: React.MouseEvent) => {
    if (narrow) {
      // 휴대폰: 모드 동안 탭은 더하기·빼기(세션을 열지 않는다)
      if (phonePick) { setPicked((p) => (p.includes(id) ? p.filter((x) => x !== id) : [...p, id])); return }
      pick(id); return
    }
    const mod = !!e && (/Mac|iPhone|iPad/.test(navigator.platform) ? e.metaKey : e.ctrlKey)
    const kb = !!e && e.detail === 0 // Space·Enter로 누른 줄 단추
    if (e?.shiftKey) {
      setPicked(pickRange(pickOrder(), picked, pickAnchor.current ?? selected, id, viewing)); pickAnchor.current ??= selected ?? id
      return
    }
    if (mod || (selMode && kb)) { setPicked((p) => pickToggle(p, id, viewing)); pickAnchor.current = id; return }
    // 그냥 클릭: 지금처럼 그 세션을 열고 고름을 푼다
    if (picked.length) endPick()
    pick(id)
  }
  // 고르는 동안 보게 된 세션(알림·키보드로 열기 등)은 고름에서 뺀다
  useEffect(() => { setPicked((p) => pickUnblock(p, viewing)) }, [viewing])
  // Esc: 고름을 푼다(터미널·입력칸·창·메뉴 안은 원래 뜻)
  useEffect(() => {
    if (!selMode || bulk) return
    const on = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      if ((e.target as Element | null)?.closest?.('input, textarea, select, [contenteditable="true"], .xterm, [role="dialog"], [role="alertdialog"], [role="menu"]')) return
      endPick()
    }
    window.addEventListener('keydown', on)
    return () => window.removeEventListener('keydown', on)
  }, [selMode, bulk, endPick])
  // 다른 곳에서 지워진 세션은 고름에서 뺀다
  useEffect(() => { const alive = new Set(tickets.map((t) => t.id)); setPicked((p) => pickPrune(p, alive)) }, [tickets])
  const onListKey = (e: React.KeyboardEvent<HTMLElement>) => {
    const el = e.target as HTMLElement
    if (el.closest('input, textarea, select, [contenteditable="true"]')) return
    // ⌘A: 목록에 초점이 있을 때만, 지금 보이는 줄만
    if ((e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'a') {
      e.preventDefault()
      const all = pickAll(pickOrder(), viewing)
      if (narrow) setPhonePick(true)
      setPicked(all); pickAnchor.current = all[0] ?? null
      return
    }
    if (e.key === 'Escape' && (picked.length || phonePick)) { e.preventDefault(); endPick(); return }
    // ⇧+↑·⇧+↓: 초점 줄에서 위아래로 고름을 넓힌다(모드가 시작된다)
    if (e.shiftKey && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
      const row = el.closest<HTMLElement>('.tk[data-key]')
      if (!row?.dataset.key) return
      e.preventDefault()
      const order = pickOrder()
      const i = order.indexOf(row.dataset.key)
      const to = order[i + (e.key === 'ArrowDown' ? 1 : -1)]
      if (i < 0 || !to) return
      const from = pickAnchor.current ?? order[i]
      pickAnchor.current = from
      setPicked((p) => pickRange(order, p.length || viewing.has(order[i]) ? p : [order[i]], from, to, viewing))
      document.querySelector<HTMLElement>(`.board .tk[data-key="${CSS.escape(to)}"] .tk__hit`)?.focus()
    }
  }

  // 설치 도우미(1.2.0): 받은 설치 셸 세션으로 옮긴다. 목록에 아직 없으면 생기는 대로
  const [shellWant, setShellWant] = useState<string | null>(null)
  useEffect(() => {
    if (!shellWant) return
    const t = tickets.find((x) => x.id === shellWant || x.liveId === shellWant)
    if (t) { setShellWant(null); setView('work'); pick(t.id) }
  }, [shellWant, tickets]) // eslint-disable-line react-hooks/exhaustive-deps

  // Arena 2단계: 같은 요청으로 Claude·Codex가 각자 계획을 세우고 비교 카드를 만든다(PlanCard.tsx)
  const startPlan = async (projectId: string, text: string) => {
    if (!liveToken) return
    const r = await api.planCreate(liveToken, projectId, text)
    setComposing(false)
    send({ type: 'add', ticket: toTicket(r.b) })
    send({ type: 'add', ticket: toTicket(r.a) })
    setSelected(r.a.id); setMobileDetail(true); setView('work')
  }
  const onSubmit = async (input: RequestInput) => {
    // Mac에 연결되지 않았으면 새 요청은 이 기기에 보관(PRODUCT 27번). 보관함이 차면 요청 창을 닫지 않아 쓴 글을 잃지 않는다
    if (!isLinked && liveToken && macKey && storable(input)) {
      if (saveOut(macKey, input) === 'full') { void playSound('err'); setToast(tr('outbox.full', { n: OUTBOX_LIMIT })); return }
      setComposing(false)
      void playSound('sent')
      setToast(tr('outbox.saved'))
      return
    }
    setComposing(false)
    setFilter('all')
    // 다른 Mac 세션에 보내기(⑧): 「있는 세션」에서 일꾼 세션을 골랐으면 그 세션에 그대로(사람 글이라 바로 들어가고, 막히면 일꾼이 줄에 세움)
    if (input.mac && liveToken && typeof input.target === 'object' && input.target.picked) {
      const id = input.target.continueId
      const tk = tickets.find((x) => x.id === id)
      const sid = splitRemote(tk?.liveId ?? id)?.id ?? ''
      const no = splitRemote(id)?.id ?? id
      const short = tk?.mac?.short || 'M2'
      const say = tk && isShell(tk.agent) ? (input.cmd ?? '') : input.text // 셸에는 '$ '를 뗀 명령만
      try {
        await api.macSessionMessage(liveToken, input.mac, sid, say)
        setToast(tr('peerSend.sent', { mac: short, no }))
        setSelected(id); setMobileDetail(true); setView('work')
      } catch (e) {
        void playSound('err')
        const key = peerErrKey(e instanceof ApiError ? e.reason : undefined)
        setToast(key ? tr(`peerSend.${key}`, { name: nameOfMac(tk?.mac) }) : (e as Error).message)
      }
      return
    }
    // 다른 Mac에서(여러 Mac): 일꾼 다리로 새 세션. 디스패처·첨부 없이 고른 프로젝트·에이전트로, 열리면 그 세션을 고른다
    if (input.mac && liveToken) {
      const agent = input.agent === 'auto' ? 'claude' : input.agent
      const picked = input.tier && input.tier !== 'auto' ? input.tier : undefined
      const remoteTier: TierMark | undefined = isShell(agent) || (!picked && !input.model && !input.effort) ? undefined
        : { tier: picked ?? 'normal', by: 'user', code: 'user', model: input.model, effort: input.effort }
      try {
        const s = await api.macCreate(liveToken, input.mac, {
          project: input.projectId, agent, prompt: isShell(agent) ? (input.cmd ?? '') : input.text, permission: input.permission,
          meta: { text: input.text, projectId: input.projectId, agent, permission: input.permission, createdAt: Date.now(), ...(remoteTier ? { tierMark: remoteTier } : {}) },
          // 공들이기: 일꾼에는 디스패처가 없어 직접 고른 칸·고급 값만 보낸다(옛 일꾼은 무시하고 기본으로 연다)
          ...tierBody({ tierMark: remoteTier, agent }),
        })
        macsChanged()
        setSelected(remoteId(input.mac, s.id)); setMobileDetail(true); setView('work'); setTipSent(true)
      } catch (e) {
        void playSound('err')
        window.alert((e as Error).message)
      }
      return
    }
    const { files, ...rest } = input
    if (files?.length && liveToken && !isShell(rest.agent)) {
      try {
        const paths = await Promise.all(files.map((f) => api.upload(liveToken, f, f.name)))
        rest.text += attachNote(paths)
      } catch (e) {
        void playSound('err')
        window.alert(mtr('quickRequest.uploadFailed', null, { msg: (e as Error).message })) // 그림은 이 Mac에 올린다
      }
    }
    // 셸은 디스패처를 거치지 않는다: '알아서'면 지금 보는 프로젝트 탭, 전체 보기면 기본 프로젝트 폴더에서 연다
    if (isShell(rest.agent) && rest.projectId === 'auto') rest.projectId = proj ?? defaultProject().id
    submit(rest)
  }

  // 숨긴 메뉴를 살리는 단추: 목록은 상세(내용) 좌상단, 메인 메뉴는 목록 좌상단(목록도 없으면 내용 좌상단)
  const railGone = !narrow && railOff
  const { dashList, boardShown, listGone } = dashLayout({ narrow, phone: liveToken === RTC, view, listOff, autoFold })
  const railInBoard = railGone && boardShown && !listGone
  const openRail = (
    <button key="rail" className="btn btn--ghost btn--icon restore__btn" onClick={() => hideRail(false)} aria-label={tr('app.showMainMenu')} title={tr('app.showMainMenu')}><PanelLeftOpen size={16} aria-hidden /></button>
  )
  const openList = (
    <button key="list" className="btn btn--ghost btn--icon restore__btn" onClick={() => { setAutoFold(false); hideList(false) }} aria-label={tr('app.showTicketList')} title={tr('app.showTicketList')}><PanelLeftOpen size={16} aria-hidden /></button>
  )
  const restoreBtns = [railGone && !railInBoard ? openRail : null, listGone ? openList : null].filter(Boolean)

  // 일괄 동작: 서버 묶음 API 없이 세션별 요청을 하나씩(BulkDialog가 동시에 4개까지). 권한 검사는 단건과 같이 걸린다
  const dropTicket = (id: string) => {
    send({ type: 'remove', id })
    setSelected((c) => (c === id ? null : c)); setSplitB((c) => (c === id ? null : c))
  }
  const bulkRun: BulkRun = {
    send: async (t, text) => {
      if (!liveToken) throw new Error(tr('bulk.cantSkip', { n: 1 }))
      if (t.mac) {
        // 다른 Mac 세션: 요청 창 「있는 세션」과 같은 길(사람 글이라 바로 들어가고, 막히면 그 Mac이 줄에 세움)
        try { await api.macSessionMessage(liveToken, t.mac.id, splitRemote(t.liveId ?? t.id)?.id ?? '', text) } catch (e) {
          const key = peerErrKey(e instanceof ApiError ? e.reason : undefined)
          throw new Error(key ? tr(`peerSend.${key}`, { name: nameOfMac(t.mac) }) : (e as Error).message)
        }
        return
      }
      let r: Awaited<ReturnType<typeof api.input>>
      try { r = await api.input(liveToken, t.liveId!, text) } catch (e) { throw e instanceof ApiError && e.status === 429 ? new Error(tr('useDispatcher.queueFull')) : e }
      const cur = ticketsRef.current.find((x) => x.id === t.id)
      if (cur) send({ type: 'patch', id: t.id, patch: { output: [...cur.output, tr('useDispatcher.continued', { text }), ...(r && typeof r === 'object' && r.queued ? [tr('useDispatcher.queued')] : [])] } })
    },
    archive: async (t, keep) => { await api.archive(liveToken!, t.liveId!, keep); dropTicket(t.id) },
    end: async (t) => { await api.end(liveToken!, t.liveId!) },
    trash: async (t, drop) => { await api.trash(liveToken!, t.liveId!, drop); dropTicket(t.id) },
  }
  // 휴대폰 입력 관문이 걸리는 프로젝트(관문 켠 프로젝트, 기본값은 경계 프로젝트) — ProjectStyle과 같은 판정
  const gatedProj = useCallback((t: Ticket) => { const p = projectOf(t.projectId); return !!(p?.phoneGate ?? p?.boundary) }, [])
  const pickSplit = () => {
    if (picked.length !== 2) return
    const [a, b] = picked
    endPick(); setView('work'); setSelected(a); openBelow(b)
  }
  const pickedTs = picked.map((id) => tickets.find((t) => t.id === id)).filter((t): t is Ticket => !!t)
  const shownIds = visible.filter((t) => !idleHidden(t, idleH)).map((t) => t.id)
  const pickable = shownIds.filter((id) => !viewing.has(id))
  const allPicked = pickable.length > 0 && pickable.every((id) => picked.includes(id))
  const moreAt = (e: React.MouseEvent<HTMLElement>, up = false) => { const b = e.currentTarget.getBoundingClientRect(); setBulkMore({ x: b.right, y: up ? b.top - 8 : b.bottom + 4, right: true }) }
  // 데스크톱 일괄 막대: 목록 머리 자리. 폭이 모자라면 글을 빼고 아이콘만(툴팁, styles.css 컨테이너 질의)
  const bulkBar = (
    <div className="bulkbar" role="toolbar" aria-label={tr('bulk.bar')}>
      <span className="bulkbar__n">{tr('bulk.count', { n: picked.length })}</span>
      <span className="board__toolsp" />
      <button type="button" className="btn btn--ghost btn--sm bulkbar__btn" disabled={picked.length !== 2} title={picked.length > 2 ? tr('bulk.splitMax') : tr('bulk.split')} onClick={pickSplit}>
        <Rows2 size={16} aria-hidden /><span className="bulkbar__lbl">{tr('bulk.split')}</span>
      </button>
      <button type="button" className="btn btn--ghost btn--sm bulkbar__btn" title={tr('bulk.sendMenu')} onClick={() => setBulk('send')}>
        <Send size={16} aria-hidden /><span className="bulkbar__lbl">{tr('bulk.sendMenu')}</span>
      </button>
      <button type="button" className="btn btn--ghost btn--sm bulkbar__btn" title={tr('bulk.archiveMenu')} onClick={() => setBulk('archive')}>
        <Archive size={16} aria-hidden /><span className="bulkbar__lbl">{tr('bulk.archiveMenu')}</span>
      </button>
      <button type="button" className="btn btn--ghost btn--icon btn--sm" aria-label={tr('bulk.moreMenu')} title={tr('bulk.moreMenu')} aria-haspopup="menu" onClick={(e) => moreAt(e)}>
        <MoreHorizontal size={16} aria-hidden />
      </button>
      <button type="button" className="btn btn--ghost btn--icon btn--sm" aria-label={tr('bulk.clear')} title={tr('bulk.clear')} onClick={endPick}>
        <X size={16} aria-hidden />
      </button>
    </div>
  )
  const pickOn = selMode && view === 'work'

  // 티켓 목록: 세션 화면과 목록 옆 대시보드(dashList)가 같이 쓴다. 거르기(visible)도 같은 값
  const boardEl = (
    <Board tools={pickOn && !narrow ? bulkBar : (
        <>
          {railInBoard && openRail}
          <span className="board__toolsp" />
          {!narrow && <button className="btn btn--ghost btn--icon hide__btn" onClick={() => hideList(true)} aria-label={tr('app.hideTicketList')} title={tr('app.hideTicketList')}><PanelLeftClose size={16} aria-hidden /></button>}
        </>
      )} tickets={visible} none={tickets.length === 0 && !dashList} hide={idleH} selected={selected} onPick={dashList ? (id) => { pick(id); setView('work') } : listPick} onHot={dashList ? setListHot : undefined} onAnswer={answerAll}
        picks={pickOn && !dashList ? new Set(picked) : null} viewing={viewing} onListKey={dashList ? undefined : onListKey}
        banner={scopeBar} onMenu={(t, x, y) => { tourSaw('menu'); setSessMenu({ id: t.id, x, y }) }}
        shelf={shelfRows} onOpenShelf={(id) => { setShelfOpen(id); setView('shelf') }}
        filterLabel={tag ? `#${tag} · ${active.label}` : proj ? `${lineOf(proj).name} · ${active.label}` : projs.length > 1 ? `${tr('tags.multi', { n: projs.length })} · ${active.label}` : active.label} />
  )
  const listHome = view === 'work' && !(mobileDetail && current)
  useEffect(() => {
    if (addHome || !listHome) return
    if (shouldOffer({ phoneWeb: liveToken === RTC, kind: addHomeKind(navigator.userAgent, canInstall()), standalone: isStandalone(), off: addHomeOff(), updFirst })) setAddHome('auto')
  }, [listHome, liveToken, addHome, updFirst])

  // 휴대폰 짝 맺기 작은 창(W55, /?pair=1): Mac 화면에서만. 휴대폰이 이 주소로 열면 보통 화면
  if (liveToken && liveToken !== RTC && wantsPair()) return <PairWindow liveToken={liveToken} />
  // 엔진룸 설정 새 창(1.4.1, 앱 showSettings → /?settingswin=1): 설정만 그린다. 닫기는 window.close() → 앱이 이 창만 닫음
  if (wantsSettingsWin()) {
    return (
      <div className="setwin">
        <Settings onClose={() => window.close()} liveToken={liveToken} toast={setToast} />
        {toast && <div className="toast" role="status"><span>{toast}</span></div>}
      </div>
    )
  }
  // ⌥Space 부르기 창 안(⑤ 1차): 메뉴바 앱 패널의 WKWebView가 #/summon을 연다. 서버가 없으면 예시 모드(가짜 미리보기·확인할 것)
  if (wantsSummon(location.hash)) {
    const summonMode = modeOf(localStorage.getItem('rp.mode')) // 부르기 창은 늘 폭 640이라 휴대폰 웹 규칙(760px 이하 일반)을 쓰지 않는다
    return (
      <Summon mode={summonMode} tickets={tickets} liveToken={liveToken} reachable={online && !!liveToken}
        onRequest={(text, projectId, agent) => void onSubmit({ text, projectId, agent, target: 'auto', permission: 'ask', attachments: [] })}
        onAnswer={answerAll}
        sample={liveToken ? undefined : { preview: SAMPLE_PREVIEW, today: sampleToday(tickets, location.hash.includes('batch=1')), failSend: location.hash.includes('fail=1') }} />
    )
  }
  if (live && !live.ok && live.reason === 'unpaired') return <PairScreen />
  if (live && !live.ok && live.reason === 'pending') return <PairScreen waiting />
  if (live && !live.ok && live.reason === 'forgotten') return <PairScreen forgotten />
  // Mac 이지 화면(⑤, 12/20): 넓은 화면에서 rp.mode=easy면 대시보드 대신. 세션 창(?session=)·짝 창은 위에서 이미 갈렸다
  // 첫 실행 랜딩(DESIGN-ld2): Mac 앱 창에서 처음 묻기 전이면 ModeAsk 자리에. 고르면 rp.mode·rp.modeAsked를 적는다(다시 보기는 모드만, 토스트 없이 말풍선이 알림). #landing=1: 서버 없는 예시(캡처·시험용)
  if (EASY_ENABLED && (landing || (!liveToken && location.hash.includes('landing=1')))) {
    return <Landing replay={landing === 'replay'} onClose={() => setLanding(null)}
      onPick={(m) => { if (landing !== 'replay') { try { localStorage.setItem('rp.modeAsked', '1') } catch { /* 사생활 모드 */ } } setMode(m); setLanding(null) }} />
  }
  if (EASY_ENABLED && ((askMode && liveToken) || (!liveToken && location.hash.includes('modeask=1')))) return <ModeAsk onPick={answerModeAsk} /> // #modeask=1: Mac 연결 전 예시(캡처·시험용, #empty=1과 같은 꼴)
  if (showEasy(mode) && !soloSessionId() && !easySettings) {
    // 「자세히 보기」(2차): 그 세션의 상세 칸 하나를 창 전체 폭으로(사이드바·목록 없이, 이지 모드 그대로). 세션 창(W61)과 같은 Detail solo
    const easySession = (id: string, back: () => void) => {
      // 예시 모드(Mac 연결 전·캡처)는 예시 세션 하나로 보여 준다
      // 비서 세션(보통 목록에서 빠짐)은 SoloFind가 ?assistant=1로 찾는다(비서 폴더 신뢰 화면에 사람이 터미널에서 답함, 12/13)
      return (
        <SoloFind id={id} tickets={tickets} liveToken={liveToken} fallback={liveToken ? undefined : tickets[0]}>
          {(st) => (
            <Detail solo ticket={st} liveToken={liveToken} allTags={allTags} onTags={liveToken ? saveTags : undefined}
              onExited={(x) => send({ type: 'patch', id: x, patch: { status: 'done', doneAt: Date.now() } })}
              onRemoved={(x) => { send({ type: 'remove', id: x }); back() }}
              onOpened={(x) => void openLive(x)}
              onRenamed={(x, title, request) => send({ type: 'patch', id: x, patch: { text: title, request } })}
              onAnswer={answerAll}
              onFollowUp={followUp}
              onBack={back}
              onRunPlan={(r) => submit({ text: r.prompt, projectId: r.project, agent: r.agent, target: 'new', permission: 'ask', attachments: [] })} />
          )}
        </SoloFind>
      )
    }
    return (
      <>
        <Easy draft={cabinDraft} pending={cabinSending} liveToken={liveToken} reachable={online && !!liveToken} renderShelf={liveToken ? (id, reopened) => <EasyShelf liveToken={liveToken} id={id} onReopened={reopened} /> : undefined} onMode={switchMode} sample={liveToken ? undefined : sampleEasy(location.hash.includes('empty=1'), location.hash.includes('brief=1'), location.hash.includes('batch=1'), location.hash.includes('settled=1'), location.hash.includes('direct=1'), location.hash.includes('wrap=1'), location.hash.includes('pick=1'))} renderSession={easySession}
          phone={narrow} onSettings={() => setEasySheet(true)}
          onNormal={(id, shelf) => { setMode('normal'); if (shelf) { setShelfOpen(id); setView('shelf') } else if (liveToken) void openLive(id); else { setSelected(id); setMobileDetail(true); setView('work') } }} />
        {/* 휴대폰 입력 관문(⑦): 이지 화면에서 답해도 패스키·PIN 시트가 뜨게(일반 화면과 같은 GateAskHost) */}
        {liveToken === RTC && <GateAskHost ticketOf={(sid) => ticketsRef.current.find((x) => x.liveId === sid || x.id === sid)?.id} />}
        {easySheet && <EasySettings liveToken={liveToken} mac={liveToken !== RTC} phone={narrow} onClose={() => setEasySheet(false)} onMore={() => { setEasySheet(false); setEasySettings(true); setView('settings') }} />}
        {toast && <div className={undoNow ? 'toast toast--act' : 'toast'} role="status"><span>{toast}</span>{undoEl}</div>}
      </>
    )
  }
  // ── 세션 메뉴(W65) ──
  // 아래 칸에 띄우기: 나눔이 꺼져 있으면 켜면서. 위 칸과 같은 세션이면 흐림
  const openBelow = (id: string) => {
    setView('work')
    if (!splitOn) { try { localStorage.setItem('rp.split', '1') } catch { /* 무시 */ } setSplitOn(true) }
    setSplitB(id); setSide('b'); setFullSide(null)
    tourSaw('split')
  }
  // 메인으로(W89): 아래 칸 세션을 위 칸으로, 위 칸 세션은 아래 칸으로 맞바꾼다. 초점은 위 칸(옮긴 세션)
  const toMain = (id: string) => {
    if (!splitActive || id !== splitB) return
    const a = selected
    setSelected(id); setSplitB(a); setSide('a'); setFullSide(null)
  }
  // 메뉴에서 Detail이 해야 하는 일: 그 세션을 열고(나눔이면 이미 있는 칸, 없으면 바뀔 칸) 요청을 넘긴다
  // Chrome 켜고 다시 열기: 확인 창 → relaunch → 새 번호를 고르고 토스트(검토: 옛 세션은 보관함으로)
  const relaunchChrome = async (id: string) => {
    setChromeAsk(null)
    const t = ticketsRef.current.find((x) => x.id === id)
    if (!liveToken || !t?.liveId) return
    try {
      const r = await api.relaunch(liveToken, t.liveId)
      send({ type: 'add', ticket: toTicket(r.session) })
      setSelected(r.id); setMobileDetail(true); setView('work')
      setToast(tr('chrome.done', { no: shortId(r.id) }))
    } catch (e) {
      void playSound('err')
      const code = e instanceof ApiError ? ((e.data?.code as string | undefined) ?? e.reason) : undefined
      setToast(code === 'busy' ? tr(chromeMenu(t, false).why === 'held' ? 'chrome.heldWhy' : 'chrome.menuWhy')
        : code === 'chrome-mac-only' ? tr('chrome.macOnly')
        : code === 'start-failed' ? tr('chrome.startFailed') : (e as Error).message)
    }
  }
  const askDetail = (id: string, act: 'info' | 'rename' | 'archive' | 'trash') => {
    setView('work')
    if (!(splitActive && (id === selected || id === splitB))) pick(id)
    else { setSide(id === selected ? 'a' : 'b'); if (fullSide) setFullSide(id === selected ? 'a' : 'b'); setMobileDetail(true) }
    setDetailAsk((p) => ({ id, act, n: (p?.n ?? 0) + 1 }))
  }
  // 세션 주소: https면 지금 주소, Mac 안 주소(앱 창·Vite·127.0.0.1)면 휴대폰에서도 열리는 app.railpun.ch
  const sessionLink = (id: string) => `${pairBase() || 'https://app.railpun.ch'}/?session=${encodeURIComponent(id)}`
  // 티켓 강조 고르기(1.2.0): 「없음」 + 다섯 색. 누르면 바로 저장, 같은 세션을 가리키는 티켓 모두 따라간다
  const setMark = (t: Ticket, k: string) => {
    if (!liveToken || !t.liveId) return
    void api.sessionMark(liveToken, t.liveId, k).then((r) => {
      const mk = r.mark || undefined
      for (const x of ticketsRef.current) if (x.liveId === t.liveId) send({ type: 'patch', id: x.id, patch: { mark: mk } })
    }, (e) => setToast(tr('marks.markFail', { message: (e as Error).message })))
  }
  const markGroups = (t: Ticket): MenuGroup[] => [{
    title: tr('marks.menu'), back: () => setSessMenu((m) => (m ? { ...m, level: undefined } : m)),
    items: [
      { key: 'none', label: tr('marks.none'), icon: <span className="mdot mdot--none" />, checked: !isMark(t.mark), onSelect: () => setMark(t, '') },
      ...MARKS.map((k) => ({ key: k, label: tr(`marks.mark_${k}`), icon: <span className="mdot" style={{ background: `var(--mark-${k})` }} />, checked: t.mark === k, onSelect: () => setMark(t, k) })),
    ],
  }]
  const sessGroups = (t: Ticket): MenuItem[][] => {
    // 다른 Mac 세션이 끊긴 동안은 이름·태그·보관·지우기를 끈다(이유: 연결 끊김). 교차 검토는 다른 Mac 세션에 없다(1.2.0)
    const macOff = !!t.mac?.off
    const live = !!liveToken && !!t.liveId && !macOff
    const needLive = live ? undefined : macOff ? tr('mac.offShort') : mtr('menu.needLive', t.mac)
    const desk = !narrow && fine
    const reviewable = (t.agent === 'claude' || t.agent === 'codex') && !t.mac
    const canReview = live && (t.status === 'idle' || t.status === 'done')
    const inBelow = splitActive && t.id === splitB
    return [
      // 휴대폰 웹 길게 누르기 메뉴 맨 위 「고르기」(DESIGN fcff8cd, iOS와 같음): 그 줄이 골라진 채 고르기 모드
      [{ key: 'pick', label: tr('bulk.pick'), icon: <CircleCheck size={15} />, hidden: !narrow || view !== 'work', onSelect: () => { setPhonePick(true); setPicked((p) => (p.includes(t.id) ? p : [...p, t.id])) } }],
      [
        { key: 'win', label: tr('menu.openWindow'), icon: <AppWindow size={15} />, hidden: !desk, onSelect: () => openSessionWindow(t.id) },
        // 아래 칸 세션이면 「아래에 띄우기」 대신 머리줄 단추와 같은 둘(W89, 검토): 위 칸으로 올리기 → 아래 칸 닫기
        { key: 'below', label: tr('menu.openBelow'), icon: <Rows2 size={15} />, hidden: !desk || inBelow, disabled: splitActive && t.id === selected, why: tr('menu.belowSame'), onSelect: () => openBelow(t.id) },
        { key: 'main', label: tr('detail.toMain'), icon: <ArrowUpToLine size={15} />, hidden: !desk || !inBelow, onSelect: () => toMain(t.id) },
        { key: 'closeBelow', label: tr('detail.closeBelow'), icon: <PanelBottomClose size={15} />, hidden: !desk || !inBelow, onSelect: toggleSplit },
      ],
      [
        { key: 'info', label: tr('menu.info'), icon: <Info size={15} />, onSelect: () => askDetail(t.id, 'info') },
        // Chrome 켜고 다시 열기(1.2.0, DESIGN 「### Chrome 켜기」 ②): Mac 화면·이 Mac Claude 세션·Chrome 꺼짐만. 일을 마친 뒤에만 켜짐
        { key: 'chrome', label: tr('chrome.menu'), icon: <Globe size={15} />, hidden: chromeMenu(t, liveToken === RTC).hidden, disabled: !live || chromeMenu(t, liveToken === RTC).disabled, why: live ? (chromeMenu(t, liveToken === RTC).why === 'held' ? tr('chrome.heldWhy') : tr('chrome.menuWhy')) : needLive, onSelect: () => setChromeAsk(t.id) },
        { key: 'rename', label: tr('menu.rename'), icon: <Pencil size={15} />, disabled: !live, why: needLive, onSelect: () => askDetail(t.id, 'rename') },
        { key: 'tags', label: tr('tags.menu'), icon: <TagIcon size={15} />, disabled: !live, why: needLive, onSelect: () => setTagMenu({ id: t.id, x: sessMenu?.x ?? 80, y: sessMenu?.y ?? 80 }) },
        // 강조(1.2.0): 하위 메뉴로. 다른 Mac 세션 강조는 서버가 아직 받지 않는다(1.2.x)
        { key: 'mark', label: tr('marks.menu'), icon: <Highlighter size={15} />, hidden: !!t.mac, disabled: !live, why: needLive, keepOpen: true,
          sub: isMark(t.mark) ? tr(`marks.mark_${t.mark}`) : undefined, subNote: true, onSelect: () => setSessMenu((m) => (m ? { ...m, level: 'mark' } : m)) },
        { key: 'link', label: tr('menu.copyLink'), icon: <Link2 size={15} />, onSelect: () => {
          if (!navigator.clipboard) { setToast(tr('menu.copyFail')); return }
          void navigator.clipboard.writeText(sessionLink(t.id)).then(() => setToast(tr('menu.copied')), () => setToast(tr('menu.copyFail')))
        } },
      ],
      [
        { key: 'review', label: t.agent === 'claude' ? tr('life.reviewWithCodex') : tr('life.reviewWithClaude'), icon: <GitCompareArrows size={15} />,
          hidden: !reviewable, disabled: !canReview, why: live ? tr('menu.reviewWhy') : needLive,
          onSelect: () => { if (liveToken && t.liveId) void api.review(liveToken, t.liveId).then((s) => void openLive(s.id), (e) => setToast((e as Error).message)) } },
      ],
      [
        // 휴대폰 + 다른 Mac 세션: 보관·지우기는 서버가 막는다(403, viaHide.ts)
        { key: 'archive', label: tr('menu.archive'), icon: <RpIcon name="tickets" size={15} />, hidden: viaHidden(liveToken === RTC, t.mac) || !!t.assistant, disabled: !live, why: needLive, onSelect: () => askDetail(t.id, 'archive') },
        { key: 'trash', label: tr('menu.delete'), icon: <Trash2 size={15} />, danger: true, hidden: viaHidden(liveToken === RTC, t.mac) || !!t.assistant, disabled: !live, why: needLive, onSelect: () => askDetail(t.id, 'trash') },
      ],
    ]
  }
  // 세션 상세 한 칸(W63): 보통 화면·나눠 보기 위(a)·아래(b)가 같이 쓴다
  const detailFor = (tk: Ticket, at: SplitSide | null) => (
    <Detail
      ticket={tk}
      liveToken={liveToken}
      keepView={at !== 'b'}
      ask={detailAsk?.id === tk.id ? detailAsk : null}
      focusTerm={focusAsk.id === tk.id ? focusAsk.n : undefined}
      point={pointFor(tk.id)}
      onAsk={answerAsk}
      focusAskText={askFocus.id === tk.id ? askFocus.n : undefined}
      permMoreN={permMore.id === tk.id ? permMore.n : undefined}
      allTags={allTags}
      onToast={setToast}
      onDropOutput={(tk, o) => { const rest = (tk.outputs ?? []).filter((x) => !(x.kind === o.kind && x.path === o.path && x.url === o.url)); send({ type: 'patch', id: tk.id, patch: { outputs: rest.length ? rest : undefined } }) }}
      onTags={liveToken ? saveTags : undefined}
      onSplit={!narrow && fine ? toggleSplit : undefined}
      onToMain={at === 'b' && splitActive ? () => toMain(tk.id) : undefined}
      onFill={at ? () => toggleFill(at) : undefined}
      filled={!!at && fullSide === at}
      splitOn={splitActive}
      onExited={(id) => send({ type: 'patch', id, patch: { status: 'done', doneAt: Date.now() } })}
      onRemoved={(id) => { send({ type: 'remove', id }); if (at === 'b') setSplitB(null); else { setSelected(null); setMobileDetail(false) } }}
      onOpened={(id) => void openLive(id)}
      onRenamed={(id, title, request) => send({ type: 'patch', id, patch: { text: title, request } })}
      onAnswer={answerAll}
      onFollowUp={followUp}
      onBack={() => setMobileDetail(false)}
      onRunPlan={(r) => submit({ text: r.prompt, projectId: r.project, agent: r.agent, target: 'new', permission: 'ask', attachments: [] })}
    />
  )
  // 세션 하나만 보는 새 창(W61, /?session=<id>): 사이드바·목록 없이 Detail 하나. 연결·목록·보내기는 본 화면과 같다
  const soloId = soloSessionId()
  if (soloId) {
    return (<>
      <SoloFind id={soloId} tickets={tickets} liveToken={liveToken}>
        {(st) => (
          <Detail solo ticket={st} liveToken={liveToken} allTags={allTags} onTags={liveToken ? saveTags : undefined}
            onExited={(id) => send({ type: 'patch', id, patch: { status: 'done', doneAt: Date.now() } })}
            onRemoved={(id) => { send({ type: 'remove', id }); window.close() }}
            onOpened={(id) => void openLive(id)}
            onRenamed={(id, title, request) => send({ type: 'patch', id, patch: { text: title, request } })}
            onAnswer={answerAll}
            onFollowUp={followUp}
            onBack={() => {}}
            point={pointFor(st.id, true)}
            onRunPlan={(r) => submit({ text: r.prompt, projectId: r.project, agent: r.agent, target: 'new', permission: 'ask', attachments: [] })} />
        )}
      </SoloFind>
      {pointMenuEl}
    </>)
  }
  return (
    <div onScroll={mlist ? (e) => { const y = e.currentTarget.scrollTop > navY - 2; if (y !== stuck) setStuck(y) } : undefined}
      className={`app${mlist ? ' app--mlist' : ''}${mlist && stuck ? ' app--stuck' : ''}${narrow && mobileDetail && current ? ' app--detail' : ''}${view === 'shelf' ? ' app--shelf' : ''}${view === 'settings' || view === 'remotes' ? ' app--settings' : ''}${view !== 'work' && !dashList ? ' app--wide' : ''}${dashList ? ' app--dashlist' : ''}${railGone ? ' app--norail' : ''}${listGone ? ' app--nolist' : ''}`}
      style={{ ...(restoreBtns.length ? { '--restore-pad': `${restoreBtns.length * 34 + 22}px` } : {}), ...(mlist ? { '--nav-y': `${navY}px` } : {}) } as CSSProperties}>
      <div className="top" ref={topBox}>
      <button className="btn btn--ghost btn--icon hide__btn rail__hide" onClick={() => hideRail(true)} aria-label={tr('app.hideMainMenu')} title={tr('app.hideMainMenu')}><PanelLeftClose size={16} aria-hidden /></button>
      <header className="bar">
        <button className={`bar__brand${view === 'dash' ? ' bar__brand--on' : ''}`} style={LOGO_VAR} onClick={() => setView((v) => (v === 'dash' ? 'work' : 'dash'))} aria-pressed={view === 'dash'} title={tr('app.dashboard')}>
          <span className="brand__hole" aria-hidden />
          Railpunch
        </button>
        {liveToken && (
          <div className={`modesw${view === 'shelf' ? ' modesw--archive' : ''}`} role="radiogroup" aria-label={tr('app.views')}>
            <span className="modesw__thumb" aria-hidden />
            <button role="radio" aria-checked={view !== 'shelf'} className="modesw__opt" onClick={() => setView((v) => (v === 'shelf' ? 'work' : v))}>
              <span className="modesw__label">{tr('app.shell')}</span><RpIcon name="session" size={15} aria-hidden />
            </button>
            <button role="radio" aria-checked={view === 'shelf'} className="modesw__opt" onClick={() => setView('shelf')} title={tr('app.shelfArtifactsWikiTrash')}>
              <span className="modesw__label">{tr('app.archive')}</span><RpIcon name="tickets" size={15} aria-hidden />
            </button>
          </div>
        )}
        <div className={`filters${narrow && pickOn ? ' filters--pick' : ''}`} ref={filtersBox} onScroll={(e) => markMore(e.currentTarget)}>
        {/* 휴대폰 고르기 모드 줄: 상태 칩 줄 자리. 모드 동안 상태 칩·거르기 단추는 숨긴다(고른 것이 거르기로 사라지지 않게) */}
        {narrow && pickOn && (
          <div className="pickrow" role="toolbar" aria-label={tr('bulk.bar')}>
            <button type="button" className="pickrow__btn" onClick={() => setPicked(allPicked ? [] : pickAll(pickOrder(), viewing))}>{allPicked ? tr('bulk.noneAll') : tr('bulk.all')}</button>
            <span className="pickrow__n">{tr('bulk.count', { n: picked.length })}</span>
            <button type="button" className="pickrow__btn pickrow__done" onClick={endPick}>{tr('bulk.done')}</button>
          </div>
        )}
        <nav className="tabs tabs--status" aria-label={tr('app.filterByStatus')} ref={statusNav} onScroll={(e) => markMore(e.currentTarget)}>
          {railHead(<span className="rail__label" aria-hidden>{tr('app.status')}</span>, fs, flipFoldStatus, tr('app.foldStatus'), tr('app.unfoldStatus'),
            <Flap n={allShownCount(sorted.filter(inProj), hideIdle, keepIds)} />)}
          {FILTERS.map((f) => {
            // 「전체」 숫자는 「전체」를 눌렀을 때 보일 수(고른 칩과 상관없이 단추 상태로), 「쉬는 중」 숫자는 숨겨도 그대로(숨긴 세션이 어디 있는지 알려 주는 자리)
            const n = f.id === 'all' ? allShownCount(sorted.filter(inProj), hideIdle, keepIds) : sorted.filter((t) => f.match(t) && inProj(t)).length
            // 접힘: 걸러 둔 상태 줄(전체 빼고)과 확인 필요(1 이상)만 남긴다. 무엇으로 걸렀는지와 사람이 할 일은 접어도 보여야 한다
            if (fs && !(f.id === filter && f.id !== 'all') && !(f.id === 'needs' && n > 0) && !(f.id === 'idle' && hideIdle)) return null
            const tab = (
              <button
                key={f.id}
                className={`tab${filter === f.id ? ' tab--on' : ''}${f.id === 'needs' && n > 0 ? ' tab--alert' : ''}${f.id === 'idle' ? ' tab--eye' : ''}`}
                aria-pressed={filter === f.id}
                onClick={() => { setFilter(f.id); setView((v) => (v === 'settings' ? 'work' : v)) }}
              >
                {/* 상태 거르기 줄도 레일 아이콘, 다만 정지 그림(사용자 12/7: 목록의 움직이는 아이콘과 같은 모양, 메뉴는 조용히) */}
                {f.id !== 'all' && <StatusIcon status={f.id} still />}
                <span className="tab__name">{f.label}</span>
                {f.id === 'idle' && !narrow && <span className="tab__eyeslot" ref={alignIdleEye} aria-hidden />}
                <Flap n={n} alert={f.id === 'needs'} />
              </button>
            )
            if (f.id !== 'idle') return tab
            // 눈 단추: 탭 단추 안이 아니라 같은 줄의 형제(단추 안 단추 금지). 이름은 늘 「쉬는 중 숨기기」, 툴팁만 상태를 따른다
            return (
              <div key={f.id} className={`tabrow${narrow ? '' : ' tabrow--slot'}`}>
                {tab}
                <button type="button" className="eyebtn" aria-pressed={hideIdle} aria-label={tr('app.hideIdle')} title={hideIdle ? tr('app.showIdle') : tr('app.hideIdle')}
                  onClick={() => setHideIdle((v) => !v)}>
                  {hideIdle ? <EyeOff className="eyebtn__ico" aria-hidden /> : <Eye className="eyebtn__ico" aria-hidden />}
                </button>
              </div>
            )
          })}
        </nav>
        {narrow && (
          <button type="button" className={`ffilter${filterOn ? ' ffilter--on' : ''}`} onClick={() => setFsheet(true)} aria-haspopup="dialog"
            aria-label={filterOn ? tr('filterSheet.labelOn', { n: filterOn }) : tr('filterSheet.title')} title={tr('filterSheet.title')}>
            <SlidersHorizontal size={18} aria-hidden />
            {filterOn > 0 && <span className="ffilter__n mono" aria-hidden>{filterOn}</span>}
          </button>
        )}
        <div className="projrow">
        {mm.macs.length > 0 && (
          <nav className="tabs tabs--proj tabs--mac" aria-label={tr('mac.filterBy')}>
            <span className="rail__label" aria-hidden>{tr('mac.title')}</span>
            {macTab('here', tr('mac.here'), null, false)}
            {mm.macs.map((m) => macTab(m.id, m.name, <MacChip mac={{ id: m.id, short: m.short || 'M2', name: m.name }} />, m.state !== 'online'))}
          </nav>
        )}
        {projects.length > 0 && (
          <nav className="tabs tabs--proj" aria-label={tr('app.filterByProject')} ref={projNav} onWheel={wheelSide} onScroll={(e) => markMore(e.currentTarget)}>
            {railHead(<span className="rail__label" aria-hidden>{tr('app.project')}</span>, fp, flipFoldProjects, tr('app.foldProjects'), tr('app.unfoldProjects'),
              <Flap n={sorted.filter((t) => shown(t) && !t.remote).length} />)}
            {/* 접힘: 고른 프로젝트 줄만 남긴다(무엇으로 걸렀는지). 「모든 프로젝트」·「새 프로젝트」는 숨김 */}
            {!fp && <button className={`tab tab--all${projs.length === 0 && !tag && !macF && !remoteF ? ' tab--on' : ''}`} aria-pressed={projs.length === 0 && !tag && !macF && !remoteF} onClick={() => { setProj(null); setView((v) => (v === 'settings' ? 'work' : v)) }}>
              <span className="tab__name">{tr('app.allProjects')}</span>
            </button>}
            {projects.filter((id) => !fp || (projs.includes(id) && !tag)).map((id) => projTab(id))}
            {!fp && addTab}
          </nav>
        )}
        {/* 원격지(1.3.0, DESIGN 「원격지는 프로젝트 자리에 선다」): 「프로젝트」 아래에 상태·프로젝트와 같은 단계의 칸(12/13 사용자), 원격지가 하나도 없으면 칸이 없다. 누르면 그 원격지만, 다시 누르면 풀기 */}
        {remotes.length > 0 && (
          <nav className="tabs tabs--proj" aria-label={tr('remote.filterBy')}>
            {/* 머리: 상태·프로젝트와 같은 꼴(접기 단추 + 칸 이름). Mac에서는 이름이 원격지 화면을 여는 단추, 머리 글자를 눌러 접지 않는다 */}
            {railHead(liveToken !== RTC ? <button type="button" className="rail__label rail__labelBtn" onClick={() => setView('remotes')} title={tr('remote.title')}>{tr('remote.title')}</button>
                : <span className="rail__label" aria-hidden>{tr('remote.title')}</span>, fr, flipFoldRemotes, tr('remote.fold'), tr('remote.unfold'),
              <>
                {/* 접힘: 원격 세션 수 합계, 할 일 있는 원격지가 있으면 숫자 앞 6px stamp 점 */}
                {(() => { const f = foldCare(remotes); const tip = f === 'todo' ? tr('remote.foldTodo') : tr('remote.foldFail'); return f && <span className={`rcare${f === 'fail' ? ' rcare--fail' : ''}`} title={tip} role="img" aria-label={tip} /> })()}
                <Flap n={sorted.filter((t) => shown(t) && !!t.remote && remotes.some((r) => r.id === t.remote)).length} />
              </>)}
            {/* 접혀도 원격지 하나로 걸러 둔 줄은 남긴다(무엇으로 걸러졌는지 보여야 한다) */}
            {remotes.filter((r) => !fr || remoteF === r.id).map((r) => remoteTab(r))}
          </nav>
        )}
        {liveToken && allTags && (
          <nav className="tabs tabs--proj tabs--tags" aria-label={tr('tags.filterBy')} ref={tagNav} onWheel={wheelSide} onScroll={(e) => markMore(e.currentTarget)}>
            <span className="rail__label" aria-hidden>{tr('tags.title')}</span>
            {allTags.length === 0 ? <p className="tags__empty">{tr('tags.empty')}</p> : allTags.map((x, i) => tagTab(x, i))}
          </nav>
        )}
        </div>
        </div>
        {liveToken && (
          <button className={`btn btn--ghost btn--icon btn--sm bar__shelf${view === 'shelf' ? ' bar__shelf--on' : ''}`} onClick={() => setView((v) => (v === 'shelf' ? 'work' : 'shelf'))} aria-pressed={view === 'shelf'} aria-label={tr('app.shelfArtifactsWiki')} title={tr('app.shelfArtifactsWiki')}>
            <RpIcon name="tickets" size={18} aria-hidden />
          </button>
        )}
        {EASY_ENABLED && !narrow && <ModeSwitch to="easy" onMode={switchMode} className="bar__mode" />}
        <PushButton token={liveToken} />
        {/* 원격지(1.3.0, 사용자 결정 12/10): 설정 톱니 바로 왼쪽. Mac 화면만, 원격지가 0개여도 보인다(등록하러 들어가는 문) */}
        {liveToken && liveToken !== RTC && (
          <button className={`btn btn--ghost btn--icon btn--sm bar__remote${view === 'remotes' ? ' bar__shelf--on' : ''}`} onClick={() => setView((v) => (v === 'remotes' ? 'work' : 'remotes'))} aria-pressed={view === 'remotes'} aria-label={tr('remote.title')} title={tr('remote.title')}>
            <Server size={18} aria-hidden />
          </button>
        )}
        <button className={`btn btn--ghost btn--icon btn--sm bar__set${view === 'settings' ? ' bar__shelf--on' : ''}`} onClick={() => setView((v) => (v === 'settings' ? 'work' : 'settings'))} aria-pressed={view === 'settings'} aria-label={tr('app.settings')} title={tr('app.settings')}>
          <Gear size={18} aria-hidden />
        </button>
        <ConnChip online={online} live={live} />
        {tourGate !== 'on' && <RelayNote live={live} onSettings={() => setView('settings')} />}
        {(
          <button className="btn btn--primary bar__new" onClick={() => setComposing(true)} title={tr('app.newRequestTitle')}>
            <RpIcon name="ticket-plus" size={18} aria-hidden />
            <span className="bar__newLabel">{tr('app.newRequest')}</span>
            <span className="bar__newKey"><kbd>⌥Space</kbd></span>
          </button>
        )}
      </header>

      {/* W54: 웹 앱은 app.railpun.ch로 옮긴다. railpun.ch(사이트가 될 주소)에서 열렸으면 한 줄 안내(사이트 배포 전 과도기) */}
      {location.hostname === 'railpun.ch' && (
        <div className="banner" role="status">
          {tr('app.moved')} <a className="banner__link" href="https://app.railpun.ch/">app.railpun.ch</a>
        </div>
      )}
      {/* 오프라인 띠는 휴대폰(안내 서버를 거침)만: 이 Mac 화면은 로컬 서버라 인터넷이 없어도 보낸다 */}
      {!online && liveToken === RTC && (
        <div className="banner" role="status">
          {tr('app.youreOfflineNewRequests')}
        </div>
      )}
      <OutboxBox items={outItems} onCancel={(id) => { if (macKey) cancelOut(macKey, id) }} />
      </div>

      {view === 'remotes' && liveToken && liveToken !== RTC ? (
        <RemotesView liveToken={liveToken} onClose={() => setView('work')} toast={setToast} onNewReq={newReqOn} filtered={remoteF} onFilter={flipRemoteF} act={rAct} onActDone={() => setRAct(null)} remotes={remotes} onSettings={() => { setSetFocus('gate'); setView('settings') }} />
      ) : view === 'settings' ? (
        <Settings key={setFocus ?? ''} onClose={() => { setView('work'); setSetFocus(null) }} liveToken={liveToken} focus={setFocus || undefined} toast={setToast} onLanding={inAppWindow() ? () => setLanding('replay') : undefined} />
      ) : view === 'shelf' && liveToken ? (
        <Shelf
          liveToken={liveToken}
          tickets={tickets}
          projects={registry}
          focusProject={proj}
          allTags={allTags}
          openId={shelfOpen}
          onOpenDone={() => setShelfOpen(null)}
          onReopened={(id) => void openLive(id)}
          multiMac={mm.macs.length > 0}
        />
      ) : view === 'dash' ? (
        <>
        {dashList && boardEl}
        <Dashboard
          tickets={tickets}
          projects={mm.projects.length ? (macF === 'here' ? registry : macF ? mm.projects.filter((p) => p.mac?.id === macF) : [...registry, ...mm.projects]) : registry}
          focusProject={proj}
          focusProjects={tag ? [] : projs}
          matches={shown}
          selected={selected}
          onPick={(id) => { setFocusAsk((f) => ({ id, n: f.n + 1 })); setSelected(id); setMobileDetail(true); setView('work') }}
          onAnswer={answerAll}
          onClose={() => setView('work')}
          onNewProject={() => setNewProj({})}
          onEditProject={canStyle ? setStyleProj : undefined}
          onNew={() => setComposing(true)}
          liveToken={liveToken}
          listMode={dashList}
          listHot={listHot}
          mark={dashMark}
          onCell={(id) => { const r = cellPick(id, visible.some((t) => t.id === id)); if (r.open) { pick(id); return void setView('work') } if (r.select) setSelected(r.select); setDashMark(r.mark) }}
          onClear={() => { setDashMark(null); setSelected((cur) => (cur === dashMark ? null : cur)) }}
          hideIdle={!!idleH?.on}
          onShowDone={() => setFilter('done')}
          onQuietProject={(id) => setProj(id)}
        />
        </>
      ) : (
      <>
      {boardEl}

      {splitActive ? (
        <Split side={side} onSide={setSide} full={fullSide}
          top={current ? detailFor(current, 'a') : <SplitEmpty />}
          bottom={bottomT ? detailFor(bottomT, 'b') : <SplitEmpty />} />
      ) : current ? (
        detailFor(current, null)
      ) : (
        <section className="detail detail--empty">
          {registry.length <= 1 ? (
            <div className="start">
              <h2>{tr('app.createAProjectTo')}</h2>
              <p>{tr('app.eachProjectHasIts')}</p>
              <div className="start__do">
                <button className="btn btn--primary" onClick={() => setNewProj({})}><FolderPlus size={17} aria-hidden /> {tr('app.newProject')}</button>
                <button className="btn" onClick={() => setComposing(true)}>{tr('app.requestWithoutAProject')}</button>
              </div>
            </div>
          ) : (
            <p>{tr('app.pickATicketAbove')}</p>
          )}
        </section>
      )}

      </>
      )}

      {restoreBtns.length > 0 && <div className="restore">{restoreBtns}</div>}

      {narrow && pickOn ? (
        // 휴대폰 일괄 막대: 「새 요청」 고정 단추 자리(엄지 자리). 나란히 보기는 휴대폰에 없다
        <div className="pbulk" role="toolbar" aria-label={tr('bulk.bar')}>
          <button type="button" className="pbulk__btn" disabled={!picked.length} onClick={() => setBulk('send')}><Send size={22} aria-hidden /><span>{tr('bulk.sendShort')}</span></button>
          <button type="button" className="pbulk__btn" disabled={!picked.length} onClick={() => setBulk('archive')}><Archive size={22} aria-hidden /><span>{tr('bulk.archiveShort')}</span></button>
          <button type="button" className="pbulk__btn" disabled={!picked.length} aria-haspopup="menu" onClick={(e) => moreAt(e, true)}><MoreHorizontal size={22} aria-hidden /><span>{tr('bulk.moreShort')}</span></button>
        </div>
      ) : (
        <button className="fab btn btn--primary" onClick={() => setComposing(true)}>
          <RpIcon name="ticket-plus" size={20} aria-hidden />
          {tr('app.newRequest')}
        </button>
      )}
      {/* 고르기 모드 알림(화면 읽기): 들어가거나 수가 바뀌면 */}
      <p className="sr" aria-live="polite">{pickOn ? tr('bulk.live', { n: picked.length }) : ''}</p>
      {bulkMore && (
        <ActionMenu x={bulkMore.x} y={bulkMore.y} align={bulkMore.right ? 'right' : undefined} label={tr('bulk.moreMenu')} onClose={() => setBulkMore(null)}
          groups={[[{ key: 'end', label: tr('bulk.endMenu'), icon: <Power size={15} />, onSelect: () => setBulk('end') }], [{ key: 'trash', label: tr('bulk.trashMenu'), icon: <Trash2 size={15} />, danger: true, onSelect: () => setBulk('trash') }]]} />
      )}
      {bulk && liveToken && (
        <BulkDialog kind={bulk} tickets={pickedTs} phone={liveToken === RTC} gated={gatedProj} run={bulkRun} toast={setToast}
          onClose={() => setBulk(null)}
          onFinished={(_ok, failed) => { if (failed.length) setPicked((p) => p.filter((id) => failed.includes(id))); else endPick() }} />
      )}

      {/* 업데이트 카드: 둘러보기가 끝난 뒤, 제안 카드(promo)보다 먼저. 한 번에 카드 하나 */}
      {upd && tourGate !== 'on' && (
        <UpdateCard version={upd.version} skipped={upd.skipped} narrow={narrow}
          onAll={() => { closeUpd(); setSetFocus('notes'); setView('settings') }} onClose={closeUpd} />
      )}
      {/* ⌥Space 처음 안내(ui34): 업데이트 카드 → 이 안내 → 디스패처 제안 차례 */}
      {tipOn && <SummonTip hotkey={tipSample ? '⌥Space' : tipHotkey!} leaving={tipLeaving} onClose={closeTip} />}
      {addHome && !upd && (addHome === 'again' || listHome) && <AddHomeCard onClose={closeAddHome} />}
      {promo && !newProj && !upd && !addHome && !tipOn && (
        <PromoteCard
          key={promo.word}
          promo={promo}
          tickets={tickets}
          defaultId={defaultProject().id}
          onAccept={(ids) => setNewProj({ initial: { name: promo.word, keywords: [promo.word] }, move: ids, word: promo.word })}
          onLater={() => setLater((l) => ({ ...l, [promo.word]: promo.ticketIds.length }))}
          onNever={() => neverAsk(promo.word)}
        />
      )}
      {pointMenuEl}
      {sessMenu && (() => {
        const mt = tickets.find((x) => x.id === sessMenu.id)
        return mt ? <ActionMenu x={sessMenu.x} y={sessMenu.y} label={tr('menu.sessionMenu', { title: mt.text })} groups={sessMenu.level === 'mark' ? markGroups(mt) : sessGroups(mt)} onClose={() => setSessMenu(null)}
          onEscape={sessMenu.level === 'mark' ? () => setSessMenu((m) => (m ? { ...m, level: undefined } : m)) : undefined} /> : null
      })()}
      {toast && <div className={actNow || undoNow ? 'toast toast--act' : 'toast'} role="status"><span>{toast}</span>{undoEl}{actNow && liveToken && registry.some((p) => p.id === actNow.project) && (
        <button type="button" className="toast__act" onClick={() => { setStyleFocus((n) => (n ?? 0) + 1); setStyleProj(actNow.project); setToast('') }}>{actNow.label}</button>
      )}</div>}
      {tagMenu && liveToken && (() => {
        const mt = tickets.find((x) => x.id === tagMenu.id)
        return mt ? (
          <TagMenu x={tagMenu.x} y={tagMenu.y} title={mt.text} tags={mt.tags ?? []} all={allTags}
            onSave={(next) => saveTags(mt, next)} onClose={() => setTagMenu(null)}
            disabled={mt.liveId ? undefined : mtr('tags.noSession', mt.mac)} />
        ) : null
      })()}
      {tagAdmin && liveToken && allTags && (() => {
        const i = allTags.findIndex((x) => x.name === tagAdmin.name)
        if (i < 0) return null
        return (
          <TagAdminMenu x={tagAdmin.x} y={tagAdmin.y} name={tagAdmin.name} canUp={i > 0} canDown={i < allTags.length - 1}
            onMove={(d) => moveTag(tagAdmin.name, i + d)}
            onRename={async (to) => {
              const from = tagAdmin.name
              await api.tagRename(liveToken, from, to)
              // 목록을 먼저 고쳐 둔다(고른 태그를 새 이름으로 옮길 때 「지워진 태그」로 보고 풀지 않게)
              setAllTags((l) => l?.map((x) => (x.name === from ? { ...x, name: to } : x)) ?? l)
              if (tag && sameTag(tag, from)) setTag(to)
              tagsChanged()
            }}
            onDelete={async () => { await api.tagDelete(liveToken, tagAdmin.name); if (tag && sameTag(tag, tagAdmin.name)) setTag(null); tagsChanged() }}
            onClose={() => setTagAdmin(null)} />
        )
      })()}
      {styleProj && liveToken && registry.find((p) => p.id === styleProj) && (
        <ProjectStyle project={registry.find((p) => p.id === styleProj)!} liveToken={liveToken} onClose={() => { setStyleProj(null); setStyleFocus(undefined) }}
          tickets={tickets} canRemove={liveToken !== RTC} onNotice={(msg) => setToast(msg)} focus={styleFocus}
          onRemoved={(p) => { setStyleProj(null); setProjs((l) => l.filter((x) => x !== p.id)); setToast(tr('projectRemove.done', { name: p.name })) }}
          onGoSession={(id) => { const t = tickets.find((x) => x.id === id || x.liveId === id); if (t) { setView('work'); pick(t.id) } }} />
      )}
      {newProj && <NewProject liveToken={liveToken} initial={newProj.initial} onClose={() => setNewProj(null)} onCreated={onProjectCreated} />}
      {fsheet && narrow && (
        <FilterSheet on={filterOn} onClear={() => setProj(null)} onClose={() => setFsheet(false)}>
          {projects.length > 0 && (
            <section className="fsheet__sec" aria-labelledby="fs-proj">
              <h3 id="fs-proj">{tr('app.project')}</h3>
              <nav className="tabs fsheet__list" aria-label={tr('app.filterByProject')}>
                <button className={`tab tab--all${filterOn === 0 ? ' tab--on' : ''}`} aria-pressed={filterOn === 0} onClick={() => setProj(null)}>
                  <span className="tab__name">{tr('app.allProjects')}</span>
                </button>
                {projects.map((id) => projTab(id))}
              </nav>
            </section>
          )}
          {/* 원격지 칸(1.3.0 다음 판): 프로젝트와 태그 사이, 원격지가 없으면 그리지 않는다. 줄은 사이드바와 같다 */}
          {remotes.length > 0 && (
            <section className="fsheet__sec" aria-labelledby="fs-remote">
              <h3 id="fs-remote">{tr('remote.title')}</h3>
              <nav className="tabs fsheet__list" aria-label={tr('remote.filterBy')}>{remotes.map((r) => remoteTab(r))}</nav>
            </section>
          )}
          {liveToken && allTags && allTags.length > 0 && (
            <section className="fsheet__sec" aria-labelledby="fs-tag">
              <h3 id="fs-tag">{tr('tags.title')}</h3>
              <nav className="tabs fsheet__chips" aria-label={tr('tags.filterBy')}>{allTags.map((x, i) => tagTab(x, i))}</nav>
            </section>
          )}
        </FilterSheet>
      )}
      {/* Chrome 켜고 다시 열기 확인 창(DESIGN 「### Chrome 켜기」 ②): 지우는 일이 아니라 주 버튼 */}
      {chromeAsk && (
        <div className="scrim wedit__scrim" onClick={(e) => { if (e.target === e.currentTarget) setChromeAsk(null) }} onKeyDown={(e) => { if (e.key === 'Escape') setChromeAsk(null) }}>
          <div className="wedit__ask" role="alertdialog" aria-modal="true" aria-labelledby="chrome-ask" aria-describedby="chrome-ask-b">
            <p id="chrome-ask" className="wedit__askQ">{tr('chrome.askTitle')}</p>
            <p id="chrome-ask-b" className="chromeAsk__body">{tr('chrome.askBody')}</p>
            <div className="life__go">
              <button type="button" className="btn btn--ghost btn--sm" autoFocus onClick={() => setChromeAsk(null)}>{tr('chrome.cancel')}</button>
              <button type="button" className="btn btn--primary btn--sm" onClick={() => void relaunchChrome(chromeAsk)}>{tr('chrome.go')}</button>
            </div>
          </div>
        </div>
      )}
      {remoteSheet}
      {liveToken && liveToken !== RTC && remoteList?.sshReady && <HostKeyWatch liveToken={liveToken} remotes={remotes} />}
      {liveToken === RTC && <GateEnroll toast={(m) => setToast(m)} />}
      {liveToken === RTC && <GateAskHost ticketOf={(sid) => ticketsRef.current.find((x) => x.liveId === sid || x.id === sid)?.id} />}
      {rMenu && (() => {
        const r = remotes.find((x) => x.id === rMenu.id)
        if (!r) return null
        const mac = liveToken !== RTC // 휴대폰은 「새로 접속」 하나만(고치기·복제·지우기는 Mac 화면, DESIGN ③)
        const toView = (kind: RemoteAct['kind']) => { setRAct({ kind, id: r.id }); setView('remotes') }
        return <ActionMenu x={rMenu.x} y={rMenu.y} align={rMenu.right ? 'right' : undefined} label={tr('remote.menu', { name: showBidi(r.name) })} onClose={() => setRMenu(null)}
          groups={remoteMenu(r, mac ? { connect: () => openRemote(r.id), newReq: () => newReqOn(r.id), filter: { on: remoteF === r.id, flip: () => flipRemoteF(r.id) }, edit: () => toView('edit'), copy: () => toView('copy'), remove: () => toView('remove'), sshReady: remoteList?.sshReady } : { connect: () => openRemote(r.id), connectWhy: phoneOpenWhy(r, true, !gateSeenOff()) })} />
      })()}
      {composing && <QuickRequest tickets={tickets} macs={mm.macs} liveToken={liveToken} remotes={remotes} remoteGroups={remoteList?.groups ?? []} pickRemote={reqRemote} onClose={() => { setComposing(false); setReqRemote(null) }} onSubmit={onSubmit} onPlan={liveToken ? startPlan : undefined} focusProject={proj} />}
      {/* 휴대폰 전체 화면 메시지함(W32). 뒤로 가기는 브라우저 뒤로 */}
      {liveToken && inboxRoute && <MobileInbox liveToken={liveToken} screen={inboxRoute} nameOf={nameOfTicket} />}
      {liveToken && (install || welcomeNow) && <Welcome liveToken={liveToken} onDone={() => { setWelcome(false); setWelcomeNow(false); setInstall(false) }} />}
      {/* 첫 실행 둘러보기(T1): Mac 화면만, 첫 실행 안내·요청 창이 닫혀 있을 때 */}
      {tourHere && liveToken && (
        <Tour liveToken={liveToken} sessions={tickets.length} blocked={install || welcomeNow || composing} onWork={() => setView('work')} onInstall={openSetupHelp} onWant={setTourWant} endNext={welcome && !welcomeNow} />
      )}
      {/* 첫 실행 설치 도우미(1.2.0): Mac 화면만, 둘러보기·첫 실행 안내·요청 창이 없을 때 저절로 한 번 */}
      {liveToken && liveToken !== RTC && (
        <SetupHelper liveToken={liveToken} blocked={tourWant !== 'off' || install || welcomeNow || composing} onStart={() => setComposing(true)} onOpenSession={setShellWant} onOpen={setSetupOpen} />
      )}
    </div>
  )
}

/** styles.css 휴대폰 머리 줄과 같은 조건 */
const PHONE_BAR = '(max-width: 760px), (max-height: 500px) and (pointer: coarse)'

function ConnChip({ online, live }: { online: boolean; live: Live | null }) {
  useMe() // /api/me의 os가 오면 다시 그린다(R35 B7)
  const host = hostName()
  const [updateReady, setUpdateReady] = useState(false)
  useEffect(() => onUpdateReady(setUpdateReady), [])
  const [rtc, setRtc] = useState<LinkState>(link.state)
  useEffect(() => link.onState(setRtc), [])
  const edgeLine = edgeLineText(useEdgeLink(online && live?.ok ? live.token : null))
  const [connToast, setConnToast] = useState<{ text: string; hint: string } | null>(null)
  const [phoneBar, setPhoneBar] = useState(() => window.matchMedia(PHONE_BAR).matches)
  useEffect(() => { const m = window.matchMedia(PHONE_BAR); const on = () => setPhoneBar(m.matches); m.addEventListener('change', on); return () => m.removeEventListener('change', on) }, [])
  useEffect(() => { if (!connToast) return; const h = window.setTimeout(() => setConnToast(null), connToast.hint ? 5000 : 3000); return () => clearTimeout(h) }, [connToast])
  let icon = <FlaskConical size={16} aria-hidden />
  let long = tr('app.sampleDataNoServer')
  let short = tr('app.sampleNoServer')
  let tip = tr('app.theRailpunchServerIs')
  let hint = ''
  let off = false
  let full = '' // 휴대폰 폭에서 연결 글을 누르면 토스트로 보일 긴 글(휴대폰 직접 연결일 때만)
  if (!online) {
    icon = <WifiOff size={16} aria-hidden />
    long = short = tr('app.offline')
    off = true
  } else if (live?.ok && live.token === RTC) {
    // 휴대폰 직접 연결: 길(같은 네트워크/인터넷/중계)과 다시 붙는 중을 보여 준다.
    icon = rtc.status === 'open' ? <Wifi size={16} aria-hidden /> : <WifiOff size={16} aria-hidden />
    // 길 낱말은 rtcLink의 judgePath 하나로 정한다: 재기 전·모르는 후보는 「연결됨」, 「직접」은 양쪽이 확인됐을 때만(DESIGN 「연결 표시 낱말」)
    // 양자 내성 여부를 낱말 하나로(사용자 확인 목록용, W24)
    const kind = rtc.pq ? tr('app.pqLink') : tr('app.plainLink')
    long = rtc.status === 'open' ? `${pathLabelMac(link.mac, rtc.path)}${rtc.rtt ? ` · ${rtc.rtt}ms` : ''} · ${kind}` : tr('app.reconnectingToMac', { mac: link.mac })
    // 휴대폰 머리 줄은 「 · 」 앞 낱말만(「직접」·「중계」), 누르면 토스트로 긴 글 + 설명(DESIGN 「휴대폰 웹 머리 줄」)
    short = rtc.status === 'open' ? pathShort(rtc.path) : tr('app.reconnecting')
    if (rtc.status === 'open' && isDirect(rtc.path)) hint = tr('rtcLink.directHint')
    full = rtc.status === 'open' ? pathLabel(rtc.path) : long
    tip = `${getMe().name} · ${kind} · ${pathLabel(rtc.path)}${rtc.rtt ? tr('app.roundTripMs', { rtt: rtc.rtt }) : ''}${rtc.reconnectMs ? tr('app.lastReconnectTookMs', { reconnectMs: rtc.reconnectMs }) : ''}${rtc.note ? ` · ${rtc.note}` : ''}${hint ? `\n${hint}` : ''}`
    off = rtc.status !== 'open'
  } else if (live?.ok) {
    icon = <Wifi size={16} aria-hidden />
    long = host ? `${host} · ${tr('app.connected')}` : tr('app.thisMacConnected')
    short = tr('app.connected')
    tip = host ? long : tr('app.connectedToTheRailpunch')
    // 안내 서버 줄(1.0.5)이 아래 붙을 때는 좁은 폭에서도 「이 Mac · 연결됨」: 무엇이 연결됐는지 헷갈리지 않게(검토 12/8)
    if (edgeLine) short = long
  } else if (live && !live.ok && live.reason === 'mac-off') {
    icon = <WifiOff size={16} aria-hidden />
    long = tr('app.macIsOffOr', { mac: link.mac })
    short = tr('app.macOff', { mac: link.mac })
    tip = tr('app.itWillReconnectWhen', { mac: link.mac })
    off = true
  } else if (live && !live.ok && live.reason !== 'no-server') {
    icon = <KeyRound size={16} aria-hidden />
    long = tr('app.serverFoundTokenRequired')
    short = tr('app.tokenRequired')
    tip = tr('app.reopenWithTheAddress')
    off = true
  }
  // 휴대폰 폭(머리 줄에 짧은 글만 보일 때)에서만: 데스크톱은 긴 글·툴팁 그대로
  const showFull = () => setConnToast({ text: full, hint })
  const tap = !!full && phoneBar // 데스크톱(넓은 폭)은 긴 글·툴팁이 이미 있어 누르기·포커스를 붙이지 않는다
  return (
    <>
      <div className={`conn${off ? ' conn--off' : ''}${updateReady ? ' conn--upd' : ''}${tap ? ' conn--tap' : ''}${live?.ok && live.token === RTC ? '' : ' conn--mac'}`} title={tip} aria-description={hint || undefined}
        {...(tap ? { role: 'button', tabIndex: 0, 'aria-label': full, onClick: showFull, onKeyDown: (e: React.KeyboardEvent) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); showFull() } } } : {})}>
        {icon}
        <span className="conn__long">{long}</span>
        <span className="conn__short">{short}</span>
      </div>
      {connToast && <div className="toast conn__toast" role="status"><strong>{connToast.text}</strong>{connToast.hint && <span>{connToast.hint}</span>}</div>}
      {/* 안내 서버 연결(1.0.5): Mac 화면에서 끊겼을 때만 한 줄(휴대폰이 이 Mac을 찾는 길) */}
      {edgeLine && <p className={`conn__edge${edgeLine.wait ? '' : ' conn__edge--bad'}`} role={edgeLine.wait ? 'status' : undefined} title={edgeLine.text}>{edgeLine.text}</p>}
      {/* 새 버전이 있는데 쓰던 글이 있어 미뤘을 때: 사용자가 눌러 새로 고친다(update.ts, W24) */}
      {updateReady && (
        <button type="button" className="btn btn--sm conn__upd" onClick={() => location.reload()} title={tr('app.updateReady')} aria-label={tr('app.updateReady')}>
          <span className="conn__updLong">{tr('app.updateReady')}</span><span className="conn__updShort" aria-hidden>{tr('app.updateShort')}</span>
        </button>
      )}
    </>
  )
}
