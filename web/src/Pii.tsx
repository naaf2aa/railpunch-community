import { useCallback, useEffect, useState } from 'react'
import { EyeOff } from 'lucide-react'
import { api } from './live'
import { t } from './i18n/core'
import type { PiiInfo, PiiMark } from './model'
import { levelName } from './Level'

const markName = (m?: PiiMark) => (m ? `[${levelName(m.level)}] ${m.project} · ${m.kind === 'wiki' ? t('pii.wiki') : ''}${m.target || t('pii.entireProject')}` : t('pii.removedMark'))

/** 설정 → 개인정보: 등급 표시 목록, 제안 확인, 표시 떼기(개인용 Only). */
export function PiiPanel({ liveToken }: { liveToken: string }) {
  const [info, setInfo] = useState<PiiInfo | null>(null)
  const [err, setErr] = useState('')
  const load = useCallback(async () => {
    try { setInfo(await api.pii(liveToken)) } catch (e) { setErr((e as Error).message) }
  }, [liveToken])
  useEffect(() => { void load() }, [load])
  const act = async (fn: () => Promise<unknown>) => {
    setErr('')
    try { await fn(); await load() } catch (e) { setErr((e as Error).message) }
  }
  if (!info) return err ? <p className="life__err" role="alert">{err}</p> : null
  const suggested = info.marks.filter((m) => m.suggested)
  const marks = info.marks.filter((m) => !m.suggested)

  return (
    <div className="pii">
      {err && <p className="life__err" role="alert">{err}</p>}
      {suggested.length > 0 && (
        <section aria-label={t('pii.suggestedMarks')}>
          <h3 className="pii__h">{t('pii.noteThatLooksLike', { n: suggested.length })}</h3>
          <ul className="pii__list">
            {suggested.map((m) => (
              <li key={m.id} className="pii__row">
                <span>{markName(m)} <span className="pii__muted">· {m.why}</span></span>
                <button className="btn btn--sm" onClick={() => void act(() => api.piiConfirm(liveToken, m.id))}>{t('pii.markAsPersonalData')}</button>
                <button className="linkbtn" onClick={() => void act(() => api.piiUnmark(liveToken, m.id))}>{t('pii.notPersonalData')}</button>
              </li>
            ))}
          </ul>
        </section>
      )}

      <section aria-label={t('pii.personalDataMarks')}>
        <h3 className="pii__h">{t('pii.markedItem', { n: marks.length })}</h3>
        {marks.length === 0
          ? <p className="pii__muted">{t('pii.noneYetPressMark')}</p>
          : (
            <ul className="pii__list">
              {marks.map((m) => (
                <li key={m.id} className="pii__row">
                  <EyeOff size={14} aria-hidden />
                  <span>{markName(m)} <span className="pii__muted">· {m.by}</span></span>
                  <button className="linkbtn" onClick={() => { if (confirm(t('pii.removingTheMarkMakes'))) void act(() => api.piiUnmark(liveToken, m.id)) }}>{t('pii.remove')}</button>
                </li>
              ))}
            </ul>
          )}
      </section>

    </div>
  )
}
