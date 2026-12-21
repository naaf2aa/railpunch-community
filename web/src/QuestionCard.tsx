import { useState } from 'react'
import type { Question } from './choices'
import { t as tr } from './i18n/core'

/** 질문 도구의 질문 여러 개·여러 개 고르기·직접 입력을 한 카드에서 답한다. 답은 질문 글 → 고른 이름(또는 직접 쓴 글). */
export function QuestionCard({ questions, onSubmit, onSkip }: {
  questions: Question[]
  onSubmit: (answers: Record<string, string | string[]>) => void
  onSkip: () => void
}) {
  const [picked, setPicked] = useState<Record<string, string[]>>({})
  const [other, setOther] = useState<Record<string, string>>({})
  const answerOf = (q: Question): string | string[] | null => {
    const typed = (other[q.question] ?? '').trim()
    const list = [...(picked[q.question] ?? []), ...(typed ? [typed] : [])]
    if (list.length === 0) return null
    return q.multiSelect ? list : typed || list[0]
  }
  const ready = questions.every((q) => answerOf(q) !== null)
  const toggle = (q: Question, label: string) => setPicked((p) => {
    const cur = p[q.question] ?? []
    if (!q.multiSelect) return { ...p, [q.question]: [label] }
    return { ...p, [q.question]: cur.includes(label) ? cur.filter((x) => x !== label) : [...cur, label] }
  })
  const submit = () => {
    const out: Record<string, string | string[]> = {}
    for (const q of questions) out[q.question] = answerOf(q)!
    onSubmit(out)
  }
  return (
    <div className="qcard">
      {questions.map((q) => (
        <fieldset key={q.question} className="qcard__q">
          <legend className="qcard__legend">
            {q.header && <span className="qcard__header">{q.header}</span>}
            {q.question}
            {q.multiSelect && <span className="qcard__hint"> · {tr('choice.pickMany')}</span>}
          </legend>
          {q.options.map((o) => (
            <label key={o.label} className="qcard__opt">
              <input type={q.multiSelect ? 'checkbox' : 'radio'} name={q.question} checked={(picked[q.question] ?? []).includes(o.label)}
                onChange={() => { toggle(q, o.label); if (!q.multiSelect) setOther((x) => ({ ...x, [q.question]: '' })) }} />
              <span>{o.label}{o.description && <span className="qcard__desc"> — {o.description}</span>}</span>
            </label>
          ))}
          <input className="qcard__other" aria-label={tr('choice.otherAria', { q: q.question })} placeholder={tr('choice.otherPlaceholder')} value={other[q.question] ?? ''}
            onChange={(e) => { const v = e.target.value; setOther((x) => ({ ...x, [q.question]: v })); if (!q.multiSelect && v) setPicked((p) => ({ ...p, [q.question]: [] })) }} />
        </fieldset>
      ))}
      <div className="ask__opts">
        <button className="btn btn--sm btn--primary" disabled={!ready} onClick={submit}>{tr('choice.submit')}</button>
        <button className="btn btn--sm" onClick={onSkip}>{tr('choice.skip')}</button>
      </div>
    </div>
  )
}
