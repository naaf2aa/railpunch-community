import { t } from './i18n/core'

export function SessionLifetime({ value, onChange, creating = false }: {
  value: number; onChange: (n: number) => void; creating?: boolean
}) {
  return <div className="sessionLife">
    <label className="sessionLife__switch">
      <input type="checkbox" checked={value > 0} onChange={e => onChange(e.target.checked ? 3 : 0)} />
      {t('usage.autoLabel')}
    </label>
    {value > 0 && <label className="sessionLife__count">
      {t('usage.compactions')}
      <select value={value} onChange={e => onChange(Number(e.target.value))}>
        {[1, 2, 3, 5, 10].map(n => <option key={n} value={n}>{n}</option>)}
      </select>
    </label>}
    <p>{t('usage.compactHelp')}</p>
    {creating && <p>{t('usage.newHelp')}</p>}
    {(value > 0 || !creating) && <p>{t('usage.handoffHelp')}</p>}
  </div>
}
