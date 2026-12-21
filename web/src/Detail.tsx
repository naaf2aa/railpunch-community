import { ContextBar } from './Usage'
import { useEffect, useRef, useState, type KeyboardEvent, type CSSProperties } from 'react'
import { remoteInfo } from './remote/registry'
import { HooksBand } from './HooksNote'
import { clearSubSent, onSubSent, subLineN, subOnlyN, subSent } from './subOnly.ts'
import { AlertTriangle, AppWindow, GitFork, Globe, ShieldOff, ChevronLeft, Clock, Code2, Copy, CornerDownLeft, ExternalLink, FileText, FoldVertical, FolderOpen, GitPullRequest, Info, Layers, Loader2, Maximize2, Pencil, Rocket, Rows2, UnfoldVertical, X, ArrowUpToLine, PanelBottomClose } from 'lucide-react'
import { openSessionWindow } from './appBridge'
import { TagEditor } from './TagPicker'
import { ActionMenu, type MenuItem } from './ActionMenu'
import { StatusIcon } from './StatusIcon'
import { DecideCard, DecideEnd } from './gate/DecideCard'
import { InputHeld } from './gate/InputHeld'
import { openRemote } from './remote/useRemoteOpen'
import { MacChip, MacBand } from './MacChip'
import { fileKind, groupOutputs, outputLabel, outputsOf, type Output } from './outputs'
import { RpIcon } from './RpIcon'
import { addProject, clock, elapsed, isShell, permissionLabel, project, shortId, type TagInfo, type Ticket } from './model'
import { AgentText, dispatchLine, Line, routeText, SessionTags, TierTag, tierLine } from './Ticket'
import { agentName, statusLabel } from './cardText'
import { StopBar } from './Stopped'
import { RecoverBar } from './Recover'
import { LiveTerminal, type TermCtl, type TermPoint } from './Terminal'
import { FullMenu } from './FullMenu'
import { CopySheet } from './CopySheet'
import { api, ApiError, RTC, ticketTitle } from './live'
import { chromeTag } from './chromeRules.ts'
import { PendFrom, PendingStack, PendText, useKeyboardOpen, type PendItem } from './PendingStack'
import { bulkOrder, sendInOrder } from './bulkSend'
import { fromPeer } from './peerSend'
import { AskCard, type AskResult } from './AskCard'
import { holdAnswer, type AskBody } from './askRules'
import { narrow, openInbox } from './inboxRoute'
import { Life } from './Life'
import { PlanCard } from './PlanCard'
import { NeedBand } from './NeedBand'
import { HeadStateName } from './StateName'
import { Changes, Files } from './Ide'
import { relIn } from './termLinks'
import { t as tr } from './i18n/core'
import { pendGate, pendGateHintKey, sendErrView } from './pendGate'
import { mtr } from './macName'
import { paneFor, saveLastView, type Pane } from './lastView'
import { Marquee } from './Marquee'
import { SubagentMenu, subagentsLabel } from './Subagents'
import { isImeEnter } from './imeSafe'
import { stateUnknown } from './reuseTicket'
import { isMark } from './marks'
import { SE_END, endShowsReconnect } from './remote/rules'

const NEED_LABEL = { permission: tr('detail.permissionRequest'), dispatch: tr('detail.dispatcherQuestion'), dispatchConfirm: tr('detail.dispatcherConfirm'), question: tr('detail.agentQuestion'), trust: tr('detail.folderCheck'), hooks: tr('detail.codexHookCheck'), decide: tr('gate.decideHead') } as const

/** 칸 가득 채우기 단축키 표시(W64, App의 키 처리와 같은 조합) */
/** ⑧ Secure Enclave 키로 접속하지 못한 이유(endReason) → 문구. 이때는 [다시 접속]을 두지 않는다(먼저 Mac에서 고쳐야 함) */
/** 점프 홉이 대상으로 잇기를 거절(①): 점프 이름을 알면 넣고, 모르면 「점프 원격지」(검토, 휴대폰에서도 어디서 고칠지 보이게) */
const jumpDeniedText = (rid?: string | null) => { const j = remoteInfo(remoteInfo(rid)?.jump); return j ? tr('remote.endJumpDeniedNamed', { name: j.name }) : tr('remote.endJumpDenied') }

export const FILL_KEY = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘⇧↩' : 'Ctrl+Shift+Enter'

/** 이어 보내기 줄을 둘지: 휴대폰·태블릿(좁은 화면·손가락)만. 데스크톱(본 화면·나눠 보기·단독 창)은 터미널에 바로 친다(12/7 사용자 결정).
 *  이 줄에만 있던 길은 없다(POST /input과 같은 일을 터미널 직접 입력이 한다). 파일 칸 「이 파일로 묻기」는 따로 남는다 */
const FOLLOW_BAR = typeof window !== 'undefined' && window.matchMedia('(max-width: 760px), (pointer: coarse)').matches

export function Detail({ ticket: t, liveToken, onExited, onRemoved, onOpened, onRenamed, onAnswer, onFollowUp, onBack, onRunPlan, solo = false, keepView = true, onSplit, splitOn = false, onToMain, allTags = null, onTags, onFill, filled = false, ask = null, onToast, onDropOutput, focusTerm, onAsk, point, focusAskText, permMoreN }: {
  /** 세션 질문에 답하기(railpunch_ask). App이 API·오류·예시 모드를 맡는다 */
  onAsk?: (t: Ticket, askId: string, body: AskBody) => Promise<AskResult>
  /** 목록 「답하기」로 왔을 때 자유 답 칸 초점 */
  focusAskText?: number
  /** 목록·대시보드 권한 「더 보기」로 왔을 때(바뀔 때마다) 띠의 더 보기를 펼친다 */
  permMoreN?: number
  /** 카드를 눌러 연 차례(1.2.0 「누르면 바로 입력」): 바뀌면 데스크톱에서 터미널에 초점. 휴대폰·키보드 이동은 주지 않는다 */
  focusTerm?: number
  /** 세션 가리키기(1.4.1): 터미널 글 속 세션 번호 링크(App이 목록·메뉴를 맡음). 없으면 링크 없음 */
  point?: TermPoint
  /** 산출물을 목록에서 뺐을 때 티켓에서도 바로 지운다(W80). 서버 목록은 다음 동기화로 따라온다 */
  onDropOutput?: (t: Ticket, o: Output) => void
  ticket: Ticket
  /** 앱 토스트(휴대폰에서 Mac에서 열었음 알림, W80). 없으면(단독 창) 머리줄 아래 한 줄 */
  onToast?: (msg: string) => void
  onRenamed: (id: string, title: string, request: string) => void
  liveToken: string | null
  onExited: (id: string) => void
  onRemoved: (id: string) => void
  onOpened: (sessionId: string) => void
  onAnswer: (t: Ticket, optionId: string) => void
  onFollowUp: (t: Ticket, text: string) => void
  onBack: () => void
  onRunPlan?: (r: { prompt: string; agent: 'claude' | 'codex'; project: string }) => void
  /** 세션 하나만 보는 새 창(W61, ?session=): 뒤로 가기·새 창 버튼 없음, 본 창의 마지막 화면 기억을 건드리지 않음 */
  solo?: boolean
  /** 마지막 화면 기억에 남길지(나눠 보기의 아래 칸은 남기지 않음, W63) */
  keepView?: boolean
  /** 위아래 나눠 보기 켜고 끄기(W63, 데스크톱만) */
  onSplit?: () => void
  /** 나눠 보기 아래 칸일 때(W89): 이 세션을 위(메인) 칸으로, 원래 메인은 아래로. 있으면 나누기 단추 대신 「메인으로」·「아래 칸 닫기」 */
  onToMain?: () => void
  splitOn?: boolean
  /** 세션 태그(W62): (i) 패널 안에서 붙이고 뗀다 */
  allTags?: TagInfo[] | null
  onTags?: (t: Ticket, next: string[]) => Promise<void>
  /** 나눠 보기에서 이 칸 가득 채우기·원래대로(W64) */
  onFill?: () => void
  filled?: boolean
  /** 목록 오른쪽 클릭 메뉴에서 온 요청(W65): 정보 보기·이름 바꾸기·보관·지우기. n이 바뀔 때마다 한 번 */
  ask?: { act: 'info' | 'rename' | 'archive' | 'trash'; n: number } | null
}) {
  const [draft, setDraft] = useState('')
  // 상세 탭은 새로 고침 뒤에도 같은 티켓이면 되살린다(lastView.ts)
  const [pane, setPane] = useState<Pane>(() => paneFor(t.id))
  // 지금 보이는 티켓과 탭을 한 쌍으로 기억한다(티켓을 바꿔도 탭은 그대로 보이므로 그 상태 그대로)
  useEffect(() => { if (!solo && keepView) saveLastView({ pane, paneFor: t.id }) }, [pane, t.id, solo, keepView])
  const [editing, setEditing] = useState(false)
  // 세션 메시지 보내기가 막힌 이유(예: 409 입력창에 글이 남음). 서버 안내 문구를 그 카드 아래 그대로 보여 준다
  // 12/5 사용자 「보내기가 안 눌러짐」: 409(치던 글)를 못 알아챔 → 누르는 동안 「보내는 중」, 거절은 단추 바로 아래 아이콘과 함께
  // 화면 안으로 끌어오고 사라지지 않게. typing이면 「입력창으로」(초점만 옮김, 사용자 글은 절대 지우지 않음)
  const [pendErr, setPendErr] = useState<Record<string, { text: string; typing: boolean }>>({})
  const [pendBusy, setPendBusy] = useState<string | null>(null)
  const humanQ = (t.pending ?? []).filter((m) => m.human) // 사람이 줄 세운 입력. 보내기 목록과 따로
  // 서브에이전트만 일하는 세션에 보낸 뒤 안내 줄(subOnly.ts): 보낸 표시 + 도는 서브에이전트 수, 0이 되면 표시를 지운다
  const [, bumpSub] = useState(0)
  useEffect(() => onSubSent(() => bumpSub((n) => n + 1)), [])
  const subN = subLineN(subSent(t), t)
  useEffect(() => { if (subSent(t) && subN === 0) clearSubSent(t) }, [t, subN])
  /** 한 건 보내기·버리기. 실패는 그 카드 아래 오류 상자에 남기고 다시 던진다(모두 보내기가 멈출 수 있게) */
  const tNow = useRef(t) // 거절이 돌아온 때의 세션 상태(누른 때가 아니라)
  tNow.current = t
  const pendDo = (id: string, send: boolean, before?: () => Promise<unknown>) => {
    setPendBusy(id)
    return (before ? before() : Promise.resolve()).then(() => api.deliver(liveToken!, t.liveId!, id, send))
      .then(() => setPendErr((e) => { const n = { ...e }; delete n[id]; return n }))
      .catch((e: Error) => {
        if (!(e instanceof ApiError && e.status === 404)) { // 이미 처리된 건은 상자 없이(모두 보내기는 건너뜀)
          // 409 waiting은 그때 세션 상태로 다시 말한다(권한 창이 아닌 보류도 waiting으로 옴, pendGate.ts)
          const v = e instanceof ApiError ? sendErrView(e, tNow.current) : { key: null, text: e.message, typing: false }
          setPendErr((x) => ({ ...x, [id]: { text: v.key ? tr(v.key) : v.text, typing: v.typing } }))
          requestAnimationFrame(() => document.getElementById(`pend-err-${id}`)?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }))
        }
        throw e
      })
      .finally(() => setPendBusy(null))
  }
  const pendSend = (id: string, send: boolean, before?: () => Promise<unknown>) => { void pendDo(id, send, before).catch(() => {}) }
  // 모두 보내기(bulkSend.ts): 보내기 전 확인 건을 받은 순서대로 하나씩. 실패하면 멈추고 묶음 아래에 남은 건수를 둔다
  // Detail은 세션을 옮겨도 그대로 남으므로(App detailFor에 key 없음) 진행·멈춤은 시작한 세션(tid)에만 보인다(검토 nit)
  const [bulkAll, setBulk] = useState<{ tid: string; done: number; n: number } | null>(null)
  const [bulkStopAll, setBulkStop] = useState<{ tid: string; id: string; left: number } | null>(null)
  const bulk = bulkAll && bulkAll.tid === t.id ? bulkAll : null
  const bulkStop = bulkStopAll && bulkStopAll.tid === t.id ? bulkStopAll : null
  const sendAll = (items: PendItem[]) => {
    if (bulkAll) return
    const tid = t.id
    const ids = bulkOrder(items).map((m) => m.id)
    setBulkStop(null)
    setBulk({ tid, done: 0, n: ids.length })
    void sendInOrder(ids, (id) => pendDo(id, true), (e) => e instanceof ApiError && e.status === 404, (done, n) => setBulk({ tid, done, n }))
      .then((r) => { setBulk(null); if (r.failedId) setBulkStop({ tid, id: r.failedId, left: r.left }) })
  }
  const focusInput = () => {
    // 터미널에만 초점(아래 「세션에 보낼 말」 칸이 아니다, W29). 글은 건드리지 않는다
    if (pane !== 'term') setPane('term')
    requestAnimationFrame(() => {
      ctl.current?.focus()
      document.querySelector('.detail .xterm')?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
    })
  }
  // 미리 안내: 치던 글·권한 창·질문·확인 화면은 지금 세션 상태로만, 메시지 reason은 「앞서 미뤄짐」으로만(pendGate.ts, 검토)
  const pendHint = (m: PendItem) => { const k = pendGateHintKey(pendGate(t, m)); return k ? tr(k) : null }
  const pendErrBox = (m: PendItem) => pendErr[m.id] ? (
        <div key={m.id} className="pend__err" id={`pend-err-${m.id}`} role="alert">
          <AlertTriangle size={15} aria-hidden className="pend__errIcon" />
          <span className="pend__errText">{pendErr[m.id].text}</span>
          {pendErr[m.id].typing && <button type="button" className="btn btn--sm pend__errBtn" onClick={focusInput}>{tr('detail.toInput')}</button>}
        </div>
  ) : null
  const kbOpen = useKeyboardOpen() // 휴대폰 자판이 열리면 세션 머리를 숨겨 터미널 자리를 늘린다(W31 ③)
  const [want, setWant] = useState<string | undefined>()
  const [info, setInfo] = useState(() => localStorage.getItem('hatch.info') === '1')
  const toggleInfo = () => setInfo((v) => {
    localStorage.setItem('hatch.info', v ? '0' : '1')
    return !v
  })
  // 전체화면: 터미널만 화면 가득. 떠 있는 버튼으로 메뉴(전체화면 끝·방향키·이어 보내기)를 연다.
  const [full, setFull] = useState(false)
  const [typing, setTyping] = useState(false) // 전체화면에서 이어 보내기 입력칸이 떠 있음
  const ctl = useRef<TermCtl | null>(null)
  // 누르면 바로 입력(1.2.0, 데스크톱만): 카드를 눌러 열거나 따로 창(solo)을 열면 터미널에 초점을 준다.
  // 휴대폰(좁은 화면·터치)은 키보드를 띄우지 않게 그대로. 답 카드(선택지 있는 권한·질문)가 떠 있으면 그 카드가 먼저라 주지 않는다.
  // 터미널은 세션이 바뀌면 새로 붙으므로 ctl이 생길 때까지 몇 프레임 기다린다
  useEffect(() => {
    if (focusTerm === undefined && !solo) return
    if (narrow() || matchMedia('(pointer: coarse)').matches) return
    if (t.need && t.need.options.length > 0) return
    let n = 0, h = 0
    const go = () => { if (ctl.current) { ctl.current.focus(); return } if (++n < 30) h = requestAnimationFrame(go) }
    h = requestAnimationFrame(go)
    return () => cancelAnimationFrame(h)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focusTerm, solo ? t.id : ''])
  const [copyText, setCopyText] = useState<string | null>(null) // 셸 글 복사 창(휴대폰)
  const openCopy = () => setCopyText(ctl.current?.text() ?? '')
  const followRef = useRef<HTMLTextAreaElement>(null)
  const native = useRef(false) // 브라우저 전체화면(Android·Mac)도 켰는지. 아이폰 Safari는 안 돼서 화면 안에서만 채운다.
  const enterFull = () => {
    setFull(true)
    const el = document.documentElement
    if (el.requestFullscreen && !document.fullscreenElement) el.requestFullscreen().then(() => { native.current = true }).catch(() => {})
  }
  const exitFull = () => {
    setFull(false)
    setTyping(false)
    if (native.current && document.fullscreenElement) void document.exitFullscreen().catch(() => {})
    native.current = false
  }
  useEffect(() => {
    const onChange = () => { if (native.current && !document.fullscreenElement) { native.current = false; setFull(false); setTyping(false) } }
    document.addEventListener('fullscreenchange', onChange)
    return () => document.removeEventListener('fullscreenchange', onChange)
  }, [])
  // 아이폰은 자판이 뜨면 화면 아래를 덮는다. 전체화면은 고정 배치라 스크롤로 비켜 주지 못하니
  // 상자를 '보이는 영역'(visualViewport: 자판을 뺀 부분)에 맞춘다. 그래야 쉘 입력 줄·이어 보내기 칸이 자판 위에 보인다.
  const [box, setBox] = useState<{ top: number; height: number } | null>(null)
  useEffect(() => {
    const vv = window.visualViewport
    if (!full || !vv) { setBox(null); return }
    const fit = () => setBox({ top: vv.offsetTop, height: vv.height })
    fit()
    vv.addEventListener('resize', fit)
    vv.addEventListener('scroll', fit)
    return () => { vv.removeEventListener('resize', fit); vv.removeEventListener('scroll', fit) }
  }, [full])
  useEffect(() => { if (!t.liveId || pane !== 'term') exitFull() }, [t.liveId, pane]) // eslint-disable-line react-hooks/exhaustive-deps
  // 다른 Mac 세션(여러 Mac): 목록이 끊김(t.mac.off)이거나 다리가 끊김을 알리면 입력·이름 바꾸기·끝내기·보관·지우기를 끈다(DESIGN 「여러 Mac」)
  const [linkOff, setLinkOff] = useState(false)
  useEffect(() => setLinkOff(false), [t.id])
  const macOff = !!t.mac && (!!t.mac.off || linkOff)
  // 복구로 같은 id가 되살아나면(done → 살아 있음) 죽은 소켓을 버리고 터미널을 다시 잇는다
  const [termGen, setTermGen] = useState(0)
  const prevDone = useRef({ id: t.liveId, done: t.status === 'done' })
  useEffect(() => {
    const was = prevDone.current
    const done = t.status === 'done'
    if (was.id === t.liveId && was.done && !done) setTermGen((n) => n + 1)
    prevDone.current = { id: t.liveId, done }
  }, [t.liveId, t.status])
  const canRename = !!liveToken && !!t.liveId && !macOff
  // 산출물(W66→W68): 머리줄 맨 끝 「아티팩트 N」 알약을 누르면 드롭다운 메뉴. 세션을 바꾸면 닫힌다
  const [artsMenu, setArtsMenu] = useState<{ x: number; y: number } | null>(null)
  const artsBtn = useRef<HTMLButtonElement>(null)
  const [fileMenu, setFileMenu] = useState<{ o: Output; x: number; y: number; blocked?: boolean; note?: string } | null>(null)
  const [outNote, setOutNote] = useState('')
  const [subsMenu, setSubsMenu] = useState<{ x: number; y: number } | null>(null) // 서브에이전트 목록(W82)
  useEffect(() => { if (!outNote) return; const h = setTimeout(() => setOutNote(''), 5000); return () => clearTimeout(h) }, [outNote])
  const artsClosed = useRef(0) // 열린 메뉴를 단추로 닫을 때: 바깥 누르기로 먼저 닫히고 click이 다시 여는 것을 막는다
  useEffect(() => { setArtsMenu(null) }, [t.id])
  const outs = outputsOf(t) // 산출물(W69): outputs, 없으면 옛 artifacts
  // 산출물 실제 확인(W80, 사용자 12/7): 드롭다운은 지금 목록으로 바로 열고, 동시에 서버에 파일이 있는지 묻는다.
  // 같은 세션은 10초 안에 다시 묻지 않는다. 없는 파일은 흐림 + 「없음」 + 「목록에서 빼기」, N은 있는 것 개수
  // blocked: 서버가 열기를 허용하지 않는 위치(민감 폴더 등). 「없음」이 아니라 그대로 보이고, 열기만 흐림
  const [gone, setGone] = useState<{ sid: string; paths: Set<string>; blocked: Set<string> } | null>(null)
  const [checking, setChecking] = useState(false)
  const lastCheck = useRef<{ sid: string; at: number } | null>(null)
  const missing = gone && gone.sid === t.liveId ? gone.paths : null
  const barred = gone && gone.sid === t.liveId ? gone.blocked : null
  const checkOuts = () => {
    const sid = t.liveId
    if (!liveToken || !sid || !outs.some((o) => o.kind === 'file')) return
    if (lastCheck.current?.sid === sid && Date.now() - lastCheck.current.at < 10_000) return
    lastCheck.current = { sid, at: Date.now() }
    setChecking(true)
    api.checkOutputs(liveToken, sid)
      .then((r) => setGone({ sid, paths: new Set(r?.missing ?? []), blocked: new Set(r?.blocked ?? []) }))
      .catch(() => { lastCheck.current = null }) // 확인 못 하면 지금 목록 그대로(서버 S50 전 포함)
      .finally(() => setChecking(false))
  }
  const removeOut = (o: Output) => {
    if (!liveToken || !t.liveId) return
    void api.removeOutput(liveToken, t.liveId, o.kind === 'file' ? { kind: o.kind, path: o.path } : { kind: o.kind, url: o.url })
      .then(() => onDropOutput?.(t, o))
      .catch((e) => setOutNote((e as Error).message))
  }
  const nArts = outs.filter((o) => !(o.kind === 'file' && o.path && missing?.has(o.path))).length
  const [lifeAsk, setLifeAsk] = useState<{ mode: 'archive' | 'trash'; n: number } | null>(null)
  useEffect(() => {
    if (!ask) return
    if (ask.act === 'info') { setInfo(true); localStorage.setItem('hatch.info', '1') }
    else if (ask.act === 'rename') { if (canRename) setEditing(true) }
    else setLifeAsk({ mode: ask.act, n: ask.n })
  }, [ask?.n]) // eslint-disable-line react-hooks/exhaustive-deps
  const rename = async (v: string) => {
    setEditing(false)
    const title = v.trim()
    if (!liveToken || !t.liveId || title === t.text) return
    try {
      const r = await api.rename(liveToken, t.liveId, title)
      const shown = ticketTitle({ handoffFrom: t.handoffFrom, handoffReq: t.handoffReq, text: r.title, request: r.request })
      onRenamed(t.id, shown.text, shown.request ?? r.request)
    } catch (e) { alert((e as Error).message) }
  }
  const p = project(t.projectId)
  const setAuto = async (on: boolean) => {
    if (!liveToken || !p) return
    try {
      await api.autoSend(liveToken, p.id, on)
      addProject({ ...p, autoSend: on }) // 화면의 프로젝트 목록도 바로 바꾼다
    } catch (e) { alert((e as Error).message) }
  }
  const decideWait = t.need?.kind === 'decide'
  const canFollow = t.status !== 'dispatching' && t.projectId !== null && !macOff && !decideWait // 중대 결정 대기 중에는 글을 넣지 않는다(DESIGN, Esc·Ctrl-C만)

  const send = () => {
    const v = draft.trim()
    if (!v) return
    onFollowUp(t, v)
    setDraft('')
    if (full) followRef.current?.blur() // 전체화면에서는 보내면 입력칸을 내린다
  }
  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === 'Enter' && !e.shiftKey && !isImeEnter(e)) {
      e.preventDefault()
      send()
    }
  }

  return (
    <section className={`detail${solo ? ' detail--solo' : ''}${full ? ' detail--full' : ''}${full && typing ? ' detail--typing' : ''}${kbOpen ? ' detail--kb' : ''}`} aria-label={tr('detail.progress', { id: t.id })}
      style={full && box ? { top: box.top, height: box.height, bottom: 'auto' } : undefined}
      onScroll={full ? (e) => { e.currentTarget.scrollTop = 0 } : undefined}>
      <div className="detail__head mq-host">
        <button className="btn btn--ghost detail__back" onClick={onBack} aria-label={tr('detail.backToTickets')}>
          <ChevronLeft size={18} aria-hidden /> {tr('detail.tickets')}
        </button>
        <span className="detail__no" style={isMark(t.mark) ? ({ '--mark-ink': `var(--mark-${t.mark}-ink)` } as CSSProperties) : undefined}><Line projectId={t.projectId} size="s" remote={t.remote} /><AgentText agent={t.agent} className="detail__agent" />{t.mac && <MacChip mac={t.mac} no={shortId(t.taskLife?.ticket ?? t.id)} />}<span className="detail__num">{shortId(t.taskLife?.ticket ?? t.id)}{t.taskLife?.generation && ` · G${t.taskLife.generation}`}</span><SessionTags t={t} full /><TierTag t={t} />{chromeTag(t, liveToken === RTC) && <span className="tk__tag detail__chrome" title={tr('chrome.tagTip')} aria-label={tr('chrome.tagTip')}><Globe size={12} aria-hidden />Chrome</span>}</span>
        {/* 이름 묶음(W58): 이름 → 이름 바꾸기 → (i). 이름이 길면 이름만 줄이고 (i)는 늘 보인다(휴대폰에서 (i)가 넘쳐 줄바꿈되던 것) */}
        <div className="detail__name">
        {editing ? (
          <input className="detail__title-in" autoFocus defaultValue={t.text} maxLength={80} aria-label={tr('detail.ticketName')}
            onKeyDown={(e) => { if (e.key === 'Enter' && !isImeEnter(e)) void rename(e.currentTarget.value); if (e.key === 'Escape') setEditing(false) }}
            onBlur={(e) => void rename(e.currentTarget.value)} />
        ) : (
          <h1 className="detail__title" title={canRename ? tr('detail.doubleClickToRename', { text: t.text }) : t.text} onDoubleClick={() => canRename && setEditing(true)}><Marquee touchAuto>{t.text}</Marquee></h1>
        )}
        {canRename && !editing && (
          <button className="btn btn--ghost btn--icon btn--sm detail__rename" onClick={() => setEditing(true)} aria-label={tr('detail.rename')} title={tr('detail.rename')}><Pencil size={15} aria-hidden /></button>
        )}
        <button
          className="btn btn--ghost btn--icon btn--sm detail__info"
          onClick={toggleInfo}
          aria-pressed={info}
          aria-controls="facts"
          aria-label={info ? tr('detail.hideTicketInfo') : tr('detail.showTicketInfo')}
          title={info ? tr('detail.hideTicketInfo') : tr('detail.showTicketInfo')}
        >
          <Info size={18} aria-hidden />
        </button>
        </div>
        {/* 상태(W70b, 사용자 12/7): 글자 없이 16px 아이콘만. 상태 이름은 아이콘의 role=img 라벨·툴팁 */}
        <span className="pill pill--bare"><StatusIcon key={t.status} status={t.status} size={20} label={statusLabel(t)} still={t.mac?.off} unknown={stateUnknown(t)} sub={subOnlyN(t)} remote={!!t.remote} /><HeadStateName status={t.status} on={!stateUnknown(t)} /></span>
        {/* 오른쪽 묶음(W68, 사용자가 정한 순서): 새 창 → 나누기 → (나눔일 때만) 가득 채우기 → 전체 화면 → 아티팩트 알약. 없는 곳은 있는 것만 같은 순서로 */}
        <div className="detail__tools">
        {!solo && (
          // 새 창(W61): 이 세션만 따로 띄운다. 휴대폰(좁은 화면·손가락)에서는 CSS로 숨긴다
          <button className="btn btn--ghost btn--icon btn--sm detail__win detail__newwin" onClick={() => openSessionWindow(t.id)}
            aria-label={tr('menu.openWindow')} title={tr('menu.openWindow')}>
            <AppWindow size={17} aria-hidden />
          </button>
        )}
        {onToMain && (
          // 아래 칸(W89): 메인과 맞바꾸기 → 아래 칸 닫기(나눔 끝, 한 칸으로)
          <button className="btn btn--ghost btn--icon btn--sm detail__win detail__tomain" onClick={onToMain}
            aria-label={tr('detail.toMain')} title={tr('detail.toMain')}>
            <ArrowUpToLine size={17} aria-hidden />
          </button>
        )}
        {onToMain && onSplit && (
          <button className="btn btn--ghost btn--icon btn--sm detail__win detail__closebelow" onClick={onSplit}
            aria-label={tr('detail.closeBelow')} title={tr('detail.closeBelow')}>
            <PanelBottomClose size={17} aria-hidden />
          </button>
        )}
        {onSplit && !onToMain && (
          <button className="btn btn--ghost btn--icon btn--sm detail__win" onClick={onSplit} aria-pressed={splitOn}
            aria-label={tr(splitOn ? 'detail.splitOff' : 'detail.splitOn')} title={tr(splitOn ? 'detail.splitOff' : 'detail.splitOn')}>
            <Rows2 size={17} aria-hidden />
          </button>
        )}
        {onFill && (
          <button className="btn btn--ghost btn--icon btn--sm detail__win" onClick={onFill} aria-pressed={filled}
            aria-label={tr(filled ? 'detail.unfillPane' : 'detail.fillPane', { key: FILL_KEY })} title={tr(filled ? 'detail.unfillPane' : 'detail.fillPane', { key: FILL_KEY })}>
            {/* D15: 탭 줄 「전체 화면」(Maximize2)과 겹치지 않게 세로로 펴고 접는 아이콘(Rows2와 같은 계열) */}
            {filled ? <FoldVertical size={17} aria-hidden /> : <UnfoldVertical size={17} aria-hidden />}
          </button>
        )}
        {liveToken && t.liveId && (
          // 전체 화면(W68: 탭 줄에서 옮김). 다른 칸(파일·변경)을 보고 있었으면 터미널로 돌리고 들어간다. 휴대폰 전체화면 메뉴(치기 등)는 그대로
          <button className="btn btn--ghost btn--icon btn--sm detail__full" onClick={() => { if (pane !== 'term') setPane('term'); enterFull() }} aria-label={tr('detail.fullScreen')} title={tr('detail.fullScreen')}><Maximize2 size={17} aria-hidden /></button>
        )}
        </div>
        {/* 아티팩트 알약(W68): 머리줄 맨 끝. 단추와 펼친 목록을 둥근 테두리 한 덩어리로. 펼치면 길어지는 유일한 것이라 끝에 둔다 */}
        {nArts > 0 && (
          <div className="artcap">
            <button ref={artsBtn} className="btn btn--ghost btn--sm artcap__btn" aria-haspopup="menu" aria-expanded={!!artsMenu}
              onClick={(e) => { if (artsMenu || Date.now() - artsClosed.current < 300) { setArtsMenu(null); return } const r = e.currentTarget.getBoundingClientRect(); setArtsMenu({ x: r.right, y: r.bottom + 6 }); checkOuts() }}
              aria-label={tr('detail.showOutputs', { n: nArts })} title={tr('detail.showOutputs', { n: nArts })}>
              <Layers size={15} aria-hidden /><span className="num">{nArts}</span>
            </button>
          </div>
        )}
        {artsMenu && (
          // 산출물 드롭다운(W68 드롭다운, W69 종류별 묶음): 아티팩트·PR·배포·파일 순, 묶음 머리 작게. 주소는 새 탭, 파일은 파일 칸으로
          <ActionMenu x={artsMenu.x} y={artsMenu.y} align="right" className="amenu--arts" label={tr('outputs.title')}
            onClose={() => { artsClosed.current = Date.now(); setArtsMenu(null); artsBtn.current?.focus() }}
            groups={groupOutputs(outs).map((g) => ({
              title: tr(`outputs.${g.kind}`),
              items: g.items.flatMap((o, i): MenuItem | MenuItem[] => {
                const { label, sub, keyed } = outputLabel(o)
                if (o.kind === 'file') {
                  // 누르면 바로 열지 않고 열기 방법을 묻는다(W80). 보관된 세션은 서버에 세션이 없어 흐림
                  const live = !!(liveToken && t.liveId)
                  const lost = !!(live && o.path && missing?.has(o.path))
                  const note = !live ? tr('outputs.archivedSession') : lost ? tr('outputs.missing') : undefined
                  const row = { key: `f${i}${o.path}`, label, sub: note ?? sub, subNote: !!note, subKey: keyed && !note, tip: [o.title?.trim(), o.path].filter(Boolean).join('\n'),
                    icon: live && checking ? <Loader2 size={15} className="spin" /> : <FileText size={15} />, disabled: !live || lost, why: tr(lost ? 'outputs.fileGone' : 'outputs.fileArchived'),
                    onSelect: () => setFileMenu({ o, x: artsMenu.x, y: artsMenu.y }) }
                  // 없는 파일 바로 아래에 「목록에서 빼기」
                  return lost ? [row, { key: `x${i}${o.path}`, label: tr('outputs.removeFromList'), icon: <X size={12} />, child: true, onSelect: () => removeOut(o) }] : [row]
                }
                return { key: `${o.kind}${i}${o.url}`, label, sub, subKey: keyed, tip: [o.title?.trim(), o.url].filter(Boolean).join('\n'), icon: o.kind === 'artifact' ? <Layers size={15} /> : o.kind === 'pr' ? <GitPullRequest size={15} /> : <Rocket size={15} />,
                  onSelect: () => { window.open(o.url, '_blank', 'noopener,noreferrer') } }
              }),
            }))} />
        )}
        {fileMenu && (() => {
          // 파일 산출물 열기 방법(W80): 코드·텍스트는 코드 보기(앱 안 파일 칸) / 기본 앱(HTML이면 브라우저), 그 밖은 파일 열기 / Finder에서 보기.
          // 열기 둘은 서버가 Mac에서 연다(전용 창·브라우저·휴대폰 같은 길). 휴대폰은 「Mac에서」를 붙인다.
          // 머리 「‹ 이름」·Esc는 산출물 목록으로 돌아간다. 막힘·없음 안내는 메뉴가 닫힐 때까지 머리 아래에 둔다(D 판정)
          const o = fileMenu.o
          const path = o.path!
          const kind = fileKind(path)
          const base = t.sessionDir || project(t.projectId)?.dir
          const rel = t.projectId && base ? relIn(project(t.projectId)?.dir, `${base.replace(/\/$/, '')}/${path}`) : null
          const mac = FOLLOW_BAR
          const back = () => { setFileMenu(null); setArtsMenu({ x: fileMenu.x, y: fileMenu.y }) }
          const close = () => { artsClosed.current = Date.now(); setFileMenu(null); artsBtn.current?.focus() }
          const open = async (how: 'open' | 'reveal') => {
            try {
              await api.openOutput(liveToken!, t.liveId!, path, how)
              close()
              // 휴대폰은 결과가 Mac 화면에만 생기니 알린다(D 판정)
              if (mac) { const msg = tr(how === 'open' ? 'outputs.openedOnMac' : 'outputs.revealedOnMac'); if (onToast) onToast(msg); else setOutNote(msg) }
            } catch (e) {
              const st = (e as { status?: number }).status
              if (st === 403 && how === 'open') setFileMenu({ ...fileMenu, blocked: true, note: tr('outputs.revealOnly') })
              else if (st === 403) setFileMenu({ ...fileMenu, blocked: true, note: mtr('outputs.notAllowed', t.mac) })
              else setFileMenu({ ...fileMenu, note: st === 404 ? tr('outputs.fileGone') : (e as Error).message })
            }
          }
          const name = path.split('/').pop() ?? path
          const short = name.length > 30 ? `${name.slice(0, 16)}…${name.slice(-12)}` : name // 가운데 말줄임(확장자가 남게)
          // check가 blocked로 알려 준 경로(허용 안 된 위치)도 처음부터 열기를 흐린다. Finder에서 보기는 눌러 보고 403이면 안내만
          const barredHere = !!barred?.has(path)
          const blocked = !!fileMenu.blocked || barredHere
          const why = barredHere ? mtr('outputs.notAllowed', t.mac) : tr('outputs.revealOnly')
          const reveal = { key: 'reveal', label: tr(mac ? 'outputs.revealOnMac' : 'outputs.reveal'), icon: <FolderOpen size={15} />, keepOpen: true, onSelect: () => void open('reveal') }
          const items = kind === 'other' ? [
            { key: 'open', label: tr(mac ? 'outputs.openOnMac' : 'outputs.openFile'), icon: <ExternalLink size={15} />, keepOpen: true, disabled: blocked, why, onSelect: () => void open('open') },
            reveal,
          ] : [
            { key: 'code', label: tr('outputs.viewCode'), icon: <Code2 size={15} />, disabled: blocked || !rel, why: blocked ? why : tr('outputs.fileNoPane'), onSelect: () => { if (rel) { setWant(rel); setPane('files') } } },
            { key: 'open', label: tr(kind === 'html' ? (mac ? 'outputs.browserOnMac' : 'outputs.openBrowser') : (mac ? 'outputs.appOnMac' : 'outputs.openApp')), icon: <ExternalLink size={15} />, keepOpen: true, disabled: blocked, why, onSelect: () => void open('open') },
            ...(blocked ? [reveal] : []),
          ]
          return (
            <ActionMenu x={fileMenu.x} y={fileMenu.y} align="right" className="amenu--arts" label={name}
              onClose={close} onEscape={back}
              groups={[{ title: short, back, note: fileMenu.note ?? (barredHere ? why : undefined), items }]} />
          )
        })()}
      </div>
      {outNote && <p className="detail__onote" role="status">{outNote}</p>}
      {subsMenu && t.subagents && <SubagentMenu sa={t.subagents} x={subsMenu.x} y={subsMenu.y} onClose={() => setSubsMenu(null)} />}


      {(() => {
        const pd = project(t.projectId ?? '')?.dir
        const sd = t.sessionDir
        // Railpunch 밖에서 만든 세션은 실제 경로(바로가기 풀린 것)로 들어올 수 있어 비교하지 않는다
        if (!pd || !sd || t.external) return null
        const norm = (d: string) => d.replace(/\/+$/, '').toLowerCase() // macOS는 대소문자를 가리지 않는다
        if (norm(sd) === norm(pd) || norm(sd).startsWith(norm(pd) + '/')) return null
        return <p className="ext" role="note"><Info size={15} aria-hidden /> {tr('detail.openedOutsideProject', { dir: sd, project: pd })}</p>
      })()}

      <StopBar t={t} liveToken={liveToken} onOpened={onOpened} />
      <RecoverBar key={t.liveId ?? t.id} t={t} liveToken={liveToken} />

      {t.mac && macOff && <MacBand mac={t.mac} liveToken={liveToken} />}

      {t.external && (
        <p className="ext" role="note">
          <RpIcon name="session" size={15} aria-hidden /> {tr('detail.thisSessionWasCreated', { external: t.external })}</p>
      )}
      {/* 대기 메시지는 한 줄 묶음, 펼쳐도 화면 1/4 안(W28, DESIGN.md D12) */}
      {liveToken && t.liveId && (
        <PendingStack key={t.id} items={(t.pending ?? []).filter((m) => !m.human)} busy={pendBusy}
          onInbox={narrow() ? () => openInbox(t.id) : undefined}
          hint={(m) => pendErr[m.id] ? null : pendHint(m)}
          onSend={(id) => pendSend(id, true)} onDrop={(id) => pendSend(id, false)}
          errBox={pendErrBox}
          bulk={bulk} onSendAll={bulkAll && !bulk ? undefined : sendAll /* 다른 세션에서 보내는 중이면 숨김 */}
          bulkStop={bulkStop && (t.pending ?? []).some((m) => m.id === bulkStop.id) ? bulkStop.left : 0}
          card={(m) => (
            <div className="pend" key={m.id} role="group" aria-label={tr('detail.messageFromSession', { from: m.from })}>
              <p className="pend__q">{fromPeer(m) ? <PendFrom m={m} /> : <><b>{m.from}</b> {tr('detail.wantsToSendA')}</>}</p>
              <PendText m={m} load={liveToken ? () => api.message(liveToken, m.id).then((x) => (x.head && x.text.startsWith(x.head + '\n') ? x.text.slice(x.head.length + 1) : x.text)) : undefined} />
              {/* 다른 Mac 세션이 보낸 글(⑧): 자동 전달을 타지 않는다 */}
              {fromPeer(m) && <p className="pend__peerNote">{tr('peerSend.cardNote')}</p>}
              {m.auto && <p className="pend__auto"><Clock size={13} aria-hidden /> {tr(m.quiet ? 'inbox.whyQuiet' : 'detail.autoWhenIdle') /* 깨우지 않음으로 쌓인 것은 쉬어도 들어가지 않는다(서버 nowake.go) */}</p>}
              <div className="pend__opts">
                <button className="btn btn--ghost btn--sm" disabled={!!bulk} onClick={() => pendSend(m.id, false)}>{tr('detail.discard')}</button>
                {p && !p.autoSend && !p.default && !fromPeer(m) && (
                  <button className="btn btn--ghost btn--sm" title={tr('detail.fromNowOnSend', { name: p.name })}
                    disabled={!!bulk} onClick={() => pendSend(m.id, true, () => setAuto(true))}>
                    {tr('detail.sendAndAutoSend')}
                  </button>
                )}
                {pendHint(m) && !pendErr[m.id] && <span className="pend__hint">{pendHint(m)}</span>}
                {/* 주 버튼은 사람이 눌러야 가는 보내기 전 확인에만. 자동 전달 예정은 보통 버튼(W23 ④·W31 ①) */}
                <button className={`btn btn--sm${m.auto ? '' : ' btn--primary'}`} disabled={pendBusy === m.id || !!bulk} aria-busy={pendBusy === m.id} onClick={() => pendSend(m.id, true)}>{pendBusy === m.id ? tr('detail.sending') : tr('detail.send')}</button>
              </div>
              {pendErrBox(m)}
            </div>
          )} />
      )}

      {full && (
        <FullMenu
          canType={canFollow}
          onKey={(k) => ctl.current?.key(k)}
          decide={decideWait}
          onPaste={() => ctl.current?.paste()}
          onType={() => followRef.current?.focus()}
          onExit={exitFull}
          onCopy={openCopy}
        />
      )}
      {copyText !== null && <CopySheet text={copyText} onClose={() => setCopyText(null)} />}
      <div className={`detail__body${info ? ' detail__body--info' : ''}`}>
        <div className="work">
        {liveToken && t.liveId && (
          <div className="work__bar">
            {t.projectId && !t.mac && (
              <nav className="panes" aria-label={tr('detail.sessionView')}>
                {([['term', tr('detail.terminal')], ['files', tr('detail.files')], ['changes', tr('detail.changes')]] as const).map(([id, label]) => (
                  <button key={id} className={`pane${pane === id ? ' pane--on' : ''}`} aria-pressed={pane === id} onClick={() => setPane(id)}>{label}</button>
                ))}
              </nav>
            )}
            {pane === 'term' && (
              <button className="btn btn--ghost btn--icon btn--sm work__copy" onClick={openCopy} aria-label={tr('detail.copyShellText')} title={tr('detail.copyShellText')}><Copy size={16} aria-hidden /></button>
            )}
            <Life t={t} liveToken={liveToken} onRemoved={onRemoved} onOpened={onOpened} ask={lifeAsk} off={macOff} />
          </div>
        )}
        {liveToken && t.planId && pane === 'term' && onRunPlan && <PlanCard planId={t.planId} liveToken={liveToken} onRun={onRunPlan} />}
        {liveToken && t.liveId && t.projectId && !t.mac && pane === 'files' && (
          <Files liveToken={liveToken} project={t.projectId} want={want} canAsk={t.status !== 'done'}
            onAsk={(text) => { onFollowUp(t, text); setPane('term') }} />
        )}
        {liveToken && t.liveId && t.projectId && !t.mac && pane === 'changes' && (
          <Changes liveToken={liveToken} project={t.projectId} onOpen={(path) => { setWant(path); setPane('files') }} />
        )}
        {t.gateDead && t.status !== 'done' && pane === 'term' && <p className="gatedead" role="status"><ShieldOff size={14} aria-hidden />{tr('gate.gateDeadBand')}</p>}
        {liveToken && t.liveId ? (
          <div className={`term-wrap${pane === 'term' || t.mac ? '' : ' term-wrap--hidden'}`}>
            <LiveTerminal key={`${t.liveId}:${termGen}`} token={liveToken} sessionId={t.liveId} onExit={() => onExited(t.id)} ctl={ctl} shell={isShell(t.agent)} codex={t.agent === 'codex'} remote={!!t.remote} decideWait={t.need?.kind === 'decide'} point={point} onLink={t.mac ? (st) => setLinkOff(st === 'offline') : undefined}
              fileIn={(abs) => { const rel = relIn(project(t.projectId)?.dir, abs); return rel ? () => { setWant(rel); setPane('files') } : null }} />
            {!t.mac && !t.doneAt && (t.agent === 'codex' || t.agent === 'claude') &&
              <ContextBar key={'context-' + t.liveId} token={liveToken} id={t.liveId} onOpened={onOpened} />}
          </div>
        ) : (
        <div className="out" role="log" aria-live="polite">
          {t.output.map((line, i) => (
            <div key={i} className={line.startsWith('+') ? 'out__add' : line.startsWith('-') ? 'out__del' : line.startsWith('→') ? 'out__you' : line.startsWith('  ') ? 'out__code' : 'out__say'}>
              {line}
            </div>
          ))}
        </div>
        )}
          {/* 원격 세션(1.3.0): 연결이 끊겨 끝났으면 「원격 연결이 끊겼습니다」 + [다시 접속](같은 원격지로 새 세션). 원격 셸이 스스로 끝나면 이유 칸이 없어 그리지 않는다 */}
          {/* 원격 명령 실패(① result error, DESIGN ⑤): 쉬는 중 + 한 줄. 상태가 짐작이면 「추정」 */}
          {t.remote && t.status !== 'done' && (t.remoteResult === 'error' || t.stateGuess) && (
            <p className="rend" role="status">{t.remoteResult === 'error' && tr('remote.failed')}{t.stateGuess && <span className="rend__guess">{tr('remote.guess')}</span>}</p>
          )}
          {t.remote && t.status === 'done' && t.endReason && (
            <p className="rend" role="status">{t.endReason === 'jump-forward-denied' ? jumpDeniedText(t.remote) : tr(t.endReason && SE_END[t.endReason] ? SE_END[t.endReason] : t.endReason === 'hostkey-revoked' ? 'remote.endRevoked' : t.endReason === 'hostkey-changed' ? 'remote.endChanged' : t.endReason === 'hostkey-wait' ? 'remote.endWait' : t.endReason === 'connect-failed' ? 'remote.endFailed' : 'remote.endLost')}
              {endShowsReconnect(t.endReason) && <button type="button" onClick={() => openRemote(t.remote!)}>{tr('remote.reconnect')}</button>}</p>
          )}
          {/* 서브에이전트만 일하는 세션에 글을 보낸 뒤(1.2.0): 「줄에 섬」 자리에 중립 안내 한 줄. N은 살아서 줄고 0이면 사라진다 */}
          {subN > 0 && <p className="subline" role="note"><GitFork size={12} aria-hidden /> {tr('detail.subStill', { n: subN })}</p>}
          {/* 줄에 섬(1.2.0, R-36, 권한 요청 줄 바로 위 — 아래 질문에 답해야 나간다): 사람이 확인 필요 세션에 보낸 글. 창이 풀리면 서버가 먼저 온 것부터 넣는다. 지우기만 있다(send:true는 서버가 400) */}
          {liveToken && t.liveId && humanQ.length > 0 && (
            <section className="hq" aria-labelledby={`hq-${t.id}`}>
              <p className="hq__head" id={`hq-${t.id}`}><Clock size={13} aria-hidden /> {tr('detail.queueHead', { n: humanQ.length })}</p>
              {humanQ.map((m) => (
                <div className="hq__row" key={m.id}>
                  <p className="hq__text">{(() => { const h = holdAnswer(m.text); return h ? (h.kind === 'dismiss' ? tr('ask.heldDismiss') : tr('ask.held', { text: h.text })) : m.text })()}</p>
                  <button type="button" className="btn btn--ghost btn--sm" disabled={pendBusy === m.id} aria-busy={pendBusy === m.id} onClick={() => pendSend(m.id, false)}>{tr('detail.queueDrop')}</button>
                  {pendErrBox(m)}
                </div>
              ))}
            </section>
          )}
          {t.need?.kind !== 'decide' && <DecideEnd end={t.decideEnd} />}
          {/* Codex 훅 다시 믿기 필요(1.2.0): 권한 요청 줄 자리의 중립 띠. 단추·닫기 없음 */}
          {t.hooksTrust && <HooksBand />}
          {t.need?.kind === 'decide' && liveToken ? <DecideCard key={`${t.id}:${t.need.reqId ?? ''}`} need={t.need} liveToken={liveToken} sessionId={t.liveId ?? t.id} ticket={t.id} name={t.sessionName} big={liveToken !== RTC} /> : t.need && (
          <NeedBand t={t} need={t.need} label={NEED_LABEL[t.need.kind]} onAnswer={onAnswer} moreN={permMoreN} />
        )}
          {/* 세션 질문(railpunch_ask): 권한 창이 있으면 그것 먼저(둘 다면 권한 아래) */}
          {t.ask && onAsk && (
            <AskCard key={t.id} ask={t.ask} focusN={focusAskText}
              off={t.mac?.off ? tr('ask.macOff', { name: t.mac.name || t.mac.short }) : undefined}
              onAnswer={async (id, body) => { const r = await onAsk(t, id, body); if (r === 'ok') focusInput(); return r }} />
          )}
          {FOLLOW_BAR && liveToken === RTC && project(t.projectId)?.phoneGate && <InputHeld />}
          {FOLLOW_BAR && (
          <div className="follow">
            <label className="sr" htmlFor="follow">{tr('detail.followUpRequestFor')}</label>
            <textarea
              id="follow"
              ref={followRef}
              rows={1}
              onFocus={() => setTyping(true)}
              onBlur={() => setTyping(false)}
              value={draft}
              disabled={!canFollow}
              placeholder={decideWait ? tr('gate.decideInputBlocked') : canFollow ? tr('detail.typeAFollowUp') : tr('detail.youCanTypeOnce')}
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={onKey}
            />
            <button className="btn btn--primary btn--sm" disabled={!canFollow || !draft.trim()} onClick={send}>
              {tr('detail.sendFollowUp')} <CornerDownLeft size={15} aria-hidden />
            </button>
          </div>
          )}
        </div>

        {info && (
        <aside className="facts" id="facts">
          <h3>{tr('usage.requestSettings')}</h3>
          <dl>
            <div><dt>{tr('detail.project')}</dt><dd>{p?.name ?? tr('detail.deciding')}</dd></div>
            <div><dt>{tr('detail.agent')}</dt><dd>{agentName(t.agent)}</dd></div>
            <div><dt>{tr('detail.permissions')}</dt><dd>{permissionLabel(t.permission, t.agent)}</dd></div>
            {onTags && (
              <div><dt>{tr('tags.title')}</dt><dd>
                <TagEditor key={t.id} tags={t.tags ?? []} all={allTags} onSave={(next) => onTags(t, next)}
                  disabled={t.liveId ? undefined : mtr('tags.noSession', t.mac)} />
              </dd></div>
            )}
            {t.request && t.request !== t.text && <div><dt>{tr('detail.originalRequest')}</dt><dd className="facts__req">{t.request}</dd></div>}
            {/* 보낸 곳(W71, 사용자 12/7): 경로 글자는 여기에서만. 새 세션 경우도 늘 보인다 */}
            <div><dt>{tr('detail.sentTo')}</dt><dd>{[dispatchLine(t), routeText(t) ?? (t.projectId ? tr('ticket.startedInANew') : tr('detail.deciding'))].filter(Boolean).join(' · ')}</dd></div>
            {tierLine(t) && <div><dt>{tr('tier.label')}</dt><dd>{tierLine(t)}</dd></div>}
            {t.why && <div><dt>{tr('detail.dispatcher')}</dt><dd>{t.why}</dd></div>}
            {chromeTag(t, liveToken === RTC) && <div><dt>Chrome</dt><dd>{tr('chrome.on')}</dd></div>}
            {t.createdName && <div><dt>{tr('detail.createdBy')}</dt><dd>{t.createdName}</dd></div>}
            {liveToken && p && (
              <div><dt>{tr('detail.sessionMessages')}</dt><dd>
                {p.autoSend ? tr('detail.deliveredDirectlyBetweenThis') : tr('detail.deliveredAfterConfirmation')}{' '}
                <button className="linkbtn" onClick={() => void setAuto(!p.autoSend)}>{p.autoSend ? tr('detail.requireConfirmation') : tr('detail.deliverDirectly')}</button>
              </dd></div>
            )}
            {t.attachments.length > 0 && <div><dt>{tr('detail.attachments')}</dt><dd>{t.attachments.join(', ')}</dd></div>}
          </dl>
          <h3>{tr('usage.activity')}</h3>
          <dl>
            <div><dt>{tr('detail.received')}</dt><dd className="num">{clock(t.createdAt)} · {elapsed(t.createdAt) === elapsed(Date.now()) ? elapsed(t.createdAt) : tr('detail.ago', { elapsed: elapsed(t.createdAt) })}</dd></div>
            {/* 서브에이전트(W82): 한 번이라도 띄웠으면 한 줄, 누르면 같은 읽기 전용 목록 */}
            {t.taskLife && (t.agent === 'claude' || t.agent === 'codex') && <>
              <div><dt>{tr('detail.turns')}</dt><dd>{t.taskLife.turns}</dd></div>
              <div><dt>{tr('detail.termOutput')}</dt><dd>{Math.ceil(t.taskLife.outputBytes / 1024)} KiB</dd></div>
              {t.taskLife.once && <div><dt>{tr('detail.archiveRule')}</dt><dd>{tr('detail.afterReply')}</dd></div>}
              {t.taskLife.continuedFrom && <div><dt>{tr('detail.previousSession')}</dt><dd>{t.taskLife.continuedFrom}</dd></div>}
            </>}
            {t.subagents && t.subagents.total > 0 && <div><dt>{tr('dashboard.subagentsTitle')}</dt><dd>
              <button type="button" className="facts__link" onClick={(e) => { const r = e.currentTarget.getBoundingClientRect(); setSubsMenu({ x: r.left, y: r.bottom + 6 }) }}>{tr('dashboard.subagents', { n: t.subagents.total })}{t.subagents.running > 0 ? ` · ${subagentsLabel(t.subagents)}` : ''}</button>
            </dd></div>}
            {t.check && !isShell(t.agent) && (t.check.none || (t.check.skipped ?? 0) > 0) && (
              <div><dt>{tr('detail.startPoint')}</dt><dd>{t.check.none ? tr('detail.noStartPoint') : tr('detail.skippedFiles', { n: t.check.skipped ?? 0 })}</dd></div>
            )}
          </dl>
        </aside>
        )}
      </div>
    </section>
  )
}
