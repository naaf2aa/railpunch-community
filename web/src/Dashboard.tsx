import { taskName } from './agentBadge'
import { Fragment, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties } from 'react'
import { DecideLine } from './gate/DecideCard'
import { hotCell } from './dashList.ts'
import { subOnlyN } from './subOnly.ts'
import { ArrowLeft, ChevronDown, ChevronRight, CornerDownRight, Info, Mail, Plus, ShieldOff } from 'lucide-react'
import { HooksLine } from './HooksNote'
import { elapsed, lineOf, project, shortId, type Project, type Ticket } from './model'
import { AgentText, TicketCard } from './Ticket'
import { agentName, statusLabel } from './cardText'
import { StatusIcon } from './StatusIcon'
import { EmptyRail } from './EmptyRail'
import { RemoteDot } from './remote/RemoteDot'
import { remoteInfo } from './remote/registry'
import { MacChip } from './MacChip'
import { t as tr } from './i18n/core'
import { Inbox } from './Inbox'
import { HealthChip } from './Health'
import { narrow, openInbox } from './inboxRoute'
import { useFrozenList, useSettledStatus, useStableOrder } from './stableOrder'
import { SubagentStubs, subagentsLabel } from './Subagents'
import { routeTalks } from './dashLanes'
import { DashFocus } from './DashFocusView'
import { useUsage } from './useUsage'
import { DASH_MODE_KEY, readDashMode, stateSince, type DashMode } from './dashFocus.ts'
import { locale } from './i18n/core'
import { stateUnknown } from './reuseTicket'
import { paint } from './marks'
import { forest, keepForLive, type TreeNode } from './dashTree'

// 가로 나무: 왼쪽에 프로젝트를 처음 연 세션, 오른쪽으로 갈라져 나간 세션들.
const W = 232 // 칸 폭
const H = 50 // 칸 높이(두 줄: 번호·상태·상태 시간 / 이름 또는 요청 글, D5 시안 A)
const LANE_GAP = 20 // 메시지 선 레인 간격(DESIGN.md W83)
const GX = 64 // 단 사이
const GY = 12 // 줄 사이
const HEAD = 46 // 프로젝트 머리
const GAP = 22 // 프로젝트 사이
const PAD = 24
const FOLD = 30 // 「끝남 N 보기」 줄
const QUIET = 52 // 「조용한 프로젝트 N」 줄(12/12)


/** 같은 부모 아래 순서: 확인 필요 → 일하는 중 → 대기 → 쉬는 중 → 끝남(작업 목록 규칙과 같다) */
const RANK: Record<string, number> = { needs: 0, running: 1, dispatching: 2, queued: 2, idle: 3, done: 4 }
/** st: 자리 잡은 상태(3초 규칙, stableOrder.ts). 구멍 색은 칸이 바로 바꾸고 순서만 늦게 바뀐다 */
const byRank = (st: Map<string, Ticket['status']>) => (a: Node, b: Node) => {
  const r = (n: Node) => RANK[st.get(n.t.id) ?? n.t.status] ?? 5
  return r(a) - r(b) || a.t.createdAt - b.t.createdAt
}

/** 대시보드 칸: 두 줄. @주소는 세션 머리줄·(i)에서만(W72) */
/** onOpen: 목록 옆 대시보드(dashList.ts)에서 세션 열기 — 두 번 누름·Enter. 없으면 한 번 누름이 onPick */
/** from: 4단 열에 이어 놓은 5단 이하 칸의 진짜 부모(번호 왼쪽에 CornerDownRight + 짧은 번호), lost: 목록에 없는 부모(툴팁·aria만), parentHot: 5단 아래 자손 칸에 hover·초점(1.5px ink-2) */
function DashCell({ t, selected, near, onPick, onOpen, from, lost, parentHot }: { t: Ticket; selected: boolean; near?: boolean; onPick: (id: string) => void; onOpen?: (id: string) => void; from?: string; lost?: string; parentHot?: boolean }) {
  const second = taskName(t)
  const since = stateSince(t)
  const pt = paint(t.remote ? remoteInfo(t.remote)?.tint : project(t.projectId)?.tint, t.mark, t.status === 'done', 'dcell') // 종이 색·강조(1.2.0): 칸 본문 전체 + 위 띠·번호
  const time = elapsed(since) === elapsed(Date.now()) ? tr('ticket.justNow') : elapsed(since)
  const made = from || lost ? tr('dashboard.madeFrom', { no: shortId((from || lost)!) }) : ''
  return (
    <button
      type="button"
      className={`dcell dcell--${t.status}${selected ? ' dcell--sel' : ''}${near ? ' dcell--near' : ''}${parentHot ? ' dcell--parentHot' : ''}${t.mac?.off ? ' dcell--off' : ''}${pt.cls}`}
      data-key={t.id}
      style={{ '--line': lineOf(t.projectId).color, ...pt.vars } as CSSProperties}
      onClick={() => onPick(t.id)}
      onDoubleClick={onOpen ? () => onOpen(t.id) : undefined}
      onKeyDown={onOpen ? (e) => { if (e.key === 'Enter') { e.preventDefault(); onOpen(t.id) } } : undefined}
      aria-pressed={selected}
      aria-label={`${t.mac ? t.mac.name + ' · ' : ''}${agentName(t.agent)} ${t.id} ${second} ${statusLabel(t)} ${time}${t.subagents?.running ? ' · ' + subagentsLabel(t.subagents) : ''}${made ? ' · ' + made : ''}`}
      title={[t.mac ? `${t.mac.name} · ${t.id}` : t.id, t.text, t.subagents?.running ? subagentsLabel(t.subagents) : '', made].filter(Boolean).join('\n')}
    >
      <span className="dcell__top">{t.remote ? <RemoteDot color={remoteInfo(t.remote)?.color} size={16} /> : <span className="line line--s dcell__line" aria-hidden>{lineOf(t.projectId).letter}</span>}<StatusIcon key={t.status} status={t.status} still={t.mac?.off} unknown={stateUnknown(t)} label={stateUnknown(t) ? '' : subOnlyN(t) ? statusLabel(t) : undefined} sub={subOnlyN(t)} remote={!!t.remote} /><AgentText agent={t.agent} className="dcell__agent" />{from && <span className="dcell__from" aria-hidden><CornerDownRight size={12} /><span className="dcell__fromNo mono">{shortId(from)}</span></span>}<span className="dcell__no mono">{shortId(t.taskLife?.ticket ?? t.id)}</span>{/* 메시지 수(12/12 ①-4): 사람이 눌러야 하는 보내기 전 확인(S22 msgPending)이 있을 때만 Mail + 숫자. 안 읽음·대기 수는 메시지함에서 본다 */}
        {t.msgPending ? <span className="dcell__msg num" onClick={(e) => { if (narrow()) { e.stopPropagation(); openInbox(t.id) } }} title={tr('ticket.anotherSessionWantsTo')} aria-label={tr('ticket.messages', { n: t.msgPending })}><Mail size={12} aria-hidden />{t.msgPending}</span> : null}
        {/* Mac 칩·서브에이전트 수는 칸에 두지 않는다(12/12 DESIGN 「다섯 가지 + 번호」, Mac은 묶음 머리, 서브에이전트 목록은 상세 (i)). 이름은 aria-label·title에 */}
        <span className="dcell__time num">{time}</span></span>
      {t.need?.kind === 'decide' ? <span className="dcell__name"><DecideLine need={t.need} /></span>
      : t.gateDead && t.status !== 'done' ? <span className="dcell__name tk__dead"><ShieldOff size={12} aria-hidden /> {tr('gate.gateDead')}</span> 
      : t.hooksTrust ? <HooksLine className="dcell__name dcell__hooks" /> : <span className="dcell__name">{second}</span>}{/* 훅 믿기 필요: 이름 대신 안내(이름은 title·aria에 남음) */}
      <SubagentStubs sa={t.subagents} />
    </button>
  )
}

interface Node { t: Ticket; kids: Node[]; depth: number; row: number; tail?: Node[]; from?: string; lost?: string }
/** parent: 실선으로 잇는 진짜 부모(tail 칸은 없음). from: tail 칸의 진짜 부모 번호, lost: 목록에 없는 부모 번호(dashTree.ts) */
interface Placed { t: Ticket; x: number; y: number; parent?: Placed; from?: string; lost?: string }

/** 끝남 접기(W21): 끝난 세션은 살아 있는 세션의 조상일 때만 남기고 나머지는 「끝남 N 보기」로 접는다(조상은 dashTree.ts 규칙). */
export function foldDone(ts: Ticket[]): { kept: Ticket[]; folded: number } {
  const keep = keepForLive(ts, (t) => t.status === 'done')
  const kept = ts.filter((t) => keep.has(t.id))
  return { kept, folded: ts.length - kept.length }
}

/** 한 프로젝트의 나무들(1.2.0, dashTree.ts): 세션이 만든 세션은 그 밑, 아무도 만들지 않은 세션은 맨 위 칸(1단)에 나란히. 4단까지.
 *  뿌리가 여럿이라 보이지 않는 머리(depth -1) 밑에 두고 줄을 매긴다. 4단 칸 뒤의 tail은 같은 열 다음 줄들 */
function grow(ts: Ticket[], st: Map<string, Ticket['status']>): Node | null {
  if (ts.length === 0) return null
  const cmp = byRank(st)
  const conv = (n: TreeNode<Ticket>): Node => ({ t: n.t, kids: n.kids.map(conv), tail: n.tail?.map(conv), depth: n.depth, row: 0, from: n.from, lost: n.lost })
  const top: Node = { t: null as unknown as Ticket, kids: forest(ts, (a, b) => cmp({ t: a } as Node, { t: b } as Node)).map(conv), depth: -1, row: 0 }
  let leaf = 0
  const place = (n: Node) => {
    if (n.kids.length === 0) { n.row = leaf++; n.tail?.forEach((k) => { k.row = leaf++ }) }
    else {
      n.kids.forEach(place)
      n.row = (n.kids[0].row + n.kids[n.kids.length - 1].row) / 2
    }
  }
  place(top)
  return top
}

/** 줄 수(4단 칸의 tail 포함) */
function leaves(n: Node): number {
  return n.kids.length ? n.kids.reduce((s, k) => s + leaves(k), 0) : 1 + (n.tail?.length ?? 0)
}

/** 휴대폰 들여쓴 목록용: 나무를 위에서 아래로 편다(보이지 않는 머리는 빼고, tail은 4단 칸 뒤) */
function flatten(n: Node | null, out: Node[] = []): Node[] {
  if (!n) return out
  if (n.depth >= 0) out.push(n)
  n.kids.forEach((k) => flatten(k, out))
  if (n.tail) out.push(...n.tail)
  return out
}

export function Dashboard({ tickets, projects, focusProject, focusProjects, matches, selected, onPick, onAnswer, onClose, onNewProject, onEditProject, onNew, liveToken, listMode = false, listHot = null, mark = null, onCell, onClear, hideIdle = false, onShowDone, onQuietProject }: {
  /** 「쉬는 중 숨기기」(12/10): 집중의 대기 칸에서 쉬는 중 묶음을 그리지 않는다 */
  hideIdle?: boolean
  /** 집중 「끝남 모두 보기」: 사이드바 상태 거르기를 끝남으로 */
  onShowDone?: () => void
  /** 집중 조용한 프로젝트 줄: 사이드바 프로젝트 거르기를 그 프로젝트로 */
  onQuietProject?: (id: string) => void
  tickets: Ticket[]
  projects: Project[]
  focusProject: string | null
  /** 여러 개 고른 프로젝트(W62). 비면 focusProject를 따른다 */
  focusProjects?: string[]
  matches: (t: Ticket) => boolean
  selected: string | null
  onPick: (id: string) => void
  /** 확인 필요 줄의 허용·거절(작업 목록과 같은 처리) */
  onAnswer?: (t: Ticket, optionId: string) => void
  onClose: () => void
  onNewProject: () => void
  /** 프로젝트 아이콘을 눌러 글자·색 바꾸기(작업자 이상) */
  onEditProject?: (id: string) => void
  /** 휴대폰 아래 줄 「새 요청」 */
  onNew?: () => void
  /** 서버에 붙어 있으면 메시지함 패널을 연다(W23) */
  liveToken?: string | null
  /** 목록 옆 대시보드(1.2.0, dashList.ts): 칸 한 번 누름 = onCell(목록에서 고름), 두 번 누름·Enter = onPick(열기) */
  listMode?: boolean
  /** 목록 줄 hover·초점 중인 세션: 그 칸 테두리·닿은 선을 올린다(대시보드는 움직이지 않음) */
  listHot?: string | null
  /** 칸 고름(잉크 테두리). 목록에 없는 세션이어도 칸만 */
  mark?: string | null
  onCell?: (id: string) => void
  /** 빈 곳 누름·Esc: 고름 풀기 */
  onClear?: () => void
}) {
  // 집중 | 전체(12/12): 기본은 집중, 고른 값은 기기마다 localStorage rp.dashMode. 전체는 지금의 프로젝트 나무 그대로
  const [mode, setModeState] = useState<DashMode>(() => { try { return readDashMode(localStorage.getItem(DASH_MODE_KEY)) } catch { return 'focus' } })
  const setMode = (m: DashMode) => { setModeState(m); try { localStorage.setItem(DASH_MODE_KEY, m) } catch { /* 저장 못 해도 이번에는 바뀐다 */ } }
  const focus = mode === 'focus'
  const bandRef = useRef<HTMLElement>(null)
  // 집중 띠의 확인 필요 수(DashFocus가 알림): 휴대폰 아래 줄 「확인 필요 N」은 집중에서 띠와 같은 값·같은 거르기(여러 프로젝트·프로젝트 없는 세션 포함)로 센다
  const [bandN, setBandN] = useState(0)
  const usage = useUsage(focus ? liveToken : null) // 집계 줄 사용량: 집중일 때만 받는다(전체에는 집계 줄이 없다)
  // 집중에 보일 프로젝트: 나무와 같은 사이드바 프로젝트 거르기
  const focusProjs = useMemo(() => projects.filter((p) => (focusProjects?.length ? focusProjects.includes(p.id) : !focusProject || p.id === focusProject)), [projects, focusProject, focusProjects])
  // 메시지함 옆 패널(W23): Mac에서 세션 칸을 누르면 그 세션, 메시지 선 이름표를 누르면 두 세션 사이만
  const [inbox, setInbox] = useState<{ session: string; peer?: string; peerOnly?: boolean } | null>(null)
  const wide = () => matchMedia('(min-width: 761px)').matches
  const pickCell = (id: string) => {
    // 목록 옆(dashList.ts): 한 번 누름은 목록에서 고르기만. 메시지함 패널을 열면 칸이 좁아져 두 번 누름이 빗나간다(메시지 선 이름표로는 그대로 연다)
    if (listMode && onCell) { onCell(id); return }
    if (liveToken && wide()) setInbox({ session: id }); else onPick(id)
  }
  const nameOf = (id: string) => { const t = tickets.find((x) => x.id === id); return t ? taskName(t) : '' }
  // 「끝남 N 보기」를 연 프로젝트
  const [openDone, setOpenDone] = useState<Set<string>>(() => new Set())
  const toggleDone = (id: string) => setOpenDone((s) => { const n = new Set(s); if (n.has(id)) n.delete(id); else n.add(id); return n })
  const settled = useSettledStatus(tickets)
  // 열 아래로 건너는 메시지 선이 있는 프로젝트는 마지막 칸 아래 틈을 늘린다(W83 검토): 한 줄이면 빈 높이 24px(+12), 더는 20px씩
  const [below, setBelow] = useState<Record<string, number>>({})
  // 조용한 프로젝트(세션 없는 프로젝트, 12/12 ①-4): 끝에 한 줄로 모으고, 펼치면 지금의 머리만 있는 묶음
  const [quietOpen, setQuietOpen] = useState(false)
  const { blocks, placed, height, width, quiet, quietTop } = useMemo(() => {
    const blocks: { p: Project; top: number; count: number; done: number; running: number; needs: number; folded: number; open: boolean; foldTop: number; rows: Node[] }[] = []
    const placed = new Map<string, Placed>()
    let top = PAD
    let maxDepth = 0
    const shownProjects = projects.filter((p) => (focusProjects?.length ? focusProjects.includes(p.id) : !focusProject || p.id === focusProject))
    const live = shownProjects.filter((p) => tickets.some((t) => t.projectId === p.id))
    const quiet = shownProjects.filter((p) => !p.default && !live.includes(p)) // 세션 없는 「기본」 줄은 숨긴다(프로젝트 목록에는 남음, D5)
    // 혼자 보는 프로젝트(사이드바에서 하나만 고름)는 비어 있어도 묶지 않는다
    const solo = shownProjects.length === 1 && quiet.length === 1
    const order = solo ? quiet : quietOpen ? [...live, ...quiet] : live
    let quietTop = -1
    for (const p of order) {
      if (!solo && quiet.length && quietTop < 0 && !live.includes(p)) { quietTop = top; top += QUIET }
      const ts = tickets.filter((t) => t.projectId === p.id)
      const open = openDone.has(p.id)
      const f = foldDone(ts)
      const root = grow(open ? ts : f.kept, settled)
      const shown = root ? leaves(root) : 0
      const extra = root && below[p.id] ? 12 + (below[p.id] - 1) * LANE_GAP : 0
      const foldTop = top + HEAD + shown * (H + GY) + extra
      blocks.push({ p, top, count: ts.length - ts.filter((t) => t.status === 'done').length, done: ts.filter((t) => t.status === 'done').length, running: ts.filter((t) => t.status === 'running').length, needs: ts.filter((t) => t.status === 'needs').length, folded: f.folded, open, foldTop, rows: flatten(root) })
      if (root) {
        const at = (n: Node, parent?: Placed): Placed => {
          maxDepth = Math.max(maxDepth, n.depth)
          const me: Placed = { t: n.t, x: PAD + n.depth * (W + GX), y: top + HEAD + n.row * (H + GY), parent, from: n.from, lost: n.lost }
          placed.set(n.t.id, me)
          return me
        }
        const walk = (n: Node, parent?: Placed) => {
          const me = at(n, parent)
          n.kids.forEach((k) => walk(k, me))
          n.tail?.forEach((k) => at(k)) // 4단 칸 아래 같은 열, 실선 없음
        }
        root.kids.forEach((r) => walk(r))
      }
      top += (root ? HEAD + shown * (H + GY) + extra : HEAD + 6) + (f.folded ? FOLD : 0) + (root || f.folded ? GAP : 0) // 빈 프로젝트는 머리만
    }
    if (!solo && quiet.length && quietTop < 0) { quietTop = top; top += QUIET }
    return { blocks, placed, height: top, width: PAD * 2 + (maxDepth + 1) * W + maxDepth * GX, quiet: solo ? [] : quiet, quietTop }
  }, [tickets, projects, focusProject, focusProjects, openDone, settled, below, quietOpen])

  // 세션끼리: 같은 요청에서 나뉨(group), 주고받은 메시지(links). 같은 두 세션 사이는 선 하나로 합친다.
  const talks = useMemo(() => {
    const pairs = new Map<string, { a: Placed; b: Placed; kind: 'split' | 'message'; notes: string[]; ab: boolean; ba: boolean }>()
    const add = (a: Placed, b: Placed, kind: 'split' | 'message', note: string) => {
      const [x, y] = a.t.id < b.t.id ? [a, b] : [b, a]
      const key = `${kind}:${x.t.id}:${y.t.id}`
      const cur = pairs.get(key) ?? { a: x, b: y, kind, notes: [], ab: false, ba: false }
      cur.notes.push(note)
      if (a === x) cur.ab = true
      else cur.ba = true
      pairs.set(key, cur)
    }
    const groups = new Map<string, Placed[]>()
    for (const pl of placed.values()) {
      if (pl.t.group) groups.set(pl.t.group, [...(groups.get(pl.t.group) ?? []), pl])
      for (const l of pl.t.links ?? []) {
        const b = placed.get(l.to)
        if (b) add(pl, b, 'message', `${pl.t.id} → ${l.to}: ${l.note}`)
      }
    }
    for (const g of groups.values()) for (let i = 1; i < g.length; i++) add(g[i - 1], g[i], 'split', tr('dashboard.splitFromTheSame'))
    // Tab 순서 = 위→아래, 왼→오른(D 판정 W83)
    return [...pairs.values()].sort((p, q) => Math.min(p.a.y, p.b.y) - Math.min(q.a.y, q.b.y) || Math.min(p.a.x, p.b.x) - Math.min(q.a.x, q.b.x))
  }, [placed])

  // 맨 위 확인 필요 줄(D5·DESIGN.md 「확인 필요 맨 위」): 트리에서 찾지 않아도 질문과 허용·거절을 바로 누른다
  // 확인 필요가 된 시각이 이른 것부터(오래 기다린 것 먼저). 손이 닿아 있으면 순서를 얼린다(stableOrder.ts)
  const asksAll = useMemo(
    () => tickets.filter((t) => t.status === 'needs' && (!focusProject || t.projectId === focusProject)).sort((a, b) => stateSince(a) - stateSince(b) || a.createdAt - b.createdAt),
    [tickets, focusProject],
  )
  const asksBox = useRef<HTMLElement>(null)
  const { list: asksStable, recentlyMoved } = useStableOrder(asksAll, asksBox)
  const asks = asksStable.map((x) => x.t)
  const answer = onAnswer && ((t: Ticket, o: string) => { if (!recentlyMoved()) onAnswer(t, o) })
  // 휴대폰 들여쓴 목록도 손이 닿아 있는 동안 얼린다(W21b, 스크롤은 dash__scroll에서 일어남). 프로젝트를 넘어 한 줄로 얼린 뒤 다시 프로젝트별로 나눈다
  const listBox = useRef<HTMLDivElement>(null)
  // 가로로 넘치면 오른쪽 끝에 흐려지는 그늘(스크롤 끝이면 없앰, 디자인 판정 W21 ③)
  const [more, setMore] = useState(false)
  const checkMore = () => { const el = listBox.current; if (el) setMore(el.scrollWidth - el.clientWidth - el.scrollLeft > 2) }
  useEffect(() => {
    const el = listBox.current
    if (!el) return
    checkMore()
    const ro = new ResizeObserver(checkMore)
    ro.observe(el)
    return () => ro.disconnect()
  }, [width, mode]) // 집중 → 전체로 바꾸면 나무 칸이 새로 생긴다
  const flatRows = useMemo(() => blocks.flatMap((b) => b.rows.map((n) => ({ n, pid: b.p.id }))), [blocks])
  const { list: frozenRows } = useFrozenList(flatRows, (x) => x.n.t.id, listBox)
  const rowsOf = (pid: string) => frozenRows.filter((x) => x.pid === pid).map((x) => x.n)
  const [legend, setLegend] = useState(false)
  const legendRef = useRef<HTMLDivElement>(null)
  // 선 설명 상자는 Esc나 바깥을 누르면 닫는다. Esc면 초점을 단추로 돌린다
  useEffect(() => {
    if (!legend) return
    const key = (e: KeyboardEvent) => { if (e.key === 'Escape') { setLegend(false); legendRef.current?.querySelector('button')?.focus() } }
    const down = (e: PointerEvent) => { if (!legendRef.current?.contains(e.target as globalThis.Node)) setLegend(false) }
    document.addEventListener('keydown', key)
    document.addEventListener('pointerdown', down)
    return () => { document.removeEventListener('keydown', key); document.removeEventListener('pointerdown', down) }
  }, [legend])

  const canvas = useRef<HTMLDivElement>(null)
  const [hot, setHot] = useState<string | null>(null)
  // 5단 아래 칸에 hover·초점: 진짜 부모 칸 테두리를 올린다
  const [focusFrom, setFocusFrom] = useState<string | null>(null)
  const hotFrom = (hot ? placed.get(hot)?.from : undefined) ?? focusFrom
  const [hotTalk, setHotTalk] = useState<number | null>(null)
  const hotId = hotCell(hot, listHot) // 칸 hover가 먼저, 없으면 목록 줄 hover·초점(dashList.ts)
  // 고른 메시지 선(W83): 번호가 아니라 쌍 열쇠(「종류:a:b」)로 기억한다. 칸 자리가 바뀌어 순서만 달라져도 강조가 다른 선으로 옮겨가지 않게
  const [selKey, setSelKey] = useState<string | null>(null)
  const talkKey = (tk: { kind: string; a: Placed; b: Placed }) => `${tk.kind}:${tk.a.t.id}:${tk.b.t.id}`
  const selIdx = selKey ? talks.findIndex((tk) => talkKey(tk) === selKey) : -1
  const selTalk = selIdx >= 0 ? selIdx : null
  const setSelTalk = (i: number | null) => setSelKey(i != null && talks[i] ? talkKey(talks[i]) : null)
  useEffect(() => { if (selKey && selIdx < 0) setSelKey(null) }, [selKey, selIdx]) // 고른 선이 없어지면 풀림
  useEffect(() => {
    if (selKey == null) return
    const key = (e: KeyboardEvent) => { if (e.key === 'Escape') setSelKey(null) }
    const down = (e: PointerEvent) => { if (!(e.target as Element).closest?.('.talkhit')) setSelKey(null) } // 빈 곳(칸 포함)을 누르면 풀림
    document.addEventListener('keydown', key)
    document.addEventListener('pointerdown', down)
    return () => { document.removeEventListener('keydown', key); document.removeEventListener('pointerdown', down) }
  }, [selKey])
  // 목록 옆 대시보드: 빈 곳 누름·Esc로 칸 고름을 푼다(선 고르기와 같은 규칙)
  useEffect(() => {
    if (!listMode || !mark || !onClear) return
    const key = (e: KeyboardEvent) => { if (e.key === 'Escape' && !legend) onClear() }
    const down = (e: PointerEvent) => {
      const el = e.target as Element
      if (el.closest?.('.dash') && !el.closest('.dcell, button, a, input, .talkhit, .inbox, [role="dialog"], [role="menu"]')) onClear()
    }
    document.addEventListener('keydown', key)
    document.addEventListener('pointerdown', down)
    return () => { document.removeEventListener('keydown', key); document.removeEventListener('pointerdown', down) }
  }, [listMode, mark, onClear, legend])
  useLayoutEffect(() => {
    if (listMode) return // 목록 옆에서는 대시보드를 움직이지 않는다(고른 칸은 누른 칸이라 이미 보임)
    // 고른 티켓이 보이게
    // 고른 티켓이 보이게 위아래로만 움직인다(옆으로 밀면 프로젝트 이름이 가려진다).
    const el = selected ? canvas.current?.querySelector<HTMLElement>(`[data-key="${CSS.escape(selected)}"]`) : null
    const box = canvas.current?.parentElement
    if (!el || !box) return
    const r = el.getBoundingClientRect(), b = box.getBoundingClientRect()
    if (r.top < b.top || r.bottom > b.bottom) box.scrollTop += r.top - b.top - 80
  }, [selected, listMode])

  const cx = (p: Placed, side: 'l' | 'r' | 'c') => p.x + (side === 'l' ? 0 : side === 'r' ? W : W / 2)
  const cy = (p: Placed) => p.y + H / 2
  // 머리와 프로젝트 줄 모두 살아 있는 세션 수(끝남은 프로젝트 줄에 따로, 디자인 판정 W21 ②)
  const totalSessions = blocks.reduce((s, b) => s + b.count, 0)
  const quietLine = (
    <button type="button" className="fquiet__head" aria-expanded={quietOpen} onClick={() => setQuietOpen((v) => !v)}>
      {quietOpen ? <ChevronDown size={16} aria-hidden /> : <ChevronRight size={16} aria-hidden />}
      <strong>{tr('dashboard.quietN', { n: quiet.length })}</strong>
      <span className="fquiet__names">{quiet.map((p) => p.name).join(' · ')}</span>
    </button>
  )
  // 메시지 선은 보낸 칸 가장자리에서 받는 칸으로 짧고 매끈하게(W34 사용자 결정). 설명 알약은 없다(W33)
  // - 같은 열: 두 칸 오른쪽 가장자리 바로 옆을 지나는 작은 호. 다른 열: 마주 보는 가장자리끼리 S자
  // - 부모·자식 실선이 가장자리 한가운데를 쓰니 메시지 선은 조금 아래에서 나간다. 여러 선은 lane만큼 띄운다
  // rev: 경로가 b에서 시작하면 참(화살표 방향을 바꾼다)
  // 메시지 선 길(W83, dashLanes.ts): 칸 둘레 12px 밖, 단 사이 통로 레인 12·32·52, 오른쪽 바깥 24부터 20 간격.
  // 단을 건너뛰면 사이 단의 칸·프로젝트 머리줄·「끝남 보기」 줄을 피한 높이로 가로지른다. 경로는 늘 a → b
  const placedById = useMemo(() => new Map([...placed.values()].map((p) => [p.t.id, p])), [placed])
  const routed = useMemo(() => routeTalks(
    new Map([...placed.values()].map((p) => [p.t.id, { id: p.t.id, x: p.x, y: p.y }])),
    talks.map((t) => ({ a: t.a.t.id, b: t.b.t.id })),
    { W, H, stubs: (id) => (placedById.get(id)?.t.subagents?.running ?? 0) > 0, within: (a, b) => { const ys = blocks.filter((k) => k.rows.some((n) => n.t.id === a || n.t.id === b)); return ys.length ? [Math.min(...ys.map((k) => k.top + HEAD)), Math.max(...ys.map((k) => k.foldTop))] : null }, blocked: blocks.flatMap((b) => [[b.top - GAP, b.top + HEAD] as [number, number], ...(b.folded ? [[b.foldTop, b.foldTop + FOLD] as [number, number]] : [])]) },
  ), [placed, talks, blocks])
  // 열 아래로 건넌 선 수를 프로젝트별로 모아 다음 그림에서 틈을 늘린다. 늘린 뒤에도 같은 선이 그 틈을 쓰므로 값이 고정된다
  useEffect(() => {
    const next: Record<string, number> = {}
    for (const k of blocks) { const n = routed.below.get(String(k.top + HEAD)); if (n) next[k.p.id] = n }
    setBelow((cur) => (JSON.stringify(cur) === JSON.stringify(next) ? cur : next))
  }, [routed, blocks])
  const cw = Math.max(width, routed.maxX + PAD) // 바깥 레인이 생기면 캔버스를 넓힌다
  // 쌍(정렬한 두 번호 「a|b」)마다 고정된 모양: FNV-1a 32비트 % 24 → 색 i % 8, 점선 무늬 ⌊i / 8⌋(DESIGN.md msg-*, W34c).
  // 방향과 자리에 상관없이 같은 쌍은 같은 모양. 색은 선과 화살표에만 쓴다
  const msgStyle = (a: string, b: string) => {
    const k = a < b ? `${a}|${b}` : `${b}|${a}`
    let h = 0x811c9dc5
    for (let i = 0; i < k.length; i++) { h ^= k.charCodeAt(i); h = Math.imul(h, 0x01000193) >>> 0 }
    const i = h % 24
    return { color: i % 8, dash: Math.floor(i / 8) }
  }
  // 누름 영역 hover·초점: 그 선 하나만 진하게, 양 끝 칸 테두리를 올린다(디자인 판정 W33 ①②)
  const endTalk = selTalk != null && talks[selTalk] ? selTalk : hotTalk
  const ends = endTalk != null && talks[endTalk] ? new Set([talks[endTalk].a.t.id, talks[endTalk].b.t.id]) : null
  const needCount = focus ? bandN : asks.length
  const needLabel = tr('dashboard.needsAttentionN', { n: needCount })
  const selOn = selTalk != null && !!talks[selTalk] // 고른 선이 있으면 양 끝이 아닌 칸은 60%(W83)

  return (
    <section className="dash" aria-label={tr('dashboard.dashboard')}>
      <div className="dash__bar">
        <button className="btn btn--ghost btn--sm" onClick={onClose}><ArrowLeft size={16} aria-hidden /> {tr('dashboard.workspace')}</button>
        <h1 className="dash__title">{tr('dashboard.dashboard')}</h1>
        {/* 날짜(12/12): 「12월 12일 금요일」 */}
        <span className="dash__date">{new Date().toLocaleDateString(locale(), { month: 'long', day: 'numeric', weekday: 'long' })}</span>
        {!focus && <span className="dash__sum num">{tr('dashboard.projectsSessions', { n: blocks.length + (quietOpen ? 0 : quiet.length), totalSessions })}</span>}
        {/* Mac 상태(W9, 서버 S7). 측정이 없으면 숨는다 */}
        <HealthChip liveToken={liveToken} onPick={onPick} nameOf={nameOf} />
        {/* 집중 | 전체(메뉴형 켜짐 규칙): 머리 오른쪽 끝 */}
        <div className="seg seg--sm dash__mode" role="radiogroup" aria-label={tr('dashboard.viewMode')}>
          {(['focus', 'all'] as const).map((m) => (
            <button key={m} type="button" role="radio" aria-checked={mode === m} className={`seg__opt${mode === m ? ' seg__opt--on' : ''}`} onClick={() => setMode(m)}>{tr(m === 'focus' ? 'dashboard.focus' : 'dashboard.all')}</button>
          ))}
        </div>
        {/* 범례는 늘 펼치지 않고 「선 설명」 단추 안에(D5). 전체에서만 */}
        {!focus && <div className="dash__legendWrap" ref={legendRef}>
          <button className="btn btn--ghost btn--sm" aria-expanded={legend} aria-controls="dash-legend" onClick={() => setLegend((v) => !v)}>
            <Info size={15} aria-hidden /> {tr('dashboard.lineGuide')}
          </button>
          {legend && (
            <ul className="dash__legend" id="dash-legend" aria-label={tr('dashboard.howToReadThe')}>
              <li><i className="lg lg--continue" aria-hidden />{tr('dashboard.tookOverThatSession')}</li>
              <li><i className="lg lg--split" aria-hidden />{tr('dashboard.splitFromTheSame')}</li>
              <li><i className="lg lg--message" aria-hidden />{tr('dashboard.sessionsExchangingMessages')}</li>
            </ul>
          )}
        </div>}
      </div>

      {focus && (
        <div className="dash__focus">
          <DashFocus tickets={tickets} projects={focusProjs} orphans={!focusProject && !focusProjects?.length} hideIdle={hideIdle}
            selected={selected} listMode={listMode} listHot={listHot} mark={mark} onOpen={onPick} onCell={onCell} onAnswer={onAnswer}
            onShowDone={onShowDone} onQuietProject={onQuietProject} bandRef={bandRef} onNeeds={setBandN} usage={usage} />
        </div>
      )}

      {!focus && asks.length > 0 && (
        <section className="dash__asks" ref={asksBox} aria-label={tr('dashboard.needsAttentionN', { n: asks.length })}>
          <h2 className="dash__asksHead"><StatusIcon status="needs" size={20} still /> {tr('dashboard.needsAttentionN', { n: asks.length })}</h2>
          <ol className="dash__asksList">
            {asks.map((t) => <TicketCard key={t.id} t={t} size="l" selected={t.id === selected} onPick={onPick} onAnswer={answer} />)}
          </ol>
        </section>
      )}

      {!focus && <div className={`dash__scrollWrap${more ? ' dash__scrollWrap--more' : ''}${inbox && liveToken ? ' dash__scrollWrap--inbox' : ''}`}>
      <div className="dash__scroll" ref={listBox} onScroll={checkMore}>
        <div className="dash__canvas" ref={canvas} style={{ width: cw, height } as CSSProperties}>
          {blocks.map(({ p, top, count, done, running, needs }) => {
            const l = lineOf(p.id)
            return (
              <div key={p.id} className="dash__proj" style={{ top, '--line': l.color } as CSSProperties}>
                <span className="dash__projIn">
                {onEditProject && !p.mac
                  ? <button type="button" className="line line--s dash__lineBtn" style={{ '--line': l.color } as CSSProperties} onClick={() => onEditProject(p.id)} aria-label={tr('dashboard.changeIconFor', { name: p.name })} title={tr('dashboard.changeIcon')}>{l.letter}</button>
                  : <span className="line line--s" style={{ '--line': l.color } as CSSProperties} aria-hidden>{l.letter}</span>}
                <strong>{p.name}</strong>
                {p.dir && <span className="dash__dir">{p.dir.replace(/^\/Users\/[^/]+/, '~')}</span>}
                <span className="dash__count num">
                  {count === 0 && done ? tr('dashboard.doneOnly', { n: done }) : <>{tr('dashboard.sessions')} {count}{running ? tr('dashboard.working', { running }) : ''}{needs ? <b> {tr('dashboard.needsAttention', { needs })}</b> : null}{done ? tr('dashboard.doneN', { n: done }) : ''}</>}
                </span>
                {p.mac && <><MacChip mac={p.mac} /><span className="dash__macname">{p.mac.name}</span></>}
                {count + done === 0 && <span className="dash__none">{tr('dashboard.noSessionsYetSend')}</span>}
                </span>
              </div>
            )
          })}

          <svg className={`dash__lines${selTalk != null && talks[selTalk] ? ' dash__lines--sel' : hotId && hotTalk == null ? ' dash__lines--hover' : ''}`} width={cw} height={height} aria-hidden>
            <defs>
              {/* 화살표 머리도 선 색: 색마다 하나(#arrow-0…7). context-stroke는 브라우저 지원이 고르지 않다 */}
              {Array.from({ length: 8 }, (_, c) => (
                <marker key={c} id={`arrow-${c}`} viewBox="0 0 8 8" refX="7" refY="4" markerUnits="userSpaceOnUse" markerWidth="9" markerHeight="9" orient="auto-start-reverse">
                  <path d="M0,0 L8,4 L0,8 z" fill={`var(--msg-${c})`} />
                </marker>
              ))}
            </defs>
            {[...placed.values()].filter((pl) => pl.parent).map((pl) => {
              const a = pl.parent!
              const x1 = cx(a, 'r'), y1 = cy(a), x2 = cx(pl, 'l'), y2 = cy(pl)
              const on = hotId === pl.t.id || hotId === a.t.id
              return (
                <path
                  key={pl.t.id}
                  className={`edge edge--continue${on ? ' edge--hot' : ''}`}
                  style={{ '--line': lineOf(pl.t.projectId).color } as CSSProperties}
                  d={`M${x1},${y1} C${x1 + GX * 0.6},${y1} ${x2 - GX * 0.6},${y2} ${x2},${y2}`}
                />
              )
            })}
            {talks.map((tk, i) => {
              const g = routed.routes[i]
              if (!g) return null
              const sel = selTalk === i
              const on = sel || hotTalk === i || (hotTalk == null && (hotId === tk.a.t.id || hotId === tk.b.t.id))
              const msg = tk.kind === 'message'
              // 화살표: a→b면 b 쪽 끝. 경로가 b에서 시작하면(rev) 반대 끝
              const toB = msg && tk.ab, toA = msg && tk.ba
              const ms = msg ? msgStyle(tk.a.t.id, tk.b.t.id) : { color: 0, dash: 0 }
              const c = ms.color
              return (
                <path
                  key={`t${i}`}
                  className={`talk talk--${tk.kind}${msg ? ` talk--p${ms.dash}` : ''}${on ? ' talk--hot' : ''}${sel ? ' talk--sel' : ''}`}
                  style={msg ? { '--talk': `var(--msg-${c})` } as CSSProperties : undefined}
                  d={g.d}
                  markerEnd={toB ? `url(#arrow-${c})` : undefined}
                  markerStart={toA ? `url(#arrow-${c})` : undefined}
                />
              )
            })}
          </svg>

          {/* 메시지 선을 누르면 두 세션 메시지함. 보이지 않는 굵은 선이 누름 영역이고, 세션 칸이 그 위에 있어 칸 누르기가 먼저다 */}
          {liveToken && (
            <svg className="dash__hits" width={cw} height={height}>
              {talks.map((tk, i) => {
                if (tk.kind !== 'message') return null
                const g = routed.routes[i]
                if (!g) return null
                // 첫 누름 = 선택(나머지 선 20%, 다른 칸 60%), 고른 선을 다시 누름 = 두 메시지함(12/5 결정), 빈 곳·Esc = 풀림
                const open = () => { if (selTalk === i) { setSelTalk(null); setInbox({ session: tk.a.t.id, peer: tk.b.t.id, peerOnly: true }) } else setSelTalk(i) }
                const label = tr('dashboard.openInboxBetween', { a: tk.a.t.id, b: tk.b.t.id })
                return (
                  <path
                    key={`h${i}`}
                    className="talkhit"
                    d={g.d}
                    role="button"
                    tabIndex={0}
                    aria-label={label}
                    aria-pressed={selTalk === i}
                    onClick={open}
                    onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); open() } }}
                    onMouseEnter={() => setHotTalk(i)}
                    onMouseLeave={() => setHotTalk(null)}
                    onFocus={() => setHotTalk(i)}
                    onBlur={() => setHotTalk(null)}
                  ><title>{label}</title></path>
                )
              })}
            </svg>
          )}

          <div className="dash__nodes">
            {[...placed.values()].map((pl) => (
              <div
                key={pl.t.id}
                className={`dash__node${matches(pl.t) ? '' : ' dash__node--dim'}${selOn && !ends?.has(pl.t.id) ? ' dash__node--off' : ''}`}
                style={{ left: pl.x, top: pl.y }}
                onMouseEnter={() => setHot(pl.t.id)}
                onMouseLeave={() => setHot(null)}
                onFocus={pl.from ? () => setFocusFrom(pl.from!) : undefined}
                onBlur={pl.from ? () => setFocusFrom(null) : undefined}
              >
                <DashCell t={pl.t} from={pl.from} lost={pl.lost} parentHot={!!hotFrom && hotFrom === pl.t.id} near={!!ends?.has(pl.t.id) || (hot == null && listHot === pl.t.id)} selected={listMode ? pl.t.id === mark : pl.t.id === (inbox?.session ?? selected) || (!!inbox?.peerOnly && pl.t.id === inbox.peer)} onPick={pickCell} onOpen={listMode ? onPick : undefined} />
              </div>
            ))}
          </div>

          {blocks.filter((b) => b.folded > 0).map((b) => (
            <button key={`f${b.p.id}`} type="button" className="btn btn--ghost btn--sm dash__fold" style={{ left: PAD, top: b.foldTop }} aria-expanded={b.open} onClick={() => toggleDone(b.p.id)}>
              {b.open ? <ChevronDown size={15} aria-hidden /> : <ChevronRight size={15} aria-hidden />}
              {b.open ? tr('dashboard.hideDone') : tr('dashboard.showDone', { n: b.folded })}
            </button>
          ))}

          {quiet.length > 0 && (
            <div className="dash__quiet" style={{ top: quietTop, left: PAD }}>{quietLine}</div>
          )}

          {blocks.length + quiet.length === 0 && (
            <div className="dash__empty">
              {tickets.length === 0 && <EmptyRail />}
              <p>{tr('dashboard.noProjects')}</p>
              <button className="btn btn--primary" onClick={onNewProject}>{tr('dashboard.newProject')}</button>
            </div>
          )}
        </div>

        {/* 휴대폰: 가로 나무 대신 들여쓴 목록(D5 시안 A). 같은 부모 아래 순서는 나무와 같다 */}
        <div className="dash__list">
          {blocks.map((b) => (<Fragment key={b.p.id}>
            {quiet.length > 0 && b.p.id === quiet[0].id && <div className="dash__lquiet">{quietLine}</div>}
            <section className="dash__lproj" style={{ '--line': lineOf(b.p.id).color } as CSSProperties} aria-label={b.p.name}>
              <h2 className="dash__lhead">
                <span className="line line--s" aria-hidden>{lineOf(b.p.id).letter}</span>
                <strong>{b.p.name}</strong>
                <span className="dash__count num">{b.count === 0 && b.done ? tr('dashboard.doneOnly', { n: b.done }) : <>{tr('dashboard.sessions')} {b.count}{b.needs ? <b> {tr('dashboard.needsAttention', { needs: b.needs })}</b> : null}{b.done ? tr('dashboard.doneN', { n: b.done }) : ''}</>}</span>
                {b.p.mac && <><MacChip mac={b.p.mac} /><span className="dash__macname">{b.p.mac.name}</span></>}
              </h2>
              <ol className="dash__lrows">
                {rowsOf(b.p.id).map((n) => (
                  <li key={n.t.id} className={matches(n.t) ? '' : 'dash__node--dim'} style={{ '--d': n.depth } as CSSProperties}>
                    <DashCell t={n.t} from={n.from} lost={n.lost} selected={n.t.id === selected} onPick={onPick} />
                  </li>
                ))}
              </ol>
              {b.folded > 0 && (
                <button type="button" className="btn btn--ghost btn--sm dash__lfold" aria-expanded={b.open} onClick={() => toggleDone(b.p.id)}>
                  {b.open ? <ChevronDown size={15} aria-hidden /> : <ChevronRight size={15} aria-hidden />}
                  {b.open ? tr('dashboard.hideDone') : tr('dashboard.showDone', { n: b.folded })}
                </button>
              )}
            </section>
          </Fragment>))}
          {quiet.length > 0 && !quietOpen && <div className="dash__lquiet">{quietLine}</div>}
          {blocks.length + quiet.length === 0 && (
            <div className="dash__empty">
              {tickets.length === 0 && <EmptyRail />}
              <p>{tr('dashboard.noProjects')}</p>
              <button className="btn btn--primary" onClick={onNewProject}>{tr('dashboard.newProject')}</button>
            </div>
          )}
        </div>
      </div>

        {inbox && liveToken && (
          <Inbox liveToken={liveToken} session={inbox.session} peer={inbox.peer} peerOnly={inbox.peerOnly} nameOf={nameOf}
            onOpen={(id) => onPick(id)} onClose={() => setInbox(null)} />
        )}
      </div>}

      {/* 휴대폰 아래 줄: 확인 필요로 바로 가기, 새 요청 */}
      <div className="dash__dock">
        {needCount > 0 && (
          <button type="button" className="btn dash__dockAsk" aria-label={needLabel} title={needLabel} onClick={() => (focus ? bandRef : asksBox).current?.scrollIntoView({ block: 'start' })}>
            <StatusIcon status="needs" size={20} still />
            <span className="dash__dockLabel">{needLabel}</span>
            <span className="dash__dockCount" aria-hidden>{needCount}</span>
          </button>
        )}
        {onNew && <button type="button" className="btn btn--primary dash__dockNew" onClick={onNew}><Plus size={18} aria-hidden /> {tr('app.newRequest')}</button>}
      </div>
    </section>
  )
}
