// 이지 「저장소」(1.4.1, DESIGN 「저장소」): 지난 대화와 결과물(Artifact·만든 파일·PR·배포)을 한곳에서 찾는다.
// 객실의 대화·맡긴 일·결과함에서 해당 화면을 연다.
// 서버(검토 easy_store.go): GET /api/easy/chats?q=&project=&since= · /chats/{id} · /outputs?project=&since= · POST /chats/{id}/resume(Easy가 부름).
// 찾기는 서버 q로 거른다(대화: 제목·요약, 결과물: 제목·주소·경로·대화 제목). 예시 모드만 화면에서(outMatch). 대화 원문은 Easy가 넘긴 renderItems로 그린다(지난 말이라 차장 칸을 접음).
import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { Check, ChevronLeft, File as FileIcon, GitPullRequest, Link as LinkIcon, Rocket, Search } from 'lucide-react'
import { useBackLayer } from './backStack'
import { call } from './live'
import { locale, t as tr } from './i18n/core'
import { dayLabel, outMatch, outName, outOpenable, periodSince, type EasyChatPage, type EasyChatRow, type EasyOutRow, type StorePeriod } from './easyRules'

import { CabinShelf, PastChat, type useShelfSelection } from './CabinShelf'
import type { CabinKind } from './cabinDates'
import type { EasyCardView } from './easyRules'

export type StoreKind = 'chats' | 'outputs' | CabinKind
export interface StoreSample { chats: EasyChatRow[]; outputs: EasyOutRow[]; pages: Record<string, EasyChatPage> }

const timeOf = (d: Date) => d.toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit' })
const dateOf = (d: Date) => d.toLocaleDateString(locale(), { month: 'long', day: 'numeric' })
export const when = (at: string | undefined, now: Date) => (at ? dayLabel(at, now, { today: (time) => tr('easy.store.todayAt', { time }), yesterday: tr('easy.store.yesterday'), date: dateOf, time: timeOf }) : '')
export const KIND_ICON: Record<string, ReactNode> = { pr: <GitPullRequest size={18} aria-hidden />, artifact: <LinkIcon size={18} aria-hidden />, deploy: <Rocket size={18} aria-hidden />, file: <FileIcon size={18} aria-hidden />, done: <Check size={18} aria-hidden /> }
export const kindName = (k: string) => (k === 'pr' || k === 'artifact' || k === 'deploy' || k === 'file' || k === 'done' ? tr(`easy.store.kind.${k}`) : k)
const external = (o: EasyOutRow) => !!o.url && o.kind !== 'file'
/** 「{GitHub·Artifact}에서 열기」의 이름: PR은 GitHub, Artifact는 Artifact, 배포는 주소의 호스트 */
const openWhere = (o: EasyOutRow) => (o.kind === 'pr' ? 'GitHub' : o.kind === 'artifact' ? 'Artifact' : (() => { try { return new URL(o.url ?? '').hostname } catch { return o.url ?? '' } })())

interface StoreProps {
  shelfAction?: ReactNode
  selection?: ReturnType<typeof useShelfSelection>
  cards?: EasyCardView[]
  liveToken: string | null
  sample?: StoreSample
  phone: boolean
  /** 두 칸(목록 400 + 펼쳐 보기)을 쓸 만큼 넓음(Mac 1040 이상) */
  wide: boolean
  kind: StoreKind
  /** workers: 그 일의 작업 세션 수(알면). 2 이상이면 Easy가 작업 세션 목록으로. shelved: 보관된 세션(보관함 항목으로 엶) */
  onOpen: (ticket: string, title: string, workers?: number, shelved?: boolean) => void
  onResume: (chat: EasyChatRow) => void
  openOut: (o: EasyOutRow, how: 'open' | 'reveal') => void
  renderItems: (page: EasyChatPage) => ReactNode
  canFinder: boolean
}

export function EasyStore(props: StoreProps) {
  const { kind } = props
  if (kind === 'results' || kind === 'tasks') {
    return <CabinShelf action={props.shelfAction} selection={props.selection} key={kind} kind={kind} liveToken={props.liveToken} sample={props.sample} cards={props.cards} onOpen={props.onOpen} />
  }
  return <StoreArchive key={kind} {...props} kind={kind} />
}

function StoreArchive({ liveToken, sample, phone, wide, kind, onOpen, onResume, openOut, renderItems, canFinder }: StoreProps & { kind: 'chats' | 'outputs' }) {
  const [q, setQ] = useState('')
  const [qd, setQd] = useState('') // 찾기 글(250ms 뒤)
  useEffect(() => { const h = window.setTimeout(() => setQd(q), 250); return () => window.clearTimeout(h) }, [q])
  const [project, setProject] = useState('')
  const [period, setPeriod] = useState<StorePeriod>('all')
  const [chats, setChats] = useState<EasyChatRow[] | null>(null)
  const [outs, setOuts] = useState<EasyOutRow[] | null>(null)
  const [titles, setTitles] = useState<Map<string, string>>(new Map()) // 결과물 줄 「「{대화 제목}」에서」
  const [sel, setSel] = useState<string | null>(null) // 고른 줄: 대화 id 또는 결과물 키
  const [page, setPage] = useState<EasyChatPage | null>(null)
  const [fail, setFail] = useState('')
  const searchRef = useRef<HTMLInputElement>(null)
  const listRef = useRef<HTMLUListElement>(null)
  const now = new Date()
  const since = periodSince(period, now)
  const sinceQ = since ? since.toISOString() : ''

  // 목록 읽기: 거르기가 바뀔 때마다. 예시 모드는 들고 온 줄을 화면에서 거름
  useEffect(() => {
    let live = true
    setFail('')
    if (sample) {
      const inRange = (at?: string) => !since || (at ? new Date(at) >= since : true)
      setChats(sample.chats.filter((c) => inRange(c.endedAt ?? c.startedAt) && (!qd.trim() || (c.title + ' ' + (c.summary ?? '')).toLowerCase().includes(qd.trim().toLowerCase())) && (!project || sample.outputs.some((o) => o.chat === c.id && o.project === project))))
      setOuts(sample.outputs.filter((o) => inRange(o.at) && (!project || o.project === project)))
      setTitles(new Map(sample.chats.map((c) => [c.id, c.title])))
      return
    }
    if (!liveToken) return
    const p = new URLSearchParams()
    if (project) p.set('project', project)
    if (sinceQ) p.set('since', sinceQ)
    const chatQ = new URLSearchParams(p)
    if (qd.trim()) chatQ.set('q', qd.trim())
    call<EasyChatRow[]>(liveToken, `/api/easy/chats?${chatQ}`).then((r) => { if (live) setChats(r ?? []) }, (e) => { if (live) { setChats([]); setFail((e as Error).message) } })
    const outQ = new URLSearchParams(chatQ)
    if (kind === 'outputs') outQ.set('excludeDone', '1')
    call<EasyOutRow[]>(liveToken, `/api/easy/outputs?${outQ}`).then((r) => { if (live) setOuts(r ?? []) }, () => { if (live) { setOuts([]); if (kind === 'outputs') setFail(tr('cabinShelf.loadError')) } })
    return () => { live = false }
  }, [liveToken, sample, kind, qd, project, sinceQ]) // eslint-disable-line react-hooks/exhaustive-deps -- since는 sinceQ로
  // 대화 제목 사전(결과물 줄용): 거르기 없이 한 번
  useEffect(() => {
    if (sample || !liveToken) return
    let live = true
    call<EasyChatRow[]>(liveToken, '/api/easy/chats').then((r) => { if (live) setTitles(new Map((r ?? []).map((c) => [c.id, c.title]))) }, () => {})
    return () => { live = false }
  }, [liveToken, sample])

  const shownOuts = useMemo(() => (outs ?? []).filter(o => o.kind !== 'done' && (!sample || outMatch(o, qd))), [outs, qd, sample])
  const projects = useMemo(() => [...new Set((outs ?? []).map((o) => o.project).filter((x): x is string => !!x))].sort(), [outs])
  const outKey = (o: EasyOutRow) => `${o.kind}|${o.url ?? ''}|${o.path ?? ''}|${o.ticket ?? ''}|${o.chat}`
  const filtered = !!qd.trim() || !!project || period !== 'all'
  const clear = () => { setQ(''); setQd(''); setProject(''); setPeriod('all') }

  const chatRequest = useRef(0)
  const closeDetail = () => { chatRequest.current++; setSel(null); setPage(null) }
  const openChat = useCallback((id: string) => {
    const request = ++chatRequest.current
    setSel(id)
    setPage(null)
    setFail('')
    if (sample) { setPage(sample.pages[id] ?? null); return }
    if (!liveToken) return
    call<EasyChatPage>(liveToken, `/api/easy/chats/${encodeURIComponent(id)}`).then(r => {
      if (request !== chatRequest.current) return
      if (r.chat.id !== id) { setSel(null); setFail(tr('cabin.chatError')); return }
      setPage(r)
    }, () => {
      if (request === chatRequest.current) { setSel(null); setFail(tr('cabin.chatError')) }
    })
  }, [liveToken, sample])
  const pickOut = (o: EasyOutRow) => {
    setSel(outKey(o))
    if (!wide) actOut(o)
  }
  // 결과물 줄 누르기: PR·Artifact·배포는 바깥 링크, 만든 파일·끝난 일은 그 작업 세션 자세히 보기
  const actOut = (o: EasyOutRow) => {
    if (external(o)) { window.open(o.url, '_blank', 'noopener'); return }
    if (o.ticket?.includes("~")) return
    if (o.ticket) onOpen(o.ticket, outName(o), o.workers, o.shelved)
    else if (outOpenable(o)) openOut(o, 'open')
  }

  // ⌘F는 찾기 칸, ↑↓로 줄 고르기(Mac 두 칸)
  useEffect(() => {
    if (phone) return
    const f = (e: globalThis.KeyboardEvent) => { if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'f') { e.preventDefault(); searchRef.current?.focus() } }
    window.addEventListener('keydown', f)
    return () => window.removeEventListener('keydown', f)
  }, [phone])
  const onListKey = (e: KeyboardEvent<HTMLUListElement>) => {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
    const btns = [...(listRef.current?.querySelectorAll<HTMLButtonElement>('.store__rowBtn') ?? [])]
    const at = btns.indexOf(document.activeElement as HTMLButtonElement)
    const next = btns[Math.max(0, Math.min(btns.length - 1, at + (e.key === 'ArrowDown' ? 1 : -1)))]
    if (!next) return
    e.preventDefault()
    next.focus()
    if (wide) next.click()
  }

  const selOut = kind === 'outputs' ? shownOuts.find((o) => outKey(o) === sel) : undefined
  const list = kind === 'chats' ? chats : shownOuts
  const loading = list === null || (kind === 'outputs' && outs === null)
  const allEmpty = kind === 'chats' && !filtered && !loading && (chats?.length ?? 0) === 0 && (outs?.length ?? 0) === 0

  const filters = (
    <div className="store__filters">
      <label className="store__search">
        <Search size={16} aria-hidden />
        <input ref={searchRef} type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder={tr('easy.store.search')} aria-label={tr('easy.store.search')} aria-keyshortcuts={phone ? undefined : 'Meta+F'} />
      </label>
      <div className="store__chips">
        <label className={`store__chip${project ? ' store__chip--on' : ''}`}>
          <select value={project} onChange={(e) => setProject(e.target.value)} aria-label={tr('easy.store.projectLabel')}>
            <option value="">{tr('easy.store.allProjects')}</option>
            {[...new Set([...projects, project].filter(Boolean))].map((p) => <option key={p} value={p}>{p}</option>)}
          </select>
        </label>
        <label className={`store__chip${period !== 'all' ? ' store__chip--on' : ''}`}>
          <select value={period} onChange={(e) => setPeriod(e.target.value as StorePeriod)} aria-label={tr('easy.store.periodLabel')}>
            {(['today', 'week', 'month', 'all'] as const).map((p) => <option key={p} value={p}>{tr(`easy.store.period.${p}`)}</option>)}
          </select>
        </label>
      </div>
    </div>
  )

  const listView = (
    <div className="store__listPane">
      {filters}
      {fail && <p className="easy__fail" role="alert">{fail}</p>}
      {fail && !list?.length ? null : allEmpty ? (
        <div className="easy__empty store__empty">
          <h2 className="easy__emptyTitle">{tr('easy.store.empty.title')}</h2>
          <p className="easy__emptySub">{tr('easy.store.empty.sub')}</p>
        </div>
      ) : !loading && list!.length === 0 ? (
        <div className="store__none">
          <p>{tr('easy.store.none')}</p>
          {filtered && <button type="button" className="easy__more" onClick={clear}>{tr('easy.store.clear')}</button>}
        </div>
      ) : (
        <ul className="store__rows" ref={listRef} onKeyDown={onListKey} aria-label={tr(kind === 'chats' ? 'easy.store.chats' : 'easy.store.outputs')}>
          {kind === 'chats' && (chats ?? []).map((c) => (
            <li key={c.id} className={`store__row${wide && sel === c.id ? ' store__row--on' : ''}`}>
              <button type="button" className="store__rowBtn" aria-current={wide && sel === c.id ? 'true' : undefined} onClick={() => openChat(c.id)}>
                <span className="store__rowTop"><span className="store__rowTitle">{c.title}</span><span className="store__rowWhen">{when(c.endedAt ?? c.startedAt, now)}</span></span>
                {c.summary && <span className="store__rowSum">{c.summary}</span>}
                <span className="store__rowMeta">{[c.current ? tr('easy.store.current') : '', c.outputs > 0 ? tr('easy.store.outputsN', { n: c.outputs }) : ''].filter(Boolean).join(' · ')}</span>
              </button>
            </li>
          ))}
          {kind === 'outputs' && shownOuts.map((o) => (
            <li key={outKey(o)} className={`store__row store__row--out${wide && sel === outKey(o) ? ' store__row--on' : ''}`}>
              <button type="button" className="store__rowBtn" aria-current={wide && sel === outKey(o) ? 'true' : undefined} onClick={() => pickOut(o)}>
                <span className="store__kind">{KIND_ICON[o.kind] ?? <LinkIcon size={18} aria-hidden />}</span>
                <span className="store__rowText">
                  <span className="store__rowTitle">{outName(o)}</span>
                  <span className="store__rowMeta">{[kindName(o.kind), o.project].filter(Boolean).join(' · ')}</span>
                  <span className="store__rowMeta">{[titles.get(o.chat) ? tr('easy.store.fromChat', { title: titles.get(o.chat)! }) : '', when(o.at, now)].filter(Boolean).join(' · ')}</span>
                </span>
              </button>
              {/* 두 칸(Mac)은 오른쪽 펼쳐 보기에 「열기」를 둔다(400 목록의 글 폭을 지킴) */}
              {outOpenable(o) && !wide && <OutOpen o={o} canFinder={canFinder} openOut={openOut} />}
            </li>
          ))}
        </ul>
      )}
    </div>
  )

  const pageView = kind === 'chats' && sel && (
    <ChatPageView page={page} phone={phone} back={wide ? undefined : closeDetail} now={now}
      onOpen={onOpen} onResume={onResume} openOut={openOut} actOut={actOut} renderItems={renderItems} canFinder={canFinder} />
  )
  const directOut = selOut?.ticket?.includes('~') && !external(selOut)
  const outView = selOut && (wide || directOut) && (
    <div className="store__page">
      {!wide && <button type="button" className="easy__back store__back" onClick={closeDetail}><ChevronLeft size={16} aria-hidden />{tr('easy.store.outputs')}</button>}
      <h2 className="store__pageTitle">{outName(selOut)}</h2>
      <p className="store__pageMeta">{[kindName(selOut.kind), selOut.project].filter(Boolean).join(' · ')}</p>
      <div className="store__band">
        <p className="store__bandHead">{tr('easy.store.whereFrom')}</p>
        <p className="store__bandText">{[titles.get(selOut.chat) ? tr('easy.store.fromChat', { title: titles.get(selOut.chat)! }) : '', when(selOut.at, now)].filter(Boolean).join(' · ')}</p>
        <div className="store__bandBtns">
          {external(selOut) && <button type="button" className="btn btn--sm" onClick={() => window.open(selOut.url, '_blank', 'noopener')}>{tr('easy.store.openIn', { where: openWhere(selOut) })}</button>}
          {outOpenable(selOut) && <OutOpen o={selOut} canFinder={canFinder} openOut={openOut} />}
          {selOut.ticket?.includes('~') ? <PastChat key={selOut.chat} ticket={selOut.ticket} id={selOut.chat} liveToken={liveToken} sample={sample} /> : selOut.ticket && <button type="button" className="easy__more" onClick={() => onOpen(selOut.ticket!, outName(selOut), selOut.workers, selOut.shelved)}>{tr('easy.store.details')}</button>}
        </div>
      </div>
    </div>
  )

  useBackLayer(phone && !wide && !!(pageView || outView), closeDetail)
  if (!wide) return <section className="store store--one" aria-label={tr(kind === 'chats' ? 'easy.store.chats' : 'easy.store.outputs')}>{pageView || outView || listView}</section>
  return (
    <section className="store store--two" aria-label={tr(kind === 'chats' ? 'easy.store.chats' : 'easy.store.outputs')}>
      {listView}
      <div className="store__detail">{pageView || outView || null}</div>
    </section>
  )
}

/** 만든 파일 「열기」(보조 작은 28) + Mac은 글자 단추 「Finder에서 보기」(DESIGN 「열기」) */
function OutOpen({ o, canFinder, openOut }: { o: EasyOutRow; canFinder: boolean; openOut: (o: EasyOutRow, how: 'open' | 'reveal') => void }) {
  return (
    <span className="store__open">
      <button type="button" className="btn btn--sm store__openBtn" onClick={() => openOut(o, 'open')} aria-label={`${tr('easy.open')} ${outName(o)}`}>{tr('easy.open')}</button>
      {canFinder && <button type="button" className="easy__more store__finder" onClick={() => openOut(o, 'reveal')}>{tr('easy.showInFinder')}</button>}
    </span>
  )
}

function ChatPageView({ page, phone, back, now, onOpen, onResume, openOut, actOut, renderItems, canFinder }: {
  page: EasyChatPage | null; phone: boolean; back?: () => void; now: Date
  onOpen: (ticket: string, title: string, workers?: number, shelved?: boolean) => void; onResume: (c: EasyChatRow) => void
  openOut: (o: EasyOutRow, how: 'open' | 'reveal') => void; actOut: (o: EasyOutRow) => void
  renderItems: (page: EasyChatPage) => ReactNode; canFinder: boolean
}) {
  const head = back && (
    <button type="button" className="easy__back store__back" onClick={back}><ChevronLeft size={16} aria-hidden /><span className="easy__backText">{tr('easy.store.chats')}</span></button>
  )
  if (!page) return <div className="store__page">{head}<p className="solo__msg" role="status">{tr('solo.loading')}</p></div>
  const c = page.chat
  const tickets = Object.keys(page.cards).filter(id => !id.includes('~') && !page.cards[id].direct)
  const project = [...new Set(Object.values(page.cards).map((x) => x.project).filter(Boolean))].join(', ')
  const range = [when(c.startedAt, now), c.endedAt ? timeOf(new Date(c.endedAt)) : ''].filter(Boolean).join('–')
  return (
    <article className="store__page" aria-label={c.title}>
      {head}
      <h2 className="store__pageTitle">{c.title}</h2>
      <p className="store__pageMeta">{[range, project].filter(Boolean).join(' · ')}</p>
      <div className="store__band">
        {c.summary && <><p className="store__bandHead">{tr('easy.store.summary')}</p><p className="store__bandText">{c.summary}</p></>}
        {page.outputs.length > 0 && <>
          <p className="store__bandHead">{tr('easy.store.outputsN', { n: page.outputs.length })}</p>
          <ul className="store__links">
            {page.outputs.map((o, i) => (
              <li key={i} className="store__link">
                <span className="store__linkIcon">{KIND_ICON[o.kind] ?? <LinkIcon size={16} aria-hidden />}</span>
                {o.ticket?.includes('~') && !external(o) ? <span className="store__linkName">{outName(o)}</span> :
                  <button type="button" className="store__linkName" onClick={() => actOut(o)}>{outName(o)}</button>}
                <span className="store__linkKind">{kindName(o.kind)}</span>
                {outOpenable(o) && <OutOpen o={o} canFinder={canFinder} openOut={openOut} />}
              </li>
            ))}
          </ul>
        </>}
        {tickets.length > 0 && <button type="button" className="easy__more store__details" onClick={() => onOpen(tickets[0], page.cards[tickets[0]].title, page.cards[tickets[0]].workers, page.cards[tickets[0]].shelved)}>{tr('easy.store.details')}</button>}
      </div>
      {!c.current && <button type="button" className={`btn store__resume${phone ? '' : ' btn--sm'}`} onClick={() => onResume(c)}>{tr('easy.store.resume')}</button>}
      <p className="store__rule"><span>{tr('easy.store.transcript')}</span></p>
      {page.trimmed && <p className="easy__sys">{tr('easy.store.trimmed')}</p>}
      <div className="store__log">{renderItems(page)}</div>
    </article>
  )
}
