// ssh config 가져오기(DESIGN 「ssh config 가져오기」). ~/.ssh/config의 Host·HostName·User·Port만 한 번 복사(② GET sshconfig → POST import).
import { useEffect, useState } from 'react'
import { t as tr } from '../i18n/core'
import { remoteApi, type SshConfig } from './api'
import { addrText } from './rules'
import './remote.css'

export function SshImport({ liveToken, onClose, onDone }: { liveToken: string; onClose: () => void; onDone: (n: number) => void }) {
  const [cfg, setCfg] = useState<SshConfig | null>(null)
  const [err, setErr] = useState('')
  const [pick, setPick] = useState<Set<string>>(new Set())
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    let stop = false
    remoteApi.sshConfig(liveToken).then((c) => { if (!stop) setCfg({ ...c, candidates: c.candidates ?? [] }) }, (e) => { if (!stop) setErr((e as Error).message) })
    return () => { stop = true }
  }, [liveToken])
  const flip = (a: string) => setPick((s) => { const n = new Set(s); if (n.has(a)) n.delete(a); else n.add(a); return n })
  const go = async () => {
    setBusy(true); setErr('')
    try {
      const r = await remoteApi.importHosts(liveToken, [...pick])
      // 점프 호스트가 등록되지 않아 넣지 않은 것(②): 창을 닫지 않고 안내
      const miss = r.results?.filter((x) => x.result === 'jump-unregistered' || x.result === 'jump-complex' || x.result === 'jump-depth').map((x) => x.alias) ?? []
      if (miss.length) { setErr(tr('remote.importJumpMissing', { names: miss.join(', ') })); setPick(new Set(miss)); setCfg((c) => c && { ...c }); return }
      onDone(r.results?.filter((x) => x.result === 'added' || x.result === 'updated').length ?? pick.size)
    } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  const list = cfg?.candidates ?? []
  return (
    <div className="scrim wedit__scrim" onKeyDown={(e) => { if (e.key === 'Escape') onClose() }} onClick={(e) => { if (e.target === e.currentTarget) onClose() }}>
      <div className="redit" role="dialog" aria-modal="true" aria-labelledby="rimp-title">
        <h2 id="rimp-title">{tr('remote.importTitle')}</h2>
        <p className="redit__note">{tr('remote.importNote')}</p>
        {!cfg && !err && <p className="redit__note">…</p>}
        {cfg?.missing && <p className="redit__note">{tr('remote.importMissing')}</p>}
        {cfg?.keyLike && <p className="redit__warn">{tr('remote.importKeyLike')}</p>}
        {cfg && !cfg.missing && !cfg.keyLike && list.length === 0 && <p className="redit__note">{tr('remote.importNone')}</p>}
        {list.length > 0 && (
          <ul className="rimp__list">
            {list.map((c) => {
              const off = !!c.imported || c.valid === false || c.jumpProblem === 'complex'
              return (
                <li key={c.alias} aria-disabled={off}>
                  <label>
                    <input type="checkbox" disabled={off} checked={pick.has(c.alias)} onChange={() => flip(c.alias)} />
                    <span className="rimp__txt"><b>{c.alias}</b><span>{addrText(c)}{c.jump && <> · {tr('remote.via', { name: c.jump })}</>}</span>
                      {c.jumpProblem && <span className="rimp__warn">{c.jumpProblem === 'complex' ? tr('remote.importJumpComplex') : tr('remote.importJumpFirst')}</span>}
                      {c.proxyCommand && <span className="rimp__warn">{tr('remote.importProxyCmd')}</span>}</span>
                  </label>
                  {c.imported ? <span className="rimp__has">{tr('remote.importHas')}</span> : c.valid === false ? <span className="rimp__has">{tr('remote.importBad')}</span> : null}
                </li>
              )
            })}
          </ul>
        )}
        {err && <p className="redit__err" role="alert">{err}</p>}
        <div className="redit__foot">
          <button type="button" className="btn btn--ghost btn--sm" onClick={onClose}>{tr('remote.cancel')}</button>
          <button type="button" className="btn btn--primary btn--sm" disabled={busy || pick.size === 0} onClick={() => void go()}>{tr('remote.importGo', { n: pick.size })}</button>
        </div>
      </div>
    </div>
  )
}
