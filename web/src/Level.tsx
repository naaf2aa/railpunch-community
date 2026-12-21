import { useState } from 'react'
import { Lock } from 'lucide-react'
import { api } from './live'
import { t } from './i18n/core'
import { LEVELS, type Level } from './model'

export const levelName = (l?: Level) => (l === 'internal' ? t('level.internal') : l === 'restricted' ? t('level.restricted') : t('level.pii'))
export const levelHint = (l: Level | '') =>
  l === '' ? t('level.generalHint') : l === 'internal' ? t('level.internalHint') : l === 'restricted' ? t('level.restrictedHint') : t('level.piiHint')

/** 등급 표지(자물쇠 + 이름). */
export function LevelTag({ level }: { level?: Level }) {
  return <span className={`lvl lvl--${level || 'pii'}`}><Lock size={12} aria-hidden /> {levelName(level)}</span>
}

/** 위키 노트·경로의 민감도 등급 고르기. 등급을 붙이면 노트는 암호화되어 저장된다. 낮추기·떼기는 팀 관리 권한. */
export function LevelPicker({ liveToken, kind, project, target, mark, level, onChange, askTarget }: {
  liveToken: string; kind: 'wiki' | 'path'; project: string; target: string
  mark?: string; level?: Level
  onChange: (r: { mark?: string; level?: Level }) => void
  /** 경로처럼 고를 때 대상을 다시 물어야 하면 */
  askTarget?: () => string | null
}) {
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const cur: Level | '' = mark ? (level || 'pii') : ''
  const pick = async (v: Level | '') => {
    if (v === cur) return
    setBusy(true); setErr('')
    try {
      if (v === '') {
        if (mark) await api.piiUnmark(liveToken, mark)
        onChange({})
      } else {
        const tg = askTarget ? askTarget() : target
        if (tg === null) return
        const m = await api.piiMark(liveToken, kind, project, tg.trim(), v)
        onChange({ mark: m.id, level: m.level || v })
      }
    } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  const id = `lvl-${kind}-${target}`
  return (
    <span className="lvlpick">
      <label className="sr" htmlFor={id}>{t('level.label')}</label>
      <select id={id} className="set__select lvlpick__sel" value={cur} disabled={busy} title={levelHint(cur)} onChange={(e) => void pick(e.target.value as Level | '')}>
        <option value="">{t('level.general')}</option>
        {LEVELS.map((l) => <option key={l} value={l}>{levelName(l)}</option>)}
      </select>
      {err && <span className="life__err" role="alert">{err}</span>}
    </span>
  )
}
