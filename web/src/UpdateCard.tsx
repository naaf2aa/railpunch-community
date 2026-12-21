import { useEffect, useState } from 'react'
import { getLang, t as tr } from './i18n/core'
import { NOTES } from './notes'
import { cardItems, pick, type Note } from './notesPlan'

/** 노트 한 판의 두 묶음(새로·고침). 묶음 이름은 화면 언어로(원본 머리 「## 새로」·「## 고침」은 구조 표시) */
export function NoteBody({ note, more = 0 }: { note: Note; more?: number }) {
  return (
    <>
      {note.added.length > 0 && <><h3 className="upd__sub">{tr('notes.added')}</h3><ul className="upd__list">{note.added.map((x, i) => <li key={i}>{x}</li>)}</ul></>}
      {note.fixed.length > 0 && <><h3 className="upd__sub">{tr('notes.fixed')}</h3><ul className="upd__list">{note.fixed.map((x, i) => <li key={i}>{x}</li>)}</ul></>}
      {more > 0 && <p className="upd__more">{tr('notes.more', { n: more })}</p>}
    </>
  )
}

/** 판이 바뀐 뒤 처음 열 때 한 번 뜨는 카드(DESIGN 「업데이트 노트」 ①). 초점을 가져가지 않고, Esc로 닫지 않고, 저절로 사라지지 않는다 */
export function UpdateCard({ version, skipped, narrow, onAll, onClose }: { version: string; skipped: number; narrow: boolean; onAll: () => void; onClose: () => void }) {
  const got = pick(NOTES, version, getLang())
  const [say, setSay] = useState('')
  // 뜰 때 화면 읽기에 한 번(polite): 제목과 판
  useEffect(() => { const id = window.setTimeout(() => setSay(`${tr('notes.updated')} ${version}`), 400); return () => clearTimeout(id) }, [version])
  if (!got) return null
  const items = cardItems(got.note, narrow ? 3 : 4)
  return (
    <section className="upd" role="region" aria-label={tr('notes.title')} lang={got.lang}>
      <span className="sr" aria-live="polite">{say}</span>
      <div className="upd__head">
        <h2>{tr('notes.updated')}</h2>
        <span className="upd__ver">{version}</span>
      </div>
      <div className="upd__body">
        <NoteBody note={{ added: items.added, fixed: items.fixed }} more={items.more} />
        {skipped > 0 && <p className="upd__more">{tr('notes.skipped', { n: skipped })}</p>}
      </div>
      <div className="upd__foot">
        <button type="button" className="btn btn--ghost btn--sm" onClick={onAll}>{tr('notes.all')}</button>
        <button type="button" className="btn btn--sm" onClick={onClose}>{tr('notes.close')}</button>
      </div>
    </section>
  )
}
