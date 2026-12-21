import { useState } from 'react'
import { FolderUp, X } from 'lucide-react'
import type { Promotion, Ticket } from './model'
import { Line } from './Ticket'
import { t as tr } from './i18n/core'

/** 디스패처의 제안: 기본 프로젝트에 같은 주제가 쌓였으니 프로젝트로 올릴까요? 터미널을 막지 않는 떠 있는 카드. */
export function PromoteCard({ promo, tickets, defaultId, onAccept, onLater, onNever }: {
  promo: Promotion
  tickets: Ticket[]
  defaultId: string
  onAccept: (ids: string[]) => void
  onLater: () => void
  onNever: () => void
}) {
  const items = promo.ticketIds.map((id) => tickets.find((t) => t.id === id)).filter((t): t is Ticket => !!t)
  const [picked, setPicked] = useState<string[]>(promo.ticketIds)
  const toggle = (id: string) => setPicked((p) => (p.includes(id) ? p.filter((x) => x !== id) : [...p, id]))

  return (
    <aside className="promo" role="dialog" aria-labelledby="promo-title">
      <div className="promo__head">
        <Line projectId={defaultId} size="s" />
        <h2 id="promo-title">{tr('promote.requestSoFar', { word: promo.word, n: items.length })}</h2>
        <button className="btn btn--ghost btn--icon" onClick={onLater} aria-label={tr('promote.later')}><X size={17} aria-hidden /></button>
      </div>
      <p className="promo__say">{tr('promote.dispatcherRequestsOnThe')}</p>
      <ul className="promo__list">
        {items.map((t) => (
          <li key={t.id}>
            <label>
              <input type="checkbox" checked={picked.includes(t.id)} onChange={() => toggle(t.id)} />
              <span className="promo__no">{t.id}</span>
              <span className="promo__text">{t.text}</span>
            </label>
          </li>
        ))}
      </ul>
      <div className="promo__foot">
        <button className="btn btn--ghost btn--sm" onClick={onNever}>{tr('promote.dontAskAboutThis')}</button>
        <button className="btn btn--sm" onClick={onLater}>{tr('promote.later')}</button>
        <button className="btn btn--primary btn--sm" disabled={picked.length === 0} onClick={() => onAccept(picked)}>
          <FolderUp size={15} aria-hidden /> {tr('promote.makeItAProject')}
        </button>
      </div>
    </aside>
  )
}
