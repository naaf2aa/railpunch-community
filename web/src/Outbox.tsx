// 보관 중인 요청 상자(PRODUCT 27번, 12/12 검토): 「줄에 섬」 상자와 같은 모양(DESIGN 「있는 세션 줄 세우기」 — 1px 점선 steel-2, Clock 13 + 머리 12/600 ink-2, 글 13 최대 3줄 + ghost sm 단추, 중립색).
// 자리: 머리 띠(오프라인 띠) 바로 아래. 보관한 것이 있을 때만. [취소]는 확인 창 없이 바로 뺀다(보내지 않은 글이라 잃는 것은 이 기기의 사본뿐).
import { Clock } from 'lucide-react'
import { t } from './i18n/core'
import { lineOf } from './model'
import type { OutItem } from './outboxRules'

export function OutboxBox({ items, onCancel }: { items: OutItem[]; onCancel: (id: string) => void }) {
  if (!items.length) return null
  return (
    <section className="hq outbox" aria-labelledby="outbox-head">
      <p className="hq__head" id="outbox-head"><Clock size={13} aria-hidden /> {t('outbox.head', { n: items.length })}</p>
      <p className="outbox__note">{t('outbox.note')}</p>
      {items.map((x) => (
        <div className="hq__row" key={x.id}>
          <p className="hq__text">{x.input.projectId !== 'auto' && <span className="outbox__proj">{lineOf(x.input.projectId).name} · </span>}{x.input.text}</p>
          <button type="button" className="btn btn--ghost btn--sm" aria-label={t('outbox.cancelAria', { text: x.input.text.slice(0, 40) })} onClick={() => onCancel(x.id)}>{t('outbox.cancel')}</button>
        </div>
      ))}
    </section>
  )
}
