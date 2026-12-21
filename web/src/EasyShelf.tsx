// 이지 「자세히 보기」의 보관함 항목(1.4.1 자동 보관, 서버 검토 easy_shelf.go): 카드에 shelved가 오면 세션 표 대신 이것을 연다.
// 보관함과 같은 길만 쓴다: api.shelf로 항목(id=ticket) 찾기 → 요약·문서(api.shelfDoc) → 「다시 열기」(api.shelfAct reopen). 새 문구 없음(shelf.*·solo.*)
import { useEffect, useState } from 'react'
import { RotateCcw } from 'lucide-react'
import { api, ApiError, RTC } from './live'
import { t as tr } from './i18n/core'
import { Markdown } from './Markdown'
import { canReopen, reopenTip } from './shelfReopen'
import { reopenBody } from './chromeRules'
import type { ShelfItem } from './model'

export function EasyShelf({ liveToken, id, onReopened }: { liveToken: string; id: string; onReopened: (sessionId: string) => void }) {
  const [item, setItem] = useState<ShelfItem | null | undefined>(undefined) // undefined = 읽는 중, null = 없음
  const [doc, setDoc] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    let live = true
    api.shelf(liveToken).then((r) => {
      if (!live) return
      const it = (r ?? []).find((x) => x.status === 'archived' && (x.ticket === id || x.id === id)) ?? null
      setItem(it)
      if (it?.doc) api.shelfDoc(liveToken, it.id).then((t) => { if (live) setDoc(t) }, () => {})
    }, () => { if (live) setItem(null) })
    return () => { live = false }
  }, [liveToken, id])
  const reopen = async (it: ShelfItem) => {
    if (busy) return
    setErr(''); setBusy(true)
    try {
      const s = await api.shelfAct(liveToken, it.id, 'reopen', reopenBody(it, liveToken === RTC))
      onReopened(s.id)
    } catch (e) {
      if (e instanceof ApiError && e.data?.code === 'project-deleted') setErr(tr('projectRemove.reopenGone'))
      else if (e instanceof ApiError && e.data?.code === 'assistant') setErr(tr('shelf.reopenAssistant'))
      else setErr((e as Error).message)
    } finally { setBusy(false) }
  }
  if (item === undefined) return <div className="easy__shelf"><p className="solo__msg" role="status">{tr('solo.loading')}</p></div>
  if (!item) return <div className="easy__shelf"><p className="solo__msg" role="status">{tr('solo.gone')}</p></div>
  return (
    <article className="easy__shelf" aria-label={item.title}>
      <header className="easy__shelfHead">
        <h2 className="easy__shelfTitle">{item.title}</h2>
        <p className="easy__shelfMeta">{[tr('shelf.archive'), item.project, item.agent === 'codex' ? 'Codex' : item.agent === 'claude' ? 'Claude' : ''].filter(Boolean).join(' · ')}</p>
        {canReopen(item) && <button type="button" className="btn btn--sm" onClick={() => void reopen(item)} disabled={busy} title={tr(reopenTip(item))}><RotateCcw size={14} aria-hidden /> {tr('shelf.reopen')}</button>}
      </header>
      {err && <p className="easy__fail" role="alert">{err}</p>}
      {doc ? <Markdown text={doc} /> : item.summary ? <p className="easy__shelfSum">{item.summary}</p> : item.building ? <p className="solo__msg">{tr('shelf.writingTheSummary')}</p> : null}
    </article>
  )
}
