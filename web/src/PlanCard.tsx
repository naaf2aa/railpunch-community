import { useEffect, useState } from 'react'
import { GitCompareArrows, Play } from 'lucide-react'
import { api } from './live'
import { t } from './i18n/core'
import type { PlanInfo, PlanSide } from './model'

/** Arena 2단계 비교 카드: A안(Claude Code)·B안(Codex)·차이·추천. 고르면 그 안대로 새 티켓을 낸다. */
export function PlanCard({ planId, liveToken, onRun }: {
  planId: string; liveToken: string
  onRun: (r: { prompt: string; agent: 'claude' | 'codex'; project: string }) => void
}) {
  const [p, setP] = useState<PlanInfo | null>(null)
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    let stop = false
    let timer = 0
    const load = async () => {
      try {
        const x = await api.plan(liveToken, planId)
        if (stop) return
        setP(x)
        if (x.status === 'planning' || x.status === 'comparing') timer = window.setTimeout(load, 5000)
      } catch (e) { if (!stop) setErr((e as Error).message) }
    }
    void load()
    return () => { stop = true; clearTimeout(timer) }
  }, [liveToken, planId])

  if (!p) return err ? <p className="life__err" role="alert">{err}</p> : null
  const pick = async (side: 'A' | 'B') => {
    setBusy(true); setErr('')
    try { onRun(await api.planPick(liveToken, planId, side)); setP({ ...p, chosen: side }) } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  const c = p.card
  return (
    <section className="plan" aria-labelledby={`plan-${p.id}`}>
      <h3 className="plan__h" id={`plan-${p.id}`}><GitCompareArrows size={16} aria-hidden /> {t('plan.title')}</h3>
      {p.status === 'planning' && <p className="plan__wait" role="status">{t('plan.planning')}</p>}
      {p.status === 'comparing' && <p className="plan__wait" role="status">{t('plan.comparing')}</p>}
      {p.status === 'failed' && <p className="life__err" role="alert">{t('plan.failed', { why: p.error || '' })}</p>}
      {c && (
        <>
          <div className="plan__sides">
            <Side label={t('plan.sideA')} s={c.a} rec={c.pick === 'A'} chosen={p.chosen === 'A'} />
            <Side label={t('plan.sideB')} s={c.b} rec={c.pick === 'B'} chosen={p.chosen === 'B'} />
          </div>
          {c.diffs.length > 0 && (
            <div className="plan__diffs">
              <h4>{t('plan.differences')}</h4>
              <ul>{c.diffs.map((d, i) => <li key={i}>{d}</li>)}</ul>
            </div>
          )}
          <p className="plan__why"><b>{c.pick === 'either' ? t('plan.recommendEither') : t('plan.recommend', { side: c.pick })}</b> {c.why}</p>
          {(
            <div className="plan__go">
              {(['A', 'B'] as const).map((side) => (
                <button key={side} className={`btn btn--sm${c.pick === side ? ' btn--primary' : ' btn--ghost'}`} disabled={busy} onClick={() => void pick(side)}>
                  <Play size={14} aria-hidden /> {t('plan.runWith', { side, agent: side === 'A' ? 'Claude Code' : 'Codex' })}
                </button>
              ))}
              {p.chosen && <span className="plan__chosen">{t('plan.chosen', { side: p.chosen })}</span>}
            </div>
          )}
        </>
      )}
      {err && <p className="life__err" role="alert">{err}</p>}
    </section>
  )
}

function Side({ label, s, rec, chosen }: { label: string; s: PlanSide; rec: boolean; chosen: boolean }) {
  return (
    <article className={`plan__side${rec ? ' plan__side--rec' : ''}`}>
      <header>
        <span className="plan__tag">{label}</span>
        {rec && <span className="plan__rec">{t('plan.recommended')}</span>}
        {chosen && <span className="plan__rec">{t('plan.picked')}</span>}
      </header>
      <h4>{s.title}</h4>
      <p>{s.gist}</p>
      <ol>{s.steps.map((x, i) => <li key={i}>{x}</li>)}</ol>
      {s.risks.length > 0 && <p className="plan__risk"><b>{t('plan.risks')}</b> {s.risks.join(' · ')}</p>}
      {s.size && <p className="plan__size">{s.size}</p>}
    </article>
  )
}
