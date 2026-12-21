import { useState } from 'react'
import { ArrowLeft, ChevronDown } from 'lucide-react'
import { getLang, t as tr } from './i18n/core'
import { APP_VERSION, NOTES } from './notes'
import { pick, versions } from './notesPlan'
import { NoteBody } from './UpdateCard'

/** 설정 → 도움말 → 「업데이트 내용」(DESIGN 「업데이트 노트」 ②): 새 판부터, 최근 3개 판은 펼치고 그 앞은 접는다. 날짜는 그리지 않는다 */
export function NotesView({ onBack }: { onBack: () => void }) {
  const list = versions(NOTES)
  const [open, setOpen] = useState<Set<string>>(() => new Set(list.slice(0, 3)))
  const toggle = (v: string) => setOpen((s) => { const n = new Set(s); if (n.has(v)) n.delete(v); else n.add(v); return n })
  return (
    <section className="settings notesv" aria-labelledby="notesv-title">
      <div className="dash__bar">
        <button className="btn btn--ghost btn--sm" onClick={onBack}><ArrowLeft size={16} aria-hidden /> {tr('settings.settings')}</button>
        <h1 className="dash__title" id="notesv-title">{tr('notes.title')}</h1>
      </div>
      <div className="notesv__body">
        {list.length === 0 && <p className="set__note">{tr('notes.empty')}</p>}
        {list.map((v) => {
          const got = pick(NOTES, v, getLang())
          const on = open.has(v)
          return (
            <article key={v} className="notesv__ver" lang={got?.lang}>
              <h2 className="notesv__h">
                <button type="button" className="notesv__toggle" aria-expanded={on} aria-controls={`notesv-${v}`} onClick={() => toggle(v)}>
                  <span className="notesv__num">{v}</span>
                  {v === APP_VERSION && <span className="tag">{tr('notes.current')}</span>}
                  <ChevronDown size={12} aria-hidden className="notesv__chev" />
                </button>
              </h2>
              {on && got && <div className="notesv__notes" id={`notesv-${v}`}><NoteBody note={got.note} /></div>}
            </article>
          )
        })}
      </div>
    </section>
  )
}
