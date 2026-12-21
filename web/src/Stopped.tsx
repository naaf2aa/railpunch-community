// 미리 보기에서 확인한 변경 범위로만 복구한다. 경유 연결에서는 상태만 표시한다.
import { useState } from 'react'
import { PauseCircle, RotateCcw, Undo2 } from 'lucide-react'
import { api, RTC } from './live'
import { viaHidden } from './viaHide.ts'
import { checkLine, clock, isoTime, remoteId, type StopCheck, type Ticket } from './model'
import { t as tr } from './i18n/core'

type Preview = {
  revision: string
  request: string
  progress?: string
  todos?: { text: string; status: string }[]
  scope?: { conflict: number; files: { path: string; owner: 'mine' | 'others' | 'conflict' | 'unknown'; by?: string[] }[] }
  secret?: number
  revert: number
  kept: number
  canHandoff: boolean
  undo?: string[]
}

type Props = { t: Ticket; liveToken: string | null; onOpened: (id: string) => void }

export function StopBar(props: Props) {
  const { id, check } = props.t
  const key = [id, check?.stopped?.at, check?.reverted, check?.resumeAt, check?.handedTo].join('|')
  return <RecoveryActions key={key} {...props} />
}

function RecoveryActions({ t, liveToken, onOpened }: Props) {
  // 버튼을 누른 뒤 서버가 돌려준 check를 바로 쓴다(세션 목록이 다시 올 때까지)
  const [local, setLocal] = useState<StopCheck | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [preview, setPreview] = useState<Preview>()
  const c = local ?? t.check
  if (!c || !liveToken || !t.liveId || !(c.stopped || c.reverted || c.handedTo)) return null
  const id = t.liveId
  const via = viaHidden(liveToken === RTC, t.mac)
  const st = c.stopped
  const until = isoTime(st?.until)
  const resumeAt = isoTime(c.resumeAt)
  const other = t.agent === 'codex' ? 'Claude Code' : 'Codex'
  const blocked = !!preview?.scope?.conflict
  const left = preview?.todos?.filter(item => item.status !== 'completed')
  const run = async (fn: () => Promise<void>) => {
    setBusy(true); setErr('')
    try { await fn() } catch (e) { setErr((e as Error).message); setPreview(undefined) } finally { setBusy(false) }
  }
  const review = () => run(async () => setPreview(await api.recoveryPreview<Preview>(liveToken, id)))
  const act = (action: 'resume' | 'handoff' | 'revert', to?: 'start' | 'undo', cancel = false) => {
    if (!cancel && !preview) return
    const notice = resumeAt ? '\n' + tr('stopped.cancelNotice') : ''
    if (to === 'start' && !window.confirm(tr('stopped.revertConfirm', { n: preview?.revert }) + notice)) return
    if (to === 'undo' && !window.confirm(tr('stopped.undoConfirm', { n: preview?.undo?.length }) + notice)) return
    if (action === 'handoff' && !window.confirm(tr('stopped.handoffConfirm', { agent: other }) + notice)) return
    void run(async () => {
      const result = await api.stopped<StopCheck & { check?: StopCheck; session?: string }>(liveToken, id, action, { revision: preview?.revision, to, cancel })
      setLocal(result.check ?? result)
      setPreview(undefined)
      if (result.session) onOpened(t.mac ? remoteId(t.mac.id, result.session) : result.session)
    })
  }
  return (
    <div className="stop" role="group" aria-label={tr('stopped.label')} aria-busy={busy}>
      <p className="stop__line"><PauseCircle size={16} aria-hidden /> <span>{checkLine(c)}</span></p>
      {st && !c.handedTo && (via ? <span>{tr('stopped.via')}</span> : <>
        <div className="stop__btns">
          <button className="btn btn--ghost btn--sm" disabled={busy} onClick={review}>{preview || err ? tr('stopped.retry') : tr('stopped.review')}</button>
          {resumeAt && <button className="btn btn--ghost btn--sm" disabled={busy} onClick={() => act('resume', undefined, true)}>{tr('stopped.resumeCancel')}</button>}
        </div>
        {!preview ? !err && <span>{tr('stopped.direct')}</span> : <>
          <div className="stop__files" aria-live="polite">
            <strong>{tr('stopped.request')}</strong> {preview.request}<br />
            <strong>{tr('stopped.progress')}</strong> {preview.progress || tr('stopped.missing')}<br />
            <strong>{tr('stopped.left')}</strong> {left?.map(item => item.text).join(' · ') || tr('stopped.missing')}
            {preview.scope ? <>
              <p>{tr('stopped.kept', { n: preview.revert, kept: preview.kept })}</p>
              <ul>{preview.scope.files.map(f => <li key={f.path}>{tr(`stopped.${f.owner}`)} {f.by?.join(', ')} · {f.path}</li>)}</ul>
            </> : <p>{tr('stopped.noStart')}</p>}
            {!!preview.secret && <p>{tr('stopped.excluded', { n: preview.secret })}</p>}
            {!!preview.undo?.length && <p>{tr('stopped.undo')} · {preview.undo.join(', ')}</p>}
          </div>
          {blocked && <span role="alert">{tr('stopped.blocked')}</span>}
          {!preview.canHandoff && <span>{tr('stopped.unavailable')}</span>}
          <div className="stop__btns">
            {!resumeAt && <button className="btn btn--primary btn--sm" disabled={busy || blocked || !!t.doneAt} onClick={() => act('resume')}>{until ? tr('stopped.resumeWhen', { time: clock(until) }) : tr('stopped.resume')}</button>}
            <button className="btn btn--ghost btn--sm" disabled={busy || blocked || !preview.canHandoff} onClick={() => act('handoff')}>{tr('stopped.handoff', { agent: other })}</button>
            {preview.revert > 0 && !c.reverted && <button className="btn btn--ghost btn--sm" disabled={busy} onClick={() => act('revert', 'start')}><RotateCcw size={14} aria-hidden /> {tr('stopped.revert')}</button>}
            {!!preview.undo?.length && <button className="btn btn--ghost btn--sm" disabled={busy} onClick={() => act('revert', 'undo')}><Undo2 size={14} aria-hidden /> {tr('stopped.undo')}</button>}
          </div>
        </>}
      </>)}
      {err && <p className="stop__err" role="alert">{err} {tr('stopped.refreshHint')}</p>}
    </div>
  )
}
