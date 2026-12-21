// ② 원격지 등록·고치기 창(DESIGN 「② 등록·고치기 창」, Mac 화면만, 520px).
// recheck(서명이 맞지 않는 항목): 값을 고칠 수 없게 보이고 [확인하고 저장] = POST confirm(화면에 보인 값 그대로 다시 서명).
// authorized_keys 줄은 제한 옵션째로만 복사한다(옵션 없이 복사하는 단추는 두지 않는다).
import { hostName } from '../model'
import { RTC, sessionFetch } from '../live'
import { useEffect, useRef, useState } from 'react'
import { Copy } from 'lucide-react'
import { ApiError } from '../rtcLink'
import { t as tr, type Key } from '../i18n/core'
import { remoteApi, type AgentKeys, type Remote, type RemoteAgent, type RemoteAuth, type RemoteGroup, type SshKey, type JumpLine } from './api'
import { TINTS, isTint } from '../marks'
import { REMOTE_COLORS, CMD_MAX, NAME_MAX, addrChanged, copyName, draftError, fieldOfCode, jumpChoices, jumpLineState, jumpAckKeys, keyComment, agentOptsCopy, jumpUsers, remoteHex, showBidi, type DraftErr } from './rules'
import { agentName } from './text'
import './remote.css'

const AGENTS: RemoteAgent[] = ['shell', 'claude', 'codex']
const AUTHS: RemoteAuth[] = ['railpunch', 'agent', 'both', 'se']
const ERR_KEY: Record<DraftErr, Key> = { name: 'remote.errName', nameChar: 'remote.errNameChar', host: 'remote.errHost', port: 'remote.errPort', user: 'remote.errUser', dir: 'remote.errDir', cmd: 'remote.errCmd', tags: 'remote.errTags' }

/** 복사 단추: 복사 뒤 2초 「복사했습니다」 */
export function CopyBox({ text, label }: { text: string; label: string }) {
  const [done, setDone] = useState(false)
  const copy = () => { void navigator.clipboard?.writeText(text).then(() => { setDone(true); window.setTimeout(() => setDone(false), 2000) }, () => {}) }
  return (
    <div className="redit__box">
      <code aria-label={label}>{text}</code>
      <button type="button" className="btn btn--ghost btn--sm" onClick={copy}><Copy size={14} aria-hidden /> {done ? tr('remote.copied') : tr('remote.copy')}</button>
    </div>
  )
}

/** ① 이 원격지를 다른 원격지가 거쳐 갈 때: 바로 붙는 줄 대신 점프용 줄(permitopen 대상만 이어 줌) + [넣었습니다].
 *  더는 점프가 아니면(gone) 바로 붙는 줄로 되돌리기 안내 + [바꿨습니다](ack sum "") */
export function JumpLineBox({ liveToken, j, auth, direct, onAcked }: { liveToken: string; j: JumpLine; auth: RemoteAuth; direct?: string; onAcked: (gone: boolean) => void }) {
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const state = jumpLineState(j)
  const gone = state === 'gone'
  const line = auth === 'se' ? j.seLine : auth === 'agent' ? undefined : j.line
  // 옛 줄 지우기(DESIGN ②): 상자 줄 끝의 실제 주석을 떼어 Mono로. 주석 값 뒤에 바뀌는 글이 붙지 않게 문장을 둘로 나눈다
  const comment = keyComment(line)
  const oldLine = tr('remote.jumpOldLine', { comment: '\u0000' }).split('\u0000') as [string, string]
  const noSe = auth === 'se' && !j.seLine // Mac에 Touch ID 키가 없으면 줄이 없다(감사 nit): 넣을 것이 없으니 단추를 끈다
  const ack = async () => {
    setBusy(true); setErr('')
    try { await remoteApi.jumpAck(liveToken, j.id, gone ? '' : j.sum ?? ''); onAcked(gone) } catch (e) {
      const code = e instanceof ApiError ? e.reason : undefined
      setErr(code === 'jumpline-changed' ? tr('remote.jumpChangedErr') : (e as Error).message)
      if (code === 'jumpline-changed') onAcked(false) // 새 줄을 다시 읽는다
    } finally { setBusy(false) }
  }
  if (state === 'allRecheck') return <div className="redit__jump"><p className="redit__warn">{tr('remote.jumpAllRecheck', { n: j.recheck ?? 0 })}</p></div>
  if (gone) return (
    <div className="redit__jump">
      <p className="redit__warn">{auth === 'agent' ? tr('remote.lineBackAgent') : tr('remote.lineBackNote')}</p>
      {auth !== 'agent' && direct && <CopyBox text={direct} label={tr('remote.authKeysLine')} />}
      <button type="button" className="shelp__link redit__ack" disabled={busy} onClick={() => void ack()}>{tr(jumpAckKeys(auth, true).btn)}</button>
      {err && <p className="redit__err" role="alert">{err}</p>}
    </div>
  )
  return (
    <div className="redit__jump">
      <p className="redit__note">{tr('remote.jumpNote')}</p>
      {j.permit.length > 0 && <ul className="redit__permit mono" aria-label={tr('remote.jumpPermit')}>{j.permit.map((x) => <li key={x}>{x}</li>)}</ul>}
      {!!j.recheck && <p className="redit__warn">{tr('remote.jumpRecheck', { n: j.recheck })}</p>}
      {(auth === 'agent' || auth === 'both') && j.opts && (
        <>
          <p className="redit__note">{tr('remote.jumpAgent')}</p>
          <CopyBox text={agentOptsCopy(j.opts)} label={tr('remote.jumpAgent')} />{/* 끝 빈칸까지 복사: 키 줄 앞에 붙이면 바로 「ssh-ed25519 …」가 이어진다(감사) */}
          {auth === 'agent' && <p className="redit__note">{tr('remote.jumpListenNote')}</p>}
        </>
      )}
      {line && <><CopyBox text={line} label={tr('remote.authKeysLine')} />{comment && <p className="redit__warn">{oldLine[0]}<code className="mono">{comment}</code>{oldLine[1]}</p>}<p className="redit__note">{tr('remote.jumpListenNote')}</p></>}
      {noSe && <p className="redit__warn">{tr('remote.seNone')}</p>}
      {state ? <button type="button" className="shelp__link redit__ack" disabled={busy || !j.sum || noSe} onClick={() => void ack()}>{tr('remote.jumpAck')}</button>
        : <p className="redit__note">{tr('remote.jumpAcked')}</p>}
      {err && <p className="redit__err" role="alert">{err}</p>}
    </div>
  )
}

export function RemoteEdit({ liveToken, remote, copyOf, recheck = false, all = [], groups = [], onClose, onSaved }: {
  liveToken: string
  remote?: Remote
  /** 「복제」(③): 이 원격지 값으로 채운 새 원격지 창. 이름은 「<이름> 사본」, [저장]해야 생기고 서버 키는 옮기지 않는다 */
  copyOf?: Remote
  /** 거쳐 갈 원격지 고르기·그룹 고르기에 쓰는 전체 목록 */
  all?: Remote[]
  groups?: RemoteGroup[]
  recheck?: boolean
  onClose: () => void
  onSaved: (r: Remote, reapprove: boolean) => void
}) {
  const src = remote ?? copyOf // 채울 값: 고치기면 그 원격지, 복제면 원본(새로 만든다)
  const [name, setName] = useState(remote?.name ?? (copyOf ? copyName(copyOf.name, (n) => tr('remote.copyName', { name: n })) : ''))
  const [host, setHost] = useState(src?.host ?? '')
  const [port, setPort] = useState(src ? String(src.port) : '22')
  const [user, setUser] = useState(src?.user ?? '')
  const [color, setColor] = useState<string>(src?.color || REMOTE_COLORS[0])
  const [tint, setTint] = useState<string>(isTint(src?.tint) ? src!.tint! : '')
  const [tags, setTags] = useState((src?.tags ?? []).join(', '))
  const [dir, setDir] = useState(src?.dir ?? '')
  const [cmd, setCmd] = useState(src?.cmd ?? '')
  // "" = 그룹에서 물려받음(그룹이 없으면 셸). 새 원격지는 셸
  const [agent, setAgent] = useState<RemoteAgent | ''>(src ? ((AGENTS as string[]).includes(src.agent) ? src.agent as RemoteAgent : '') : 'shell')
  const [jump, setJump] = useState(src?.jump ?? '')
  const [group, setGroup] = useState(src?.group ?? '')
  const [auth, setAuth] = useState<RemoteAuth>(() => {
    if (src?.auth?.startsWith('file:') || (!src && hostName())) return 'file'
    return (AUTHS as string[]).includes(src?.auth ?? '') ? src!.auth as RemoteAuth : 'railpunch'
  })
  const keyFile = useRef<HTMLInputElement>(null)
  const password = useRef<HTMLInputElement>(null)
  const localKeys = liveToken !== RTC && ['localhost', '127.0.0.1', '[::1]'].includes(location.hostname)
  const [locked, setLocked] = useState(false)
  const [key, setKey] = useState<SshKey | null>(null)
  const [keyErr, setKeyErr] = useState('')
  const [agentKeys, setAgentKeys] = useState<AgentKeys | null>(null)
  const [field, setField] = useState<DraftErr | null>(null)
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    let stop = false
    remoteApi.key(liveToken).then((k) => { if (!stop) setKey(k) }, (e) => { if (!stop) setKeyErr((e as Error).message) })
    remoteApi.agentKeys(liveToken).then((k) => { if (!stop) setAgentKeys(k) }, () => { if (!stop) setAgentKeys({ sock: false, keys: [] }) })
    return () => { stop = true }
  }, [liveToken])

  const [backDone, setBackDone] = useState<Key | null>(null) // 되돌리기 확인 뒤 글(ssh-agent면 「지웠다고 표시했습니다」)
  const reloadKey = () => { remoteApi.key(liveToken).then(setKey, () => {}) }
  // 저장된 인증 방식 그대로일 때만 점프용 줄(서버 줄은 저장 값으로 만든다)
  const jl0 = remote && auth === remote.auth ? key?.jumps?.find((x) => x.id === remote.id) : undefined
  const jl = jl0 && jl0.verified !== false ? jl0 : undefined // 서명이 깨지면 줄이 없다: 보통 상자 + 「바뀐 원격지」 흐름
  const tagList = tags.split(',').map((x) => x.trim()).filter(Boolean)
  const moved = !!remote && addrChanged(remote, host, port)
  const keyRequest = async (data: { key: string; pass: string } | { lock: string }) => {
    if (!localKeys) throw new Error(tr('remote.fileLocal'))
    // Never use macPath, RTC or the relay for key material.
    const res = await sessionFetch('/api/ssh/file-key', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(data), cache: 'no-store' })
    const result = await res.json().catch(() => ({}))
    if (!res.ok) {
      const why = result.reason ?? result.code
      throw new Error(tr(why === 'file-locked' || why === 'file-password' ? 'remote.filePasswordError' : 'remote.fileInvalid'))
    }
    return result.auth as RemoteAuth
  }
  const unlock = async (): Promise<RemoteAuth> => {
    if (jump || !localKeys) throw new Error(tr('remote.fileLocal'))
    const file = keyFile.current?.files?.[0]
    if (!file && remote?.auth.startsWith('file:') && !password.current?.value) return remote.auth as RemoteAuth
    if (!file || file.size > 131072) throw new Error(tr('remote.fileInvalid'))
    try {
      const key = await file.text().catch(() => { throw new Error(tr('remote.fileRead')) })
      return await keyRequest({ key, pass: password.current?.value ?? '' })
    } finally { if (password.current) password.current.value = '' }
  }
  const save = async () => {
    setErr('')
    if (recheck && remote) {
      setBusy(true)
      try { const r = await remoteApi.confirm(liveToken, remote.id, remote); onSaved(r.remote, true) } catch (e) {
        const code = e instanceof ApiError ? e.reason : undefined
        setErr(code === 'remote-changed' ? tr('remote.errChanged') : (e as Error).message)
      } finally { setBusy(false) }
      return
    }
    const bad = draftError({ name, host, port, user, dir, cmd, tags: tagList })
    setField(bad)
    if (bad) return
    const body = { name: name.trim(), host: host.trim(), port: port.trim() === '' ? 22 : Number(port), user: user.trim(), color, tint, tags: tagList, dir, cmd, agent, auth, jump, group }
    setBusy(true)
    try {
      if (auth === 'file') body.auth = await unlock()
      if (remote) { const r = await remoteApi.edit(liveToken, remote.id, body); onSaved(r.remote, !!r.hostKeyReapprove) } else { const r = await remoteApi.add(liveToken, body); onSaved(r, false) }
    } catch (e) {
      const code = e instanceof ApiError ? e.reason : undefined
      const f = fieldOfCode(code)
      if (f) setField(f)
      else setErr(code === 'remotes-key' ? tr('remote.errKeychain') : code === 'remote-recheck' ? tr('remote.errRecheck') : code === 'remote-jump' ? tr('remote.errJump') : (e as Error).message)
    } finally { setBusy(false) }
  }
  const grp = groups.find((g) => g.id === group)
  const gHint = (v?: string) => (grp && v ? tr('remote.fromGroup', { v }) : undefined) // 빈 칸이면 그룹 값을 물려받는다(자리 글)
  const jumps = jumpChoices(all, remote?.id).filter((r) => r.id === jump || !r.auth?.startsWith('file:'))
  const users = remote ? jumpUsers(all, remote.id) : []
  const jr = all.find((r) => r.id === jump)
  const fe = (f: DraftErr) => field === f ? <p className="redit__err" role="alert">{tr(ERR_KEY[f])}</p> : null
  const ro = recheck

  return (
    <div className="scrim wedit__scrim" onKeyDown={(e) => { if (e.key === 'Escape') onClose() }} onClick={(e) => { if (e.target === e.currentTarget) onClose() }}>
      <form className="redit" role="dialog" aria-modal="true" aria-labelledby="redit-title" onSubmit={(e) => { e.preventDefault(); void save() }}>
        <h2 id="redit-title">{recheck ? tr('remote.recheckTitle') : remote ? tr('remote.editTitle') : tr('remote.addTitle')}</h2>
        {recheck && <p className="redit__warn">{tr('remote.recheckBody')}</p>}
        <label className="redit__f"><span>{tr('remote.fName')}</span>
          <input value={name} disabled={ro} maxLength={NAME_MAX} required autoFocus={!ro} onChange={(e) => setName(e.target.value)} />{fe('name')}{field === 'nameChar' || (field !== 'name' && /[\u0000-\u001f\u007f\u061c\u200e\u200f\u202a-\u202e\u2066-\u2069]/.test(name)) ? <p className="redit__err" role="alert">{tr('remote.errNameChar')}</p> : null}</label>
        <div className="redit__pair">
          <label className="redit__f"><span>{tr('remote.fHost')}</span>
            <input className="mono" value={host} disabled={ro} autoCapitalize="off" autoCorrect="off" spellCheck={false} placeholder="example.com" onChange={(e) => setHost(e.target.value)} />{fe('host')}</label>
          <label className="redit__f"><span>{tr('remote.fPort')}</span>
            <input className="mono" value={port} disabled={ro} inputMode="numeric" onChange={(e) => setPort(e.target.value.replace(/\D/g, '').slice(0, 5))} />{fe('port')}</label>
        </div>
        {moved && !ro && <p className="redit__warn">{tr('remote.movedNote')}</p>}
        <label className="redit__f"><span>{tr('remote.fUser')}</span>
          <input className="mono" value={user} disabled={ro} autoCapitalize="off" autoCorrect="off" spellCheck={false} onChange={(e) => setUser(e.target.value)} />{fe('user')}</label>
        {/* 거쳐 갈 원격지(ProxyJump, 깊이 1): 바로 붙는 다른 원격지만. 다른 원격지가 이 원격지를 거쳐 가면 고를 수 없다 */}
        <label className="redit__f"><span>{tr('remote.fJump')}</span>
          {users.length > 0 ? <p className="redit__note">{tr('remote.jumpUsed', { names: users.map((u) => u.name).join(', ') })}</p> : (
            <select value={jump} disabled={ro} onChange={(e) => setJump(e.target.value)}>
              <option value="">{tr('remote.jumpNone')}</option>
              {jr && !jumps.some((x) => x.id === jr.id) && <option value={jr.id}>{showBidi(jr.name)}</option>}
              {jumps.map((r) => <option key={r.id} value={r.id}>{showBidi(r.name)}</option>)}
            </select>
          )}
        </label>
        {jr && <p className="redit__path">{tr('remote.pathLine', { jump: showBidi(jr.name), name: showBidi(name.trim()) || tr('remote.thisRemote') })}</p>}
        {jr && jump !== (remote?.jump ?? '') && <p className="redit__note">{tr('remote.jumpWillChange', { name: showBidi(jr.name) })}</p>}{/* 거쳐 갈 곳을 새로 고르거나 바꾸면 그 점프의 줄이 바뀐다(R-58) */}
        {groups.length > 0 && (
          <label className="redit__f"><span>{tr('remote.fGroup')}</span>
            <select value={group} disabled={ro} onChange={(e) => setGroup(e.target.value)}>
              <option value="">{tr('remote.groupNone')}</option>
              {groups.map((g) => <option key={g.id} value={g.id}>{showBidi(g.name)}</option>)}
            </select>
          </label>
        )}
        <div className="redit__f"><span id="redit-color">{tr('remote.fColor')}</span>
          <div className="redit__colors" role="radiogroup" aria-labelledby="redit-color">
            {REMOTE_COLORS.map((c) => <button key={c} type="button" role="radio" aria-checked={color === c} aria-label={tr(`remote.color_${c}` as Key)} disabled={ro} className="redit__color" style={{ background: remoteHex(c) }} onClick={() => setColor(c)} />)}
          </div>
        </div>
        {/* 종이 색(③): 이 원격지에서 연 세션 티켓 본문 바탕. 프로젝트 종이 색과 같은 다섯 + 없음(모양은 프로젝트 창 pstyle 그대로) */}
        <div className="redit__f"><span id="redit-tint">{tr('marks.tintRow')}</span>
          <div className="pstyle__swatches pstyle__tints" role="radiogroup" aria-labelledby="redit-tint">
            {['', ...TINTS].map((k) => {
              const nm = k ? tr(`marks.tint_${k as (typeof TINTS)[number]}`) : tr('marks.none')
              return <button key={k || 'none'} type="button" role="radio" aria-checked={tint === k} disabled={ro} className={`pstyle__tint${k ? '' : ' pstyle__tint--none'}${tint === k ? ' pstyle__tint--on' : ''}`}
                style={k ? { background: `var(--tint-${k})` } : undefined} onClick={() => setTint(k)} title={tr('marks.tintAria', { name: nm })} aria-label={tr('marks.tintAria', { name: nm })} />
            })}
          </div>
        </div>
        <label className="redit__f"><span>{tr('remote.fTags')}</span>
          <input value={tags} disabled={ro} placeholder={tr('remote.tagsHint')} onChange={(e) => setTags(e.target.value)} />{fe('tags')}</label>
        <label className="redit__f"><span>{tr('remote.fDir')}</span>
          <input className="mono" value={dir} disabled={ro} placeholder={gHint(grp?.dir) ?? '~'} autoCapitalize="off" autoCorrect="off" spellCheck={false} onChange={(e) => setDir(e.target.value)} />{fe('dir')}</label>
        <label className="redit__f"><span>{tr('remote.fCmd')}</span>
          <textarea rows={3} value={cmd} disabled={ro} placeholder={gHint(grp?.cmd) ?? 'tmux new -A -s rp'} autoCapitalize="off" autoCorrect="off" spellCheck={false} onChange={(e) => setCmd(e.target.value.slice(0, CMD_MAX * 2))} />{fe('cmd')}</label>
        <div className="redit__f"><span id="redit-agent">{tr('remote.fAgent')}</span>
          <div className="seg" role="radiogroup" aria-labelledby="redit-agent">
            {grp && <button type="button" role="radio" aria-checked={agent === ''} disabled={ro} className={`seg__opt${agent === '' ? ' seg__opt--on' : ''}`} onClick={() => setAgent('')}>{tr('remote.fromGroup', { v: agentName(grp.agent || 'shell') })}</button>}
            {AGENTS.map((a) => <button key={a} type="button" role="radio" aria-checked={agent === a} disabled={ro} className={`seg__opt${agent === a ? ' seg__opt--on' : ''}`} onClick={() => setAgent(a)}>{agentName(a)}</button>)}
          </div>
        </div>
        <label className="redit__f"><span>{tr('remote.fKey')}</span>
          <select value={auth} disabled={ro} onChange={(e) => setAuth(e.target.value as RemoteAuth)}>
            <option value="railpunch">{tr('remote.authRailpunch')}</option>
            <option value="file">{tr('remote.fileAuth')}</option>
            <option value="agent">{tr('remote.authAgent')}</option>
            <option value="both">{tr('remote.authBoth')}</option>
            {(key?.se?.available || auth === 'se') && <option value="se">{tr('remote.authSe')}</option>}
          </select>
        </label>
        {auth === 'file' && <div className="redit__keys">
          <p className="redit__note">{hostName() && <strong>{hostName()} · </strong>}{tr('remote.fileNote')}</p>
          {src?.auth.startsWith('file:') && <code style={{ overflowWrap: 'anywhere' }}>{src.auth.slice(5)}</code>}
          {!ro && (localKeys && !jump ? <>
            <label className="redit__f"><span>{tr('remote.fileAuth')}</span><input ref={keyFile} type="file" disabled={busy} /></label>
            <label className="redit__f"><span>{tr('remote.filePass')}</span><input ref={password} type="password" autoComplete="off" disabled={busy} /></label>
            {remote?.auth.startsWith('file:') && <button type="button" disabled={busy || locked} onClick={async () => {
              setBusy(true)
              try { await keyRequest({ lock: remote.auth }); setLocked(true) } catch { setErr(tr('remote.fileRead')) } finally { setBusy(false) }
            }}>{tr(locked ? 'remote.fileLocked' : 'remote.fileLock')}</button>}
          </> : <p className="redit__warn">{tr('remote.fileLocal')}</p>)}
        </div>}
        {auth === 'se' && !jl && (
          <>
            <p className="redit__note">{tr('remote.seNote')}</p>
            {key?.se?.line ? <CopyBox text={key.se.line} label={tr('remote.authKeysLine')} /> : <p className="redit__warn">{tr('remote.seNone')}</p>}
          </>
        )}
        {(auth === 'agent' || auth === 'both') && agentKeys && (
          !agentKeys.sock || agentKeys.keys.length === 0 ? (
            <>
              <p className="redit__warn">{agentKeys.sock ? tr('remote.agentNoKeys') : tr('remote.agentNone')}</p>
              <CopyBox text="ssh-add --apple-use-keychain ~/.ssh/id_ed25519" label={tr('remote.agentCmd')} />
            </>
          ) : (
            <>
              <p className="redit__note">{tr('remote.agentMustBeThere')}</p>
              <ul className="redit__keys">{agentKeys.keys.map((k) => <li key={k.fp}>{k.comment || k.type} · {k.fp.replace(/^SHA256:/, 'SHA256:').slice(0, 15)}…</li>)}</ul>
            </>
          )
        )}
        {jl && auth !== 'file' ? <JumpLineBox liveToken={liveToken} j={jl} auth={jl.auth as RemoteAuth} direct={jl.auth === 'se' ? key?.se?.line : key?.line} onAcked={(gone) => { if (gone) setBackDone(jumpAckKeys(jl.auth, true).done); reloadKey() }} /> : (
          <>{backDone && <p className="redit__note">{tr(backDone)}</p>}{/* 되돌리기 확인 뒤 서버 기록이 지워져 보통 상자로 돌아온다 */}</>
        )}
        {!jl && (auth === 'railpunch' || auth === 'both') && (
          <>
            <p className="redit__note">{tr('remote.authKeysNote')}</p>
            {key ? <CopyBox text={key.line} label={tr('remote.authKeysLine')} /> : keyErr ? <p className="redit__err">{keyErr}</p> : <p className="redit__note">…</p>}
          </>
        )}
        {err && <p className="redit__err" role="alert">{err}</p>}
        <div className="redit__foot">
          <button type="button" className="btn btn--ghost btn--sm" onClick={onClose}>{tr('remote.cancel')}</button>
          <button type="submit" className="btn btn--primary btn--sm" disabled={busy}>{recheck ? tr('remote.confirmSave') : tr('remote.save')}</button>
        </div>
      </form>
    </div>
  )
}
