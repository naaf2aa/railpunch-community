// 끊긴 세션 복구 안내(서버 recover_session.go). 호스트 소유자(직접 연결)가 눌렀을 때만 새 셸·AI 대화를 이어 연다.
// 끊기기 전에 돌던 명령이나 못 보낸 입력은 다시 실행하지 않는다는 점을 단추 곁에 늘 보인다.
import { useEffect, useState } from 'react'
import { PlugZap, RotateCcw } from 'lucide-react'
import { api, RTC } from './live'
import { viaHidden } from './viaHide.ts'
import { recoverErrKey, recoverKey, recoverView } from './recoverRules.ts'
import type { Ticket } from './model'
import { t as tr, type Key } from './i18n/core'

export function RecoverBar({ t, liveToken }: { t: Ticket; liveToken: string | null }) {
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [okKey, setOkKey] = useState<string | null>(null) // 복구 성공 직후, 목록이 따라오기 전에 안내를 먼저 거둔다
  const view = recoverView(t.recover, { via: viaHidden(liveToken === RTC, t.mac), ended: !!t.ended, done: t.status === 'done' })
  // 목록이 정상 상태로 돌아오면(안내가 숨겨지면) 성공 표시를 지워, 다음에 같은 상태로 끊겨도 안내가 다시 보이게 한다
  useEffect(() => { if (view.kind === 'hidden' && okKey !== null) setOkKey(null) }, [view.kind, okKey])
  if (view.kind === 'hidden' || !liveToken || !t.liveId || okKey === recoverKey(t.recover)) return null
  const id = t.liveId
  const run = async () => {
    setBusy(true); setErr('')
    try { await api.recover(liveToken, id); setOkKey(recoverKey(t.recover)) } catch (e) {
      const key = recoverErrKey((e as { reason?: string }).reason)
      setErr(key ? tr(key as Key) : (e as Error).message)
    } finally { setBusy(false) }
  }
  const body = view.kind === 'via' ? tr('recover.via')
    : view.kind === 'reconnecting' ? tr('recover.reconnecting')
    : view.kind === 'unreachable' ? tr('recover.unreachable')
    : view.kind === 'none' ? tr(view.why === 'remote' ? 'recover.remote' : 'recover.noConversation')
    : tr(view.kind === 'agent' ? 'recover.agent' : 'recover.shell')
  return (
    <div className="stop" role="group" aria-label={tr('recover.label')} aria-busy={busy}>
      <p className="stop__line"><PlugZap size={16} aria-hidden /> <span>{tr('recover.title')}</span></p>
      <p style={{ margin: 0 }} aria-live="polite">{body}</p>
      {(view.kind === 'agent' || view.kind === 'shell') && <>
        <div className="stop__btns">
          <button className="btn btn--ghost btn--sm" disabled={busy} onClick={() => void run()}>
            <RotateCcw size={14} aria-hidden /> {busy ? tr('recover.working') : tr(view.kind === 'agent' ? 'recover.openAgent' : 'recover.openShell')}
          </button>
        </div>
        <span>{tr('recover.noRerun')}</span>
      </>}
      {err && <p className="stop__err" role="alert">{err}</p>}
    </div>
  )
}
