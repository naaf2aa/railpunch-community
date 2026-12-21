import { Clock3, FileText, TriangleAlert, X } from 'lucide-react'
import { SessionLifetime } from './SessionLifetime'
import { useEffect, useRef, useState } from 'react'
import { api } from './live'
import { t, locale } from './i18n/core'
import { weekLine, type WeekOut } from './usageWeek'
import './usage.css'

type Meter = { lifetimeTokens?: number; warningAt?: number; origin?: string; compactions: number; limit: number; ready: boolean; revision?: string; writing?: boolean; next?: string; auto?: boolean; configurable?: boolean; instance?: string }
const n = (value: number) => value.toLocaleString(locale())
const date = (at: string | number) => new Date(at).toLocaleString(locale(), { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })

export function ContextBar({ token, id, onOpened }: { token: string; id: string; onOpened: (id: string) => void }) {
  const [notice, setNotice] = useState(false)
  const [meter, setMeter] = useState<Meter>()
  const [sent, setSent] = useState(false)
  const [limit, setLimit] = useState(0)
  const [saving, setSaving] = useState(false)
  const [autoInstance, setAutoInstance] = useState('')
  const open = useRef(onOpened)
  useEffect(() => { open.current = onOpened }, [onOpened])
  const [revision, setRevision] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const dialog = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    if (saving) return
    let off = false
    let timer: number
    const poll = async () => {
      if (!document.hidden) {
        const next = await api.meter<Meter>(token, id).catch(() => undefined)
        if (off) return
        setMeter(next)
        if (next?.origin && next.warningAt && (next.lifetimeTokens ?? 0) >= next.warningAt) {
          const key = 'rp.usage.notice.' + next.origin
          if (!localStorage.getItem(key)) {
            localStorage.setItem(key, '1')
            setNotice(true)
          }
        }
        if (next?.writing && !sent) setSent(true)
        if (sent && next?.next) {
          setSent(false)
          open.current(next.next)
          return
        }
        if (sent && next?.writing === false) {
          setSent(false)
          setError(t('usage.incomplete'))
        }
      }
      if (!off) timer = window.setTimeout(poll, sent ? 900 : 5000)
    }
    void poll()
    return () => { off = true; clearTimeout(timer) }
  }, [token, id, sent, saving])
  async function configure(instance: string) {
    const auto = limit > 0
    dialog.current?.close()
    setSaving(true)
    setError('')
    try {
      await api.setAutoHandoff(token, id, instance, auto, limit)
      setMeter(prev => prev && prev.instance === instance ? { ...prev, auto, limit } : prev)
    } catch (e) { setError((e as Error).message) } finally { setSaving(false) }
  }
  function confirm() {
    if (!meter?.revision || sent || busy) return
    setAutoInstance('')
    setRevision(meter.revision)
    setError('')
    dialog.current?.showModal()
  }
  async function transfer() {
    if (busy || sent || !revision) return
    dialog.current?.close()
    setBusy(true)
    try {
      await api.requestHandoff(token, id, revision)
      setSent(true)
    } catch (e) { setError((e as Error).message) } finally { setBusy(false) }
  }
  const writing = sent || busy || meter?.writing
  const count = meter?.compactions ?? 0
  const usage = meter?.lifetimeTokens ?? 0
  const high = !!meter?.warningAt && usage >= meter.warningAt
  return <>
    <div className="ctxMeter">
      {meter?.configurable && meter.instance && <button className="btn btn--sm ctxLife" type="button" disabled={saving || !!writing} onClick={() => {
        setAutoInstance(meter.instance!)
        setLimit(meter.auto ? meter.limit || 3 : 0)
        setError('')
        dialog.current?.showModal()
      }}><Clock3 size={15} aria-hidden />{t('usage.lifespan')}{meter.auto && <b>{count} / {meter.limit}</b>}</button>}
      {high && <span className="ctxUsage" title={t('usage.tokenWarning')} role={notice ? 'status' : undefined}>
        <TriangleAlert size={14} aria-hidden />
        {notice ? t('usage.tokenWarning') : <>{t('usage.cumulative')} {n(usage)}</>}
        {notice && <button type="button" aria-label={t('quickRequest.close')} onClick={() => setNotice(false)}><X size={15} aria-hidden /></button>}
      </span>}
      {writing ? <span role="status">{t('usage.writing')}</span>
        : meter?.ready && meter.revision
          ? <button type="button" className="btn btn--sm btn--ghost" disabled={saving} onClick={confirm}><FileText size={15} aria-hidden />{t('usage.write')}</button>
          : meter?.auto && count >= meter.limit && <span>{t('usage.wait')}</span>}
      {error && <span role="alert">{error}</span>}
    </div>
    <dialog ref={dialog} className="ctxDialog" aria-label={autoInstance ? t('usage.lifespan') : t('usage.write')}>
      {autoInstance ? <>
        <h2>{t('usage.lifespan')}</h2>
        <p>{t('usage.compactions')} · {count}<br />{t('usage.cumulative')} · {n(meter?.lifetimeTokens ?? 0)}</p>
        <SessionLifetime value={limit} onChange={setLimit} />
      </> : <>
        <h2>{t('usage.write')}</h2>
        <p>{t('usage.confirm')}</p>
      </>}
      <footer>
        <button type="button" className="btn btn--ghost" onClick={() => dialog.current?.close()}>{t('usage.cancel')}</button>
        <button type="button" className="btn btn--primary" onClick={autoInstance ? () => configure(autoInstance) : transfer}>{autoInstance ? t('usage.saveLife') : t('usage.transfer')}</button>
      </footer>
    </dialog>
  </>
}

type Counts = { input_tokens: number; cache_read_input_tokens: number; cache_creation_input_tokens: number; output_tokens: number }
type WindowUsage = { used_percent: number; window_minutes: number; resets_at: number }
type Kind = 'dispatch' | 'wiki' | 'summary' | 'compare' | 'review' | 'plan'
type Report = {
  projects?: { ID: string; Name: string; Sessions: number; Measured: number; Total: Counts }[]
  sessions: { ID: string; Agent: string; Kind: Kind | ''; Meter: {
    model?: string; usd?: number; total: Counts; at: string; tokens: number
    quota?: { Primary?: WindowUsage; Secondary?: WindowUsage; Credits?: { balance: string; unlimited: boolean } }
  } }[]
  automation: { Day: string; Kind: Kind; Agent: string; Model: string; Tokens: Counts; Calls: number; Failed: number; Measured: number; USD: number }[] | null
  limited: Record<string, string>
}
const sum = (v: Counts) => v.input_tokens + v.cache_read_input_tokens + v.cache_creation_input_tokens + v.output_tokens
function CountsLine({ v }: { v: Counts }) {
  return <span>{sum(v) ? t('usage.counts', { input: n(v.input_tokens), read: n(v.cache_read_input_tokens), write: n(v.cache_creation_input_tokens), output: n(v.output_tokens) }) : '—'}</span>
}
const links = [
  ['Codex', 'https://chatgpt.com/codex/settings/usage', 'https://platform.openai.com/usage'],
  ['Claude Code', 'https://claude.ai/settings/usage', 'https://platform.claude.com/usage'],
]
export function Usage({ token }: { token: string }) {
  const [report, setReport] = useState<Report>()
  const [err, setErr] = useState('')
  const [week, setWeek] = useState<WeekOut | null>(null)
  useEffect(() => {
    let off = false
    let timer: number
    const update = async () => {
      // 이번 주 한 줄은 따로 받는다: 옛 서버(경로 없음)나 실패면 줄만 숨긴다
      void api.weekUsage(token).then((w) => { if (!off) setWeek(w) }, () => { if (!off) setWeek(null) })
      try {
        const data = await api.tokenUsage<Report>(token)
        if (!off) { setReport(data); setErr('') }
      } catch (e) { if (!off) setErr((e as Error).message) }
      if (!off) timer = window.setTimeout(update, 30000)
    }
    void update()
    return () => { off = true; clearTimeout(timer) }
  }, [token])

  const auto = report?.automation?.slice().sort((a, b) => b.Day.localeCompare(a.Day)) ?? []
  const agents = report?.sessions.filter(s => s.Kind) ?? []
  const wk = weekLine(week)
  return <section className="set usagePanel">
    <h2 className="set__head">{t('usage.title')}</h2>
    {wk && <p className="usageWeek" title={t('usage.weekTip')}>
      <strong>{t(wk.approx ? 'usage.weekApprox' : 'usage.week', { tokens: wk.tokens, pct: wk.share })}</strong>
    </p>}
    <p className="set__note">{t('usage.info')}</p>
    {links.map(([name, plan, apiLink]) => <div className="usageLinks" key={name}>
      <strong>{name}</strong>
      <a href={plan} target="_blank" rel="noreferrer">{t('usage.extra')} ↗</a>
      <a href={apiLink} target="_blank" rel="noreferrer">{t('usage.api')} ↗</a>
    </div>)}
    {err && <p role="alert">{err}</p>}
    {['codex', 'claude'].map(agent => {
      const latest = report?.sessions.find(s => s.Agent === agent && s.Meter.quota)?.Meter
      const q = latest?.quota
      return q && latest && <div key={agent} className="usageRow">
      <strong>{agent === 'codex' ? 'Codex' : 'Claude Code'} · {date(latest.at)} · {t('usage.balance')} {q.Credits?.unlimited ? '∞' : q.Credits?.balance || '—'}</strong>
      {[q.Primary, q.Secondary].map((v, i) => v && v.resets_at > Date.now() / 1000 && <span key={i}>
        {t('usage.window', { hours: v.window_minutes / 60, percent: v.used_percent, reset: date(v.resets_at * 1000) })}
        {v.used_percent >= 90 && <b> · {t('usage.low')}</b>}
      </span>)}
    </div>
    })}
    {Object.entries(report?.limited ?? {}).map(([agent, until]) => <p key={agent} role="alert">{agent} · {agent === 'claude' ? t('usage.claudeStop') : t('usage.codexStop')} · {date(until)}</p>)}
    {report?.projects && <details className="usageProjects">
      <summary>{t('usage.projects')} · {n(report.projects.length)}</summary>
      <p className="set__note">{t('usage.coverage')}</p>
      {report.projects.map(p => <div className="usageRow" key={p.ID}>
        <div className="usageProjectTitle"><strong>{p.Name}</strong><b>{p.Measured ? n(sum(p.Total)) : '—'}</b></div>
        <span>{n(p.Measured)} / {n(p.Sessions)}</span>
        {p.Measured > 0 && <CountsLine v={p.Total} />}
      </div>)}
    </details>}
    <details>
      <summary>{t('usage.sessions')} · {report?.sessions.length ?? '—'}</summary>
      {report?.sessions.map(({ ID, Agent, Meter: m }) => <div className="usageRow" key={ID}>
        <strong>{ID} · {m.model || Agent} · {sum(m.total) ? n(sum(m.total)) : '—'} {m.usd ? `≈ $${m.usd.toFixed(4)}` : ''}</strong>
        <CountsLine v={m.total} />
      </div>)}
    </details>
    <details>
      <summary>{t('usage.details')} · {auto.reduce((a, v) => a + v.Calls, 0) + agents.length}</summary>
      <p className="set__note">{t('usage.detailHint')}</p>
      {agents.map(v => v.Kind && <div className="usageRow" key={v.ID}>
        <strong>{t(`usage.${v.Kind}`)} · {v.ID} · {v.Meter.model || v.Agent}</strong>
        <CountsLine v={v.Meter.total} />
      </div>)}
      {auto.map(a => <div key={[a.Day, a.Agent, a.Kind, a.Model].join('/')} className="usageRow">
        <strong>{a.Day} · {t(`usage.${a.Kind}`)} · {a.Model} {a.USD > 0 ? `≈ $${a.USD.toFixed(4)}` : ''}</strong>
        <span>{t('usage.calls', { all: a.Calls, measured: a.Measured, failed: a.Failed })}</span>
        <CountsLine v={a.Tokens} />
      </div>)}
    </details>
  </section>
}
