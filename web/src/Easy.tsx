import { CabinLatest, useLatestOutput, readOutput, type FileData } from './CabinLatest'
import { CabinDebate } from './CabinDebate'
// Mac 이지 화면(UI 개편 ⑤, 12/20). rp.mode=easy이고 넓은 화면이면 App이 대시보드 대신 이것을 그린다(웹·메뉴바 앱 창 같은 화면).
// 꼴: 창 머리(차장 24 + 이름 + 오른쪽 seg) 아래 두 칸 — 왼쪽 대화(바닥 입력칸 44), 오른쪽 360(내가 할 일 → 일하는 중 → 한 줄).
// 1040px 아래면 오른쪽 칸이 대화 위 접힌 띠(확인할 것만). 설계: DESIGN 「Mac·iPad 이지 화면」·「② 대화」·「차장 캐릭터 자리」.
// 휴대폰 웹(760px 이하, phone): iPhone 이지 짜임 — 오늘·대화·맡긴 일·결과함 네 탭 + 바닥 입력칸, 확인할 것은 시트(DESIGN 「iPhone: 탭 셋 + 승인 시트」). 자료·답하기 길은 넓은 화면과 같다.
import { Fragment, createContext, useCallback, useContext, useId, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { Archive, ArrowUp, Check, ChevronDown, ChevronLeft, ChevronRight, CircleAlert, File as FileIcon, FolderPlus, History, PenLine, Link as LinkIcon, ListChecks, MessageCircle, Settings as SettingsIcon, SquarePen, Sun, X } from 'lucide-react'
import { StatusIcon } from './StatusIcon'
import { Armchair, CalendarDays, SquareTerminal } from 'lucide-react'
import { CabinCompanion, CabinQuestion } from './CabinControls'
import lockupUrl from '../../brand/logo/railpunch-lockup.svg?url'
import { approvalText } from './cabinPolicy'
import { Chajang, useCharOk } from './Chajang'
import { EasySheet, useEqualCols } from './EasySheet'
import { BriefCard } from './EasyBrief'
import { api, call, ApiError, RTC } from './live'
import { EasyPairCard } from './EasyPairCard'
import { inAppWindow, openSessionWindow } from './appBridge'
import { locale, t as tr, type Key } from './i18n/core'
import { useBackLayer } from './backStack'
import { elapsed, hostName } from './model'
import { useMe } from './useProjects'
import { errKey, exampleLines, type Example } from './summonRules'
import { sampleBatch, sampleStore, sampleWorkers } from './easySample'
import { EasyWorkers } from './EasyWorkers'
import { useShelfSelection } from './CabinShelf'
import { EasyStore, KIND_ICON } from './EasyStore'
import {
  AGENT_NAME, batchItems, batchMeta, briefSeen, nameAssistant, busyCount, actLine, localDay, type BriefSeen, type EasyBrief, easyUsage, isBackKey, sheetable, EASY_SIDE_MIN, WORKING_SHOWN, boldParts, linkParts, cardLines, cardSay, cardStatus, composeKey, decideButtons, greetingOf, headLine, mergeChat, phoneAct, PHONE_SHOWN, restLine, reviewAct, steps,
  pickName, askBeforeNew, chatSpot, freshChat, isNewChat, showSettled, reviewAgent, nextChoices, pickFace, DONE_FACE_MS, wrapTickets, outName, outOpenable, outputAction, type EasyChatPage, type EasyChatRow, type EasyOut,
  type CardWords, type EasyTab, type CabinPage, cabinTab, type EasyCardView, type EasyChat, type EasyDecision, type EasyItem,
} from './easyRules'
import type { SummonMode } from './summonRules'

/** GET /api/easy/today 한 줄(서버 easyReviewItem) */
export interface EasyReviewRow { kind: string; ticket: string; sessionId: string; project?: string; title: string; /** 비서 세션 자신(서버 easyReviewItem.assistant): 이름·프로젝트 대신 언어별 「차장」(nameAssistant) */ assistant?: boolean; text?: string; reqId?: string; askId?: string; manual?: boolean; at?: string; options?: string[]; decision?: EasyDecision; /** 프로젝트 고르기 질문의 새 프로젝트 줄(서버 검토 SessionAsk.create): choice는 그 선택지 번호 */ create?: { name: string; choice: number; /** 만들 경로를 보이는 꼴(「~/dev/블로그」) */ dir?: string } }
export interface EasyTodayFull { review: EasyReviewRow[]; working: EasyCardView[]; queued: EasyCardView[]; done: EasyCardView[]; usage?: EasyChat['usage']; brief?: EasyBrief }

const W: CardWords = {
  working: (agent) => tr('summon.cardWorking', { agent }),
  waiting: (agent) => tr('summon.cardWaiting', { agent }),
  queuedAhead: (n) => tr('easy.card.queuedAhead', { n }),
  queuedSoon: tr('easy.card.queuedSoon'),
  done: tr('easy.card.done'),
  failed: tr('easy.card.failed'),
  stopped: tr('easy.card.stopped'),
}
const errLine = (e: unknown) => {
  if (!(e instanceof ApiError)) return tr('easy.sendFailed')
  const k = errKey(e.status, e.reason)
  return k === 'badText' ? tr('peerSend.err_tooLong') : k ? tr(`summon.err.${k}` as Key) : e.message
}
// 차장 말: 굵게 + 주소는 링크(새 창, 앱 창이면 기본 브라우저). 단추 안에 그리는 글(카드·줄)에는 쓰지 않는다(링크 안 단추 금지)
const linkOf = (t: string, k: string, strong?: boolean) => linkParts(t).map((q, j) => (q.url
  ? <a key={`${k}-${j}`} className="easy__link" href={q.url} target="_blank" rel="noopener noreferrer">{q.text}</a>
  : strong ? <strong key={`${k}-${j}`}>{q.text}</strong> : <span key={`${k}-${j}`}>{q.text}</span>))
const rich = (t: string) => boldParts(t).flatMap((p, i) => linkOf(p.text, String(i), p.strong))

/** 메뉴바 앱이 넣는 지금 단축키(window.rpHotkey: 끄기·등록 실패면 ''). 바꾸면 앱이 'railpunchapp' 이벤트를 보낸다. 옛 앱은 ⌥Space, 브라우저는 없음 */
function useHotkey() {
  const read = () => (inAppWindow() ? ((window as unknown as { rpHotkey?: string }).rpHotkey ?? '⌥Space') : '')
  const [k, setK] = useState(read)
  useEffect(() => { const f = () => setK(read()); window.addEventListener('railpunchapp', f); return () => window.removeEventListener('railpunchapp', f) }, [])
  return k
}

function useWide(min: number) {
  const q = `(min-width: ${min}px)`
  const [wide, setWide] = useState(() => window.matchMedia(q).matches)
  useEffect(() => { const m = window.matchMedia(q); const f = () => setWide(m.matches); m.addEventListener('change', f); return () => m.removeEventListener('change', f) }, [q])
  return wide
}

/** 창 머리 seg 「이지 | 일반」(작게 28). 일반 모드 사이드바 브랜드 줄에도 같은 부품 */
export function ModeSeg({ mode, onMode, big }: { mode: SummonMode; onMode: (m: SummonMode) => void; /** 설정 줄: 보통 seg 크기 */ big?: boolean }) {
  return (
    <div className={big ? 'seg' : 'seg seg--sm modeseg'} role="radiogroup" aria-label={tr('easy.modeLabel')}>
      {(['easy', 'normal'] as const).map((m) => (
        <button key={m} type="button" role="radio" aria-checked={mode === m} className={`seg__opt${mode === m ? ' seg__opt--on' : ''}`} onClick={() => onMode(m)}>
          {m === 'easy' ? tr('easy.modeEasy') : tr('easy.modeStandard')}{m === 'easy' && <small className="cabinBeta">{tr('easy.beta')}</small>}
        </button>
      ))}
    </div>
  )
}

export function ModeSwitch({ to, onMode, className }: { to: SummonMode; onMode: (m: SummonMode) => void; className: string }) {
  return <div className={`cabinSwitch ${className}`} role="group" aria-label={tr('easy.modeLabel')}>
    {(['easy', 'normal'] as const).map(mode => {
      const Icon = mode === 'easy' ? Armchair : SquareTerminal
      const label = tr(mode === 'easy' ? 'easy.modeEasy' : 'easy.modeStandard')
      return <button type="button" key={mode} aria-pressed={mode !== to} title={label} onClick={() => { if (mode === to) onMode(mode) }}>
        <Icon size={16} aria-hidden /><span>{label}</span>{mode === 'easy' && <small className="cabinBeta">{tr('easy.beta')}</small>}
      </button>
    })}
  </div>
}

export interface EasyProps {
  draft: [string, React.Dispatch<React.SetStateAction<string>>]
  pending: [boolean, React.Dispatch<React.SetStateAction<boolean>>]
  liveToken: string | null
  reachable: boolean
  onMode: (m: SummonMode) => void
  /** 예시 모드(서버 없음): 캡처·시험용 */
  sample?: { chat: EasyChat; today: EasyTodayFull; examples?: Example[] }
  /** 「자세히 보기」: 그 세션의 상세 칸 하나(사이드바·목록 없이, App이 그림). 없으면 세션 창 */
  renderSession?: (id: string, back: () => void) => ReactNode
  /** 보관된 카드(shelved, 1.4.1 자동 보관)의 자세히 보기: 보관함 항목. reopened는 다시 연 새 세션으로 옮김 */
  renderShelf?: (id: string, reopened: (sessionId: string) => void) => ReactNode
  /** 휴대폰 웹(760px 이하): 세 탭 꼴 */
  phone?: boolean
  /** 「오늘」 머리 설정 단추(휴대폰): App이 설정 화면을 연다 */
  onSettings?: () => void
  /** 들여다본 세션 맨 위 「일반 모드에서 보기」: 모드를 일반으로 바꾸고 그 세션(보관된 것은 보관함 항목)을 고른 채 연다(DESIGN 「작업 세션」 목록) */
  onNormal?: (id: string, shelf: boolean) => void
}

/** 「자세히 보기」로 연 세션: 돌아갈 곳(카드 → 대화 스크롤 그대로, 시트 → 시트를 그 자리로 다시, 그 밖 → 이지 화면) */
type Peek = { id: string; title: string; from: 'card' | 'sheet' | 'side'; sheetAt?: number; sheetRows?: EasyReviewRow[]; /** 보관된 카드(shelved): 세션 표 대신 보관함 항목 */ shelf?: boolean
  /** 작업 세션 목록(id = 일 ticket, 작업 세션이 둘 이상) */ list?: boolean; /** 목록에서 고른 줄 */ at?: number
  /** 목록에서 들여다본 세션: 「목록으로 돌아가기」가 이 목록(고른 줄 그대로)으로 */ parent?: Peek }

export function Easy({ draft, pending, liveToken, reachable, onMode, sample, renderSession, renderShelf, phone = false, onSettings, onNormal }: EasyProps) {
  const [liveChat, setChat] = useState<EasyChat | null>(null)
  const [liveToday, setToday] = useState<EasyTodayFull | null>(null)
  const [liveExamples, setExamples] = useState<Example[] | null>(null)
  // 예시 모드에서 「새 대화」를 누르면 서버 없이 첫 인사 화면으로(캡처·처음 보는 사람용)
  const [sampleChat, setSampleChat] = useState<EasyChat | null>(null)
  const chat = sample ? sampleChat ?? sample.chat : liveChat
  const today = sample ? sample.today : liveToday
  const [text, setText] = draft
  const [failed, setFailed] = useState<string | null>(null)
  const [sending, setSending] = pending
  const [gone, setGone] = useState<Set<string>>(() => new Set())
  const [now, setNow] = useState(() => Date.now())
  const wide = useWide(EASY_SIDE_MIN)
  const [page, setTab] = useState<CabinPage>(() => {
    const hash = location.hash
    if (hash.includes('tab=store') || hash.includes('view=store')) return 'chats'
    if (hash.includes('tab=progress')) return phone ? 'progress' : 'tasks'
    return phone && !hash.includes('tab=chat') ? 'today' : 'chat'
  })
  const current = !phone && page === 'today' ? 'chat' : !phone && page === 'progress' ? 'tasks' : page
  const tab = cabinTab(current)
  const resultsSelection = useShelfSelection()
  const tasksSelection = useShelfSelection()
  const lastPage = useRef(current)
  useLayoutEffect(() => {
    const prev = lastPage.current
    lastPage.current = current
    if (!phone || prev === current || cabinTab(prev) !== tab) return
    document.getElementById('easy-pane-' + current)?.focus()
  }, [phone, current, tab])
  const [showDone, setShowDone] = useState(false)
  const subpage = current === 'chats' || current === 'outputs' || current === 'progress'
  useBackLayer(phone && subpage, () => setTab(tab))
  const seeAll = () => {
    resultsSelection.date[1](null)
    resultsSelection.ticket[1]('')
    resultsSelection.query[1]('')
    resultsSelection.all[1](false)
    resultsSelection.project[1]('')
    setTab('results')
  }
  const historyButton = <button className="btn btn--ghost btn--sm cabinHistory" type="button" onClick={() => setTab('chats')}><History size={16} aria-hidden />{tr('easy.store.chats')}</button>
  const narrow = !useWide(360) // 360 미만: 대화 차장을 말 위 이름표로(DESIGN 「좁은 폭」)
  const inputRef = useRef<HTMLTextAreaElement>(null)
  const logRef = useRef<HTMLDivElement>(null)
  const lastSayRef = useRef(-1)
  const seqRef = useRef(0)
  const crevRef = useRef<{ n: number; epoch: string }>({ n: 0, epoch: '' }) // 카드 모습 순번(서버 crev·cepoch): 이어 읽기에서 그 뒤 바뀐 카드만 받는다
  const chatBusyRef = useRef<{ at: number } | null>(null) // 대화 이어 읽기가 도는 중이면 그 요청(시작 시각 ms)
  // 메뉴바 앱 ⌥Space 「답하기」(이지): 전용 창을 /?ask=<세션>으로 연다 → 한 번 읽고 지운 뒤 그 줄로 초점(2차 DESIGN ui16b도 시트를 열지 않고 초점만, 검토)
  const askFor = useRef<string | null>(null)
  // 메뉴바 알림(Mac Notifier → 전용 창 /?ticket=<세션>, 지우기는 App이 함): 이지면 지금 모드의 자리로(DESIGN 「알림을 누르면 지금 모드의 자리로」)
  const noteFor = useRef<string | null>(new URLSearchParams(location.search).get('ticket'))
  useEffect(() => {
    const u = new URL(location.href)
    const id = u.searchParams.get('ask')
    if (!id) return
    askFor.current = id
    u.searchParams.delete('ask')
    history.replaceState(history.state, '', u.pathname + u.search + u.hash)
  }, [])

  // 대화: ?after=seq로 이어 받기(2초), 오늘: 5초. 탭이 숨으면 쉬고 보이면 바로
  const loadChat = useCallback(() => {
    if (!liveToken || sample || document.hidden) return
    // 한 번에 하나만: 늦게 온 앞 응답이 새 카드 상태를 덮고 순번을 앞당기지 않게(감사 9KEO ②). 끝나지 않는 요청은 15초 뒤 버린다(감사 6LU0 ⑥)
    if (chatBusyRef.current && Date.now() - chatBusyRef.current.at < 15000) return
    const mine = { at: Date.now() } // 요청마다 고유한 값(같은 밀리초에 시작해도 구분, 감사 O7B8 ②)
    chatBusyRef.current = mine
    const rev = crevRef.current
    call<EasyChat>(liveToken, `/api/easy/assistant?after=${seqRef.current}${rev.epoch ? `&crev=${rev.n}&cepoch=${rev.epoch}` : ''}`).then((d) => {
      if (chatBusyRef.current !== mine) return // 15초를 넘겨 버린 요청의 늦은 응답
      seqRef.current = Math.max(seqRef.current, d.seq)
      if (d.cepoch) crevRef.current = { n: d.crev ?? 0, epoch: d.cepoch }
      setChat((p) => mergeChat(p, d))
    }, () => {}).finally(() => { if (chatBusyRef.current === mine) chatBusyRef.current = null })
  }, [liveToken, sample])
  // 아침 브리핑(E5): 시각은 서버 설정(prefs brief.at). seen = 「오늘 브리핑 시각 전에 마지막으로 본 시각」을 그날 내내 같게(rp.briefSeen),
  // 이지 화면을 본 시각은 rp.easySeen(오늘 목록을 받을 때마다). 닫기는 이 기기에서만 그날(rp.briefClosed = 브리핑 날짜)
  const briefAt = useRef<string | null | undefined>(undefined) // undefined = 설정을 아직 못 읽음
  useEffect(() => {
    if (!liveToken || sample) return
    call<{ brief?: { on: boolean; at: string } }>(liveToken, '/api/easy/prefs').then((d) => { briefAt.current = d.brief?.on ? d.brief.at : null; loadTodayRef.current() }, () => {})
  }, [liveToken, sample])
  const loadTodayRef = useRef<() => void>(() => {})
  // 그날 seen 붙들기: 오늘 브리핑 시각 뒤 처음이면 그때까지의 rp.easySeen을 rp.briefSeen으로(본 시각을 새로 쓰기 전에 먼저 해야 한다)
  const freezeSeen = useCallback((now: number): number | undefined => {
    const read = (k: string) => { try { return localStorage.getItem(k) } catch { return null } }
    let stored: BriefSeen | null = null
    try { stored = JSON.parse(read('rp.briefSeen') ?? 'null') } catch { stored = null }
    const { seen, store } = briefSeen(now, briefAt.current, stored, Number(read('rp.easySeen')) || null)
    try { if (store && store !== stored) localStorage.setItem('rp.briefSeen', JSON.stringify(store)) } catch { /* 사생활 모드 */ }
    return seen
  }, [])
  const loadToday = useCallback(() => {
    if (!liveToken || sample || document.hidden) return
    const seen = freezeSeen(Date.now())
    call<EasyTodayFull>(liveToken, `/api/easy/today${seen ? `?seen=${seen}` : ''}`).then((d) => { setNow(Date.now()); setToday(d); setGone(new Set()) }, () => {})
  }, [liveToken, sample, freezeSeen])
  // 본 시각(rp.easySeen) = 사람이 마지막으로 만진 시각: 키 입력·클릭/탭·창이 앞으로 옴(포커스)만 친다. 열려 있고 가려지지 않은 것만으로는 치지 않는다
  // (밤새 띄워 둔 Mac 이지 창 때문에 아침 브리핑이 비면 안 됨, 12/12 개발총괄 결정). 설정을 읽기 전에는 쓰지 않는다(그날 값을 붙들기 전에 덮지 않게)
  useEffect(() => {
    if (!liveToken || sample) return
    let last = 0
    const touch = () => {
      const now = Date.now()
      if (briefAt.current === undefined || now - last < 1000) return
      last = now
      freezeSeen(now)
      try { localStorage.setItem('rp.easySeen', String(now)) } catch { /* 사생활 모드 */ }
    }
    window.addEventListener('keydown', touch, true)
    window.addEventListener('pointerdown', touch, true)
    window.addEventListener('focus', touch)
    return () => { window.removeEventListener('keydown', touch, true); window.removeEventListener('pointerdown', touch, true); window.removeEventListener('focus', touch) }
  }, [liveToken, sample, freezeSeen])
  useLayoutEffect(() => { loadTodayRef.current = loadToday })
  const [briefClosed, setBriefClosed] = useState(() => { try { return localStorage.getItem('rp.briefClosed') ?? '' } catch { return '' } })
  const closeBrief = (date: string) => { setBriefClosed(date); try { localStorage.setItem('rp.briefClosed', date) } catch { /* 사생활 모드 */ } }
  useEffect(() => {
    loadChat(); loadToday()
    const a = window.setInterval(loadChat, 2000), b = window.setInterval(loadToday, 5000)
    const vis = () => { if (!document.hidden) { loadChat(); loadToday() } }
    document.addEventListener('visibilitychange', vis)
    return () => { clearInterval(a); clearInterval(b); document.removeEventListener('visibilitychange', vis) }
  }, [loadChat, loadToday])
  useEffect(() => {
    if (!liveToken || sample) return
    call<{ examples?: Example[] }>(liveToken, '/api/easy/examples').then((d) => setExamples(d.examples ?? []), () => setExamples([]))
  }, [liveToken, sample])

  // 모든 화면에서 사용량의 만료 시각과 오늘 날짜를 갱신한다.
  useEffect(() => {
    const refresh = () => setNow(Date.now())
    const timer = window.setInterval(refresh, 60_000)
    document.addEventListener('visibilitychange', refresh)
    return () => { clearInterval(timer); document.removeEventListener('visibilitychange', refresh) }
  }, [])

  // 새 줄이 오면 아래로(읽던 사람이 위로 올려 둔 때는 그대로)
  const nItems = chat?.items.length ?? 0
  // 쓰는 중 말풍선(①)·끝 줄이 새로 생기거나 글이 바뀔 때도 따라간다(검토 nit, 맨 아래에 있던 때만)
  const tail = `${chat?.assistant?.state ?? ''}:${chat?.assistant?.phase ?? ''}:${chat?.settled ?? 0}`
  useLayoutEffect(() => {
    const el = logRef.current
    if (!el) return
    if (el.scrollHeight - el.scrollTop - el.clientHeight < 120 || nItems <= 1) el.scrollTop = el.scrollHeight
  }, [nItems, tail])
  // 휴대폰: 「대화」 탭으로 오면 맨 끝(카드로 가는 길은 goCard가 그 카드로 다시 옮김)
  useLayoutEffect(() => { if (phone && current === 'chat' && logRef.current) logRef.current.scrollTop = logRef.current.scrollHeight }, [phone, current])
  // 입력칸 높이: 44에서 6줄까지
  useLayoutEffect(() => {
    const el = inputRef.current
    if (!el) return
    el.style.height = 'auto'
    const line = parseFloat(getComputedStyle(el).lineHeight) || 22
    const max = line * (phone ? 5 : 6) + 24, want = el.scrollHeight + 2 // 테두리 1px 둘(border-box)
    el.style.height = `${Math.min(want, max)}px`
    el.classList.toggle('easy__input--max', want > max)
  }, [text, phone])

  const off = !reachable && !sample
  const review = useMemo(() => (today?.review ?? []).filter((r) => !gone.has(rowKey(r))).map((r) => nameAssistant(r, tr('easy.name'))), [today, gone])
  useEffect(() => {
    const id = askFor.current
    if (!id || !review.some((r) => r.sessionId === id)) return
    askFor.current = null
    requestAnimationFrame(() => document.querySelector<HTMLElement>(`.easy__ask[data-ask="${CSS.escape(id)}"] button`)?.focus())
  }, [review])
  const working = today?.working ?? []
  // 묶음 결정: 항목 티켓의 카드(제목·프로젝트), 시트를 닫았다 열어도 남는 고름(askId → 티켓)
  const cardOf = (t: string) => chat?.cards[t] ?? [...working, ...(today?.queued ?? []), ...(today?.done ?? [])].find((c) => c.ticket === t)
  const [batchPicks] = useState(() => new Map<string, Set<string>>())
  const queued = today?.queued ?? []
  const done = today?.done ?? []

  const send = () => sendText(text)
  // 입력칸과 추천 칩(1.4.1 ④-2)이 함께 쓴다: 칩 글도 지금처럼 POST /api/easy/message
  const sendText = async (raw: string) => {
    const q = raw.trim()
    if (!q || sending) return
    setFailed(null)
    if (phone) setTab('chat') // 「오늘」·「진행」에서 보내면 대화로 옮겨 그 말풍선을 보인다(iPhone과 같음)
    if (sample) { setText(''); return }
    if (!liveToken || off) { setFailed(tr('summon.unreachable')); return }
    const message = approvalText(q, tr('cabin.instruction'))
    if ([...message].length > 4000) {
      const n = [...q].length
      setFailed(tr('cabin.bodyLimit', { n, max: 4000 - ([...message].length - n) }))
      return
    }
    setSending(true)
    try {
      const r = await call<{ item?: EasyItem; hold?: string }>(liveToken, '/api/easy/message', { method: 'POST', body: JSON.stringify({ text: message }) })
      setText(prev => prev.trim() === q ? '' : prev)
      // 같은 말이 이미 가 있으면(서버 hold "dup") 말풍선을 더하지 않고 조용히 넘긴다(검토 첫 시험 고침)
      if (r.item && r.hold !== 'dup') setChat((p) => mergeChat(p ?? { items: [], cards: {}, seq: 0, assistant: null }, { items: [r.item!], cards: {}, seq: r.item!.seq, assistant: p?.assistant ?? null, macs: p?.macs, usage: p?.usage, debate: p?.debate }))
      loadChat()
    } catch (e) { setFailed(errLine(e)) } finally { setSending(false); inputRef.current?.focus() }
  }

  // ── 새 대화(1.4.1, DESIGN 「이지 모드」 새 대화): 지금 비서를 끝내고 새로. 맡긴 일은 그대로 돌고 「끝난 일」에 남는다 ──
  // 확인 시트: 'ask' 새 대화를 열까요 · 'blocked' 비서가 중대 결정을 기다려 열 수 없음(서버 409 decide-pending, DESIGN 「중대 결정을 기다릴 때」)
  const [newAsk, setNewAsk] = useState<'ask' | 'blocked' | null>(null)
  const [newBusy, setNewBusy] = useState(false)
  useBackLayer(!!newAsk, () => setNewAsk(null))
  // 저장소 「이 대화 이어서 하기」(DESIGN 「저장소」): 새 대화와 같은 확인·같은 409. resumeFrom이 있으면 POST /chats/{id}/resume
  const [resumeFrom, setResumeFrom] = useState<EasyChatRow | null>(null)
  const [chatTitles, setChatTitles] = useState<Map<string, string>>(() => new Map()) // 이어서 하는 대화 제목(첫 인사 둘째 줄)
  const startNew = async (from: EasyChatRow | null) => {
    if (newBusy) return
    setFailed(null)
    setTab('chat')
    const mark = (seq: number): EasyItem => (from ? { seq, role: 'system', code: 'resume', chat: from.id } : { seq, role: 'system', code: 'new-chat' })
    if (from) setChatTitles((m) => new Map(m).set(from.id, from.title))
    if (sample) { setNewAsk(null); setResumeFrom(null); const base = sampleChat ?? sample.chat; setSampleChat({ ...base, items: [mark(base.seq + 1)], seq: base.seq + 1, settled: 0 }); setText(''); return }
    if (!liveToken || off) { setNewAsk(null); setFailed(tr('summon.unreachable')); return }
    setNewBusy(true)
    try {
      const r = await call<{ ok: boolean; seq: number; running?: number }>(liveToken, from ? `/api/easy/chats/${encodeURIComponent(from.id)}/resume` : '/api/easy/new', { method: 'POST', body: '{}' })
      seqRef.current = r.seq // 경계부터 다시 읽는다: 그사이 이어 읽기가 경계 뒤 줄을 먼저 받았어도 비운 뒤 다시 받게(감사 O7B8 ①)
      chatBusyRef.current = null // 도는 중인 앞 이어 읽기의 늦은 응답은 버린다(옛 카드가 되살아나지 않게, 감사 7D3K ②)
      setResumeFrom(null)
      // 경계 줄 하나로 비운다(뒤에 이어 받는 줄은 mergeChat이 경계 앞을 버림)
      setChat((p) => ({ cards: {}, decisions: p?.decisions, agent: p?.agent, macs: p?.macs, usage: p?.usage, debate: p?.debate, assistant: null, items: [mark(r.seq)], seq: r.seq, settled: 0 }))
      loadChat()
      setNewAsk(null)
    } catch (e) {
      // 비서가 중대 결정을 기다리면 409 decide-pending: 확인 시트 자리(없으면 새로)에 「먼저 중대 결정에 답해 주세요」. 단추는 끄지 않는다(눌러서 왜 안 되는지 알게)
      if (e instanceof ApiError && e.status === 409 && e.reason === 'decide-pending') { setResumeFrom(from); setNewAsk('blocked'); return }
      setNewAsk(null)
      setResumeFrom(null)
      setFailed(errLine(e))
    } finally { setNewBusy(false); if (!document.querySelector('.easy__newAsk')) inputRef.current?.focus() }
  }
  // 내 말이 하나도 없는 대화는 묻지 않는다
  const askNew = () => { setResumeFrom(null); if (askBeforeNew(chat?.items ?? [])) setNewAsk('ask'); else void startNew(null) }
  const askResume = (c: EasyChatRow) => { setResumeFrom(c); if (askBeforeNew(chat?.items ?? [])) setNewAsk('ask'); else void startNew(c) }
  // 이어서 하는 대화의 제목을 모르면(다른 기기에서 이어 감·다시 열기) 한 번 읽어 온다
  const resumeIds = (chat?.items ?? []).filter((it) => it.code === 'resume' && it.chat).map((it) => it.chat!).join(',')
  useEffect(() => {
    if (!liveToken || sample || !resumeIds) return
    for (const id of resumeIds.split(',')) {
      if (chatTitles.has(id)) continue
      call<EasyChatPage>(liveToken, `/api/easy/chats/${encodeURIComponent(id)}`).then((pg) => setChatTitles((m) => new Map(m).set(id, pg.chat.title)), () => {})
    }
  }, [liveToken, sample, resumeIds]) // eslint-disable-line react-hooks/exhaustive-deps -- 이미 아는 제목은 다시 읽지 않음
  // 대화 끝 두 단추: 같은 settled seq에는 한 번만(치기 시작했거나 눌렀으면 다시 안 뜸, 이 기기에 기억)
  const [dismissed, setDismissed] = useState(() => { try { return Number(localStorage.getItem('rp.easySettledSeen')) || 0 } catch { return 0 } })
  const dismiss = (seq: number) => { setDismissed(seq); try { localStorage.setItem('rp.easySettledSeen', String(seq)) } catch { /* 사생활 모드 */ } }
  // 「{다른 에이전트}에게 검토 맡기기」(1.4.1 ④-2, 서버 POST /api/easy/review): 서버가 비서에게 사람 말 줄을 넣으므로 대화에 내 말로 보인다. 줄에 섰으면(queued) 그대로 기다림
  const askReview = async () => {
    setFailed(null)
    if (sample) return
    if (!liveToken || off) { setFailed(tr('summon.unreachable')); return }
    // 칩이 가리킨 카드 그대로 보낸다(그린 뒤 다른 일이 끝나도 같은 카드, 검토 nit)
    try { await call<{ agent: string; card: string; queued: boolean }>(liveToken, '/api/easy/review', { method: 'POST', body: JSON.stringify(chat?.review?.card ? { ticket: chat.review.card } : {}) }); loadChat() } catch (e) {
      if (e instanceof ApiError && e.status === 409 && e.reason === 'no-agent') setFailed(tr('easy.next.noAgent'))
      else if (e instanceof ApiError && e.status === 404 && e.reason === 'no-card') setFailed(tr('easy.next.noCard'))
      else if (e instanceof ApiError && e.status === 409 && e.reason === 'decide-pending') setNewAsk('blocked') // 관문은 새 대화와 같음
      else setFailed(errLine(e))
    }
  }
  const [preview, setPreview] = useState<{ sid: string; o: EasyOut } | null>(null)
  useBackLayer(!!preview, () => setPreview(null))
  const openOut = async (o: EasyOut & { ticket?: string }, how: 'open' | 'reveal') => {
    const sid = o.session || o.ticket || chat?.assistant?.id // 말 속 결과물은 session(서버 검토), 저장소 줄은 ticket
    setFailed(null)
    if (!sid || sid.includes('~') || !o.path) { setFailed(tr('outputs.fileGone')); return }
    const action = outputAction(o.path, how, phone)
    if (action === 'preview') { setPreview({ sid, o }); return }
    if (sample) return
    if (!liveToken) { setFailed(tr('summon.unreachable')); return }
    try {
      await api.openOutput(liveToken, sid, o.path, action)
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) setFailed(tr('outputs.fileGone'))
      else if (e instanceof ApiError && e.status === 403 && action === 'open') setPreview({ sid, o })
      else setFailed(e instanceof ApiError ? e.message : tr('summon.unreachable'))
    }
  }

  // ── 프로젝트 고르기 카드(DESIGN 「프로젝트 고르기 카드」, 서버 검토 create) ──
  const pickRow = review.find((r) => r.kind === 'ask' && !!r.create && !!r.askId && (r.options?.length ?? 0) > 0)
  const [picked, setPicked] = useState<{ after: number; text: string } | null>(null) // 답한 뒤 접힌 한 줄(그때 맨 아래 차장 말 뒤에 남음)
  const goPick = () => { setTab('chat'); requestAnimationFrame(() => document.querySelector<HTMLElement>('.easy__pick')?.scrollIntoView({ block: 'center' })) }
  /** 답: 지금 질문 답 그대로(choice), 새 프로젝트 이름을 고쳤으면 name도. 409 project-exists·400 bad-name은 카드 안 화면 글로(서버 글은 싣지 않음) */
  const answerPick = async (r: EasyReviewRow, choice: number, name?: string): Promise<'exists' | 'bad' | null> => {
    setFailed(null)
    const isNew = choice === r.create?.choice
    const done = () => setPicked({ after: lastSayRef.current, text: isNew ? tr('easy.pick.made', { name: name ?? r.create!.name }) : tr('easy.pick.chose', { project: r.options?.[choice] ?? '' }) })
    if (sample) { done(); hide(r); return null }
    if (!liveToken || off) { setFailed(tr('summon.unreachable')); return null }
    try {
      await api.askAnswer(liveToken, r.sessionId, r.askId!, isNew && name && name !== r.create!.name ? { choice, name } : { choice })
      done(); hide(r); loadChat(); return null
    } catch (e) {
      if (e instanceof ApiError && e.status === 409 && e.reason === 'project-exists') return 'exists'
      if (e instanceof ApiError && e.status === 400 && e.reason === 'bad-name') return 'bad'
      setFailed(errLine(e)); return null
    }
  }
  const hide = (r: EasyReviewRow) => setGone((g) => new Set(g).add(rowKey(r)))
  const unhide = (r: EasyReviewRow) => setGone((g) => { const n = new Set(g); n.delete(rowKey(r)); return n })
  const allow = async (r: EasyReviewRow, yes: boolean) => {
    hide(r)
    if (sample || !liveToken) return
    try { await api.answer(liveToken, r.sessionId, yes ? 'allow' : 'deny', 0, r.reqId ?? '') } catch (e) { unhide(r); setFailed(errLine(e)) }
  }
  const choose = async (r: EasyReviewRow, index: number) => {
    hide(r)
    if (sample || !liveToken || !r.askId) return
    try { await api.askAnswer(liveToken, r.sessionId, r.askId, { choice: index }); loadChat() } catch (e) { unhide(r); setFailed(errLine(e)) }
  }
  const option = async (r: EasyReviewRow, index: number) => {
    hide(r)
    if (sample || !liveToken) return
    try {
      if (r.kind === 'ask' && r.askId) await api.askAnswer(liveToken, r.sessionId, r.askId, { choice: index })
      else await api.answer(liveToken, r.sessionId, 'option', index, r.reqId ?? '') // 일반 화면 useDispatcher와 같은 꼴(choice 'option' + index)
    } catch (e) { unhide(r); throw e }
  }
  // 시트 안 답: 실패하면 시트가 닫히지 않고 「다시 눌러 주세요」(그래서 오류를 던짐)
  const sheetAnswer = {
    allow: async (r: EasyReviewRow, yes: boolean) => { hide(r); if (sample || !liveToken) return; try { await api.answer(liveToken, r.sessionId, yes ? 'allow' : 'deny', 0, r.reqId ?? '') } catch (e) { if (!(e instanceof ApiError && e.reason === 'answered')) unhide(r); throw e } }, // 이미 답한 줄은 다시 보이지 않게
    choose: async (r: EasyReviewRow, index: number, body?: { items?: string[] }) => {
      hide(r)
      if (sample) return sampleBatch(r, body) // 예시: 막힘 결과 화면을 볼 수 있게(#batch=1)
      if (!liveToken || !r.askId) return
      try { const out = await api.askAnswer(liveToken, r.sessionId, r.askId, { choice: index, ...body }); loadChat(); return out.items } catch (e) { unhide(r); throw e }
    },
    option,
  }

  // 승인 시트(사람이 누를 때만). 닫으면 초점은 연 자리로
  const [sheet, setSheet] = useState<{ rows: EasyReviewRow[]; start: number } | null>(null)
  const opener = useRef<HTMLElement | null>(null)
  // WebKit(메뉴바 앱 창)은 단추를 눌러도 초점을 주지 않아 activeElement가 body다 → 마지막에 누른 단추를 연 자리로 쓴다
  const pressed = useRef<HTMLElement | null>(null)
  useEffect(() => {
    const f = (e: PointerEvent) => { pressed.current = (e.target as Element | null)?.closest?.('button') ?? null }
    document.addEventListener('pointerdown', f, true)
    return () => document.removeEventListener('pointerdown', f, true)
  }, [])
  const here = () => { const a = document.activeElement as HTMLElement | null; return a && a !== document.body ? a : pressed.current }
  const openSheet = (r?: EasyReviewRow, rows?: EasyReviewRow[], start?: number) => {
    if (r?.create) { goPick(); return } // 프로젝트 고르기는 대화의 카드로
    const list = rows ?? review.filter(sheetable)
    if (!list.length) { if (pickRow) goPick(); return } // 「확인할 것」 줄이 프로젝트 고르기 하나뿐이면 그 카드로
    opener.current = here()
    setSheet({ rows: list, start: start ?? Math.max(0, r ? list.findIndex((x) => rowKey(x) === rowKey(r)) : 0) })
  }
  // 알림으로 열었으면: 권한·질문 → 승인 시트(중대 결정은 세션, Touch ID 길), 끝남 → 대화의 그 카드. 둘 다 아니면(일꾼 세션 등) 이지 화면 그대로
  useEffect(() => {
    const id = noteFor.current
    if (!id || !today || !chat) return
    noteFor.current = null
    const r = review.find((x) => x.ticket === id || x.sessionId === id) // 메뉴바 알림은 ticket(meta.id, 없으면 세션 id)
    if (r) { if (r.create) goPick(); else if (sheetable(r)) openSheet(r); else open(r.sessionId, r.title); return }
    if (cardOf(id)) { setTab('chat'); requestAnimationFrame(() => document.querySelector<HTMLElement>(`.easy__card[data-card="${CSS.escape(id)}"]`)?.scrollIntoView({ block: 'center' })) }
  }, [today, chat, review]) // eslint-disable-line react-hooks/exhaustive-deps -- 한 번만(자료가 처음 온 때)
  const closeSheet = useCallback(() => { setSheet(null); requestAnimationFrame(() => opener.current?.focus?.()) }, [])

  // 「자세히 보기」: 세션 상세 칸을 창 전체로(이지 모드 그대로), 맨 위 「대화로 돌아가기」(⌘[)
  const [peek, setPeek] = useState<Peek | null>(null)
  const scrollAt = useRef(0)
  const open = (id: string, title = '', from: Peek['from'] = 'side', extra: Partial<Peek> = {}) => {
    if (!renderSession) { openSessionWindow(id); return }
    scrollAt.current = logRef.current?.scrollTop ?? 0
    if (from !== 'sheet') opener.current = here()
    setSheet(null)
    // 작업 세션이 둘 이상인 일: 세션 대신 「작업 세션」 목록(하나면 바로 그 세션, DESIGN)
    const many = (cardOf(id)?.workers ?? 0) >= 2
    setPeek({ id, title, from, shelf: !many && !!cardOf(id)?.shelved, list: many, ...extra })
  }
  const back = useCallback(() => {
    setPeek((p) => {
      if (p?.parent) return p.parent // 「목록으로 돌아가기」: 고른 줄 그대로
      if (p?.from === 'sheet' && p.sheetRows?.length) setSheet({ rows: p.sheetRows, start: p.sheetAt ?? 0 })
      else requestAnimationFrame(() => opener.current?.focus?.())
      return null
    })
  }, [])
  useLayoutEffect(() => { if (!peek && logRef.current) logRef.current.scrollTop = scrollAt.current }, [peek])
  // 휴대폰 뒤로 가기(몸짓·Android 뒤로 단추): 시트는 닫고, 「자세히 보기」는 대화로 돌아간다(useBackLayer는 좁은 화면에서만 칸을 차지)
  useBackLayer(!!sheet, closeSheet)
  useBackLayer(!!peek, back)
  useEffect(() => {
    if (!peek) return
    const f = (e: globalThis.KeyboardEvent) => { if (isBackKey(e)) { e.preventDefault(); back() } }
    window.addEventListener('keydown', f, true)
    return () => window.removeEventListener('keydown', f, true)
  }, [peek, back])

  const counts = { review: review.length, working: busyCount(working), done: done.length }
  const empty = !!chat && chat.items.length === 0 || (!chat && !!sample)
  const examples = exampleLines(sample ? sample.examples : liveExamples, { kind: (k, project) => tr(`easy.example.${k}` as Key, { project }), fixed: [tr('easy.example.fixed1'), tr('easy.example.fixed2'), tr('easy.example.fixed3')] })
  const others = chat?.macs?.others ?? 0
  const replying = chat?.assistant?.state === 'working'
  // 「결과를 정리하는 중」(1.4.1 ③, 서버 assistant.phase): 맡긴 일이 모두 끝나 차장이 최종 대답을 쓰는 동안. 그 카드는 막대 끝 칸에 빛을 두고 「차장 · 결과를 정리하는 중」 줄을 더한다
  const wrapping = replying && chat?.assistant?.phase === 'wrapping'
  // 「검토를 기다리는 중」(DESIGN-ez5b, 서버 assistant.phase "reviewing"): 검토 담당 작업 세션의 결과를 기다리는 동안. wrapping이 먼저
  const reviewing = chat?.assistant?.phase === 'reviewing' // 비서가 쉬어도 실림(검토 일꾼이 일하는 중·줄에 섬, 검토) → 맡기고 쉬는 보통 흐름에서도 보이게(12/13 밤 개발총괄)
  const typing = replying || reviewing
  const typingKey = wrapping ? 'easy.wrapping' : reviewing ? 'easy.reviewing' : 'easy.replying'
  const wrapSet = useMemo(() => new Set(wrapping && chat ? wrapTickets(chat.items, chat.cards) : []), [wrapping, chat])
  // 입력칸 kbd: 메뉴바 앱이 넣는 지금 단축키(window.rpHotkey, 끄기면 ''), 옛 앱은 ⌥Space, 브라우저는 없음
  const hotkey = useHotkey()

  const reviewList = (band: boolean) => review.length > 0 && (
    <section className={`easy__group easy__review${band ? ' easy__review--band' : ''}`} aria-label={tr('easy.toReview')}>
      <ul className="easy__rows">
        {review.map((r) => <ReviewRow key={rowKey(r)} r={r} cardOf={cardOf} onAllow={allow} onChoose={choose} onOpen={(x) => open(x.sessionId, x.title)} onSheet={(x) => openSheet(x)} />)}
      </ul>
    </section>
  )

  // 그날(브리핑 날짜)까지 머물고, 닫으면 지금 「내가 할 일」로. 기기 날짜가 브리핑 날짜를 지나면(자정) 보이지 않음
  const brief = today?.brief && today.brief.date !== briefClosed && (sample || today.brief.date >= localDay(now || Date.now())) ? today.brief : undefined
  const usage = easyUsage(chat?.usage ?? today?.usage, now || Date.now(), (name) => tr('easy.sys.why.limit', { from: name }), (name, pct) => tr('easy.usageWeek', { name, pct }))

  const handOff = tr('easy.handOff', { name: tr('easy.name') })
  // 한 화면에 차장 하나(DESIGN ui29): 아침 브리핑 > 맨 아래 비서 말 > 빈 화면. Mac 넓은 화면은 오른쪽 브리핑과 왼쪽 대화가 함께 보이므로 브리핑이 있으면 대화의 차장을 그리지 않는다(휴대폰은 탭마다 한 화면)
  const sideBrief = !phone && wide && !!brief
  const sideActive = !phone && wide && current === 'chat'
  const sideToken = sideActive && !sample && !off ? liveToken : null
  const latest = useLatestOutput(chat, sideToken)
  const space = useRef<HTMLDivElement>(null)
  const [room, setRoom] = useState(false)
  useLayoutEffect(() => {
    const el = space.current
    if (!el || !sideActive) { setRoom(false); return }
    const observer = new ResizeObserver(([entry]) => setRoom(entry.contentRect.height >= 224))
    observer.observe(el)
    return () => observer.disconnect()
  }, [sideActive])
  const recent = done.find(c => c.doneAt && now - Date.parse(c.doneAt) < DONE_FACE_MS)
  const busy = counts.working || (typing ? 1 : 0)
  const sideFace = pickFace({ ask: review.length, typing: !!text.trim(), doneRecent: !!recent, working: busy })
  const sideOk = useCharOk(sideFace, 'l')
  const sideShown = sideActive && !sideBrief && room && sideOk
  const caption = sideFace === 'ask' ? tr('easy.toReview')
    : sideFace === 'done' && recent ? tr('easy.next.finished', { name: recent.title })
    : sideFace === 'work' ? (typing ? tr(typingKey) : tr('easy.head.working', { n: busy }))
    : tr('easy.next.ready')
  const lastSay = (chat?.items ?? []).reduce((n, it) => (it.role === 'assistant' ? it.seq : n), -1)
  lastSayRef.current = lastSay
  const fresh = freshChat(chat?.items ?? []) && !(chat?.items ?? []).some((i) => i.role === 'user') // 첫 인사 l은 내 첫 말을 보내면 사라짐(⑥)
  const settledSeq = chat?.settled ?? 0
  const endShown = showSettled(settledSeq, lastSay, dismissed, !!text.trim()) && review.length === 0 // 확인할 것 줄이 오면 사라짐
  // 한 화면에 차장 하나(1.4.1): 브리핑(Mac 오른쪽) > 대화 끝 두 단추 옆 > 맨 아래 말 > 빈 화면 > 새 대화 첫 인사
  const spot = chatSpot({ briefShown: sideBrief || sideShown, settled: endShown, lastSay, empty, fresh })
  // 답을 쓰는 동안 차장은 쓰는 중 말풍선 앞으로 옮긴다(①, 한 화면에 하나: 브리핑·끝남 줄 자리면 그대로)
  const typingFace = typing && (spot === 'say' || spot === 'none') && !sideBrief && !sideShown
  // 숨쉬기(DESIGN 「일하는 중에는 숨쉬기」): 대화는 이 대화가 맡긴 일·직접 하는 일이 일하는 중일 때, 인사는 이지 모드 일 전체. 연결이 끊기면 멈춤
  const chatBusy = !off && Object.values(chat?.cards ?? {}).some((c) => c.state === 'working')
  const allBusy = !off && (today?.working ?? []).some((c) => c.state === 'working')
  const phoneWeb = liveToken === RTC
  const lastPair = (chat?.items ?? []).reduce((m, it) => (it.role === 'system' && it.code === 'pair' ? Math.max(m, it.seq) : m), 0)
  // 처음 불러온 대화에 이미 있던 pair 줄은 다시 연 대화라 「시간이 지났습니다」로 시작(번호를 새로 받아 다른 곳 번호를 죽이지 않게)
  const pairSeen = useRef<number | null>(null)
  if (chat && pairSeen.current === null) pairSeen.current = lastPair
  const ctx: ChatCtxT = { narrow, breathe: chatBusy || wrapping, openOut, canFinder: !phone, resumeTitle: (id) => chatTitles.get(id) ?? '', live: !off, wrap: wrapSet, pair: { liveToken, mac: !phoneWeb, paired: chat?.paired, last: lastPair, seen: pairSeen.current ?? 0 } }
  const nextAgent = reviewAgent(chat?.review)
  // 대화 차장은 대화를 처음 열 때 한 번만 움직이고, 새 말이 와서 맨 아래 말로 옮겨 갈 때는 멈춘 그림으로(DESIGN 「동작하는 자리」)
  const firstSay = useRef<number | null>(null)
  if (firstSay.current === null && spot === 'say') firstSay.current = lastSay
  // 빈 화면: 대화 칸은 차장 자리가 'empty'일 때만, 휴대폰 「오늘」 탭은 탭마다 한 화면이라 늘
  const emptyOf = (face: boolean) => (
    <div className="easy__empty">
      {face && <Chajang face={text.trim() ? 'listen' : 'base'} plate="l" size={120} />}
      <h2 className="easy__emptyTitle">{tr('easy.empty.title')}</h2>
      <p className="easy__emptySub">{tr('easy.empty.sub')}</p>
      <ul className="easy__examples" aria-label={tr('easy.example.title')}>
        {examples.map((x) => <li key={x}><button type="button" className="easy__example" onClick={() => { setText(x); setFailed(null); inputRef.current?.focus() }}>{x}</button></li>)}
      </ul>
    </div>
  )
  const emptyBlock = emptyOf(spot === 'empty')
  // 대화 끝 「확인할 것 N」 줄(넓은 화면 두 칸·휴대폰): 누르면 승인 시트
  const toReviewLine = review.length > 0 && (wide || phone) && (
    <button type="button" className="easy__toReview" onClick={() => openSheet()}>
      <StatusIcon status="needs" size={20} /> <span className="sr">{tr('summon.toReviewN', { n: review.length })}</span><span aria-hidden>{review.length}</span> <span className="easy__toReviewQ">{review[0].decision?.question || review[0].text || review[0].title}</span>
    </button>
  )
  const chatLog = (
    <ChatCtx.Provider value={ctx}>
    <div className="easy__log" ref={logRef} role="log" aria-live="polite">
      {empty ? emptyBlock : (
        <>
          {(chat?.items ?? []).map((it) => <Fragment key={it.seq}><ChatItem it={it} chat={chat!} face={(spot === 'say' && !typingFace && it.seq === lastSay) || (spot === 'fresh' && isNewChat(it))} still={it.seq !== firstSay.current} onOpen={(id, title) => open(id, title, 'card')} />
            {picked?.after === it.seq && <p className="easy__picked"><Check size={16} aria-hidden />{picked.text}</p>}</Fragment>)}
          {pickRow && <ProjectPick key={pickRow.askId} r={pickRow} onAnswer={answerPick} />}
          {endShown && <EndRow narrow={narrow} face={spot === 'end'} chips={nextChoices(chat?.suggest, [tr('easy.next.recap'), latest ? tr('easy.next.check') : tr('easy.next.example')])} reviewer={nextAgent}
            onChip={(q) => { dismiss(settledSeq); void sendText(q) }} onReview={() => { dismiss(settledSeq); void askReview() }}
            onMore={() => { dismiss(settledSeq); inputRef.current?.focus() }} onFresh={() => { dismiss(settledSeq); void startNew(null) }} />}
          {typing && <Typing text={tr(typingKey)} face={typingFace} narrow={narrow} live={!off} />}
          {toReviewLine}
        </>
      )}
    </div>
    </ChatCtx.Provider>
  )
  // 휴대폰 연결 끊김: 보내기를 끄고 자리 글을 「Mac에 닿으면 보낼 수 있습니다」로(쓴 글은 지우지 않음, DESIGN iPhone 「연결 끊김」)
  const offPhone = phone && off
  const failLine = (failed || (off && !phone)) && <p className="easy__fail" role="alert"><CircleAlert size={14} aria-hidden /> {off && !phone ? tr('summon.unreachable') : failed}</p>
  const compose = (
    <form className="easy__compose" onSubmit={(e) => { e.preventDefault(); void send() }}>
      <CabinCompanion paused={!!text.trim() || sending || !!peek} />
      <textarea ref={inputRef} className="easy__input" rows={1} value={text} onChange={(e) => { setText(e.target.value); setFailed(null); if (endShown && e.target.value.trim()) dismiss(settledSeq) }}
        placeholder={offPhone ? tr('easy.offlineHint') : handOff} aria-label={handOff}
        onKeyDown={(e) => { const a = composeKey({ key: e.key, shift: e.shiftKey, composing: e.nativeEvent.isComposing, keyCode: e.keyCode }, text); if (a !== 'pass') { e.preventDefault(); if (a === 'send' && !offPhone) void send() } }} />
      {hotkey && <kbd className="easy__kbd" aria-hidden>{hotkey}</kbd>}
      <button type="submit" className="btn btn--primary easy__send" disabled={!text.trim() || sending || offPhone} aria-label={tr('summon.handOffKey')}><ArrowUp size={16} aria-hidden /></button>
    </form>
  )
  // 맨 위 한 줄: 「대화로 돌아가기」(목록에서 들여다본 세션은 「목록으로 돌아가기」), 오른쪽 끝은 일 이름 — 세션 화면이면 그 자리에 「일반 모드에서 보기」
  const backWord = peek?.parent ? tr('easy.wk.backToList') : tr('easy.back')
  const peekView = peek && renderSession && (
    <div className="easy__peek">
      <div className="easy__backBar">
        <button type="button" className="easy__back" onClick={back} aria-label={backWord} aria-keyshortcuts={phone ? undefined : 'Meta+BracketLeft'}>
          <ChevronLeft size={16} aria-hidden />
          <span className="easy__backText">{backWord}</span>
          {peek.title && (peek.list || !onNormal) && <span className="easy__backTitle">{peek.title}</span>}
        </button>
        {!peek.list && onNormal && <button type="button" className="easy__toNormal" onClick={() => onNormal(peek.id, !!peek.shelf)}>{tr('easy.wk.toNormal')}</button>}
      </div>
      <div className="easy__peekBody">{peek.list
        ? <EasyWorkers key={peek.id} liveToken={liveToken} ticket={peek.id} card={cardOf(peek.id)} title={peek.title} sample={sample ? sampleWorkers(peek.id) : undefined} at={peek.at} phone={phone}
            onPeek={(w, role, at) => setPeek((p) => (p ? { id: w.id, title: role, from: p.from, shelf: !!w.shelved, parent: { ...p, at } } : p))} />
        : peek.shelf && renderShelf ? renderShelf(peek.id, (sid) => setPeek((p) => (p ? { ...p, id: sid, shelf: false } : p))) : renderSession(peek.id, back)}</div>
    </div>
  )
  const sheetView = sheet && <EasySheet rows={sheet.rows} start={sheet.start} onClose={closeSheet} answer={sheetAnswer} picks={batchPicks} cardOf={cardOf}
    onStale={() => { loadToday(); loadChat() }}
    onItem={(x, title, at, rows) => open(x.ticket, title, 'sheet', { sheetAt: at, sheetRows: rows })}
    onDetails={(r, at, rows) => open(r.sessionId, r.title, 'sheet', { sheetAt: at, sheetRows: rows })} />
  // [중대 결정 보기]: 비서의 그 「확인할 것」 줄을 승인 시트로(중대 결정은 Touch ID 길을 시트가 엶). 줄이 아직 없으면 닫기만
  // [중대 결정 보기]: 비서의 중대 결정 줄(서버 kind "gate", easy.go)을 연다. 중대 결정은 Touch ID 길이라 세션으로, 그 밖 줄은 승인 시트로
  const showDecide = () => { setNewAsk(null); const r = review.find((x) => x.assistant && x.kind === 'gate') ?? review.find((x) => x.assistant); if (r) { if (sheetable(r)) openSheet(r); else open(r.sessionId, r.title) } }
  const previewView = preview && <FilePreview liveToken={liveToken} sid={preview.sid} o={preview.o} onClose={() => setPreview(null)} />
  const newAskView = newAsk && <NewChatAsk resume={!!resumeFrom} blocked={newAsk === 'blocked'} busy={newBusy} onGo={() => void startNew(resumeFrom)} onDecide={showDecide} onCancel={() => { setNewAsk(null); setResumeFrom(null) }} />
  // 저장소 원문: 지난 말이라 차장 칸을 접고(noFace), 진행 카드는 끝난 모습으로 멈춤(frozen)
  const storeItems = (pg: EasyChatPage) => (
    <ChatCtx.Provider value={{ ...ctx, breathe: false, frozen: true, live: false }}>
      {pg.items.filter((it) => !isNewChat(it)).map((it) => <ChatItem key={it.seq} it={it} chat={{ items: pg.items, cards: pg.cards, decisions: pg.decisions, seq: 0, assistant: null }} face={false} noFace onOpen={(id, title) => open(id, title, 'card')} />)}
    </ChatCtx.Provider>
  )
  const inStore = current === 'chats' || current === 'outputs' || current === 'tasks' || current === 'results'
  const storeView = (two: boolean) => inStore && (
    <EasyStore shelfAction={secondary} selection={current === 'results' ? resultsSelection : tasksSelection} liveToken={liveToken} sample={sample ? sampleStore() : undefined} phone={phone} wide={two} kind={current}
      cards={[...working, ...queued, ...done]}
      onOpen={(id, title, n, shelved) => open(id, title, 'card', n != null ? { list: n >= 2, shelf: n < 2 && !!shelved } : shelved ? { shelf: true } : {})} onResume={askResume} openOut={(o, how) => void openOut(o, how)} renderItems={storeItems} canFinder={!phone} />
  )
  const usageId = useId()
  useMe() // /api/me의 os가 오면 다시 그린다(R35 B7)
  const macs = others > 0 ? tr('easy.macsN', { n: others }) : hostName() || tr('easy.thisMac')
  const details = usage.map(u => u.pct === null ? tr('cabin.limitReached', { name: u.name })
    : u.name + ' · ' + tr(u.weekly ? 'dashboard.usage7d' : 'dashboard.usage5h', { pct: u.pct }))
  const usageLine = usage.length > 0 && <>
    <button type="button" className="easy__usage" popoverTarget={usageId} aria-describedby={usageId}>
      <span className="sr">{tr('cabin.usageDetails')}</span>
      {usage.map(u => <span key={u.name} className={u.strong ? 'easy__strong' : ''}>
        <span className="usageFull">{u.text}</span>
        <span className="usageShort">{u.name} {u.weekly && <CalendarDays size={12} aria-hidden />}{u.pct === null ? <span aria-hidden>!</span> : u.pct + '%'}</span>
        {u.pct !== null && <span className="usageTrack" aria-hidden><span style={{ width: u.pct + '%' }} /></span>}
      </span>)}
    </button>
    <div popover="auto" className="usageDetail" id={usageId}>{details.map(line => <div key={line}>{line}</div>)}</div>
  </>

  const destinations = [
    { key: 'chat', icon: <MessageCircle size={22} aria-hidden />, label: tr('easy.tab.chat') },
    { key: 'tasks', icon: <ListChecks size={22} aria-hidden />, label: tr('cabinShelf.tasks') },
    { key: 'results', icon: <Archive size={22} aria-hidden />, label: tr('cabinShelf.results') },
  ] as const
  const secondary = subpage
    ? <button type="button" className="btn btn--ghost btn--sm" onClick={() => setTab(tab)}><ChevronLeft size={16} aria-hidden />{destinations.find(d => d.key === tab)?.label}</button>
    : current === 'results'
      ? <button type="button" className="btn btn--ghost btn--sm" onClick={() => setTab('outputs')}><FileIcon size={16} aria-hidden />{tr('easy.store.outputs')}</button>
      : phone && current === 'tasks'
        ? <button type="button" className="btn btn--ghost btn--sm" onClick={() => setTab('progress')}>{tr('easy.tab.progress')}</button>
        : null
  const subheading = current === 'chats' ? tr('easy.store.chats') : current === 'outputs' ? tr('easy.store.outputs') : current === 'progress' ? tr('easy.tab.progress') : null

  if (phone) {
    // 끝난 일·진행 줄을 누르면 「대화」 탭의 그 카드로
    const goCard = (ticket: string) => {
      setTab('chat')
      requestAnimationFrame(() => document.querySelector<HTMLElement>(`.easy__card[data-card="${CSS.escape(ticket)}"]`)?.scrollIntoView({ block: 'center' }))
    }
    const todayEmpty = !review.length && !working.length && !queued.length && !done.length && !brief
    const shownReview = review.slice(0, PHONE_SHOWN.review)
    const moreWorking = Math.max(0, working.length - PHONE_SHOWN.working)
    const workMore = restLine({ more: moreWorking, queued: queued.length, done: 0 }, { more: (n) => tr('summon.moreN', { n }), queued: (n) => tr('easy.queuedN', { n }), done: () => '', sep: ' · ' })
    const nowAt = now
    const date = new Date(nowAt).toLocaleDateString(locale(), { month: 'long', day: 'numeric', weekday: 'long' })
    const timeOf = (c: EasyCardView) => { const t = Date.parse((c.state === 'done' ? c.doneAt : c.createdAt) ?? ''); return Number.isFinite(t) ? elapsed(t) : '' }
    const progRow = (c: EasyCardView) => {
      const st = cardStatus(c), sp = stepsOf(c), glow = st === 'running' && !off
      return (
        <li key={c.ticket} className="easy__prow">
          <button type="button" className="easy__prowBtn" onClick={() => goCard(c.ticket)}>
            <span className="easy__prowTitle">{c.title}</span>
            <span className="easy__workSay">{c.direct && !c.status?.lines?.length ? linesOf(c)[0].text : cardSay(c, W)}</span>
            {sp && <StepBar sp={sp} st={st} glow={glow} />}
          </button>
          <span className="easy__stub"><StatusIcon status={st} size={28} still={st === 'done' || st === 'idle'} /><span className="easy__time">{timeOf(c)}</span></span>
        </li>
      )
    }
    const tabs: { key: EasyTab; icon: ReactNode; label: string }[] = [
      { key: 'today', icon: <Sun size={22} aria-hidden />, label: tr('easy.tab.today') },
      ...destinations,
    ]
    return (
      <>
      {peekView}
      <div className="easy easy--phone" hidden={!!peek}>
        <div className="cabinTop">
          <ModeSwitch to="normal" onMode={onMode} className="easy__modeBtn" />
          {usageLine}
          {onSettings && <button type="button" className="btn btn--ghost btn--icon" onClick={onSettings} aria-label={tr('easySet.title')}><SettingsIcon size={20} aria-hidden /></button>}
        </div>
        <div className="easy__panes">
          <section className="easy__pane" id="easy-pane-today" tabIndex={-1} role="tabpanel" aria-labelledby="easy-tabname-today" hidden={tab !== 'today'}>
            <header className="easy__todayHead">
              <div className="easy__todayText">
                <p className="easy__date"><span>{date}</span>{off && <span className="easy__offMark">{tr('summon.unreachable')}</span>}</p>
                <h1 className="easy__greet">{tr(`easy.greet.${greetingOf(new Date(nowAt).getHours())}` as Key)}</h1>
              </div>
              {/* 「오늘」 머리 인사 옆 m(1.4.1 (라)): 브리핑이 없고 빈 화면(l 차장)도 아닐 때만 — 한 화면에 차장 하나 */}
              {!brief && !todayEmpty && <Chajang face="base" plate="m" size={64} className="easy__greetFace" breathe={allBusy} />}
            </header>
            {todayEmpty ? emptyOf(true) : (
              <div className="easy__todayBody">
                {review.length > 0 && (
                  <section className="easy__group easy__review" aria-label={tr('easy.toReview')}>
                    <ul className="easy__rows">
                      {shownReview.map((r) => <ReviewRow key={rowKey(r)} r={r} cardOf={cardOf} phone onAllow={allow} onChoose={choose} onOpen={(x) => open(x.sessionId, x.title)} onSheet={(x) => openSheet(x)} />)}
                    </ul>
                    {review.length > PHONE_SHOWN.review && <button type="button" className="easy__rowMore" onClick={() => openSheet(undefined, review.filter(sheetable), 0)}>{tr('easy.seeAllN', { n: review.length })}<ChevronRight size={14} aria-hidden /></button>}
                  </section>
                )}
                {working.length > 0 && (
                  <section className="easy__group" aria-label={tr('easy.group.working')}>
                    <h2 className="easy__gh"><StatusIcon status="running" size={20} still /> {tr('easy.group.working')} <span className="easy__n">{working.length}</span></h2>
                    <ul className="easy__rows">
                      {working.slice(0, PHONE_SHOWN.working).map((c) => (
                        <li key={c.ticket} className="easy__work">
                          <button type="button" className="easy__workBtn easy__workBtn--line" onClick={() => goCard(c.ticket)}>
                            <span className="easy__workTitle">{c.title}</span>
                            <span className="easy__workSay">{cardSay(c, W)}</span>
                          </button>
                        </li>
                      ))}
                    </ul>
                    {workMore && <button type="button" className="easy__rowMore" onClick={() => setTab('progress')}>{workMore}<ChevronRight size={14} aria-hidden /></button>}
                  </section>
                )}
                {!working.length && queued.length > 0 && <button type="button" className="easy__rowMore" onClick={() => setTab('progress')}>{tr('easy.queuedN', { n: queued.length })}<ChevronRight size={14} aria-hidden /></button>}
                {brief ? <BriefCard brief={brief} review={review} onClose={() => closeBrief(brief.date)} onOpen={(id) => goCard(id)} /> : done.length > 0 && (
                  <section className="easy__group" aria-label={tr('easy.finished')}>
                    <h2 className="easy__gh"><StatusIcon status="done" size={20} still /> {tr('easy.finished')} <span className="easy__n">{done.length}</span></h2>
                    <ul className="easy__rows">
                      {done.slice(0, PHONE_SHOWN.done).map((c) => (
                        <li key={c.ticket} className="easy__work"><button type="button" className="easy__doneBtn" onClick={() => goCard(c.ticket)}>{c.summary || c.title}</button></li>
                      ))}
                    </ul>
                    <button type="button" className="easy__rowMore easy__seeAll" onClick={seeAll}><Archive size={16} aria-hidden />{tr('easy.store.seeAll')}</button>
                  </section>
                )}
              </div>
            )}
          </section>
          <section className="easy__pane easy__pane--chat" id="easy-pane-chat" tabIndex={-1} role="tabpanel" aria-labelledby="easy-tabname-chat" hidden={current !== 'chat'}>
            <header className="easy__paneHead">
              <div className="cabinIdentity">
                <h1 className="easy__paneTitle">{tr('easy.name')}</h1>
                <span className="easy__macs" title={macs}>{macs}</span>
              </div>
              {liveToken && chat?.debate && !sample && <CabinDebate connection={liveToken} />}
              {historyButton}
              <button type="button" className="btn btn--ghost btn--icon easy__newIcon" onClick={askNew} disabled={newBusy} aria-label={tr('easy.newChat')} title={tr('easy.newChat')}><SquarePen size={20} aria-hidden /></button>
            </header>
            {chatLog}
          </section>
          <section className="easy__pane" id="easy-pane-progress" tabIndex={-1} role="tabpanel" aria-labelledby="easy-tabname-tasks" hidden={current !== 'progress'}>
            <header className="easy__paneHead">
              {secondary}<h1 className="easy__paneTitle">{subheading}</h1>
            </header>
            {!working.length && !queued.length && !done.length ? (
              <div className="easy__empty">
                <Chajang face={text.trim() ? 'listen' : 'base'} plate="l" size={120} />
                <h2 className="easy__emptyTitle">{tr('easy.progEmpty.title')}</h2>
                <p className="easy__emptySub">{tr('easy.progEmpty.sub')}</p>
              </div>
            ) : (
              <div className="easy__todayBody">
                {working.length > 0 && <section className="easy__group" aria-label={tr('easy.group.working')}>
                  <h2 className="easy__gh"><StatusIcon status="running" size={20} still /> {tr('easy.group.working')} <span className="easy__n">{working.length}</span></h2>
                  <ul className="easy__rows">{working.map(progRow)}</ul>
                </section>}
                {queued.length > 0 && <section className="easy__group" aria-label={tr('easy.queued')}>
                  <h2 className="easy__gh"><StatusIcon status="queued" size={20} still /> {tr('easy.queued')} <span className="easy__n">{queued.length}</span></h2>
                  <ul className="easy__rows">{queued.map(progRow)}</ul>
                </section>}
                {done.length > 0 && <section className="easy__group" aria-label={tr('easy.doneToday')}>
                  <h2 className="easy__gh">
                    <button type="button" className="easy__fold" aria-expanded={showDone} onClick={() => setShowDone((v) => !v)}>
                      <StatusIcon status="done" size={20} still /> {tr('easy.doneToday')} <span className="easy__n">{done.length}</span>
                      <ChevronDown size={16} aria-hidden className={showDone ? 'easy__foldIcon easy__foldIcon--open' : 'easy__foldIcon'} />
                    </button>
                  </h2>
                  {showDone && <ul className="easy__rows">{done.map(progRow)}</ul>}
                </section>}
              </div>
            )}
          </section>
          {inStore && <section className="easy__pane easy__pane--store" id={`easy-pane-${current}`} tabIndex={-1} role="tabpanel" aria-labelledby={`easy-tabname-${tab}`}>
            {subpage && <header className="easy__paneHead cabinSubhead">
              {secondary}
              {subheading && <h1 className="easy__paneTitle">{subheading}</h1>}
            </header>}
            {storeView(false)}
          </section>}
        </div>
        {(['tasks', 'results'] as const).map(key => current !== key && <section key={key} hidden id={`easy-pane-${key}`} role="tabpanel" aria-labelledby={`easy-tabname-${key}`} />)}
        {failLine}
        {!inStore && compose}
        <nav className="easy__tabs" role="tablist" aria-label={tr('easy.modeEasy')}>
          {tabs.map((x) => (
            <button key={x.key} type="button" role="tab" id={`easy-tab-${x.key}`} aria-controls={`easy-pane-${tab === x.key ? current : x.key}`} aria-selected={tab === x.key} className={`easy__tab${tab === x.key ? ' easy__tab--on' : ''}`} onClick={() => setTab(x.key)}>
              <span className="easy__tabIcon">{x.icon}{x.key === 'today' && review.length > 0 && <span className="easy__badge" aria-hidden>{review.length}</span>}</span>
              <span className="easy__tabName" id={`easy-tabname-${x.key}`}>{x.label}</span>{/* 패널 이름은 탭 글자만(배지 「확인할 것 N」은 탭 단추에만 읽힘, R-947) */}
              {x.key === 'today' && review.length > 0 && <span className="sr">{tr('summon.toReviewN', { n: review.length })}</span>}
            </button>
          ))}
        </nav>
      </div>
      {sheetView}
      {newAskView}
      {previewView}
      </>
    )
  }

  return (
    <>
    {peekView}
    <div className={`easy${wide ? '' : ' easy--band'}`} hidden={!!peek}>
      <header className="easy__head cabinHeader">
        <div className="cabinBrand">
          <h1 className="cabinLogo" aria-label="Railpunch" style={{ maskImage: `url("${lockupUrl}")` }} />
          <ModeSwitch to="normal" onMode={onMode} className="easy__modeBtn" />
        </div>
        <nav className="seg seg--sm easy__viewSeg" aria-label={tr('easy.store.viewLabel')}>
          {destinations.map(({ key, label }) => <button key={key} type="button" aria-current={tab === key ? 'page' : undefined} className={`seg__opt${tab === key ? ' seg__opt--on' : ''}`} onClick={() => setTab(key)}>{label}</button>)}
        </nav>
        <div className="cabinAccount">
          {usageLine}
          {onSettings && <button type="button" className="btn btn--ghost btn--sm btn--icon easy__gearW" onClick={onSettings} aria-label={tr('easySet.title')} title={tr('easySet.title')}><SettingsIcon size={18} aria-hidden /></button>}
        </div>
      </header>
      {subpage && <header className="easy__paneHead cabinSubhead">{secondary}<h2 className="easy__paneTitle">{subheading}</h2></header>}
      {inStore && failLine}
      {inStore ? <div className="easy__body easy__body--store">{storeView(wide)}</div> : <div className="easy__body">
        <section className="easy__chat" aria-label={tr('easy.chat')}>
          <header className="cabinChatTools">
            <span className="easy__macs" title={macs}>{macs}</span>
            {liveToken && chat?.debate && !sample && <CabinDebate connection={liveToken} />}
            {historyButton}
            <button type="button" className="btn btn--ghost btn--sm easy__new" onClick={askNew} disabled={newBusy}><SquarePen size={14} aria-hidden />{tr('easy.newChat')}</button>
          </header>
          {!wide && reviewList(true)}
          {chatLog}
          {failLine}
          {compose}
        </section>
        {wide && (
          <aside className="easy__side" aria-label={tr('easy.mine')}>
            <div className="cabinSideContent">
              {brief ? <BriefCard brief={brief} review={review} onClose={() => closeBrief(brief.date)} onOpen={(id, title) => open(id, title)} /> : <div className="easy__me">
                <p className="easy__headline">{headLine(counts, { one: tr('easy.head.one'), many: (n) => tr('easy.head.many', { n }), rest: (n) => tr('easy.head.rest', { n }), working: (n) => tr('easy.head.working', { n }), done: (n) => tr('easy.head.done', { n }), none: tr('easy.head.none'), sep: ' · ' })}</p>
              </div>}
              {reviewList(false)}
              {working.length > 0 && (
                <section className="easy__group" aria-label={tr('easy.group.working')}>
                  <h3 className="easy__gh"><StatusIcon status="running" size={20} still /> {tr('easy.group.working')} <span className="easy__n">{working.length}</span></h3>
                  <ul className="easy__rows">
                    {working.slice(0, WORKING_SHOWN).map((c) => (
                      <li key={c.ticket} className="easy__work">
                        <button type="button" className="easy__workBtn" onClick={() => open(c.ticket, c.title)}>
                          <span className="easy__workTitle">{c.title}</span>
                          <span className="easy__workSay">{cardSay(c, W)}</span>
                        </button>
                        <StatusIcon status={cardStatus(c)} size={24} />
                      </li>
                    ))}
                  </ul>
                </section>
              )}
              {(() => {
                const line = restLine({ more: Math.max(0, working.length - WORKING_SHOWN), queued: queued.length, done: done.length }, { more: (n) => tr('summon.moreN', { n }), queued: (n) => tr('easy.queuedN', { n }), done: (n) => tr('easy.doneTodayN', { n }), sep: ' · ' })
                return line ? <p className="easy__rest">{line}</p> : null
              })()}
              {latest && <CabinLatest now={now} o={latest} token={sideToken} open={() => void openOut(latest, 'open')} all={() => setTab('outputs')} />}
            </div>
            <div className="cabinSideSpace" ref={space}>
              {sideShown && <div className="cabinSideFace">
                <Chajang face={sideFace} plate="l" size={120} breathe={!off && sideFace === 'work'} />
                <span title={caption}>{caption}</span>
              </div>}
            </div>
          </aside>
        )}
      </div>}
    </div>
    {sheetView}
    {newAskView}
    {previewView}
    </>
  )
}

// 대화 줄을 그릴 때 함께 쓰는 것(좁은 폭 이름표·숨쉬기·결과물 열기·이어서 하는 대화 제목·저장소 원문의 멈춘 카드)
type ChatCtxT = { narrow: boolean; breathe: boolean; openOut: (o: EasyOut, how: 'open' | 'reveal') => void; canFinder: boolean; resumeTitle: (id: string) => string; live: boolean; frozen?: boolean; /** 대화 pair 줄(QR 카드, 1.4.1): 마지막 pair 줄만 살아 있고 앞 줄은 「시간이 지났습니다」 */ pair?: { liveToken: string | null; mac: boolean; paired?: boolean; last: number; seen: number }; /** 「결과를 정리하는 중」 카드 티켓(1.4.1 ③) */ wrap?: Set<string> }
const ChatCtx = createContext<ChatCtxT>({ narrow: false, breathe: false, openOut: () => {}, canFinder: false, resumeTitle: () => '', live: true })

/** 단계: 서버 칸 2~4개, 직접 하는 일은 칸을 안 주면 칸 하나 「직접」(DESIGN 「직접 하는 일」) */
const stepsOf = (c: EasyCardView) => steps(c.status) ?? (c.direct ? { names: [tr('easy.direct.step')], now: 0 } : null)
/** 카드 줄: 직접 하는 일이 일하는 중이면 「{name} · 직접 하는 중 · 1분」(이름 뒤 조사 없음) */
const ACT_KEY = { web: 'easy.act.web', read: 'easy.act.read', write: 'easy.act.write', run: 'easy.act.run', agent: 'easy.act.agent', tool: 'easy.act.tool' } as const
const ACT_WORDS = { kind: (k: string) => tr(ACT_KEY[k as keyof typeof ACT_KEY] ?? ACT_KEY.tool), todo: (done: number, total: number) => tr('easy.act.todo', { done, total }), since: (t: number) => elapsed(t) }
function linesOf(c: EasyCardView) {
  const act = actLine(c.direct ? { ...c, createdAt: undefined } : c, ACT_WORDS) // 서버 진행 줄(1.4.1.1 S1): 차장이 쓴 줄 아래 한 줄 더. 직접 카드는 위 줄에 이미 경과 시간이 있어 빼고
  if (c.direct && !c.status?.lines?.length && c.state === 'working') {
    const t = Date.parse(c.createdAt ?? '')
    const direct = [tr('easy.direct.working', { name: tr('easy.name') }), Number.isFinite(t) ? elapsed(t) : ''].filter(Boolean).join(' · ')
    return act ? [{ text: direct }, { text: act }] : [{ text: direct }]
  }
  const lines = cardLines(c, W)
  return act ? [...lines, { text: act }] : lines
}
/** 단계 막대. 일하는 중이면 지금 칸 위로 살아 있음 빛(DESIGN 「살아 있음 빛」, 확인 필요·연결 끊김은 멈춤) */
function StepBar({ sp, st, glow, wrap }: { sp: { names: string[]; now: number }; st: string; glow: boolean; /** 정리하는 중(1.4.1 ③): 칸이 모두 찬 채 마지막 칸에 빛 */ wrap?: boolean }) {
  const last = sp.names.length - 1
  if (wrap) return (
    <span className="easy__steps" role="img" aria-label={tr('easy.wrapping')}>
      {sp.names.map((_, i) => <span key={i} className={`easy__step easy__step--past${i === last && glow ? ' easy__step--live' : ''}`} />)}
    </span>
  )
  return (
    <span className="easy__steps" role="img" aria-label={tr('easy.stepOf', { total: sp.names.length, n: sp.now + 1, name: sp.names[sp.now] })}>
      {sp.names.map((_, i) => <span key={i} className={`easy__step${i < sp.now ? ' easy__step--past' : i === sp.now ? (st === 'needs' ? ' easy__step--need' : ` easy__step--now${glow ? ' easy__step--live' : ''}`) : ''}`} />)}
    </span>
  )
}
/** 점 셋(①): 하나씩 30% → 100% → 30%, 1.33초, 0.22초씩 늦게. 화면 읽기에서는 숨기고 옆 글이 이름을 맡는다 */
const Dots = ({ sm }: { sm?: boolean }) => <span className={`easy__dots${sm ? ' easy__dots--sm' : ''}`} aria-hidden><i /><i /><i /></span>
/** 쓰는 중 말풍선(1.4.1 ①): 차장 선 말풍선 꼴 안에 점 셋 + 글. 차장은 이 앞(답을 쓰는 동안 숨쉬기), 답이 오면 그 답으로 바뀐다 */
function Typing({ text, face, narrow, live }: { text: string; face: boolean; narrow: boolean; live: boolean }) {
  const charOk = useCharOk('base', 'm')
  const bubble = <p className="easy__sayBody easy__typing"><Dots /><span>{text}</span></p>
  if (face && narrow) return <div className="easy__say easy__say--narrow"><div className="easy__tag"><Chajang face="base" plate="m" size={64} className="easy__sayFace" still breathe={live} /><span className="easy__tagName">{tr('easy.name')}</span></div>{bubble}</div>
  const blank = charOk && !narrow ? <span className="easy__sayFace" aria-hidden /> : null
  return <div className="easy__say">{face ? <Chajang face="base" plate="m" size={64} className="easy__sayFace" fallback={blank} still breathe={live} /> : blank}{bubble}</div>
}
/** 검토 맡기기 칩 아이콘(시안 ScanCheck: 네 모서리 + 체크, 이 판 lucide에 없어 같은 선으로) */
const ScanCheck = () => (
  <svg aria-hidden width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"><path d="M3 7V5a2 2 0 0 1 2-2h2M17 3h2a2 2 0 0 1 2 2v2M21 17v2a2 2 0 0 1-2 2h-2M7 21H5a2 2 0 0 1-2-2v-2" /><path d="m9 12 2 2 4-4" /></svg>
)
/** 결과물 줄(차장 말 속 파일, DESIGN 「열기」): 아이콘 + 이름 + 「열기」(+ Mac 「Finder에서 보기」). 경로 글은 쓰지 않는다 */
function OutLine({ o }: { o: EasyOut }) {
  const { openOut, canFinder } = useContext(ChatCtx)
  // 주소 결과물(아티팩트·PR·배포): 종류 아이콘 + 이름 링크(새 창). 파일은 아래 「열기」·Finder
  if (o.kind !== 'file' && o.url) return (
    <li className="easy__out">
      <span className="easy__outIcon">{KIND_ICON[o.kind] ?? <LinkIcon size={16} aria-hidden />}</span>
      <a className="easy__outName easy__link" href={o.url} target="_blank" rel="noopener noreferrer">{outName(o)}</a>
    </li>
  )
  return (
    <li className="easy__out">
      <FileIcon size={16} aria-hidden className="easy__outIcon" />
      <span className="easy__outName">{outName(o)}</span>
      {outOpenable(o) && <>
        <button type="button" className="btn btn--sm easy__outOpen" onClick={() => openOut(o, 'open')} aria-label={`${tr('easy.open')} ${outName(o)}`}>{tr('easy.open')}</button>
        {canFinder && <button type="button" className="easy__more" onClick={() => openOut(o, 'reveal')}>{tr('easy.showInFinder')}</button>}
      </>}
    </li>
  )
}

/** 휴대폰 「열기」: 앱 안 미리 보기 시트(글·그림·PDF). 서버 GET /api/sessions/{id}/outputs/file?path=&as=json → {text}|{data,mime}|{binary}, 그 밖은 「Mac에서 열 수 있습니다」 */
function FilePreview({ liveToken, sid, o, onClose }: { liveToken: string | null; sid: string; o: EasyOut; onClose: () => void }) {
  const [got, setGot] = useState<FileData | null | 'fail'>(null)
  // 종류는 서버가 정한다: 그림·PDF {data,mime}(4MB), 글 {text,mime}(512KB, md·HTML·SVG 포함), 그 밖 {binary}
  useEffect(() => {
    if (!liveToken) { setGot('fail'); return }
    let live = true
    readOutput(liveToken, sid, o.path ?? '').then((g) => { if (live) setGot(g) }, () => { if (live) setGot('fail') })
    return () => { live = false }
  }, [liveToken, sid, o.path])
  useEffect(() => {
    const k = (e: globalThis.KeyboardEvent) => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); onClose() } }
    document.addEventListener('keydown', k, true)
    return () => document.removeEventListener('keydown', k, true)
  }, [onClose])
  const g = got && got !== 'fail' ? got : null
  const openPdf = (b64: string) => {
    const bytes = Uint8Array.from(atob(b64), (ch) => ch.charCodeAt(0))
    const url = URL.createObjectURL(new Blob([bytes], { type: 'application/pdf' }))
    window.open(url, '_blank', 'noopener')
    window.setTimeout(() => URL.revokeObjectURL(url), 60000)
  }
  const src = g?.data && g.mime ? `data:${g.mime};base64,${g.data}` : ''
  const body = got === null ? <p className="solo__msg" role="status">{tr('solo.loading')}</p>
    : g?.text != null ? <pre className="easy__previewText">{g.text}</pre>
    : src && g?.mime?.startsWith('image/') ? <img className="easy__previewImg" src={src} alt={outName(o)} />
    // PDF: data: 프레임은 CSP(frame-src 없음 → default-src 'self')에 막히고 iOS Safari도 잘 못 그린다 → 사람이 눌러 Blob 주소를 새 탭으로(최상위라 frame-src와 무관, 팝업 막힘도 피함)
    : g?.data && g.mime === 'application/pdf' ? <button type="button" className="btn btn--primary easy__previewPdf" onClick={() => openPdf(g.data!)}>{tr('easy.open')}</button>
    : <p className="easy__previewNone">{tr('easy.macOnly')}</p>
  return (
    <div className="easy__scrim" onMouseDown={(e) => { if (e.target === e.currentTarget) onClose() }}>
      <div className="easy__sheet easy__preview" role="dialog" aria-modal="true" aria-label={outName(o)}>
        <div className="easy__previewHead">
          <h2 className="easy__previewTitle">{outName(o)}</h2>
          <button type="button" className="btn btn--ghost btn--icon" onClick={onClose} aria-label={tr('easy.newBlocked.close')}><X size={18} aria-hidden /></button>
        </div>
        {body}
      </div>
    </div>
  )
}

const rowKey = (r: EasyReviewRow) => `${r.kind}:${r.sessionId}:${r.reqId ?? r.askId ?? ''}`

function ReviewRow({ r, phone, cardOf, onAllow, onChoose, onOpen, onSheet }: { r: EasyReviewRow; phone?: boolean; cardOf?: (t: string) => { project?: string } | undefined; onAllow: (r: EasyReviewRow, yes: boolean) => void; onChoose: (r: EasyReviewRow, i: number) => void; onOpen: (r: EasyReviewRow) => void; onSheet: (r: EasyReviewRow) => void }) {
  const act = reviewAct(r)
  const q = r.decision?.question || r.text || r.title
  let btns: ReactNode
  // 2차(ui16b): 질문의 「답하기」·넘치는 결정의 「답하기」·권한의 「더 보기」는 승인 시트, 중대 결정·폴더 믿기·훅·화면 짐작은 세션(자세히 보기)
  const asks = r.kind === 'question' || r.kind === 'ask'
  const batch = act === 'decide' ? batchItems(r.decision) : null
  const btnsRef = useRef<HTMLDivElement>(null)
  useEqualCols(btnsRef, [r.decision?.actions.length, act])
  if (r.create) btns = <button type="button" className="btn btn--sm" onClick={() => onSheet(r)}>{tr('summon.answer')}</button> // 프로젝트 고르기: 「답하기」는 대화의 카드로(openSheet가 카드로 보냄)
  else if (phone) {
    // 휴대폰(iPhone ① 오늘과 같음): 권한은 [허용] [거절] 같은 폭 44, 질문·비서 결정은 「답하기」 → 시트, 중대 결정·폴더 믿기 등은 「답하기」 → 세션(패스키·PIN 관문 그대로)
    const pa = phoneAct(r)
    btns = pa === 'allowDeny'
      ? <><button type="button" className="btn btn--primary btn--sm" onClick={() => onAllow(r, true)}>{tr('live.allow')}</button><button type="button" className="btn btn--sm" onClick={() => onAllow(r, false)}>{tr('live.deny')}</button><button type="button" className="btn btn--ghost btn--sm easy__moreBtn" onClick={() => onSheet(r)}>{tr('easy.more')}</button></>
      : <button type="button" className="btn btn--sm" onClick={() => (pa === 'sheet' ? onSheet(r) : onOpen(r))}>{tr('summon.answer')}</button>
  } else if (batch) btns = <button type="button" className="btn btn--sm" onClick={() => onSheet(r)}>{tr('summon.answer')}</button> // 묶음: 줄에서 동사로 바로 답하지 않는다(어느 일에 적용되는지 보고 답하게, DESIGN ui21)
  else if (act === 'allowDeny') btns = <><button type="button" className="btn btn--primary btn--sm" onClick={() => onAllow(r, true)}>{tr('live.allow')}</button><button type="button" className="btn btn--sm" onClick={() => onAllow(r, false)}>{tr('live.deny')}</button><button type="button" className="btn btn--ghost btn--sm easy__moreBtn" onClick={() => onSheet(r)}>{tr('easy.more')}</button></>
  else if (act === 'decide' && r.decision) {
    const { buttons, more } = decideButtons(r.decision)
    btns = <>{buttons.map((b) => <button key={b.id} type="button" className={`btn btn--sm${b.primary ? ' btn--primary' : ''}`} onClick={() => onChoose(r, b.index)}>{b.label}</button>)}{more && <button type="button" className="btn btn--sm" onClick={() => onSheet(r)}>{tr('summon.answer')}</button>}</>
  } else if (act === 'touchId') btns = <button type="button" className="btn btn--primary btn--sm" onClick={() => onOpen(r)}>{tr('summon.touchId')}</button>
  else btns = <button type="button" className="btn btn--sm" onClick={() => (asks ? onSheet(r) : onOpen(r))}>{tr('summon.answer')}</button>
  return (
    <li className="easy__ask" data-ask={r.sessionId}>
      {asks && !r.manual ? <CabinQuestion key={q} text={q} /> : <p className="easy__q">{q}</p>}
      <p className="easy__meta">{batch ? batchMeta(batch, (t) => cardOf?.(t)?.project, (n) => tr('easy.batch.tasksN', { n })) : [r.title !== q ? r.title : '', r.project].filter(Boolean).join(' · ')}</p>
      <div ref={btnsRef} className={`easy__btns${act === 'decide' && !batch ? ' easy__btns--verbs' : ''}`}>{btns}</div>
    </li>
  )
}

/** 프로젝트 고르기 카드(DESIGN 「프로젝트 고르기 카드」): 선 띠 안 머리 + 후보 줄(선택지 차례 그대로) + 서버가 붙인 새 프로젝트 줄 + 「이름 고치기」. 고르면 그 줄 오른쪽 작은 점 셋 */
function ProjectPick({ r, onAnswer }: { r: EasyReviewRow; onAnswer: (r: EasyReviewRow, choice: number, name?: string) => Promise<'exists' | 'bad' | null> }) {
  const make = r.create!
  const [editing, setEditing] = useState(false)
  const [name, setName] = useState(make.name)
  const [busy, setBusy] = useState<number | null>(null)
  const [err, setErr] = useState<'exists' | 'bad' | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)
  useEffect(() => { if (editing) inputRef.current?.focus() }, [editing])
  const go = async (i: number, nm?: string) => {
    if (busy !== null) return
    setErr(null); setBusy(i)
    const e = await onAnswer(r, i, nm)
    setBusy(null)
    if (e) setErr(e)
  }
  const nm = pickName(name)
  const base = make.dir && make.dir.includes('/') ? make.dir.slice(0, make.dir.lastIndexOf('/') + 1) : '~/dev/' // 서버 dir의 앞부분, 이름만 입력을 따라감
  return (
    <section className="easy__pick" aria-label={tr('easy.pick.head')}>
      <h3 className="easy__pickHead">{tr('easy.pick.head')}</h3>
      <ul className="easy__pickRows">
        {(r.options ?? []).map((label, i) => i !== make.choice ? (
          <li key={i}><button type="button" className="easy__pickRow" onClick={() => void go(i)} disabled={busy !== null}>
            <span className="easy__pickName">{label}</span>{busy === i ? <Dots sm /> : <ChevronRight size={16} aria-hidden className="easy__pickGo" />}
          </button></li>
        ) : (
          <li key={i} className="easy__pickNew">
            {editing ? (
              <form className="easy__pickEdit" onSubmit={(e) => { e.preventDefault(); if (nm) void go(i, nm) }}>
                <span className="easy__pickPlus" aria-hidden><FolderPlus size={18} /></span>
                <span className="easy__pickField">
                  <input ref={inputRef} className="easy__pickInput" value={name} onChange={(e) => { setName(e.target.value); setErr(null) }} onKeyDown={(e) => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); setEditing(false); setName(make.name); setErr(null) } }} aria-label={tr('easy.pick.rename')} maxLength={64} />
                  <span className="easy__pickPath">{base + nm}</span>
                </span>
                <button type="submit" className="btn btn--primary easy__pickMake" disabled={!nm || busy !== null}>{busy === i ? <Dots sm /> : tr('easy.pick.make')}</button>
              </form>
            ) : (
              <button type="button" className="easy__pickRow" onClick={() => void go(i)} disabled={busy !== null}>
                <span className="easy__pickPlus" aria-hidden><FolderPlus size={18} /></span>
                <span className="easy__pickField"><span className="easy__pickName">{label}</span><span className="easy__pickPath">{make.dir || base + make.name}</span></span>
                {busy === i ? <Dots sm /> : <ChevronRight size={16} aria-hidden className="easy__pickGo" />}
              </button>
            )}
            {!editing && <button type="button" className="easy__pickRename" onClick={() => setEditing(true)} disabled={busy !== null}><PenLine size={13} aria-hidden />{tr('easy.pick.rename')}</button>}
            {err && <p className="easy__pickErr" role="alert"><CircleAlert size={14} aria-hidden />{tr(err === 'exists' ? 'easy.pick.exists' : 'easy.pick.badName')}</p>}
          </li>
        ))}
      </ul>
    </section>
  )
}

/** 시스템 줄: restarted · start-failed · agent-switch(E4, 검토: from·to·why prefs|limit|missing|back), 모르는 code는 서버 글 */
function sysLine(it: EasyItem): string {
  if (it.code === 'restarted') return tr('easy.sys.restarted')
  if (it.code === 'start-failed') return tr('easy.sys.startFailed')
  if (it.code === 'agent-switch') {
    const from = AGENT_NAME(it.from), to = AGENT_NAME(it.to)
    const why = it.why === 'prefs' || it.why === 'limit' || it.why === 'missing' || it.why === 'back' ? tr(`easy.sys.why.${it.why}` as Key, { from }) : ''
    return [tr('easy.sys.switch', { from, to }), why].filter(Boolean).join(' · ')
  }
  return it.text ?? ''
}

/** 대화 끝 두 단추(1.4.1 ②·③(나)): 맨 아래 차장 말 바로 아래 글 시작선. 차장 자리면 m 「끝남」 표정, 아니면 72 자리를 비워 줄을 맞춘다 */
/** 위 층(1.4.1 ④-2): 추천이 있으면 머리 「이어서 해 볼 만한 것」 + 추천 칩 2~3개 + 검토 칩, 없으면 머리 없이 검토 칩 하나. 칩은 알약(모서리 16)이라 두 단추(모서리 8)와 꼴로 갈린다 */
function EndRow({ face, narrow, chips, reviewer, onChip, onReview, onMore, onFresh }: { face: boolean; narrow: boolean; chips: { text: string; label: string }[]; reviewer: 'claude' | 'codex' | ''; onChip: (text: string) => void; onReview: () => void; onMore: () => void; onFresh: () => void }) {
  const charOk = useCharOk('done', 'm')
  const blank = charOk && !narrow ? <span className="easy__sayFace" aria-hidden /> : null // 좁은 폭은 72칸 비움 없음
  const top = chips.length > 0 || !!reviewer
  return (
    <div className={`easy__end${narrow ? ' easy__end--narrow' : ''}${top ? ' easy__end--two' : ''}`}>
      {face ? <Chajang face="done" plate="m" size={64} className="easy__sayFace" fallback={blank} /> : blank}
      <div className="easy__endStack">
        <span className="sr">{tr('easy.end.sr')}</span>
        {top && (
          <div className="easy__chips" role="group" aria-label={chips.length ? tr('easy.next.head') : undefined}>
            {chips.length > 0 && <span className="easy__chipsHead" aria-hidden>{tr('easy.next.head')}</span>}
            {chips.map((c) => <button key={c.text} type="button" className="easy__chip" title={c.label !== c.text ? c.text : undefined} onClick={() => onChip(c.text)}>{c.label}</button>)}
            {reviewer && <button type="button" className="easy__chip" onClick={onReview}><ScanCheck />{tr('easy.next.review', { agent: AGENT_NAME(reviewer) })}</button>}
          </div>
        )}
        <div className="easy__endBtns">
          <button type="button" className="btn btn--sm easy__endBtn" onClick={onMore}>{tr('easy.end.more')}</button>
          <button type="button" className="btn btn--sm easy__endBtn" onClick={onFresh}>{tr('easy.end.fresh')}</button>
        </div>
      </div>
    </div>
  )
}

/** 「새 대화」 확인 한 번(1.4.1): 휴대폰은 아래 시트, Mac은 가운데 작은 창. Esc·바깥 누르기는 취소 */
function NewChatAsk({ resume, blocked, busy, onGo, onDecide, onCancel }: { resume: boolean; blocked: boolean; busy: boolean; onGo: () => void; onDecide: () => void; onCancel: () => void }) {
  const go = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    const was = document.activeElement as HTMLElement | null
    go.current?.focus()
    return () => { if (was?.isConnected) was.focus() }
  }, [])
  useEffect(() => { go.current?.focus() }, [blocked]) // 409로 내용이 바뀌면 새 주 단추로
  useEffect(() => {
    const k = (e: globalThis.KeyboardEvent) => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); onCancel() } }
    document.addEventListener('keydown', k, true)
    return () => document.removeEventListener('keydown', k, true)
  }, [onCancel])
  return (
    <div className="easy__scrim" onMouseDown={(e) => { if (e.target === e.currentTarget) onCancel() }}>
      <div className="easy__sheet easy__newAsk" role="alertdialog" aria-modal="true" aria-labelledby="easy-new-q" aria-describedby="easy-new-d">
        <h2 id="easy-new-q" className="easy__newAskQ">{tr(blocked ? 'easy.newBlocked.title' : resume ? 'easy.store.resume' : 'easy.newAsk.title')}</h2>
        <p id="easy-new-d" className="easy__newAskD">{blocked ? tr(resume ? 'easy.newBlocked.resumeBody' : 'easy.newBlocked.body', { name: tr('easy.name') }) : tr('easy.newAsk.body')}</p>
        <div className="easy__newAskBtns">
          {blocked
            ? <><button ref={go} type="button" className="btn btn--primary" onClick={onDecide}>{tr('easy.newBlocked.show')}</button>
              <button type="button" className="btn" onClick={onCancel}>{tr('easy.newBlocked.close')}</button></>
            : <><button ref={go} type="button" className="btn btn--primary" onClick={onGo} disabled={busy}>{tr(resume ? 'easy.store.resume' : 'easy.newChat')}</button>
              <button type="button" className="btn" onClick={onCancel}>{tr('easy.newAsk.cancel')}</button></>}
        </div>
      </div>
    </div>
  )
}

function ChatItem({ it, chat, face, still, noFace, onOpen }: { it: EasyItem; chat: EasyChat; face: boolean; still?: boolean; /** 저장소 원문: 차장 칸을 접음 */ noFace?: boolean; onOpen: (id: string, title: string) => void }) {
  const charOk = useCharOk('base', 'm')
  const x = useContext(ChatCtx)
  if (it.role === 'user') return <div className="easy__me-say"><p className="easy__bubble">{it.text}</p></div>
  // 차장(m 72×64, 1.4.1 안 1)은 맨 아래 비서 말에만, 지난 말은 72 자리를 비워 글 줄을 맞춘다(DESIGN ui29). 그림을 못 읽는 판이면 모든 비서 말의 자리를 접는다(「그림이 없을 때」)
  // 좁은 폭(360 미만, DESIGN-live2): 맨 아래 말의 차장은 말 위 이름표(차장 64 + 「{name}」), 지난 말의 72칸 비움은 없앰
  const blank = charOk && !noFace && !x.narrow ? <span className="easy__sayFace" aria-hidden /> : null
  if (it.role === 'assistant') {
    // 파일과 주소 결과물 모두(결함 ②: url 종류를 버렸음). 말 글에 이미 링크로 있는 주소는 줄을 겹쳐 두지 않는다
    const inText = new Set(linkParts(it.text ?? '').flatMap((q) => (q.url ? [q.url] : [])))
    const outs = (it.outputs ?? []).filter((o) => (o.kind === 'file' && o.path) || (o.kind !== 'file' && o.url && !inText.has(o.url)))
    const text = <div className="easy__sayBody"><p className="easy__sayText">{rich(it.text ?? '')}</p>{outs.length > 0 && <ul className="easy__outs">{outs.map((o, i) => <OutLine key={i} o={o} />)}</ul>}</div>
    if (face && x.narrow) return (
      <div className="easy__say easy__say--narrow">
        <div className="easy__tag"><Chajang face="base" plate="m" size={64} className="easy__sayFace" still={still} breathe={x.breathe} /><span className="easy__tagName">{tr('easy.name')}</span></div>
        {text}
      </div>
    )
    return <div className="easy__say">{face ? <Chajang face="base" plate="m" size={64} className="easy__sayFace" fallback={blank} still={still} breathe={x.breathe} /> : blank}{text}</div>
  }
  // 새 대화 첫 인사(1.4.1 (가)): 경계 줄 자리. 차장은 아직 말이 없을 때만(말이 오면 맨 아래 말로 옮겨 감). 이어서 하기면 둘째 줄이 「「{대화 제목}」에서 이어 갑니다.」
  if (isNewChat(it)) {
    const from = it.code === 'resume' && it.chat ? x.resumeTitle(it.chat) : ''
    return (
      <div className="easy__fresh">
        {face && <Chajang face="base" plate="l" size={120} breathe={x.breathe} />}
        <div className="easy__freshText"><p className="easy__freshTitle">{tr(it.code === 'resume' ? 'easy.fresh.resumed' : 'easy.fresh.title')}</p><p className="easy__freshSub">{from ? tr('easy.store.resumedFrom', { title: from }) : tr('easy.fresh.sub')}</p></div>
      </div>
    )
  }
  // 차장이 띄운 휴대폰 연결(code pair): 그 자리에 QR 카드. 휴대폰 화면이면 이미 연결된 기기라 카드 대신 한 줄
  if (it.role === 'system' && it.code === 'pair') {
    const p = x.pair
    if (!p?.liveToken || x.frozen) return null
    return p.mac ? <EasyPairCard liveToken={p.liveToken} paired={p.paired} stale={it.seq !== p.last || it.seq <= p.seen} /> : <p className="easy__sys">{tr('easyPair.already')}</p>
  }
  if (it.role === 'system') { const t = sysLine(it); return t ? <p className="easy__sys">{t}</p> : null } // 모르는 code에 글도 없으면 빈 줄을 그리지 않는다
  if (it.role === 'card') {
    const c = it.ticket ? chat.cards[it.ticket] : undefined
    return c ? <Card c={c} onOpen={onOpen} frozen={x.frozen} live={x.live} wrap={!!x.wrap?.has(c.ticket)} /> : null
  }
  if (it.role === 'review') {
    const d = it.decide ? chat.decisions?.[it.decide] : undefined
    if (!d) return null
    const chose = d.choice ? d.actions.find((a) => a.id === d.choice)?.label : ''
    return (
      <div className="easy__decided">
        <p className="easy__decidedQ">{d.question}</p>
        {chose ? <p className="easy__decidedA"><Check size={14} aria-hidden /> {chose}</p> : d.state === 'open' ? <p className="easy__decidedA easy__decidedA--wait">{tr('easy.waitingAnswer')}</p> : null}
      </div>
    )
  }
  return null
}

function Card({ c, onOpen, frozen, live = true, wrap }: { c: EasyCardView; onOpen: (id: string, title: string) => void; /** 저장소 원문: 움직이지 않음 */ frozen?: boolean; live?: boolean; /** 결과를 정리하는 중(1.4.1 ③): 아직 끝나지 않은 것처럼 끝 칸에 빛 + 차장 줄 */ wrap?: boolean }) {
  const st = cardStatus(c)
  const sp0 = stepsOf(c)
  // 정리하는 중(1.4.1 ③): 끝 줄 단계 이름 자리는 「정리」(마지막 이름 자리, 굵게)
  const sp = wrap && sp0 ? { names: [...sp0.names.slice(0, -1), tr('easy.step.wrap')], now: sp0.names.length - 1 } : sp0
  const lines = wrap ? [...linesOf(c), { text: tr('easy.wrapLine', { name: tr('easy.name') }) }] : linesOf(c)
  const glow = !frozen && live && (st === 'running' || !!wrap) && !!sp // 상태 아이콘도 일하는 중엔 돎(12/13 밤 사용자 결정, 전 「한 자리에 하나」로 정지)
  return (
    <article className="easy__card" aria-label={c.title} data-card={c.ticket}>
      <div className="easy__cardHead">
        <h3 className="easy__cardTitle">{c.title}</h3>
        <StatusIcon status={st} size={32} still={st === 'done' || st === 'idle' || !!frozen} />
      </div>
      <ul className="easy__cardLines">
        {lines.map((l, i) => (
          <li key={i} className={l.done ? 'easy__line easy__line--done' : 'easy__line'}>
            {l.done ? <Check size={16} aria-hidden className="easy__lineIcon" /> : wrap && i === lines.length - 1 ? <Dots sm /> : <span className="easy__dot" aria-hidden />}
            <span>{l.agent ? <><strong>{AGENT_NAME(l.agent) || l.agent}</strong> · </> : null}{l.text}</span>
          </li>
        ))}
      </ul>
      {sp && <StepBar sp={sp} st={st} glow={glow} wrap={wrap} />}
      <div className="easy__cardFoot">
        {sp && <span className="easy__stepNames" aria-hidden>{sp.names.map((n, i) => <span key={i}>{i > 0 && ' → '}<span className={i === sp.now ? 'easy__stepName--now' : ''}>{n}</span></span>)}</span>}
        {/* 직접 하는 일은 맡긴 작업 세션이 없으므로 비서 세션(session)으로 */}
        <button type="button" className="easy__more" onClick={() => onOpen(c.direct && c.session ? c.session : c.ticket, c.title)}>{tr('easy.details')}</button>
      </div>
    </article>
  )
}
