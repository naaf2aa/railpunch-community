// 설정 「공들이기」 카드(M1 고급 1.1.0, DESIGN 「공들이기」): 세 칸(빠르게·보통·꼼꼼하게)이 어느 모델·추론 강도로 여는지.
//  - 목록·현재 값은 GET /api/models 그대로(모델 이름·강도를 코드에 두지 않음, 모르는 값도 그대로 보인다)
//  - 바꾸면 바로 저장: PATCH /api/dispatch/prefs {tiers:{<에이전트>:{<칸>:{model?,effort?}}}}. {} = 인자 없음(「기본값」), null = 처음 값으로(검토 12/8)
//  - 설치된 에이전트만. 옛 서버(목록 없음)면 카드 전체를 그리지 않는다. Mac 화면만
import { useCallback, useEffect, useState } from 'react'
import { api } from './live'
import { AGENT_LABEL, effortsOf, shownModels, type AgentModels, type ModelsOut, type Tier } from './model'
import { tierName } from './Ticket'
import { locale, t } from './i18n/core'

const TIERS: Tier[] = ['fast', 'normal', 'thorough']
const AGENTS = ['claude', 'codex'] as const

export function TierSettings({ liveToken }: { liveToken: string }) {
  const [cat, setCat] = useState<ModelsOut | null>(null)
  const [busy, setBusy] = useState('')
  const [err, setErr] = useState('')
  const load = useCallback(() => api.models(liveToken).then(setCat, () => setCat(null)), [liveToken])
  useEffect(() => { void load() }, [load])
  const shown = AGENTS.filter((a) => cat?.[a]?.installed !== false && cat?.[a])
  if (!cat || !shown.length) return null

  const save = async (key: string, tiers: Parameters<typeof api.setTiers>[1]) => {
    setBusy(key); setErr('')
    try { await api.setTiers(liveToken, tiers); await load() } catch (e) { setErr((e as Error).message) } finally { setBusy('') }
  }
  const nameOf = (a: AgentModels | undefined, id?: string) => (id ? a?.models.find((m) => m.id === id)?.name || id : '')
  const until = (s: string) => { const d = new Date(s); return isNaN(d.getTime()) ? s : d.toLocaleString(locale(), { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' }) }

  return (
    <section className="set" aria-labelledby="set-tier">
      <h2 className="set__head" id="set-tier">{t('tier.label')}</h2>
      <p className="set__note">{t('tier.setNote')}</p>
      {shown.map((ag) => {
        const a = cat[ag]!
        return (
          <div key={ag} className="tierset">
            {/* 소제목 줄: 이름·「처음 값으로」, 그 오른쪽에 열 이름(select 열 위에 한 번만, R-58 12/8) */}
            <div className="tierset__grid tierset__head">
              <div className="tierset__name">
                <strong>{AGENT_LABEL[ag]}</strong>
                <button type="button" className="btn btn--ghost btn--sm" disabled={!!busy}
                  onClick={() => void save(ag, { [ag]: { fast: null, normal: null, thorough: null } })}>{t('tier.setReset')}</button>
              </div>
              <span className="tierset__col" aria-hidden>{t('tier.advModel')}</span>
              <span className="tierset__col" aria-hidden>{t('tier.advEffort')}</span>
            </div>
            {TIERS.map((k) => {
              const cur = a.tiers?.[k] ?? {}
              const put = (model: string, effort: string) => {
                // 모델을 바꿔 강도가 그 모델 목록 밖이면 강도는 기본값으로(서버가 400을 주지 않게)
                const e = effort && effortsOf(a, model || undefined).includes(effort) ? effort : ''
                void save(`${ag}.${k}`, { [ag]: { [k]: { ...(model ? { model } : {}), ...(e ? { effort: e } : {}) } } })
              }
              const id = `tier-${ag}-${k}`
              return (
                <div key={k} className="tierset__grid tierset__row" role="group" aria-labelledby={id}>
                  <div className="set__label">
                    <strong id={id}>{tierName(k)}</strong>
                    {k === 'normal' && <span>{t('tier.setNormalNote')}</span>}
                  </div>
                  <label className="tierset__cell">
                    <span className="tierset__mini">{t('tier.advModel')}</span>
                    <select aria-label={`${tierName(k)} · ${t('tier.advModel')}`} value={cur.model ?? ''} disabled={!!busy} onChange={(e) => put(e.target.value, cur.effort ?? '')}>
                      <option value="">{t('tier.setDefault')}</option>
                      {shownModels(a).map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
                      {cur.model && !a.models.some((m) => m.id === cur.model) && <option value={cur.model}>{cur.model}</option>}
                    </select>
                  </label>
                  <label className="tierset__cell">
                    <span className="tierset__mini">{t('tier.advEffort')}</span>
                    <select aria-label={`${tierName(k)} · ${t('tier.advEffort')}`} value={cur.effort ?? ''} disabled={!!busy} onChange={(e) => put(cur.model ?? '', e.target.value)}>
                      <option value="">{t('tier.setDefault')}</option>
                      {effortsOf(a, cur.model || undefined).map((x) => <option key={x} value={x}>{x}</option>)}
                      {cur.effort && !effortsOf(a, cur.model || undefined).includes(cur.effort) && <option value={cur.effort}>{cur.effort}</option>}
                    </select>
                  </label>
                </div>
              )
            })}
          </div>
        )
      })}
      {err && <p className="life__err" role="alert">{err}</p>}
      {(cat.rejected ?? []).filter((r) => (AGENTS as readonly string[]).includes(r.agent)).map((r, i) => (
        <p key={i} className="tierset__rejected">
          {r.effort
            ? t('tier.setRejectedEffort', { v: r.effort, until: until(r.until) })
            : t('tier.setRejected', { v: nameOf(cat[r.agent as 'claude' | 'codex'], r.model), until: until(r.until) })}
        </p>
      ))}
    </section>
  )
}
