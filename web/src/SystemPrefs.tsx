// 설정 → 「Mac 상태」 칸(W37, PRODUCT 5.6). 지금 상태(대시보드 칩 세부와 같은 지표) + 기준 조정.
// - 상태: GET /api/system(서버 S7). 없으면(503·옛 서버) 칸 전체를 숨긴다
// - 기준: GET/PATCH /api/system/prefs(서버 S28). 없으면 기준 조정 줄만 숨긴다
import { useEffect, useState } from 'react'
import { api, RTC } from './live'
import type { SystemPrefs as Prefs } from './model'
import { HealthRows, stateWord, useSystemStatus } from './Health'
import { t as tr } from './i18n/core'
import { mtr } from './macName'

export function SystemPrefs({ liveToken }: { liveToken: string }) {
  const st = useSystemStatus(liveToken)
  const [p, setP] = useState<Prefs | null>(null)
  // 저장 실패는 실패한 줄 바로 아래에, 어느 기준인지 붙여서(디자인 판정 W37 ③)
  const [err, setErr] = useState<{ key: keyof Prefs; text: string } | null>(null)
  useEffect(() => { api.systemPrefs(liveToken).then(setP, () => setP(null)) }, [liveToken])
  if (!st) return null
  const save = (next: Partial<Prefs>, label: string) => {
    if (!p) return
    const prev = p
    const key = Object.keys(next)[0] as keyof Prefs
    setP({ ...p, ...next })
    setErr(null)
    api.systemPrefs(liveToken, next).then(setP, (e) => { setP(prev); setErr({ key, text: `${label}: ${(e as Error).message}` }) })
  }
  const errAt = (key: keyof Prefs) => err?.key === key ? <p className="sysp__err" role="alert">{err.text}</p> : null
  return (
    <section className="set" aria-labelledby="set-mac">
      <h2 className="set__head" id="set-mac">{mtr('health.title')}</h2>
      <p className="set__note">{mtr('health.macState', null, { state: stateWord(st.state) })} · {tr('health.foot')}</p>
      <div className="sysp__now"><HealthRows st={st} mac={liveToken !== RTC} /></div>
      {p && (
        <>
          {/* 줄마다 그 필드가 있을 때만(서버 이름이 다르면 그 줄이 숨는다) */}
          {typeof p.recoverNotify === 'boolean' && <div className="set__row">
            <div className="set__label">
              <strong id="sysp-recover">{tr('sysPrefs.recover')}</strong>
              <span>{tr('sysPrefs.recoverHint')}</span>
            </div>
            <label className="switch">
              <input type="checkbox" aria-labelledby="sysp-recover" checked={p.recoverNotify} onChange={(e) => save({ recoverNotify: e.target.checked }, tr('sysPrefs.recover'))} />
              <span aria-hidden />
            </label>
          </div>}
          {errAt('recoverNotify')}
          {typeof p.batteryPct === 'number' && <NumRow id="sysp-batt" label={tr('sysPrefs.battery')} hint={tr('sysPrefs.batteryHint')} unit="%" min={5} max={50} step={5} value={p.batteryPct} onSave={(v) => save({ batteryPct: v }, tr('sysPrefs.battery'))} />}
          {errAt('batteryPct')}
          {/* 디스크는 % 또는 GB 둘 다 문턱(어느 하나라도 밑돌면 알림) */}
          {typeof p.diskPct === 'number' && <NumRow id="sysp-diskpct" label={tr('sysPrefs.diskPct')} hint={tr('sysPrefs.diskPctHint')} unit="%" min={1} max={50} step={1} value={p.diskPct} onSave={(v) => save({ diskPct: v }, tr('sysPrefs.diskPct'))} />}
          {errAt('diskPct')}
          {typeof p.diskGB === 'number' && <NumRow id="sysp-diskgb" label={tr('sysPrefs.disk')} hint={tr('sysPrefs.diskHint')} unit="GB" min={1} max={500} step={5} value={p.diskGB} onSave={(v) => save({ diskGB: v }, tr('sysPrefs.disk'))} />}
          {errAt('diskGB')}
        </>
      )}
    </section>
  )
}

/** 숫자 기준 한 줄. 칸을 떠나거나 Enter를 누르면 저장, 범위 밖이면 범위 안으로 */
function NumRow({ id, label, hint, unit, min, max, step, value, onSave }: {
  id: string; label: string; hint: string; unit: string; min: number; max: number; step: number; value: number; onSave: (v: number) => void
}) {
  const [v, setV] = useState(String(value))
  useEffect(() => { setV(String(value)) }, [value])
  const commit = () => {
    const n = Math.round(Number(v))
    if (!Number.isFinite(n)) { setV(String(value)); return }
    const c = Math.min(max, Math.max(min, n))
    setV(String(c))
    if (c !== value) onSave(c)
  }
  return (
    <div className="set__row">
      <div className="set__label">
        <strong id={id}>{label}</strong>
        <span>{hint}</span>
      </div>
      <span className="sysp__num">
        <input type="number" inputMode="numeric" aria-labelledby={id} min={min} max={max} step={step} value={v}
          onChange={(e) => setV(e.target.value)} onBlur={commit} onKeyDown={(e) => { if (e.key === 'Enter') (e.target as HTMLInputElement).blur() }} />
        <span className="sysp__unit" aria-hidden>{unit}</span>
      </span>
    </div>
  )
}
