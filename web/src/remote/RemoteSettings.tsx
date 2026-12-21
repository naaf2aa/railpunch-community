// ① 설정 「원격지」 칸(DESIGN 「① 원격지 목록」, Mac 화면만). 더하기·가져오기·고치기·지우기·[접속]·서버 키 확인.
// 목록은 3초마다(보일 때만) 다시 읽는다. 서버 키 대기는 App의 HostKeyWatch가 창을 띄우고, 여기서는 줄의 상태 글을 누르면 연다.
import { useCallback, useEffect, useState } from 'react'
import { MoreHorizontal } from 'lucide-react'
import { ActionMenu } from '../ActionMenu'
import { t as tr } from '../i18n/core'
import { agentName, agoText, failTip } from './text'
import { ApiError } from '../rtcLink'
import { remoteApi, type HostKeyPending, type Remote, type RemoteGroup, type RemoteList, type JumpLine } from './api'
import { addrText, byGroup, jumpPath, pendingFor, remoteStatus, hkRemotes, showBidi, remoteDotKind, rowJump, lastOkAt } from './rules'
import { GroupEdit } from './GroupEdit'
import { openAllToast } from './groupOpen'
import { RemoteDot } from './RemoteDot'
import { RemoteEdit } from './RemoteEdit'
import { SshImport } from './SshImport'
import { HostKeyDialog } from './HostKeyDialog'
import { openRemote, remotesChanged } from './useRemoteOpen'
import { isMenuKey, remoteMenu } from './remoteMenu'
import './remote.css'

/** 사이드바 원격지 메뉴에서 넘어온 일(③): 이 화면을 열고 그 원격지의 고치기·복제·지우기 창을 띄운다 */
export type RemoteAct = { kind: 'edit' | 'copy' | 'remove'; id: string }

export function RemoteSettings({ liveToken, toast, onNewReq, filtered, onFilter, act, onActDone, tabbed, jumps: jumpsIn }: {
  liveToken: string
  toast?: (msg: string) => void
  /** 메뉴 「새 요청…」: 요청 창을 「원격지」 탭으로, 이 원격지를 골라 둔다 */
  onNewReq?: (id: string) => void
  /** 사이드바 거르기에 걸린 원격지 id(「거르기 풀기」로 보인다) */
  filtered?: string | null
  onFilter?: (id: string) => void
  act?: RemoteAct | null
  onActDone?: () => void
  /** 「원격지」 탭 안: 칸 머리가 탭 이름과 같아 화면에서 뺀다(읽기 이름은 남김) */
  tabbed?: boolean
  /** 점프용 줄 상태를 원격지 화면이 읽어 넘긴다(탭 점도 같은 값을 써서 요청이 늘지 않게). 없으면 여기서 읽는다 */
  jumps?: JumpLine[]
}) {
  const [data, setData] = useState<RemoteList | null>(null)
  const [ownJumps, setJumps] = useState<JumpLine[]>([])
  const jumps = jumpsIn ?? ownJumps
  const ownKey = !jumpsIn
  const [pending, setPending] = useState<HostKeyPending[]>([])
  const [edit, setEdit] = useState<{ r?: Remote; recheck?: boolean; copy?: Remote } | null>(null)
  const [imp, setImp] = useState(false)
  const [hk, setHk] = useState<{ p: HostKeyPending; r: Remote } | null>(null)
  const [del, setDel] = useState<Remote | null>(null)
  const [menu, setMenu] = useState<{ r: Remote; x: number; y: number; right?: boolean } | null>(null)
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const [gEdit, setGEdit] = useState<{ g?: RemoteGroup } | null>(null)
  const [gMenu, setGMenu] = useState<{ g: RemoteGroup; x: number; y: number } | null>(null)
  const [gDel, setGDel] = useState<RemoteGroup | null>(null)
  const [allAsk, setAllAsk] = useState<RemoteGroup | null>(null)
  const load = useCallback(() => {
    remoteApi.list(liveToken).then((d) => setData({ ...d, remotes: d.remotes ?? [] }), () => {})
    if (ownKey) remoteApi.key(liveToken).then((k) => setJumps(k.jumps ?? []), () => {}) // 점프용 줄 상태(①)
    remoteApi.hostKeys(liveToken).then((h) => setPending(h.pending ?? []), () => {})
  }, [liveToken, ownKey])
  useEffect(() => {
    load()
    const id = window.setInterval(() => { if (document.visibilityState === 'visible') load() }, 3000)
    return () => clearInterval(id)
  }, [load])
  const done = () => { load(); remotesChanged() }
  const remove = async (r: Remote) => {
    setBusy(true); setErr('')
    try { const out = await remoteApi.remove(liveToken, r.id); setDel(null); done(); if (out?.hostKeyShared) toast?.(tr('remote.removeKeptKey')) } catch (e) { // 서버 키를 남겼을 때만 알림
      // 다른 원격지가 거쳐 가는 원격지는 지울 수 없다(409 remote-in-use, usedBy = 쓰는 원격지 이름)
      const used = e instanceof ApiError && e.reason === 'remote-in-use' ? ((e.data?.usedBy as string[] | undefined) ?? []) : null
      setErr(used ? tr('remote.inUse', { names: used.join(', ') }) : (e as Error).message)
    } finally { setBusy(false) }
  }
  const removeGroup = async (g: RemoteGroup) => {
    setBusy(true); setErr('')
    try { await remoteApi.groupRemove(liveToken, g.id); setGDel(null); done() } catch (e) {
      setErr(e instanceof ApiError && e.reason === 'remote-recheck' ? tr('remote.groupRemoveRecheck') : (e as Error).message)
    } finally { setBusy(false) }
  }
  // [모두 접속](Mac 화면): 결과는 토스트 한 줄(DESIGN ⑧). 세션은 목록에 생긴다
  const openAll = async (g: RemoteGroup) => {
    setAllAsk(null); setErr('')
    try { const r = await remoteApi.groupOpen(liveToken, g.id); done(); toast?.(openAllToast(r.results)) } catch (e) {
      const code = e instanceof ApiError ? e.reason : undefined
      setErr(code === 'group-too-big' ? tr('remote.groupTooBig') : code === 'group-empty' ? tr('remote.groupEmpty') : (e as Error).message)
    }
  }
  const list = data?.remotes ?? []
  const groups = data?.groups ?? []
  // 「새로 접속」: [접속]과 같은 동작. 서버 키 확인 필요면 ③ 확인 창을 먼저 연다(상태 글을 누를 때와 같음, DESIGN ③)
  const connect = (r: Remote) => { const p = remoteStatus(r) === 'hostkey' ? pendingFor(pending, r.id) : undefined; if (p) setHk({ p, r }); else openRemote(r.id) }
  const editOf = (r: Remote) => setEdit(r.verified === false ? { r, recheck: true } : { r })
  // 사이드바에서 넘어온 일: 목록을 읽은 뒤 한 번만(그리는 중에 받아 둔 일과 비교, 받은 뒤 부모가 지운다)
  const [gotAct, setGotAct] = useState<RemoteAct | null>(null)
  if (act && data && act !== gotAct) {
    setGotAct(act)
    const r = data.remotes.find((x) => x.id === act.id)
    if (r) { if (act.kind === 'copy') { if (r.verified !== false) setEdit({ copy: r }) } else if (act.kind === 'remove') setDel(r); else setEdit(r.verified === false ? { r, recheck: true } : { r }) }
  }
  useEffect(() => { if (gotAct) onActDone?.() }, [gotAct, onActDone])
  const menuAt = (r: Remote, el: HTMLElement) => { const b = el.getBoundingClientRect(); setMenu({ r, x: b.right, y: b.bottom + 4, right: true }) }
  const rowOf = (r: Remote) => {
        const st = remoteStatus(r)
        const p = pendingFor(pending, r.id)
        const jl = rowJump(st, jumps.find((x) => x.id === r.id)) // 차례: 바뀐 원격지 > 서버 키 > 점프용 줄 > 보통(탭 점 remotesTodo와 같은 판정)
        const stText = st === 'recheck' ? tr('remote.stRecheck') : st === 'hostkey' ? tr('remote.stHostKey') : jl === 'gone' ? tr('remote.stLineBack') : jl === 'changed' ? tr('remote.stJumpChanged') : jl === 'pending' ? tr('remote.stJumpPending') : st === 'fail' ? tr('remote.stFail') : st === 'used' ? tr('remote.stUsed', { v: agoText(lastOkAt(r)) }) : tr('remote.stNever')
        const dot = remoteDotKind(st, jl)
        const onSt = st === 'recheck' ? () => setEdit({ r, recheck: true }) : st === 'hostkey' ? () => { if (p) setHk({ p, r }); else openRemote(r.id) } : jl ? () => setEdit({ r }) : undefined
        return (
          <div key={r.id} className="rlist__row"
            onContextMenu={(e) => { e.preventDefault(); setMenu({ r, x: e.clientX, y: e.clientY }) }}
            onKeyDown={(e) => { if (isMenuKey(e)) { e.preventDefault(); menuAt(r, e.currentTarget) } }}>
            <RemoteDot color={r.color} />
            <div className="rlist__main">
              <span className="rlist__name">{showBidi(r.name)}</span>
              <span className="rlist__addr">{addrText(r)}{r.jump && <> · {tr('remote.via', { name: jumpPath(list, r)[0] })}</>}</span>
            </div>
            {!!r.tags?.length && <span className="rlist__tags">{r.tags.map((t) => <span key={t} className="tk__tag">{t}</span>)}</span>}
            {/* 상태 점(DESIGN 「원격지 상태 점」): 할 일이면 stamp 점 + 지금 글(누르면 그 일로), 마지막 접속 실패면 빈 stamp 고리 + 글(누르는 곳 아님, 툴팁 「<갈래> · 시각」), 아니면 점만(글은 툴팁·화면 읽기 이름) */}
            {dot === 'todo' && onSt ? <span className="rlist__st rlist__st--todo"><span className="rstat rstat--todo" aria-hidden />
                <button type="button" className="rlist__st rlist__st--warn" title={st === 'hostkey' && !p ? tr('remote.stHostKeyTip') : undefined} onClick={onSt}>{stText}</button></span>
              : dot === 'fail' ? <span className="rlist__st rlist__st--todo"><span className="rstat rstat--fail" aria-hidden />
                <span className="rlist__st rlist__st--warn" title={failTip(r)}>{stText}<span className="sr"> · {failTip(r)}</span></span></span>
              : <span className={`rstat rstat--${dot}`} role="img" aria-label={stText} title={stText} />}
            <button type="button" className="btn btn--ghost btn--sm" disabled={st === 'recheck' || data?.sshReady === false} title={data?.sshReady === false ? tr('remote.sshUnavailable') : undefined} onClick={() => openRemote(r.id)}>{tr('remote.connect')}</button>
            <button type="button" className="btn btn--ghost btn--sm btn--icon rlist__more" aria-label={tr('remote.menu', { name: showBidi(r.name) })} aria-haspopup="menu"
              onClick={(e) => menuAt(r, e.currentTarget)}>
              <MoreHorizontal size={16} aria-hidden />
            </button>
          </div>
        )
      }
  return (
    <section className="set" aria-labelledby="set-remotes">
      <div className="rlist__head">
        <h2 className={`set__head${tabbed ? ' sr' : ''}`} id="set-remotes">{tr('remote.title')}</h2>
        <div className="rlist__acts">
          <button type="button" className="shelp__link" onClick={() => setImp(true)}>{tr('remote.importOpen')}</button>
          <button type="button" className="shelp__link" onClick={() => setGEdit({})}>{tr('remote.groupAdd')}</button>
          <button type="button" className="btn btn--primary btn--sm" onClick={() => setEdit({})}>{tr('remote.add')}</button>
        </div>
      </div>
      <p className="set__note">{tr('remote.intro')}</p>
      {data && !data.keyOK && <p className="life__err">{tr('remote.errKeychain')}</p>}
      {data && list.length === 0 && (
        <div className="rlist__empty">{/* 빈 상태(③): 글 아래에 [가져오기] 주 단추를 먼저(손으로 쓰는 것보다 쉽다), 옆에 [원격지 추가] ghost */}
          <p>{tr('remote.empty')}</p>
          <div className="rlist__emptyActs">
            <button type="button" className="btn btn--primary btn--sm" onClick={() => setImp(true)}>{tr('remote.importOpen')}</button>
            <button type="button" className="btn btn--ghost btn--sm" onClick={() => setEdit({})}>{tr('remote.add')}</button>
          </div>
        </div>
      )}
      {byGroup(list, groups).map(({ g, items }) => (
        <div key={g?.id ?? '-'} className="rlist__grp" role="group" aria-label={g ? showBidi(g.name) : tr('remote.groupNone')}>
          {groups.length > 0 && (
            <div className="rlist__ghead">
              <span className="rlist__gname">{g ? showBidi(g.name) : tr('remote.groupNone')}</span>
              {g && <span className="rlist__gmeta">{[g.dir, g.cmd, g.agent && agentName(g.agent)].filter(Boolean).join(' · ')}</span>}
              {g?.verified === false && <button type="button" className="rlist__st rlist__st--warn" onClick={() => setGEdit({ g })}>{tr('remote.groupRecheck')}</button>}
              {g && <button type="button" className="shelp__link" disabled={g.verified === false || items.length === 0 || data?.sshReady === false} onClick={() => (items.length > 1 ? setAllAsk(g) : void openAll(g))}>{tr('remote.openAll')}</button>}
              {g && <button type="button" className="btn btn--ghost btn--sm btn--icon rlist__more" aria-label={tr('remote.menu', { name: showBidi(g.name) })} aria-haspopup="menu"
                onClick={(e) => { const b = (e.currentTarget as HTMLElement).getBoundingClientRect(); setGMenu({ g, x: b.right, y: b.bottom + 4 }) }}><MoreHorizontal size={16} aria-hidden /></button>}
            </div>
          )}
          {items.map(rowOf)}
        </div>
      ))}
      {err && <p className="life__err" role="alert">{err}</p>}
      {menu && (
        <ActionMenu x={menu.x} y={menu.y} align={menu.right ? 'right' : undefined} label={tr('remote.menu', { name: showBidi(menu.r.name) })} onClose={() => setMenu(null)} groups={remoteMenu(menu.r, {
          connect: () => connect(menu.r),
          newReq: onNewReq && (() => onNewReq(menu.r.id)),
          filter: onFilter && { on: filtered === menu.r.id, flip: () => onFilter(menu.r.id) },
          edit: () => editOf(menu.r),
          copy: () => setEdit({ copy: menu.r }),
          remove: () => setDel(menu.r),
          sshReady: data?.sshReady,
        })} />
      )}
      {edit && <RemoteEdit liveToken={liveToken} remote={edit.r} copyOf={edit.copy} recheck={edit.recheck} all={list} groups={groups} onClose={() => setEdit(null)} onSaved={() => { setEdit(null); done() }} />}
      {imp && <SshImport liveToken={liveToken} onClose={() => setImp(false)} onDone={() => { setImp(false); done() }} />}
      {hk && <HostKeyDialog liveToken={liveToken} pending={hk.p} user={hk.r.user} name={showBidi(hkRemotes(hk.p, list).name ?? hk.r.name)} onClose={() => setHk(null)} onDone={() => { setHk(null); done() }} />}
      {gMenu && (
        <ActionMenu x={gMenu.x} y={gMenu.y} align="right" label={tr('remote.menu', { name: showBidi(gMenu.g.name) })} onClose={() => setGMenu(null)} groups={[[
          { key: 'edit', label: tr('remote.edit'), onSelect: () => setGEdit({ g: gMenu.g }) },
          { key: 'del', label: tr('remote.remove'), danger: true, onSelect: () => setGDel(gMenu.g) },
        ]]} />
      )}
      {gEdit && <GroupEdit liveToken={liveToken} group={gEdit.g} onClose={() => setGEdit(null)} onSaved={() => { setGEdit(null); done() }} />}
      {gDel && (
        <div className="scrim wedit__scrim" onKeyDown={(e) => { if (e.key === 'Escape') setGDel(null) }} onClick={(e) => { if (e.target === e.currentTarget) setGDel(null) }}>
          <div className="rask" role="alertdialog" aria-modal="true" aria-labelledby="rgdel">
            <p id="rgdel">{tr('remote.groupRemoveAsk', { name: showBidi(gDel.name) })}</p>
            {err && <p className="redit__err" role="alert">{err}</p>}
            <div className="rask__foot">
              <button type="button" className="btn btn--ghost btn--sm" autoFocus onClick={() => setGDel(null)}>{tr('remote.cancel')}</button>
              <button type="button" className="btn btn--danger btn--sm" disabled={busy} onClick={() => void removeGroup(gDel)}>{tr('remote.delete')}</button>
            </div>
          </div>
        </div>
      )}
      {allAsk && (
        <div className="scrim wedit__scrim" onKeyDown={(e) => { if (e.key === 'Escape') setAllAsk(null) }} onClick={(e) => { if (e.target === e.currentTarget) setAllAsk(null) }}>
          <div className="rask" role="alertdialog" aria-modal="true" aria-labelledby="rall">
            <p id="rall">{tr('remote.openAllAsk', { name: showBidi(allAsk.name), n: list.filter((r) => r.group === allAsk.id).length })}</p>
            <div className="rask__foot">
              <button type="button" className="btn btn--ghost btn--sm" autoFocus onClick={() => setAllAsk(null)}>{tr('remote.cancel')}</button>
              <button type="button" className="btn btn--primary btn--sm" onClick={() => void openAll(allAsk)}>{tr('remote.openAll')}</button>
            </div>
          </div>
        </div>
      )}
      {del && (
        <div className="scrim wedit__scrim" onKeyDown={(e) => { if (e.key === 'Escape') setDel(null) }} onClick={(e) => { if (e.target === e.currentTarget) setDel(null) }}>
          <div className="rask" role="alertdialog" aria-modal="true" aria-labelledby="rdel">
            <p id="rdel">{tr('remote.removeAsk', { name: showBidi(del.name) })}</p>
            {err && <p className="redit__err" role="alert">{err}</p>}
            <div className="rask__foot">
              <button type="button" className="btn btn--ghost btn--sm" autoFocus onClick={() => setDel(null)}>{tr('remote.cancel')}</button>
              <button type="button" className="btn btn--danger btn--sm" disabled={busy} onClick={() => void remove(del)}>{tr('remote.delete')}</button>
            </div>
          </div>
        </div>
      )}
    </section>
  )
}
