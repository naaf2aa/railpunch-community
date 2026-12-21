// 원격지 그룹 만들기·고치기(② 「설계/1.3.0 점프·그룹」 B, DESIGN ⑧). 이름 + 물려줄 시작 폴더·명령·에이전트(빈 값 = 물려주지 않음).
// 바뀐 그룹(verified:false)은 값을 고칠 수 없게 보이고 [확인하고 저장] = POST confirm(화면에 보인 값 그대로).
import { useState } from 'react'
import { ApiError } from '../rtcLink'
import { t as tr } from '../i18n/core'
import { remoteApi, type RemoteAgent, type RemoteGroup } from './api'
import { CMD_MAX, NAME_MAX } from './rules'
import { agentName } from './text'
import './remote.css'

const AGENTS: (RemoteAgent | '')[] = ['', 'shell', 'claude', 'codex']
const CTL = /[\u0000-\u001f\u007f‎‏‪-‮⁦-⁩]/ // eslint-disable-line no-control-regex

export function GroupEdit({ liveToken, group, onClose, onSaved }: { liveToken: string; group?: RemoteGroup; onClose: () => void; onSaved: () => void }) {
  const recheck = group?.verified === false
  const [name, setName] = useState(group?.name ?? '')
  const [dir, setDir] = useState(group?.dir ?? '')
  const [cmd, setCmd] = useState(group?.cmd ?? '')
  const [agent, setAgent] = useState<RemoteAgent | ''>((group?.agent ?? '') as RemoteAgent | '')
  const [err, setErr] = useState('')
  const [nameBad, setNameBad] = useState(false)
  const [busy, setBusy] = useState(false)
  const save = async () => {
    setErr(''); setNameBad(false)
    if (!recheck) {
      const n = name.trim()
      if (CTL.test(n) || /\u061c/.test(n)) { setNameBad(true); return } // ②와 같게: 제어·양방향 문자는 name-bad-char
      if (!n || [...n].length > NAME_MAX) { setErr(tr('remote.errName')); return }
      if (CTL.test(dir)) { setErr(tr('remote.errDir')); return }
      if (new TextEncoder().encode(cmd).length > CMD_MAX || /[‎‏‪-‮⁦-⁩]/.test(cmd)) { setErr(tr('remote.errCmd')); return }
    }
    setBusy(true)
    try {
      if (recheck && group) await remoteApi.groupConfirm(liveToken, group)
      else if (group) await remoteApi.groupEdit(liveToken, group.id, { name: name.trim(), dir, cmd, agent })
      else await remoteApi.groupAdd(liveToken, { name: name.trim(), dir, cmd, agent })
      onSaved()
    } catch (e) {
      const code = e instanceof ApiError ? e.reason : undefined
      if (code === 'name-bad-char') { setNameBad(true); return }
      setErr(code === 'remote-changed' || code === 'group-changed' ? tr('remote.errChanged') : code === 'remotes-key' ? tr('remote.errKeychain') : (e as Error).message)
    } finally { setBusy(false) }
  }
  return (
    <div className="scrim wedit__scrim" onKeyDown={(e) => { if (e.key === 'Escape') onClose() }} onClick={(e) => { if (e.target === e.currentTarget) onClose() }}>
      <form className="redit" role="dialog" aria-modal="true" aria-labelledby="gedit-title" onSubmit={(e) => { e.preventDefault(); void save() }}>
        <h2 id="gedit-title">{recheck ? tr('remote.groupRecheckTitle') : group ? tr('remote.groupEditTitle') : tr('remote.groupAddTitle')}</h2>
        <p className="redit__note">{recheck ? tr('remote.recheckBody') : tr('remote.groupNote')}</p>
        <label className="redit__f"><span>{tr('remote.fName')}</span>
          <input value={name} disabled={recheck} maxLength={NAME_MAX} required autoFocus={!recheck} onChange={(e) => setName(e.target.value)} />{(nameBad || (!recheck && /[\u0000-\u001f\u007f\u061c\u200e\u200f\u202a-\u202e\u2066-\u2069]/.test(name))) && <p className="redit__err" role="alert">{tr('remote.errNameChar')}</p>}</label>
        <label className="redit__f"><span>{tr('remote.fDir')}</span>
          <input className="mono" value={dir} disabled={recheck} autoCapitalize="off" autoCorrect="off" spellCheck={false} onChange={(e) => setDir(e.target.value)} /></label>
        <label className="redit__f"><span>{tr('remote.fCmd')}</span>
          <textarea rows={2} value={cmd} disabled={recheck} autoCapitalize="off" autoCorrect="off" spellCheck={false} onChange={(e) => setCmd(e.target.value.slice(0, CMD_MAX * 2))} /></label>
        <div className="redit__f"><span id="gedit-agent">{tr('remote.fAgent')}</span>
          <div className="seg" role="radiogroup" aria-labelledby="gedit-agent">
            {AGENTS.map((a) => <button key={a || 'none'} type="button" role="radio" aria-checked={agent === a} disabled={recheck} className={`seg__opt${agent === a ? ' seg__opt--on' : ''}`} onClick={() => setAgent(a)}>{a ? agentName(a) : tr('remote.groupNoAgent')}</button>)}
          </div>
        </div>
        {err && <p className="redit__err" role="alert">{err}</p>}
        <div className="redit__foot">
          <button type="button" className="btn btn--ghost btn--sm" onClick={onClose}>{tr('remote.cancel')}</button>
          <button type="submit" className="btn btn--primary btn--sm" disabled={busy}>{recheck ? tr('remote.confirmSave') : tr('remote.save')}</button>
        </div>
      </form>
    </div>
  )
}
