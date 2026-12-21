import { useEffect, useRef, useState, type ReactNode } from 'react'
import { CalendarDays, ChevronDown, ChevronLeft, ChevronRight, Search } from 'lucide-react'
import { call } from './live'
import { locale, t as tr } from './i18n/core'
import { cardLines, type EasyChatPage, type EasyCardView, type EasyOutRow } from './easyRules'
import type { StoreSample } from './EasyStore'
import { EasyShelf } from './EasyShelf'
import { cabinRows, moveDay, weekDays, type CabinKind } from './cabinDates'
import './cabinShelf.css'

type Today = { working: EasyCardView[]; queued: EasyCardView[]; done: EasyCardView[] }
export function useShelfSelection() {
  return {
    date: useState<Date | null>(null),
    ticket: useState(''),
    query: useState(''),
    all: useState(false),
    project: useState(''),
  }
}
type Props = {
  action?: ReactNode
  selection?: ReturnType<typeof useShelfSelection>
  kind: CabinKind
  liveToken: string | null
  sample?: StoreSample
  cards?: EasyCardView[]
  onOpen?: (ticket: string, title: string, workers?: number, shelved?: boolean) => void
  onReopened?: (id: string) => void
}

function summary(c: EasyCardView) {
  return c.status?.summary || c.summary || cardLines(c, {
    working: agent => tr('summon.cardWorking', { agent }),
    waiting: agent => tr('summon.cardWaiting', { agent }),
    queuedAhead: n => tr('easy.card.queuedAhead', { n }),
    queuedSoon: tr('easy.card.queuedSoon'), done: tr('easy.card.done'),
    failed: tr('easy.card.failed'), stopped: tr('easy.card.stopped'),
  }).map(line => line.text).join('\n')
}

const label = (d: Date) => d.toLocaleDateString(locale(), { dateStyle: 'long' })

export function CabinShelf(props: Props) {
  const [attempt, setAttempt] = useState(0)
  return <CabinBrowser key={attempt} {...props} retry={() => setAttempt(n => n + 1)} />
}

function CabinBrowser({ action, kind, selection, liveToken, sample, cards = [], onOpen, onReopened, retry }: Props & { retry: () => void }) {
  const results = kind === 'results'
  const local = useShelfSelection()
  const { date: [selected, setSelected], ticket: [ticket, setTicket], query: [query, setQuery],
    all: [all, setAll], project: [project, setProject] } = selection ?? local
  const [calendar, setCalendar] = useState(false)
  const [history, setHistory] = useState<EasyCardView[] | null>(null)
  const [outputs, setOutputs] = useState<EasyOutRow[]>([])
  const [error, setError] = useState('')
  const search = useRef<HTMLInputElement>(null)
  const preview = useRef<HTMLElement>(null)
  const list = useRef<HTMLDivElement>(null)
  const demo = !!sample
  useEffect(() => {
    if (demo || !liveToken) return
    let live = true
    // today 기본 범위는 오늘이다. outputs의 500건 제한 밖에 있는 완료 카드도 읽는다.
    call<Today>(liveToken, '/api/easy/today?since=1970-01-01T00:00:00Z').then(r => {
      if (live) setHistory([...r.working, ...r.queued, ...r.done])
    }, e => { if (live) { setError(e.message); setHistory([]) } })
    call<EasyOutRow[]>(liveToken, '/api/easy/outputs?kind=done').then(r => {
      if (live) setOutputs(r ?? [])
    }, e => { if (live) setError(e.message) })
    return () => { live = false }
  }, [demo, liveToken])

  useEffect(() => {
    const find = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'f') {
        e.preventDefault()
        search.current?.focus()
      }
    }
    window.addEventListener('keydown', find)
    return () => window.removeEventListener('keydown', find)
  }, [])

  const [today, setToday] = useState(() => moveDay(new Date(), 0))
  useEffect(() => {
    const midnight = moveDay(today, 1)
    midnight.setHours(0, 0, 0, 0)
    const timer = window.setTimeout(() => setToday(moveDay(new Date(), 0)), Math.max(1, midnight.getTime() - Date.now()))
    return () => window.clearTimeout(timer)
  }, [today])
  const day = selected ?? today
  const week = weekDays(day)
  const current = day.getTime() === today.getTime()
  function step(next: Date) {
    setAll(false)
    setSelected(results && next > today ? null : next)
    setTicket('')
  }

  const source = sample
    ? [...Object.values(sample.pages).flatMap(page => Object.values(page.cards)), ...cards]
        .filter(c => !results || c.state === 'done')
        .map(c => ({ ...c, createdAt: c.createdAt || c.doneAt || today.toISOString(), doneAt: c.doneAt || today.toISOString() }))
    : [...(history ?? []), ...cards]
  const saved = sample?.outputs ?? outputs
  const projects = [...new Set([project, ...source.map(c => c.project), ...saved.filter(o => o.kind === 'done').map(o => o.project)].filter(Boolean))].sort()
  const rows = cabinRows(kind, all ? null : day, query, source, saved).filter(r => !project || r.card.project === project)
  const active = rows.find(r => r.card.ticket === ticket) ?? rows[0]
  const card = active?.card
  const origin = (sample?.outputs ?? outputs).find(o => o.kind === 'done' && o.ticket === card?.ticket)?.chat
  const direct = card?.direct || card?.ticket.includes('~')
  const title = tr(`cabinShelf.${kind}`)
  return (
    <section className="cabinShelf" data-calendar={calendar} aria-label={title}>
      <div className="cs-top">
        <button type="button" className="cs-calendar" aria-expanded={calendar} onClick={() => setCalendar(v => !v)}>
          <CalendarDays size={16} aria-hidden />{label(day)}<ChevronDown size={14} aria-hidden />
        </button>
        <div className="cs-nav" onFocus={() => setCalendar(true)}>
          <button type="button" onClick={() => step(moveDay(day, -1))}><ChevronLeft size={16} aria-hidden />{current ? tr('easy.store.yesterday') : tr('cabinShelf.previous')}</button>
          <button type="button" onClick={() => step(today)}>{tr('easy.store.period.today')}</button>
          <button type="button" disabled={results && current} onClick={() => step(moveDay(day, 1))}>{current ? tr('cabinShelf.tomorrow') : tr('cabinShelf.next')}<ChevronRight size={16} aria-hidden /></button>
        </div>
        <button type="button" className="cs-all" aria-pressed={all} onClick={() => { setAll(!all); setTicket('') }}>{tr('easy.store.period.all')}</button>
        <label className="store__chip">
          <select aria-label={tr('easy.store.projectLabel')} value={project} onChange={e => { setProject(e.target.value); setTicket('') }}>
            <option value="">{tr('easy.store.allProjects')}</option>
            {projects.map(p => <option key={p} value={p}>{p}</option>)}
          </select>
          <ChevronDown size={14} aria-hidden />
        </label>
        <label className="store__search"><Search size={16} aria-hidden />
          <input ref={search} type="search" placeholder={tr('cabinShelf.search')} aria-label={tr('cabinShelf.search')} value={query} onChange={e => { setQuery(e.target.value); setTicket('') }} />
        </label>
        {action}
      </div>
      <div className="cs-week" onFocus={() => setCalendar(true)}>
        <button type="button" onClick={() => step(moveDay(day, -7))}><ChevronLeft size={16} aria-hidden />{tr('cabinShelf.lastWeek')}</button>
        <strong aria-live="polite">{label(day)}</strong>
        <button type="button" disabled={results && moveDay(week[0], 7) > today} onClick={() => step(moveDay(day, 7))}>{tr('cabinShelf.nextWeek')}<ChevronRight size={16} aria-hidden /></button>
      </div>
      <div className="cs-days" onFocus={() => setCalendar(true)}>
        {week.map(d => <button type="button" key={d.getDay()} disabled={results && d > today} aria-label={label(d)}
          aria-pressed={!all && day.getTime() === d.getTime()} onClick={() => step(d)}>
          {d.toLocaleDateString(locale(), { weekday: 'short' })}<b>{d.getDate()}</b>
        </button>)}
      </div>
      {error && <div role="alert">{tr('cabinShelf.loadError')} <button type="button" onClick={retry}>{tr('cabinShelf.retry')}</button></div>}
      {!card ? !error && <p role="status">{!demo && history === null ? tr('solo.loading') : all || project || query.trim() ? tr('easy.store.none') : tr(results ? 'cabinShelf.noResults' : 'cabinShelf.noTasks')}</p> :
        <div className="cs-split">
          <div className="cs-list" ref={list} key={day.getTime() + query} aria-label={title} role="group">
            {rows.map(({ card: c, date }) => <button type="button" key={c.ticket} aria-pressed={card.ticket === c.ticket}
              onClick={() => {
                setTicket(c.ticket)
                if (preview.current && list.current && preview.current.offsetTop > list.current.offsetTop) {
                  requestAnimationFrame(() => preview.current?.scrollIntoView({ block: 'nearest' }))
                }
              }}>
              <b>{c.title}</b><small>{[c.project, all && label(date)].filter(Boolean).join(' · ')}</small>{!results && !c.createdAt && <small>{tr('cabinShelf.dateFallback')}</small>}<span>{summary(c)}</span>
            </button>)}
          </div>
          <article key={card.ticket} className="cs-preview" ref={preview}>
            <h2>{card.title}</h2>
            <small>{[card.project, label(active.date)].filter(Boolean).join(' · ')}</small>
            {!results && !card.createdAt && <p>{tr('cabinShelf.dateFallback')}</p>}
            <p>{summary(card)}</p>
            {direct && (origin || card.doneAt) && <PastChat key={origin || card.ticket} id={origin} ticket={card.ticket} liveToken={liveToken} sample={sample} />}
            {onOpen && !direct && <button type="button" className="btn" onClick={() => onOpen(card.ticket, card.title, card.workers, card.shelved)}>{tr('easy.store.details')}</button>}
            {onReopened && liveToken && !direct && card.shelved && <EasyShelf id={card.ticket} liveToken={liveToken} onReopened={onReopened} />}
          </article>
        </div>}
    </section>
  )
}


// 차장 세션은 새 대화 때 사라질 수 있어, 직접 만든 결과는 저장된 대화에서 읽는다.
export function PastChat({ id, ticket, liveToken, sample }: { id?: string; ticket: string; liveToken: string | null; sample?: StoreSample }) {
  const [page, setPage] = useState<EasyChatPage>()
  const [busy, loading] = useState(false)
  const [error, fail] = useState(false)
  async function load() {
    loading(true)
    fail(false)
    try {
      let chat = id
      if (!chat && liveToken && !sample) {
        const rows = await call<EasyOutRow[]>(liveToken, '/api/easy/outputs?kind=done&ticket=' + encodeURIComponent(ticket))
        chat = rows?.find(o => o.ticket === ticket)?.chat
      }
      if (!chat) { fail(true); return }
      const result = sample ? sample.pages[chat] : liveToken ? await call<EasyChatPage>(liveToken, '/api/easy/chats/' + encodeURIComponent(chat)) : null
      if (result) setPage(result)
      else fail(true)
    } catch { fail(true) } finally { loading(false) }
  }
  return <div>
    {error && <p role="alert">{tr('cabin.chatError')}</p>}
    <button type="button" className="btn" disabled={busy} aria-expanded={!!page} onClick={() => page ? setPage(undefined) : void load()}>
      {tr(page ? 'cabin.less' : busy ? 'cabin.chatLoading' : 'cabin.relatedChat')}
    </button>
    {page && <section className="cs-history">
      <h3>{page.chat.title}</h3>
      {page.trimmed && <p className="easy__sys">{tr('easy.store.trimmed')}</p>}
      {page.items.filter(i => (i.role === 'assistant' || i.role === 'user') && i.text).map(i =>
        <p key={i.seq} className={i.role === 'user' ? 'easy__bubble' : 'easy__sayText'}>{i.text}</p>)}
    </section>}
  </div>
}
