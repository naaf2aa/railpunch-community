// 처음 묻는 화면(DESIGN ⑤ 「처음 켜는 기준」, 휴대폰 웹 이지 12/13): 이 브라우저에서 짝 맺기를 막 끝낸 새 기기에만 한 번(App이 rp.modeAsked로 가린다).
// 꼴은 iPhone 「처음 묻는 화면」과 같다: 제목 22 700, 같은 크기 고르기 줄 둘(높이 72, 미리 골라 두지 않음), 바닥 주 버튼 「시작하기」(고르기 전 꺼짐), 글자 단추 「나중에 정하기」(일반).
import { useState } from 'react'
import { Check } from 'lucide-react'
import { t as tr } from './i18n/core'
import type { SummonMode } from './summonRules'

export function ModeAsk({ onPick }: { onPick: (m: SummonMode) => void }) {
  const [pick, setPick] = useState<SummonMode | null>(null)
  const name = tr('easy.name')
  const rows: { m: SummonMode; title: string; hint: string }[] = [
    { m: 'easy', title: tr('easy.ask.easy'), hint: tr('easy.ask.easyHint', { name }) },
    { m: 'normal', title: tr('easy.ask.normal'), hint: tr('easy.modeStandardHint') },
  ]
  return (
    <main className="modeask">
      <h1 className="modeask__title" id="modeask-title">{tr('easy.ask.title')}</h1>
      <div className="modeask__rows" role="radiogroup" aria-labelledby="modeask-title">
        {rows.map((r) => (
          <button key={r.m} type="button" role="radio" aria-checked={pick === r.m} className={`modeask__row${pick === r.m ? ' modeask__row--on' : ''}`} onClick={() => setPick(r.m)}>
            <span className="modeask__text">
              <span className="modeask__rowTitle">{r.title}{r.m === 'easy' && <small className="cabinBeta">{tr('easy.beta')}</small>}</span>
              <span className="modeask__hint">{r.hint}</span>
            </span>
            {pick === r.m && <Check size={18} aria-hidden className="modeask__check" />}
          </button>
        ))}
      </div>
      <div className="modeask__foot">
        <button type="button" className="btn btn--primary modeask__start" disabled={!pick} onClick={() => pick && onPick(pick)}>{tr('easy.ask.start')}</button>
        <button type="button" className="modeask__later" onClick={() => onPick('normal')}>{tr('easy.ask.later')}</button>
      </div>
    </main>
  )
}
