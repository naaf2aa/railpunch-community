import { useEffect, useState } from 'react'
import { call } from './live'
import { t as tr } from './i18n/core'
import { isNewChat, latestOutput, outName, outOpenable, type EasyChat, type EasyOutRow } from './easyRules'
import { KIND_ICON, kindName, when } from './EasyStore'

// Fetch only this conversation's saved work, on a new reply or a change in completed cards.
export function useLatestOutput(chat: EasyChat | null, token: string | null) {
  const items = chat?.items ?? []
  const first = items[0]
  const id = 'c' + (first && isNewChat(first) ? first.seq : 0)
  const completed = items.filter(i => i.ticket && chat?.cards[i.ticket]?.state === 'done').length
  const reply = items.findLast(i => i.role === 'assistant')?.seq
  const [saved, setSaved] = useState<EasyOutRow[]>([])
  useEffect(() => {
    if (!token || !completed) return
    let live = true
    call<EasyOutRow[]>(token, '/api/easy/outputs?excludeDone=1&chat=' + id).then(
      rows => { if (live) setSaved(rows ?? []) }, () => { if (live) setSaved([]) })
    return () => { live = false }
  }, [token, id, completed, reply])
  return latestOutput(items, token && completed ? saved : [])
}

export type FileData = { text?: string; data?: string; mime?: string; binary?: boolean; size?: number }
export function readOutput(token: string, sid: string, path: string) {
  return call<FileData>(token, '/api/sessions/' + encodeURIComponent(sid) + '/outputs/file?path=' + encodeURIComponent(path) + '&as=json')
}

function Snippet({ token, sid, path }: { token: string; sid: string; path: string }) {
  const [file, setFile] = useState<FileData>()
  useEffect(() => {
    let live = true
    readOutput(token, sid, path).then(f => { if (live) setFile(f) }, () => {})
    return () => { live = false }
  }, [token, sid, path])
  if (file?.text) return <pre dir="auto">{file.text.slice(0, 480)}</pre>
  if (file?.data && /^image\/(png|jpeg|gif|webp)$/.test(file.mime ?? '')) return <img alt="" src={`data:${file.mime};base64,${file.data}`} />
  return null
}

export function CabinLatest({ o, token, open, all, now }: { now: number; o: EasyOutRow; token: string | null; open: () => void; all: () => void }) {
  const sid = o.session || o.ticket
  const name = outName(o)
  return <section className="cabinLatest">
    <h3>{tr('easy.next.latest')}</h3>
    <div>
      {token && sid && o.path && outOpenable(o) && <Snippet key={JSON.stringify([sid, o.path, o.at])} token={token} sid={sid} path={o.path} />}
      <strong>{KIND_ICON[o.kind]}<span title={name}>{name}</span></strong>
      <p className="easy__meta">{[kindName(o.kind), when(o.at, new Date(now))].filter(Boolean).join(' · ')}</p>
      <footer>
        {o.kind !== 'file' ? <a className="btn btn--sm" href={o.url} target="_blank" rel="noopener noreferrer">{tr('easy.open')}</a>
          : sid && outOpenable(o) && <button className="btn btn--sm" onClick={open}>{tr('easy.open')}</button>}
        <button className="btn btn--ghost btn--sm" onClick={all}>{tr('easy.store.seeAll')}</button>
      </footer>
    </div>
  </section>
}
