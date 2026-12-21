// ③ 서버 키 확인(DESIGN 「③ 서버 키 확인」, Mac 화면만). 처음 키: [그만두기] · [믿고 접속]. 바뀐 키: [닫기] · [저장한 키 지우기…] — 「그래도 접속」은 없다.
// 승인은 화면에 보인 지문 그대로 보낸다(①이 대기 지문과 다르면 409 fp-mismatch). Return 기본 단추를 두지 않는다(짝 승인과 같음).
import { useState } from 'react'
import { ApiError } from '../rtcLink'
import { t as tr } from '../i18n/core'
import { remoteApi, type HostKeyPending } from './api'
import { addrText } from './rules'
import './remote.css'

const keyText = (type: string, fp: string) => `${type.replace(/^ssh-/, '').toUpperCase()} ${fp}`

export function HostKeyDialog({ liveToken, pending, user, name, onClose, onDone }: {
  liveToken: string
  pending: HostKeyPending
  /** 그 원격지의 사용자(표의 「원격지」 줄) */
  user?: string
  name?: string
  onClose: () => void
  onDone: () => void
}) {
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [ask, setAsk] = useState(false)
  const changed = pending.kind === 'changed' || !!pending.conflict
  const addr = addrText({ user, host: pending.host, port: pending.port })
  const run = async (fn: () => Promise<unknown>) => {
    setBusy(true); setErr('')
    try { await fn(); onDone() } catch (e) {
      const code = e instanceof ApiError ? e.reason : undefined
      // hostkey-revoked: known_hosts @revoked 키라 승인할 수 없다. remote-clear-failed: forget이 아무것도 지우지 못함 → 다시 시도
      setErr(code === 'fp-mismatch' ? tr('remote.hkMismatch') : code === 'hostkey-revoked' ? tr('remote.endRevoked') : code === 'remote-clear-failed' ? tr('remote.hkClearFailed') : code === 'hostkey-changed' || code === 'hostkey-conflict' ? tr('remote.hkChangedErr') : (e as Error).message)
    } finally { setBusy(false) }
  }
  const esc = (e: React.KeyboardEvent) => { if (e.key === 'Escape') { if (ask) setAsk(false); else onClose() } }

  if (ask) {
    return (
      <div className="scrim wedit__scrim" onKeyDown={esc} onClick={(e) => { if (e.target === e.currentTarget) setAsk(false) }}>
        <div className="rask" role="alertdialog" aria-modal="true" aria-labelledby="hk-forget">
          <p id="hk-forget">{tr('remote.hkForgetAsk')}</p>
          {err && <p className="redit__err" role="alert">{err}</p>}
          <div className="rask__foot">
            <button type="button" className="btn btn--ghost btn--sm" autoFocus onClick={() => setAsk(false)}>{tr('remote.cancel')}</button>
            <button type="button" className="btn btn--danger btn--sm" disabled={busy} onClick={() => void run(() => remoteApi.forget(liveToken, pending))}>{tr('remote.delete')}</button>
          </div>
        </div>
      </div>
    )
  }
  return (
    <div className="scrim wedit__scrim" onKeyDown={esc} onClick={(e) => { if (e.target === e.currentTarget) onClose() }}>
      <div className="rask" role="alertdialog" aria-modal="true" aria-labelledby="hk-title" aria-describedby="hk-body">
        <h2 id="hk-title" className={changed ? 'rask__bad' : undefined}>{changed ? tr('remote.hkChangedTitle') : tr('remote.hkNewTitle')}</h2>
        {name && <p className="redit__note">{pending.hop === 'jump' ? tr('remote.hkJumpOf', { name }) : pending.via ? tr('remote.hkViaOf', { name }) : name}</p>}
        <p id="hk-body">
          {changed ? (pending.conflict && pending.kind !== 'changed' ? tr('remote.hkConflictBody') : tr('remote.hkChangedBody'))
            : <>{tr('remote.hkNewBody')} <code>ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub</code></>}
        </p>
        <dl className="rask__tbl">
          <div><dt>{tr('remote.hkRemote')}</dt><dd>{addr}</dd></div>
          {changed && pending.old && <div><dt>{tr('remote.hkSaved')}</dt><dd>{pending.old}</dd></div>}
          <div><dt>{changed ? tr('remote.hkGot') : tr('remote.hkKey')}</dt><dd>{keyText(pending.type, pending.fp)}</dd></div>
        </dl>
        {err && <p className="redit__err" role="alert">{err}</p>}
        <div className="rask__foot">
          {changed ? (
            <>
              <button type="button" className="btn btn--sm" disabled={busy} onClick={() => { setErr(''); setAsk(true) }}>{tr('remote.hkForget')}</button>
              <button type="button" className="btn btn--primary btn--sm" autoFocus onClick={onClose}>{tr('remote.close')}</button>
            </>
          ) : (
            <>
              <button type="button" className="btn btn--ghost btn--sm" autoFocus onClick={onClose}>{tr('remote.cancel')}</button>
              <button type="button" className="btn btn--primary btn--sm" disabled={busy} onClick={() => void run(() => remoteApi.approve(liveToken, { host: pending.host, port: pending.port, fp: pending.fp, via: pending.via }))}>{tr('remote.hkTrust')}</button>
            </>
          )}
        </div>
      </div>
    </div>
  )
}
