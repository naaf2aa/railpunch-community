import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { CabinShelf } from './CabinShelf'
import { Inbox, Archive, BookOpen, Copy, Pencil, ChevronDown, ChevronLeft, ChevronRight, ExternalLink, EyeOff, FileText, Lock, Folder, FolderInput, Layers, Link2, MessageSquare, Plus, RotateCcw, Search, Shapes, Trash2, Undo2, RefreshCw, Tag as TagIcon } from 'lucide-react'
import { api, RTC } from './live'
import { reopenBody } from './chromeRules.ts'
import { canReopen, reopenTip } from './shelfReopen.ts'
import { Markdown, type WikiLinks } from './Markdown'
import { Line } from './Ticket'
import { getProjects, goneProject, lineOf, setGoneProjects, type Project, type ShelfItem, type SystemStatus, type TagInfo, type Ticket, type WikiComment, type WikiNote } from './model'
import { useMe } from './useProjects'
import { LevelPicker, LevelTag, levelName } from './Level'
import { locale, t as tr } from './i18n/core'
import { rich } from './i18n/rich'
import { snippetLines, splitNote } from './wikiBody'
import { draftAt, draftStale, editBlock, editFail, loadDraft, saveDraft, stripFront, whoChanged, type Draft } from './wikiEdit'
import { ApiError } from './live'
import { multiMacOn } from './macName'
import { setLeaveHandler } from './leaveGuard'
import { WikiKeyBand } from './Health'
import { keyFromFail } from './wikiKey'
import { TagChips, TagMenu } from './TagPicker'
import { outputsOf } from './outputs'
import { ActionMenu, type MenuItem } from './ActionMenu'
import { reopenGone } from './projectRemove.ts'
import { tagsChanged } from './tags'
import { OBJ_DIR, dirLabel, titleLabel } from './wikiTitle'
import { WikiTour, takeWikiTourGo } from './WikiTour'
import { narrow } from './inboxRoute'

type Tab = 'cabin' | 'archive' | 'artifacts' | 'wiki' | 'trash'
const TABS: { id: Tab; label: string; icon: typeof Archive }[] = [
  { id: 'archive', label: tr('shelf.archive'), icon: Archive },
  { id: 'artifacts', label: tr('shelf.artifacts'), icon: Layers },
  { id: 'cabin', label: tr('cabinShelf.archive'), icon: Inbox },
  { id: 'wiki', label: tr('shelf.wiki'), icon: BookOpen },
  { id: 'trash', label: tr('shelf.trash'), icon: Trash2 },
]

const OBJ = OBJ_DIR // 서버가 만드는 폴더 이름과 비교(화면 표시는 dirLabel·titleLabel, W81)

type WikiDir = { name: string; path: string; dirs: WikiDir[]; notes: WikiNote[]; count: number }

/** 노트 제목("폴더/이름")으로 폴더 나무를 만든다. 폴더는 이름순(오브젝트는 맨 뒤), 노트는 최근순. */
function wikiTree(notes: WikiNote[]): WikiDir {
  const root: WikiDir = { name: '', path: '', dirs: [], notes: [], count: 0 }
  for (const n of notes) {
    const segs = n.title.split('/')
    let cur = root
    cur.count++
    for (let i = 0; i < segs.length - 1; i++) {
      const path = segs.slice(0, i + 1).join('/')
      let d = cur.dirs.find((x) => x.name === segs[i])
      if (!d) { d = { name: segs[i], path, dirs: [], notes: [], count: 0 }; cur.dirs.push(d) }
      d.count++
      cur = d
    }
    cur.notes.push(n)
  }
  const sort = (d: WikiDir) => {
    d.dirs.sort((a, b) => Number(a.path === OBJ) - Number(b.path === OBJ) || a.name.localeCompare(b.name, locale()))
    d.notes.sort((a, b) => b.updated.localeCompare(a.updated))
    d.dirs.forEach(sort)
  }
  sort(root)
  return root
}
const leafOf = (t: string) => t.slice(t.lastIndexOf('/') + 1)

const day = (s?: string) => (s ? new Date(s).toLocaleDateString(locale(), { month: 'long', day: 'numeric' }) : '')
const projOf = (id: string) => id || null

type Reading = { kind: 'doc'; item: ShelfItem; text: string } | { kind: 'note'; note: WikiNote } | { kind: 'new'; title?: string; project?: string } | null

/** 제목이 그 날짜로 시작하면 아래 줄의 날짜는 되풀이라 뺀다. */
function noteMeta(n: WikiNote) {
  const d = n.updated ? new Date(n.updated) : null
  const iso = d ? `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}` : ''
  const who = n.author || '—'
  return iso && leafOf(n.title).startsWith(iso) ? who : `${who} · ${day(n.updated)}`
}

/** 아카이브: 끝난 세션의 요약·대화, 모든 아티팩트, 프로젝트 위키, 휴지통. 프로젝트는 왼쪽 메뉴에서 고른다. */
export function Shelf({ liveToken, tickets, focusProject, onReopened, allTags = null, openId, onOpenDone, multiMac = false }: {
  liveToken: string
  /** 일꾼 Mac이 있다(위키 둘러보기 s4 「여러 Mac」을 보인다) */
  multiMac?: boolean
  tickets: Ticket[]
  projects: Project[]
  focusProject: string | null
  onReopened: (sessionId: string) => void
  /** 태그(W62): 보관 항목 칩과 「태그…」 */
  allTags?: TagInfo[] | null
  /** 작업 목록 「보관 포함」 줄에서 눌러 온 보관 항목: 받은 뒤 그 문서를 연다 */
  openId?: string | null
  onOpenDone?: () => void
}) {
  const [tagMenu, setTagMenu] = useState<{ id: string; x: number; y: number } | null>(null)
  const [cardMenu, setCardMenu] = useState<{ id: string; x: number; y: number } | null>(null) // 보관 카드 오른쪽 클릭(W65)
  // 설정 「위키 둘러보기」로 왔으면 위키 칸부터(1.2.0)
  const [tab, setTab] = useState<Tab>(() => (takeWikiTourGo() ? 'wiki' : 'archive'))
  const [tourKey, setTourKey] = useState(0)
  useEffect(() => {
    const go = () => { if (takeWikiTourGo()) { setTab('wiki'); setTourKey((k) => k + 1) } }
    window.addEventListener('rp:wikitour', go)
    return () => window.removeEventListener('rp:wikitour', go)
  }, [])
  // 위키 둘러보기는 Mac 화면에서만(휴대폰 웹·좁은 화면 X)
  const tourOk = liveToken !== RTC && !narrow()
  const [items, setItems] = useState<ShelfItem[]>([])
  const [notes, setNotes] = useState<WikiNote[]>([])
  const [q, setQ] = useState('')
  // 위키 범위 = 왼쪽 메뉴에서 고른 프로젝트(없으면 모든 프로젝트). 쓰기·링크는 읽는 노트의 프로젝트를 따른다.
  const scope = focusProject
  const [reading, setReading0] = useState<Reading>(null)
  // 노트를 고치는 중(① 고치기)에 다른 노트·목록으로 가면 먼저 「고친 내용을 버릴까요?」
  const editDirty = useRef<{ current: boolean; sealed?: boolean }>({ current: false }).current
  const [leaveAsk, setLeaveAsk] = useState<(() => void) | null>(null)
  const setReading = useCallback((v: Reading | ((r: Reading) => Reading)) => {
    if (!editDirty.current) { setReading0(v); return }
    setLeaveAsk(() => () => { editDirty.current = false; setReading0(v) })
  }, [])
  // 등급 노트를 고치는 중에 탭·보기를 바꾸면 먼저 묻는다(그 글은 저장소에 남기지 않으므로). 보통 노트는 sessionStorage에서 되살린다
  const leave = useCallback((go: () => void) => {
    if (!(editDirty.current && editDirty.sealed)) { go(); return }
    setLeaveAsk(() => () => { editDirty.current = false; go() })
  }, [editDirty])
  useEffect(() => { setLeaveHandler(leave); return () => setLeaveHandler(null) }, [leave])
  const [err, setErr] = useState('')
  const [closedDirs, setClosedDirs] = useState<Set<string>>(new Set([OBJ]))
  const [allTitles, setAllTitles] = useState<string[]>([])
  // 위키 목차에서 고른 곳(W22 시안 A): 'pin' 고정 · 'recent' 최근 · 'd:<폴더>' · 'loose' 폴더 밖 · 'obj' 오브젝트
  const [wsel, setWsel] = useState<string | null>(null)

  const load = useCallback(async () => {
    try { setItems((await api.shelf(liveToken)) ?? []) } catch (e) { setErr((e as Error).message) }
  }, [liveToken])
  const loadWiki = useCallback(async () => {
    try {
      const list = (await api.wiki(liveToken, scope ?? '', q)) ?? []
      setNotes(list)
      // 자동 링크에는 찾기와 상관없이 모든 노트 제목이 필요하다
      const all = q ? ((await api.wiki(liveToken, scope ?? '', '')) ?? []) : list
      setAllTitles(all.map((n) => n.project + '\u0000' + n.title))
    } catch (e) { setErr((e as Error).message) }
  }, [liveToken, scope, q])
  useEffect(() => { setReading((r) => (r && r.kind !== 'doc' ? null : r)) }, [scope])
  // 목차: 고정, 최근, 사람이 쓴 폴더(이름 순서로 고정), 폴더 밖, 오브젝트(맨 아래)
  const idx = useMemo(() => {
    const pinned = notes.filter((n) => n.pinned).sort((a, b) => (b.pinnedAt ?? '').localeCompare(a.pinnedAt ?? ''))
    const human = notes.filter((n) => !n.title.startsWith(OBJ + '/'))
    const recent = [...human].sort((a, b) => b.updated.localeCompare(a.updated)).slice(0, 12)
    const dirs = new Map<string, WikiNote[]>()
    const loose: WikiNote[] = []
    const obj: WikiNote[] = []
    for (const n of notes) {
      const i = n.title.indexOf('/')
      if (i < 0) loose.push(n)
      else if (n.title.slice(0, i) === OBJ) obj.push(n)
      else { const d = n.title.slice(0, i); dirs.set(d, [...(dirs.get(d) ?? []), n]) }
    }
    loose.sort((a, b) => b.updated.localeCompare(a.updated))
    obj.sort((a, b) => leafOf(a.title).localeCompare(leafOf(b.title), locale()))
    const names = [...dirs.keys()].sort((a, b) => a.localeCompare(b, locale()))
    return { pinned, recent, dirs, names, loose, obj }
  }, [notes])
  const valid = (k: string | null) => !!k && (k === 'pin' ? idx.pinned.length > 0 : k === 'recent' ? true : k === 'loose' ? idx.loose.length > 0 : k === 'obj' ? idx.obj.length > 0 : idx.dirs.has(k.slice(2)))
  const wcur = valid(wsel) ? wsel! : idx.pinned.length ? 'pin' : 'recent'
  // 가로 칩 줄(읽는 중·휴대폰)이 오른쪽으로 넘치면 그늘, 끝이면 없앤다(디자인 판정 W22 ③)
  const wfRef = useRef<HTMLElement>(null)
  const [wfMore, setWfMore] = useState(false)
  const checkWf = () => { const el = wfRef.current; if (el) setWfMore(el.scrollWidth - el.clientWidth - el.scrollLeft > 2) }
  useEffect(() => {
    const el = wfRef.current
    if (!el) return
    checkWf()
    const ro = new ResizeObserver(checkWf)
    ro.observe(el)
    return () => ro.disconnect()
  })


  useEffect(() => { void load() }, [load])
  // 작업 목록 「보관 포함」 줄에서 눌러 왔으면 보관 탭에서 그 문서를 연다(W62)
  useEffect(() => {
    if (!openId) return
    const it = items.find((x) => x.id === openId)
    if (!it) return
    setTab('archive'); onOpenDone?.()
    if (it.doc) void openDoc(it)
  }, [openId, items]) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (tab === 'wiki') void loadWiki() }, [tab, loadWiki])
  // 요약을 만드는 중인 것이 있으면 3초마다 다시 본다
  const building = items.some((x) => x.building)
  useEffect(() => {
    if (!building) return
    const iv = window.setInterval(() => void load(), 3000)
    return () => window.clearInterval(iv)
  }, [building, load])

  // 3분 넘게 '요약 중'이면 멈춘 것으로 본다(서버가 다른 일로 꺼졌던 경우 등). 서버는 실제로 만드는 중이면 다시 만들기를 거절한다.
  const stuck = (x: ShelfItem) => !!x.buildAt && Date.now() - new Date(x.buildAt).getTime() > 3 * 60_000
  const match = (s: string) => !q || s.toLowerCase().includes(q.toLowerCase())
  const archived = items.filter((x) => x.status === 'archived' && match(`${x.ticket} ${x.title} ${x.summary ?? ''} ${x.project}`))
  const trashed = items.filter((x) => x.status === 'trash' && match(`${x.ticket} ${x.title}`))

  // 아티팩트: 진행 중인 티켓 + 보관한 세션
  const artifacts = useMemo(() => {
    const out: { url: string; ticket: string; title: string; project: string; when: string; live: boolean }[] = []
    const seen = new Set<string>()
    for (const t of tickets) for (const u of t.artifacts ?? []) if (!seen.has(u)) { seen.add(u); out.push({ url: u, ticket: t.id, title: t.text, project: t.projectId ?? 'default', when: new Date(t.createdAt).toISOString(), live: true }) }
    for (const x of items) if (x.status === 'archived') for (const u of x.artifacts ?? []) if (!seen.has(u)) { seen.add(u); out.push({ url: u, ticket: x.ticket, title: x.title, project: x.project, when: x.endedAt, live: false }) }
    return out.filter((a) => match(`${a.ticket} ${a.title} ${a.project}`)).sort((a, b) => b.when.localeCompare(a.when))
  }, [tickets, items, q])

  const act = async (fn: () => Promise<unknown>) => {
    setErr('')
    try { await fn(); await load() } catch (e) { setErr((e as Error).message) }
  }
  const openDoc = async (item: ShelfItem) => {
    setErr('')
    try { setReading({ kind: 'doc', item, text: await api.shelfDoc(liveToken, item.id) }) } catch (e) { setErr((e as Error).message) }
  }
  // 봉인 노트를 열지 못했으면(열쇠 키체인 문제, ⑨) 서버 오류 글 대신 /api/system wikiKey로 까닭을 띠로 보인다
  const [keyErr, setKeyErr] = useState<SystemStatus['wikiKey'] | null>(null)
  const openNote = async (n: WikiNote) => {
    setErr(''); setKeyErr(null)
    try { setReading({ kind: 'note', note: await api.wikiRead(liveToken, n.project, n.title) }) } catch (e) {
      const msg = (e as Error).message
      // 새 서버는 403 no-key(reason)를 준다. 없으면(옛 서버) /api/system wikiKey로
      const k = keyFromFail(e instanceof ApiError ? e.data : undefined)
        ?? await api.system(liveToken).then((s) => s.wikiKey ?? null, () => null)
      if (k) setKeyErr(k); else setErr(msg)
    }
  }
  const curProj = (reading?.kind === 'note' ? reading.note.project : null) ?? scope ?? 'default'
  const openTitle = (title: string, project = curProj) => void openNote({ project, title, author: '', updated: '', size: 0 })
  const links: WikiLinks = {
    titles: allTitles.filter((t) => t.startsWith(curProj + '\u0000')).map((t) => t.slice(curProj.length + 1)),
    self: reading?.kind === 'note' ? reading.note.title : undefined,
    open: (t) => openTitle(t),
    create: (title) => setReading({ kind: 'new', title }),
  }
  const toggleDir = (path: string) => setClosedDirs((s) => { const n = new Set(s); if (n.has(path)) n.delete(path); else n.add(path); return n })
  const isOn = (n: WikiNote) => reading?.kind === 'note' && reading.note.title === n.title && reading.note.project === n.project
  const noteRow = (n: WikiNote, full = false) => (
    <li key={n.project + n.title}>
      <button className={`note${isOn(n) ? ' note--on' : ''}`} onClick={() => void openNote(n)}>
        <span className="note__title">{n.pii && <Lock size={13} aria-label={levelName(n.level)} className="note__lock" />}<span className="note__titleText">{full ? titleLabel(n.title) : leafOf(n.title)}</span>{n.pinned && <span className="note__pin">{tr('shelf.pin')}</span>}</span>
        <span className="note__meta">{full && !scope ? `${lineOf(projOf(n.project)).name} · ` : ''}{noteMeta(n)}</span>
        {/* 찾기 결과: 맞은 줄 조각, 맞은 글자는 warn-tint(D6) */}
        {n.snippet && <span className="note__snip">{snippetLines(n.snippet, n.hits).slice(0, 2).map((ln, li) => (
          <span key={li} className="note__snipLine">{ln.map((p, i) => (p.hit ? <mark key={i} className="note__hit">{p.text}</mark> : <span key={i}>{p.text}</span>))}</span>
        ))}</span>}
      </button>
    </li>
  )
  const objChip = (n: WikiNote) => (
    <li key={n.project + n.title}>
      <button className={`objchip${isOn(n) ? ' objchip--on' : ''}`} onClick={() => void openNote(n)} title={`${n.title} · ${day(n.updated)}`}>{leafOf(n.title)}</button>
    </li>
  )
  // 폴더: 머리줄(접기) + 그 안의 노트 격자. 오브젝트는 작은 낱말 칩.
  const renderDir = (d: WikiDir, key: string, project: string): React.ReactNode => (
    <>
      {d.notes.length > 0 && <ul className="notes">{d.notes.map((n) => noteRow(n))}</ul>}
      {d.dirs.map((x) => {
        const id = key + '/' + x.path
        const isObj = x.path === OBJ
        const open = !closedDirs.has(isObj ? (scope ? OBJ : id) : id)
        return (
          <section key={id} className={`wdir${isObj ? ' wdir--obj' : ''}`} aria-label={tr('shelf.folder', { name: dirLabel(x.path, x.name) })}>
            <div className="wdir__row">
              <button className="wdir__btn" aria-expanded={open} onClick={() => toggleDir(isObj && scope ? OBJ : id)}>
                {open ? <ChevronDown size={15} aria-hidden /> : <ChevronRight size={15} aria-hidden />}
                {isObj ? <Shapes size={15} aria-hidden /> : <Folder size={15} aria-hidden />}
                <span className="wdir__name">{dirLabel(x.path, x.name)}</span>
                <span className="shelf__n">{x.count}</span>
              </button>
              {!isObj && (
                <button className="btn btn--ghost btn--icon btn--sm wdir__add" aria-label={tr('shelf.newNoteIn', { name: dirLabel(x.path, x.name) })} title={tr('shelf.newNoteInThis')} onClick={() => setReading({ kind: 'new', title: x.path + '/', project })}><Plus size={14} aria-hidden /></button>
              )}
            </div>
            {open && (isObj
              ? <ul className="objchips">{x.notes.map(objChip)}</ul>
              : <div className="wdir__in">{renderDir(x, id, project)}</div>)}
          </section>
        )
      })}
    </>
  )
  // 목록에서 뺀 프로젝트(1.2.0): 이름·글자·색은 ?deleted=1로 채우고, 그 세션은 다시 열 수 없다(서버 400 project-deleted)
  useEffect(() => { api.projectsGone(liveToken).then(setGoneProjects, () => {}) }, [liveToken])
  const [goneToast, setGoneToast] = useState(false)
  useEffect(() => { if (!goneToast) return; const h = window.setTimeout(() => setGoneToast(false), 3000); return () => window.clearTimeout(h) }, [goneToast])
  const isGone = (item: ShelfItem) => reopenGone(item.project, getProjects(), goneProject)
  const reopen = async (item: ShelfItem) => {
    setErr('')
    if (isGone(item)) return // 꺼진 단추(aria-disabled): 눌러도 아무 일 없음. 서버가 400을 줄 때만 토스트
    try {
      const s = await api.shelfAct(liveToken, item.id, 'reopen', reopenBody(item, liveToken === RTC))
      onReopened(s.id)
    } catch (e) {
      if (e instanceof ApiError && e.data?.code === 'project-deleted') setGoneToast(true)
      else if (e instanceof ApiError && e.data?.code === 'assistant') setErr(tr('shelf.reopenAssistant')) // 목록이 낡아 단추가 남았을 때(서버 409)
      else setErr((e as Error).message)
    }
  }

  const count = { archive: items.filter((x) => x.status === 'archived').length, artifacts: artifacts.length, wiki: notes.length, trash: items.filter((x) => x.status === 'trash').length }

  return (
    <section className={`shelf${reading ? ' shelf--reading' : ''}`} aria-label={tr('shelf.archive')}>
      {goneToast && <div className="toast" role="status">{tr('projectRemove.reopenGone')}</div>}
      <div className="shelf__bar">
        <nav className="tabs" aria-label={tr('shelf.archiveTabs')}>
          {TABS.map(({ id, label, icon: I }) => (
            <button key={id} className={`tab${tab === id ? ' tab--on' : ''}`} aria-pressed={tab === id} onClick={() => leave(() => { setTab(id); setReading0(null) })}>
              <I size={15} aria-hidden /> {label}
              {id !== 'wiki' && id !== 'cabin' && <span className="shelf__n">{count[id]}</span>}
            </button>
          ))}
        </nav>
        {tab !== 'cabin' && <label className="shelf__search">
          <Search size={15} aria-hidden />
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder={tab === 'wiki' ? tr('shelf.searchTheWiki') : tr('shelf.search')} aria-label={tr('shelf.search')} />
        </label>}
      </div>
      {err && <p className="shelf__err" role="alert">{err}</p>}
      {keyErr && <WikiKeyBand k={keyErr} />}

      {tab === 'cabin' ? <CabinShelf kind="results" liveToken={liveToken} onReopened={onReopened} /> :
      <div className="shelf__body">
        <div className="shelf__list">
          {tab === 'archive' && (archived.length === 0
            ? <p className="shelf__empty">{rich(tr('shelf.noArchivedSessionsYet'), { b: <b>{tr('shelf.archive2')}</b> })}</p>
            : archived.map((x) => (
              <article key={x.id} className={`card${reading?.kind === 'doc' && reading.item.id === x.id ? ' card--on' : ''}`}
                onContextMenu={(e) => { e.preventDefault(); setCardMenu({ id: x.id, x: e.clientX, y: e.clientY }) }}>
                <header className="card__head">
                  <Line projectId={projOf(x.project)} size="s" />
                  <span className="card__no">{x.ticket}{x.generation && x.generation > 1 ? ` · G${x.generation}` : ''}</span>
                  <span className="card__proj">{lineOf(projOf(x.project)).name}</span>
                  <span className="card__date">{day(x.endedAt)}</span>
                </header>
                {!!x.tags?.length && <TagChips tags={x.tags} max={8} />}
                <h3 className="card__title">{x.title}</h3>
                {x.building && stuck(x) ? <p className="card__sum card__sum--err">{tr('shelf.summaryStuck')}</p>
                  : x.building ? <p className="card__sum card__sum--wait">{tr('shelf.writingTheSummary')}</p>
                  : x.summary ? <p className="card__sum">{x.summary.replace(/\*\*/g, '').split('\n').filter(Boolean).slice(0, 3).join(' · ')}</p>
                  : x.error ? <p className="card__sum card__sum--err">{x.error}</p> : null}
                <footer className="card__acts">
                  <button className="btn btn--ghost btn--sm" disabled={!x.doc} onClick={() => void openDoc(x)}><FileText size={15} aria-hidden /> {tr('shelf.document')}</button>
                  {canReopen(x) && <button className="btn btn--ghost btn--sm" onClick={() => void reopen(x)} {...(isGone(x) ? { 'aria-disabled': true, title: tr('projectRemove.reopenGone'), 'aria-description': tr('projectRemove.reopenGone') } : { title: tr(reopenTip(x)) })}><RotateCcw size={15} aria-hidden /> {tr('shelf.reopen')}</button>}
                  {x.keep !== 'transcript' && ((x.building && stuck(x)) || (!x.building && !!x.error)) && <button className="btn btn--ghost btn--sm" onClick={() => void act(() => api.shelfAct(liveToken, x.id, 'rebuild'))}><RefreshCw size={15} aria-hidden /> {tr('shelf.rebuildSummary')}</button>}
                  <button className="btn btn--ghost btn--sm" onClick={(e) => { const r = e.currentTarget.getBoundingClientRect(); setTagMenu({ id: x.id, x: r.left, y: r.bottom + 4 }) }} title={tr('tags.menu')} aria-label={tr('tags.menu')}><TagIcon size={15} aria-hidden /></button>
                  {outputsOf(x).length > 0 && <span className="card__meta">{tr('outputs.count', { n: outputsOf(x).length })}</span>}
                  {<button className="btn btn--ghost btn--sm card__del" onClick={() => void act(() => api.shelfAct(liveToken, x.id, 'trash'))} title={tr('shelf.moveToTrashDeleted')}><Trash2 size={15} aria-hidden /></button>}
                </footer>
              </article>
            )))}

          {tab === 'artifacts' && (artifacts.length === 0
            ? <p className="shelf__empty">{tr('shelf.noArtifactsYetWhen')}</p>
            : <ul className="arts-grid">{artifacts.map((a) => (
              <li key={a.url}>
                <a className="art-card" href={a.url} target="_blank" rel="noopener noreferrer">
                  <span className="art-card__top"><Line projectId={projOf(a.project)} size="s" /><span className="card__no">{a.ticket}</span>{a.live ? <span className="art-card__live">{tr('shelf.inProgress')}</span> : <span className="card__date">{day(a.when)}</span>}</span>
                  <span className="art-card__title">{a.title}</span>
                  <span className="art-card__id"><ExternalLink size={13} aria-hidden /> {a.url.split('/').pop()?.slice(0, 10)}</span>
                </a>
              </li>
            ))}</ul>)}

          {tab === 'wiki' && tourOk && <WikiTour key={tourKey} multi={multiMac} />}
          {tab === 'wiki' && (
            <div className="wiki">
              <div className="wiki__bar">
                <h2 className="wiki__scope">{scope ? <><Line projectId={projOf(scope)} size="s" /> {tr('shelf.wiki2', { name: lineOf(projOf(scope)).name })}</> : tr('shelf.allProjectWikis')}</h2>
                {<button className="btn btn--ghost btn--sm wiki__new" onClick={() => setReading({ kind: 'new', project: scope ?? 'default' })}><Plus size={15} aria-hidden /> {tr('shelf.newNote')}{scope ? '' : ' '}{scope ? '' : tr('shelf.default')}</button>}
                {scope && notes.length > 0 && (
                  <button className="btn btn--ghost btn--sm" title={tr('shelf.reExtractKeyTerms')}
                    onClick={async () => { try { const r = await api.wikiReindex(liveToken, scope); setErr(''); alert(tr('shelf.extractingKeyTermsFrom', { queued: r.queued })) } catch (e) { setErr((e as Error).message) } }}>
                    <Shapes size={15} aria-hidden /> {tr('shelf.rebuildObjects')}
                  </button>
                )}
              </div>
              {notes.length === 0
                ? <p className="shelf__empty">{q ? tr('shelf.noNotesMatch', { q }) : tr('shelf.noNotesYetSessions')}</p>
                : q ? <ul className="notes">{notes.map((n) => noteRow(n, true))}</ul>
                : (
                  // 시안 A: 왼쪽 폴더 목차 + 행 목록(읽는 중이거나 휴대폰이면 목차가 위쪽 칩 줄이 된다)
                  <div className="wiki__a">
                    <nav className={`wfold${wfMore ? ' wfold--more' : ''}`} aria-label={tr('shelf.wikiIndex')} ref={wfRef} onScroll={checkWf}>
                      {([
                        idx.pinned.length ? ['pin', tr('shelf.pin'), idx.pinned.length] : null,
                        ['recent', tr('shelf.recent'), idx.recent.length],
                        'gap',
                        ...idx.names.map((d) => ['d:' + d, d, idx.dirs.get(d)!.length]),
                        idx.loose.length ? ['loose', tr('shelf.outsideFolders'), idx.loose.length] : null,
                        idx.obj.length ? 'gap' : null,
                        idx.obj.length ? ['obj', dirLabel(OBJ), idx.obj.length] : null,
                      ] as ([string, string, number] | 'gap' | null)[]).map((e, i) => e === null ? null : e === 'gap'
                        ? <span key={'g' + i} className="wfold__gap" aria-hidden />
                        : (
                          <button key={e[0]} type="button" className={`wfold__item${wcur === e[0] ? ' wfold__item--on' : ''}`} aria-current={wcur === e[0] ? 'true' : undefined} onClick={() => setWsel(e[0])}>
                            <span className="wfold__ico" aria-hidden>{e[0] === 'obj' ? <Shapes size={14} /> : e[0].startsWith('d:') ? <Folder size={14} /> : null}</span>
                            <span className="wfold__name">{e[1]}</span>
                            <span className="shelf__n">{e[2]}</span>
                          </button>
                        ))}
                    </nav>
                    <div className="wiki__rows">
                      {wcur === 'pin' ? <ul className="notes notes--rows">{idx.pinned.map((n) => noteRow(n, true))}</ul>
                        : wcur === 'recent' ? <ul className="notes notes--rows">{idx.recent.map((n) => noteRow(n, true))}</ul>
                        : wcur === 'loose' ? <ul className="notes notes--rows">{idx.loose.map((n) => noteRow(n))}</ul>
                        : wcur === 'obj' ? <ul className="objchips">{idx.obj.map(objChip)}</ul>
                        : (() => {
                          const d = wcur.slice(2)
                          const ns = idx.dirs.get(d)!
                          const tree = wikiTree(ns).dirs[0]
                          const project = scope ?? ns[0].project
                          return (
                            <>
                              <div className="wiki__rowsHead">
                                <h3 className="wiki__rowsTitle"><Folder size={15} aria-hidden /> {d}</h3>
                                <button className="btn btn--ghost btn--sm" onClick={() => setReading({ kind: 'new', title: d + '/', project })}><Plus size={14} aria-hidden /> {tr('shelf.newNoteInThis')}</button>
                              </div>
                              {renderDir(tree, project + '/' + d, project)}
                            </>
                          )
                        })()}
                    </div>
                  </div>
                )}
            </div>
          )}


          {tab === 'trash' && (trashed.length === 0
            ? <p className="shelf__empty">{tr('shelf.trashIsEmpty')}</p>
            : trashed.map((x) => {
              const left = Math.max(0, 7 - Math.floor((Date.now() - Date.parse(x.deletedAt ?? '')) / 86400_000))
              return (
                <article key={x.id} className="card card--trash">
                  <header className="card__head"><Line projectId={projOf(x.project)} size="s" /><span className="card__no">{x.ticket}{x.generation && x.generation > 1 ? ` · G${x.generation}` : ''}</span><span className="card__date">{tr('shelf.deletedInDays', { left })}{x.dropTranscript ? ' · ' : ''}{x.dropTranscript ? tr('shelf.includesFullTranscript') : ''}</span></header>
                  <h3 className="card__title">{x.title}</h3>
                  <footer className="card__acts">{<button className="btn btn--ghost btn--sm" onClick={() => void act(() => api.shelfAct(liveToken, x.id, 'restore'))}><Undo2 size={15} aria-hidden /> {tr('shelf.restore')}</button>}</footer>
                </article>
              )
            }))}
        </div>

        {reading && (
          <div className="shelf__read">
            <button className="btn btn--ghost btn--sm shelf__back" onClick={() => setReading(null)}><ChevronLeft size={16} aria-hidden /> {tr('shelf.list')}</button>
            {reading.kind === 'doc' && <Markdown text={reading.text} />}
            {reading.kind === 'note' && <NoteView key={reading.note.title} liveToken={liveToken} note={reading.note} links={links} dirtyRef={editDirty} onChanged={async (n) => { await loadWiki(); if (n) setReading0({ kind: 'note', note: n }); else setReading0(null) }} />}
            {leaveAsk && <DiscardAsk onKeep={() => setLeaveAsk(null)} onDiscard={() => { const go = leaveAsk; setLeaveAsk(null); go() }} />}
            {reading.kind === 'new' && <NoteForm key={(reading.project ?? '') + (reading.title ?? '')} liveToken={liveToken} project={reading.project ?? curProj} initial={reading.title} onSaved={async (title) => { const p = reading.project ?? curProj; await loadWiki(); openTitle(title, p) }} />}
          </div>
        )}
      </div>}
      {cardMenu && (() => {
        const it = items.find((x) => x.id === cardMenu.id)
        if (!it) return null
        // 보관함 카드에 맞는 것만: 문서 열기, 다시 열기(Claude 대화가 있을 때), 태그, 휴지통으로(카드 단추와 같은 규칙)
        const groups: MenuItem[][] = [
          [
            { key: 'doc', label: tr('menu.openDoc'), icon: <FileText size={15} />, disabled: !it.doc, onSelect: () => void openDoc(it) },
            { key: 'reopen', label: tr('shelf.reopen'), icon: <RotateCcw size={15} />, hidden: !canReopen(it), disabled: isGone(it), why: isGone(it) ? tr('projectRemove.reopenGone') : undefined, onSelect: () => void reopen(it) },
          ],
          [{ key: 'tags', label: tr('tags.menu'), icon: <TagIcon size={15} />, onSelect: () => setTagMenu({ id: it.id, x: cardMenu.x, y: cardMenu.y }) }],
          [{ key: 'trash', label: tr('menu.toTrash'), icon: <Trash2 size={15} />, danger: true, onSelect: () => void act(() => api.shelfAct(liveToken, it.id, 'trash')) }],
        ]
        return <ActionMenu x={cardMenu.x} y={cardMenu.y} label={tr('menu.sessionMenu', { title: it.title })} groups={groups} onClose={() => setCardMenu(null)} />
      })()}
      {tagMenu && (() => {
        const it = items.find((x) => x.id === tagMenu.id)
        return it ? (
          <TagMenu x={tagMenu.x} y={tagMenu.y} title={it.title} tags={it.tags ?? []} all={allTags}
            onSave={async (next) => { await api.shelfTags(liveToken, it.id, next); await load(); tagsChanged() }}
            onClose={() => setTagMenu(null)} />
        ) : null
      })()}
    </section>
  )
}

/** 노트 본문: 제목과 같은 첫 # 머리는 숨기고, 날짜 칸은 최신 먼저. 오래된 칸은 「이전 갱신 N개」로 접는다(W18). */
function NoteBody({ note, links }: { note: WikiNote; links: WikiLinks }) {
  const parts = useMemo(() => splitNote(note.body ?? '', note.title), [note.body, note.title])
  const [older, setOlder] = useState(false)
  if (parts.sections.length === 0) return <Markdown text={parts.intro} links={links} />
  const [first, ...rest] = parts.sections
  const sec = (s: { head: string; body: string }) => (
    <section key={s.head + s.body.length} className="nsec" aria-label={s.head}>
      <h3 className="nsec__head">{s.head}</h3>
      <Markdown text={s.body} links={links} />
    </section>
  )
  return (
    <>
      {parts.intro && <Markdown text={parts.intro} links={links} />}
      {sec(first)}
      {rest.length > 0 && (older
        ? rest.map(sec)
        : null)}
      {rest.length > 0 && (
        // 누를 수 있는 것으로 보이게 펼침 화살표를 앞에, 펼친 뒤에는 「이전 갱신 접기」(디자인 판정 W18 ③)
        <button type="button" className="btn btn--ghost btn--sm nsec__more" aria-expanded={older} onClick={() => setOlder((v) => !v)}>
          {older ? <ChevronDown size={15} aria-hidden /> : <ChevronRight size={15} aria-hidden />}
          {older ? tr('shelf.hideOlderUpdates') : tr('shelf.olderUpdates', { n: rest.length })}
        </button>
      )}
    </>
  )
}

/** 「고친 내용을 버릴까요?」 [계속 고치기] [버리기](danger) */
function DiscardAsk({ onKeep, onDiscard }: { onKeep: () => void; onDiscard: () => void }) {
  const keep = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    keep.current?.focus()
    const esc = (e: KeyboardEvent) => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); onKeep() } }
    window.addEventListener('keydown', esc, true)
    return () => window.removeEventListener('keydown', esc, true)
  }, [onKeep])
  return (
    <div className="scrim wedit__scrim" onClick={(e) => { if (e.target === e.currentTarget) onKeep() }}>
      <div className="wedit__ask" role="alertdialog" aria-modal="true" aria-labelledby="wedit-ask">
        <p id="wedit-ask" className="wedit__askQ">{tr('wikiEdit.discardQ')}</p>
        <div className="life__go">
          <button ref={keep} type="button" className="btn btn--ghost btn--sm" onClick={onKeep}>{tr('wikiEdit.keepEditing')}</button>
          <button type="button" className="btn btn--danger btn--sm" onClick={onDiscard}>{tr('wikiEdit.discard')}</button>
        </div>
      </div>
    </div>
  )
}

type Fail = ReturnType<typeof editFail>

/** 본문 고치기(① DESIGN 「웹 노트 본문 고치기」): 렌더된 본문 자리를 원문 textarea로. 저장은 본문 전체 바꾸기 + base(rev) */
function NoteEditor({ liveToken, note, owner, dirtyRef, onDone, resume }: {
  liveToken: string; note: WikiNote; owner: { name: string } | null; resume: Draft | null
  dirtyRef: { current: boolean; sealed?: boolean }; onDone: (saved: WikiNote | null) => void
}) {
  const me = useMe()
  const start = useMemo(() => stripFront(note.body ?? ''), [note.body])
  const [orig, setOrig] = useState(start)
  const [draft, setDraft] = useState(resume?.text ?? start)
  const [base, setBase] = useState(resume?.base ?? note.rev ?? '')
  const [busy, setBusy] = useState<'' | 'save' | 'force'>('')
  // 이어 고치기인데 그사이 노트가 바뀌었으면 처음부터 충돌 띠: 새 내용은 지금 읽은 노트
  const [fail, setFail] = useState<Fail | null>(() => resume && draftStale(resume, note.rev) ? { kind: 'conflict', rev: note.rev ?? '', by: note.author, body: note.body ?? '' } : null)
  const [mine, setMine] = useState<string | null>(null) // 새 내용을 불러온 뒤 남겨 둔 내 글
  const [ask, setAsk] = useState(false)
  const box = useRef<HTMLTextAreaElement>(null)
  const dirty = draft !== orig
  dirtyRef.current = dirty
  dirtyRef.sealed = !!note.pii
  // 고치던 글은 노트별로 남긴다. 버리기·저장으로 닫히면 지우고, 탭·보기를 바꿔 사라지면(dirty인 채) 남겨 둔다
  useEffect(() => { saveDraft(sessionStorage, note.project, note.title, dirty ? { text: draft, base, at: new Date().toISOString() } : null, !!note.pii) }, [dirty, draft, base, note.project, note.title, note.pii])
  useEffect(() => () => { if (!dirtyRef.current) saveDraft(sessionStorage, note.project, note.title, null); dirtyRef.current = false }, [dirtyRef, note.project, note.title])
  useEffect(() => { const t = box.current; if (t) { t.focus(); t.setSelectionRange(0, 0); t.scrollTop = 0 } }, [])
  // 높이는 글에 맞춰(최소 240px·최대 70vh는 CSS)
  useEffect(() => { const t = box.current; if (t) { t.style.height = 'auto'; t.style.height = `${t.scrollHeight + 2}px` } }, [draft])
  // 창 닫기: 바뀐 것이 있으면 브라우저 확인
  useEffect(() => {
    if (!dirty) return
    const f = (e: BeforeUnloadEvent) => { e.preventDefault(); e.returnValue = '' }
    window.addEventListener('beforeunload', f)
    return () => window.removeEventListener('beforeunload', f)
  }, [dirty])
  const save = async (force = false) => {
    if (!dirty && !force) return
    const b = force && fail?.kind === 'conflict' ? fail.rev : base
    setBusy(force ? 'force' : 'save')
    try {
      await api.wikiReplace(liveToken, note.project, note.title, draft, b)
      dirtyRef.current = false
      onDone(await api.wikiRead(liveToken, note.project, note.title))
    } catch (e) {
      setFail(editFail(e instanceof ApiError ? e : { message: (e as Error).message }))
    } finally { setBusy('') }
  }
  const cancel = () => { if (dirty) setAsk(true); else onDone(null) }
  // 새 내용은 GET을 다시(일꾼의 409 body는 그 Mac 사본이라 주인보다 늦을 수 있다, 검토). GET이 안 되면 409 body로
  const loadNew = async () => {
    if (fail?.kind !== 'conflict') return
    let fresh = stripFront(fail.body), rev = fail.rev
    try { const n = await api.wikiRead(liveToken, note.project, note.title); if (n.rev) { fresh = stripFront(n.body ?? ''); rev = n.rev } } catch { /* 409 body로 */ }
    setMine(draft); setOrig(fresh); setDraft(fresh); setBase(rev); setFail(null)
  }
  const who = fail?.kind === 'conflict' ? whoChanged(fail.by, me.name) : null
  const whoText = who ? (who.kind === 'window' ? tr('wikiEdit.otherWindow') : who.kind === 'session' ? tr('wikiEdit.bySession', { no: who.name }) : who.name) : ''
  const ownerName = owner?.name || tr('mac.here')
  return (
    <div className="wedit">
      {note.pii && <p className="wedit__sealed"><Lock size={13} aria-hidden /> {tr('wikiEdit.sealed')}</p>}
      {fail?.kind === 'conflict' && (
        <div className="wedit__band wedit__band--warn" role="alert">
          <p>{tr('wikiEdit.conflict', { who: whoText })}</p>
          <div className="wedit__bandActs">
            <button type="button" className="btn btn--sm" onClick={() => void loadNew()}>{tr('wikiEdit.loadNew')}</button>
            <button type="button" className="btn btn--sm wedit__force" disabled={!!busy} onClick={() => void save(true)}>{busy === 'force' ? tr('wikiEdit.saving') : tr('wikiEdit.saveAnyway')}</button>
          </div>
        </div>
      )}
      {fail && fail.kind !== 'conflict' && (
        <p className="wedit__band wedit__band--stamp" role="alert">
          {fail.kind === 'offline' ? tr('wikiEdit.sendFail', { name: ownerName })
            : fail.kind === 'noKey' ? tr('wikiEdit.noKey')
            : fail.kind === 'tooBig' ? tr('wikiEdit.tooBig')
            : fail.msg}
        </p>
      )}
      <label className="sr" htmlFor="wedit-box">{tr('wikiEdit.aria', { title: note.title })}</label>
      <textarea id="wedit-box" ref={box} className="wedit__box" value={draft} spellCheck={false} aria-label={tr('wikiEdit.aria', { title: note.title })}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={(e) => {
          if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 's') { e.preventDefault(); void save() }
          else if (e.key === 'Escape' && !e.nativeEvent.isComposing) { e.preventDefault(); e.stopPropagation(); cancel() }
        }} />
      <div className="wedit__go">
        {busy === 'save' && owner && <span className="wedit__sending">{tr('wikiEdit.sending', { name: ownerName })}</span>}
        <button type="button" className="btn btn--ghost btn--sm" onClick={cancel}>{tr('wikiEdit.cancel')}</button>
        <button type="button" className="btn btn--primary btn--sm" disabled={!dirty || !!busy} aria-busy={busy === 'save'} onClick={() => void save()}>{busy === 'save' ? tr('wikiEdit.saving') : tr('wikiEdit.save')}</button>
      </div>
      {mine !== null && (
        <details className="wedit__mine">
          <summary><span>{tr('wikiEdit.mine')}</span>
            <button type="button" className="btn btn--ghost btn--sm wedit__copy" onClick={(e) => { e.preventDefault(); void navigator.clipboard?.writeText(mine) }}><Copy size={14} aria-hidden /> {tr('wikiEdit.copy')}</button>
          </summary>
          <pre className="wedit__mineText">{mine}</pre>
        </details>
      )}
      {ask && <DiscardAsk onKeep={() => { setAsk(false); box.current?.focus() }} onDiscard={() => { setAsk(false); dirtyRef.current = false; onDone(null) }} />}
    </div>
  )
}

/** 이 Mac이 일꾼이면 주인 Mac(이름·연결). 여러 Mac이 아니면 null. 일꾼의 위키 쓰기는 서버가 주인에게 넘긴다 */
function useOwnerMac(liveToken: string): { name: string; online: boolean } | null {
  const [o, setO] = useState<{ name: string; online: boolean } | null>(null)
  useEffect(() => {
    if (!multiMacOn()) return
    let live = true
    const load = () => api.rtcDevicesFull(liveToken).then((r) => {
      const d = (r.devices ?? []).find((x) => x.kind === 'mac' && !x.pending)
      if (live) setO(d ? { name: d.name, online: !!r.online?.[d.id] } : null)
    }, () => {})
    void load()
    const id = window.setInterval(load, 10000)
    return () => { live = false; clearInterval(id) }
  }, [liveToken])
  return o
}

function NoteView({ liveToken, note, links, onChanged, dirtyRef }: { liveToken: string; note: WikiNote; links: WikiLinks; onChanged: (n: WikiNote | null) => void; dirtyRef: { current: boolean; sealed?: boolean } }) {
  const me = useMe()
  const [editing, setEditing] = useState(false)
  const owner = useOwnerMac(liveToken)
  // 등급 노트인데 본문이 없으면 열쇠를 아직 못 받은 Mac. 주인이 끊긴 일꾼도 못 고친다
  const block = editBlock(note) // rev 없는 서버(옛 판·일꾼의 주인이 옛 판)는 덧붙이기만 알아 끈다
  const editOff = block === 'noKey' ? tr('wikiEdit.noKeyTip') : block === 'noServer' ? tr('wikiEdit.noServerTip') : owner && !owner.online ? tr('wikiEdit.ownerOff', { name: owner.name }) : ''
  const [resume, setResume] = useState<Draft | null>(() => note.pii ? null : loadDraft(sessionStorage, note.project, note.title))
  const [useResume, setUseResume] = useState(false)
  const [undo, setUndo] = useState<Draft | null>(null)
  useEffect(() => { if (!undo) return; const id = window.setTimeout(() => setUndo(null), 5000); return () => clearTimeout(id) }, [undo])
  const [add, setAdd] = useState('')
  const [busy, setBusy] = useState(false)
  const save = async () => {
    if (!add.trim()) return
    setBusy(true)
    try {
      await api.wikiWrite(liveToken, note.project, note.title, add)
      setAdd('')
      onChanged(await api.wikiRead(liveToken, note.project, note.title))
    } finally { setBusy(false) }
  }
  const move = async () => {
    const to = prompt(tr('shelf.moveToUseFor'), note.title)?.trim()
    if (!to || to === note.title) return
    try {
      const r = await api.wikiMove(liveToken, note.project, note.title, to)
      onChanged(await api.wikiRead(liveToken, note.project, r.title))
    } catch (e) { alert((e as Error).message) }
  }
  const [pinBusy, setPinBusy] = useState(false)
  const pin = async () => {
    setPinBusy(true)
    try {
      const on = !note.pinned
      await api.wikiPin(liveToken, note.project, note.title, on)
      onChanged({ ...note, pinned: on, pinnedAt: on ? new Date().toISOString() : undefined })
    } catch (e) { alert((e as Error).message) } finally { setPinBusy(false) }
  }
  const crumbs = note.title.split('/')
  const isObj = note.title.startsWith(OBJ + '/')
  return (
    <>
      {crumbs.length > 1 && <p className="note__crumbs">{crumbs.slice(0, -1).map((c, i) => <span key={i}>{i === 0 ? dirLabel(c) : c} / </span>)}</p>}
      {/* 노트 이름은 여기서 한 번(본문 첫 # 제목은 숨김, W18b) */}
      <div className="note__nameRow">
        <h2 className="note__name">{crumbs[crumbs.length - 1]}</h2>
        {/* 고정(W22): 보통 버튼, 켜지면 채운 칩. 서버 위키 메타에 저장(S12) */}
        {!isObj && !editing && (
          <button type="button" className="btn btn--ghost btn--sm note__editBtn" disabled={!!editOff} title={editOff || undefined} onClick={() => setEditing(true)}>
            <Pencil size={14} aria-hidden /> {tr('wikiEdit.edit')}
          </button>
        )}
        {!isObj && (
          <button type="button" className="btn btn--sm note__pinBtn" aria-pressed={!!note.pinned} disabled={pinBusy} onClick={() => void pin()} title={note.pinned ? tr('shelf.unpin') : undefined}>
            {note.pinned ? tr('shelf.pinnedOn') : tr('shelf.pinAction')}
          </button>
        )}
      </div>
      <p className="note__by">{tr('shelf.wiki3', { project: note.project, v: ' · ' })}{isObj ? tr('shelf.autoObject') : <>{tr('shelf.lastEditedBy')} <b>{note.author || '—'}</b></>}{note.pii && <> · <LevelTag level={note.level} /></>}</p>
      {!note.pii && note.piiSuggest && (
        <p className="note__pii" role="status">
          <EyeOff size={14} aria-hidden /> {tr('shelf.thisSeemsToContain')}
          <button className="btn btn--sm" onClick={async () => { await api.piiConfirm(liveToken, note.piiSuggest!); onChanged({ ...note, pii: note.piiSuggest, piiSuggest: undefined }) }}>{tr('shelf.markAsPersonalData')}</button>
        </p>
      )}
      {!editing && resume && !editOff && (
        <p className="wedit__resume" role="status">
          <span>{draftAt(resume.at) ? tr('wikiEdit.resumeAt', { at: draftAt(resume.at) }) : tr('wikiEdit.resumeQ')}</span>
          <button type="button" className="btn btn--ghost btn--sm" onClick={() => {
            // 확인 없이 바로 지우고, 5초 동안 되돌릴 수 있게
            const d = resume
            saveDraft(sessionStorage, note.project, note.title, null); setResume(null); setUndo(d)
          }}>{tr('wikiEdit.discard')}</button>
          <button type="button" className="btn btn--primary btn--sm" onClick={() => { setUseResume(true); setEditing(true) }}>{tr('wikiEdit.resume')}</button>
        </p>
      )}
      {editing
        ? <NoteEditor liveToken={liveToken} note={note} owner={owner} dirtyRef={dirtyRef} resume={useResume ? resume : null} onDone={(n) => { setEditing(false); setResume(null); setUseResume(false); if (n) onChanged(n) }} />
        : <NoteBody note={note} links={links} />}
      {(note.backlinks?.length ?? 0) > 0 && (
        <section className="blinks" aria-label={tr('shelf.notesLinkingHere')}>
          <h3 className="cmts__h"><Link2 size={15} aria-hidden /> {tr('shelf.notesLinkingHere2', { n: note.backlinks!.length })}</h3>
          <ul className="blinks__list">{note.backlinks!.map((t) => <li key={t}><button type="button" className={`wl${t.startsWith(OBJ + '/') ? ' wl--obj' : ''}`} title={titleLabel(t)} onClick={() => links.open(t)}>{leafOf(t)}</button></li>)}</ul>
        </section>
      )}
      {!editing && (
        <div className="note__add">
          <label className="sr" htmlFor="note-add">{tr('shelf.addToThisNote')}</label>
          <textarea id="note-add" rows={3} value={add} onChange={(e) => setAdd(e.target.value)} placeholder={tr('shelf.textToAddTo', { name: me.name })} />
          <div className="life__go">
            <button className="btn btn--ghost btn--sm" onClick={async () => { if (confirm(tr('shelf.deleteNote', { title: note.title }))) { await api.wikiDelete(liveToken, note.project, note.title); onChanged(null) } }}>{tr('shelf.delete')}</button>
            <button className="btn btn--ghost btn--sm" onClick={() => void move()}><FolderInput size={15} aria-hidden /> {tr('shelf.move')}</button>
            {(
              <LevelPicker liveToken={liveToken} kind="wiki" project={note.project} target={note.title} mark={note.pii} level={note.level}
                onChange={(r) => onChanged({ ...note, pii: r.mark, level: r.level })} />
            )}
            <button className="btn btn--primary btn--sm" disabled={busy || !add.trim()} onClick={() => void save()}>{tr('shelf.add')}</button>
          </div>
        </div>
      )}
      <Comments liveToken={liveToken} project={note.project} title={note.title} />
      {undo && (
        <div className="toast wedit__toast" role="status">
          <span>{tr('wikiEdit.discarded')}</span>
          <button type="button" className="btn btn--sm wedit__undo" onClick={() => { saveDraft(sessionStorage, note.project, note.title, undo); setResume(undo); setUndo(null) }}>{tr('wikiEdit.undo')}</button>
        </div>
      )}
    </>
  )
}

const ago = (s: string) => new Date(s).toLocaleString(locale(), { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })

/** 위키 댓글: 누구나(보기 역할 포함) 달고, 자기 것은 지운다. 작성자 이름과 역할이 붙는다. */
function Comments({ liveToken, project, title }: { liveToken: string; project: string; title: string }) {
  const me = useMe()
  const [list, setList] = useState<WikiComment[]>([])
  const [text, setText] = useState('')
  const [err, setErr] = useState('')
  const load = useCallback(async () => {
    try { setList((await api.comments(liveToken, project, title)) ?? []) } catch (e) { setErr((e as Error).message) }
  }, [liveToken, project, title])
  useEffect(() => { void load() }, [load])
  const post = async () => {
    setErr('')
    try { await api.commentAdd(liveToken, project, title, text); setText(''); await load() } catch (e) { setErr((e as Error).message) }
  }
  return (
    <section className="cmts" aria-label={tr('shelf.comments')}>
      <h3 className="cmts__h"><MessageSquare size={15} aria-hidden /> {tr('shelf.comments2', { n: list.length })}</h3>
      <ul className="cmts__list">
        {list.map((c) => (
          <li key={c.id} className="cmt">
            <span className="cmt__avatar" aria-hidden>{c.author.slice(0, 1)}</span>
            <div className="cmt__body">
              <p className="cmt__meta"><b>{c.author}</b> · {ago(c.at)}
                {<button className="linkbtn cmt__del" onClick={async () => { await api.commentDelete(liveToken, project, title, c.id); await load() }}>{tr('shelf.delete')}</button>}
              </p>
              <p className="cmt__text">{c.text}</p>
            </div>
          </li>
        ))}
      </ul>
      {(
        <form className="cmts__form" onSubmit={(e) => { e.preventDefault(); if (text.trim()) void post() }}>
          <label className="sr" htmlFor="cmt-new">{tr('shelf.comments')}</label>
          <textarea id="cmt-new" rows={2} value={text} onChange={(e) => setText(e.target.value)} placeholder={tr('shelf.commentAs', { name: me.name })} />
          <div className="life__go"><button className="btn btn--primary btn--sm" disabled={!text.trim()}>{tr('shelf.postComment')}</button></div>
        </form>
      )}
      {err && <p className="life__err" role="alert">{err}</p>}
    </section>
  )
}

function NoteForm({ liveToken, project, initial, onSaved }: { liveToken: string; project: string; initial?: string; onSaved: (title: string) => void }) {
  const [title, setTitle] = useState(initial ?? '')
  const [body, setBody] = useState('')
  const [err, setErr] = useState('')
  const save = async () => {
    setErr('')
    try { const r = await api.wikiWrite(liveToken, project, title.trim(), body); onSaved(r.title ?? title.trim()) } catch (e) { setErr((e as Error).message) }
  }
  return (
    <div className="note__form">
      <h2 className="md__h">{tr('shelf.newNote2')} {project === 'default' ? tr('shelf.default2') : project}</h2>
      <input className="note__title-in" value={title} onChange={(e) => setTitle(e.target.value)} placeholder={tr('shelf.topicNoDateUse')} aria-label={tr('shelf.noteTopic')} />
      <textarea rows={10} value={body} onChange={(e) => setBody(e.target.value)} placeholder={tr('shelf.decisionsWhatAndWhy')} aria-label={tr('shelf.noteContent')} />
      {err && <p className="life__err" role="alert">{err}</p>}
      <div className="life__go"><button className="btn btn--primary btn--sm" disabled={!title.trim() || !body.trim()} onClick={() => void save()}>{tr('shelf.save')}</button></div>
    </div>
  )
}
