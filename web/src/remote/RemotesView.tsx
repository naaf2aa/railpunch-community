// 「원격지」 화면(1.3.0, 사용자 결정 12/10 「설정은 이미 포화. 원격지 설정 버튼을 따로 만들어. 설정 옆에.」).
// 위 막대 설정 톱니 바로 왼쪽 Server 단추로 연다. Mac 화면만. 탭 둘: 원격지 · 키. 본인 확인(패스키·PIN)은 설정 「기기」 탭으로 옮겼다(ui22, 12/13).
import { useEffect, useState } from 'react'
import { Copy, KeyRound, Server } from 'lucide-react'
import { SetTabs, type TabDef } from '../SetTabs'
import { useMinWidth } from '../useMinWidth'
import { WIDE_MIN, remoteTab, type RemoteTab } from '../settingsTabs'
import { t as tr } from '../i18n/core'
import { remoteApi, type JumpLine, type Remote, type SshKey } from './api'
import { RemoteSettings, type RemoteAct } from './RemoteSettings'
import { CopyBox } from './RemoteEdit'
import { remotesTodo, seOldLine } from './rules'
import './remote.css'
import '../gate/gate.css'

/** 이 Mac의 Railpunch 키: 지문 앞 12자 + [authorized_keys 줄 복사](GET /api/ssh/key의 line, 제한 옵션째 한 줄 전체) */
function MacKeyRow({ liveToken }: { liveToken: string }) {
  const [key, setKey] = useState<SshKey | null>(null)
  const [err, setErr] = useState('')
  const [done, setDone] = useState(false)
  useEffect(() => {
    let stop = false
    remoteApi.key(liveToken).then((k) => { if (!stop) setKey(k) }, (e) => { if (!stop) setErr((e as Error).message) })
    return () => { stop = true }
  }, [liveToken])
  const copy = () => { if (key) void navigator.clipboard?.writeText(key.line).then(() => { setDone(true); window.setTimeout(() => setDone(false), 2000) }, () => {}) }
  return (
    <section className="set" aria-labelledby="set-mackey">
      <div className="set__row">
        <div className="set__label">
          <strong id="set-mackey">{tr('remote.macKey')}</strong>
          <span>{key ? <code className="mono" title={key.fp}>{key.fp.slice(0, 12)}</code> : err || '…'}</span>
        </div>
        <button type="button" className="btn btn--ghost btn--sm" disabled={!key} onClick={copy} title={key?.line}>
          <Copy size={14} aria-hidden /> {done ? tr('remote.copied') : tr('remote.copyLine')}
        </button>
      </div>
    </section>
  )
}

/** ⑧ 이 Mac의 Secure Enclave 키: 없으면 만들기(+ 서명할 때마다 Touch ID), 있으면 지문·줄 복사·다시 만들기(옛 줄 안내) */
function SeKeyRow({ liveToken }: { liveToken: string }) {
  const [key, setKey] = useState<SshKey | null>(null)
  const [presence, setPresence] = useState(false)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [old, setOld] = useState('')
  const [ask, setAsk] = useState(false)
  const load = () => remoteApi.key(liveToken).then((k) => { setKey(k); setPresence(!!k.se?.presence) }, (e) => setErr((e as Error).message))
  useEffect(() => { void load() }, [liveToken]) // eslint-disable-line react-hooks/exhaustive-deps
  const se = key?.se
  if (!key || !se) return null
  const make = async (again: boolean) => {
    setBusy(true); setErr(''); setAsk(false)
    try {
      if (again) { const r = await remoteApi.seRegenerate(liveToken, presence); setOld(seOldLine(r.old)) } else await remoteApi.seCreate(liveToken, presence)
      await load()
    } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  return (
    <section className="set" aria-labelledby="set-sekey">
      <div className="set__row">
        <div className="set__label">
          <strong id="set-sekey">{tr('remote.seTitle')}</strong>
          <span>{!se.available ? tr('remote.seUnavailable') : se.fp ? <code className="mono" title={se.fp}>{se.fp.slice(0, 12)}</code> : tr('remote.seNone')}</span>
        </div>
        {se.available && se.line && <CopyBox text={se.line} label={tr('remote.authKeysLine')} />}
      </div>
      {se.available && (
        <>
          <label className="redit__check"><input type="checkbox" checked={presence} disabled={busy} onChange={(e) => setPresence(e.target.checked)} /> {tr('remote.sePresence')}</label>
          {presence && <p className="set__note">{tr('remote.sePresenceNote')}</p>}
          <p className="set__note">{tr('remote.seNote')}</p>
          {!se.line ? <button type="button" className="btn btn--primary btn--sm" disabled={busy} onClick={() => void make(false)}>{tr('remote.seCreate')}</button>
            : ask ? (
              <div className="rask__foot">
                <span>{tr('remote.seRegenAsk')}</span>
                <button type="button" className="btn btn--ghost btn--sm" onClick={() => setAsk(false)}>{tr('remote.cancel')}</button>
                <button type="button" className="btn btn--danger btn--sm" disabled={busy} onClick={() => void make(true)}>{tr('remote.seRegen')}</button>
              </div>
            ) : <button type="button" className="shelp__link" onClick={() => setAsk(true)}>{tr('remote.seRegen')}</button>}
          {old && <><p className="se__oldNote">{tr('remote.seOld')}</p><CopyBox text={old} label={tr('remote.seOld')} /></>}
        </>
      )}
      {err && <p className="life__err" role="alert">{err}</p>}
    </section>
  )
}

export function RemotesView({ liveToken, onClose, toast, onNewReq, filtered, onFilter, act, onActDone, focus, remotes, onSettings }: {
  liveToken: string; onClose: () => void; toast?: (msg: string) => void
  /** ③ 원격지 메뉴(사이드바와 같은 메뉴): 새 요청·거르기, 사이드바에서 넘어온 고치기·복제·지우기 */
  onNewReq?: (id: string) => void; filtered?: string | null; onFilter?: (id: string) => void; act?: RemoteAct | null; onActDone?: () => void
  /** 다른 곳이 가리킨 탭(「키」). 없으면 늘 「원격지」 탭(기억하지 않음) */
  focus?: RemoteTab | null
  /** 원격지 목록(App useRemotes): 「원격지」 탭 이름 뒤 6px stamp 점을 정한다 */
  remotes?: Remote[]
  /** 「원격지」 탭 맨 아래 「설정 열기」: 설정 「기기」 탭 본인 확인 칸(/?settings=gate)으로 */
  onSettings?: () => void
}) {
  // 탭 둘(DESIGN 「원격지 화면 탭 둘」): 넓은 폭은 세로 탭, 760 미만 창은 첫 쪽(원격지) + 키 들어가는 줄
  const wide = useMinWidth(WIDE_MIN)
  const [tab, setTab] = useState<RemoteTab>(() => remoteTab(focus))
  const [page, setPage] = useState<RemoteTab | null>(() => (focus && focus !== 'remotes' ? remoteTab(focus) : null))
  // 점프용 줄 상태: 여기서 3초마다(보일 때만) 읽어 탭 점과 원격지 목록이 같이 쓴다(전에는 목록이 읽었다, 요청 수 같음)
  const [jumps, setJumps] = useState<JumpLine[]>([])
  useEffect(() => {
    const get = () => { if (document.visibilityState === 'visible') remoteApi.key(liveToken).then((k) => setJumps(k.jumps ?? []), () => {}) }
    get()
    const id = window.setInterval(get, 3000)
    return () => clearInterval(id)
  }, [liveToken])
  const care = remotesTodo(remotes ?? [], jumps)
  // 사이드바 메뉴의 고치기·복제·지우기는 「원격지」 탭에서 창을 띄운다
  const [seenAct, setSeenAct] = useState(act)
  if (act !== seenAct) { setSeenAct(act); if (act) { setTab('remotes'); setPage(null) } }
  const tabs: TabDef<RemoteTab>[] = [
    { key: 'remotes', label: tr('remote.title'), icon: Server, dot: care ? tr('remote.foldTodo') : undefined },
    { key: 'keys', label: tr('remote.tabKeys'), icon: KeyRound },
  ]
  const body = (k: RemoteTab) => k === 'remotes'
    ? <>
        <RemoteSettings liveToken={liveToken} toast={toast} onNewReq={onNewReq} filtered={filtered} onFilter={onFilter} act={act} onActDone={onActDone} tabbed jumps={jumps} />
        {/* 목록 맨 아래(빈 상태 포함) 한 줄(ui22): 옛 「본인 확인」 탭을 찾는 사람에게 옮긴 곳을 알린다. 다음 큰 판에서 뺄지 다시 본다 */}
        <p className="gset__moved">{tr('gate.remotesNote')}{onSettings && <button type="button" className="shelp__link" onClick={onSettings}>{tr('gate.openSettings')}</button>}</p>
      </>
    : <><MacKeyRow liveToken={liveToken} /><SeKeyRow liveToken={liveToken} /></>
  return <SetTabs title={tr('remote.title')} idp="remtab" tabs={tabs} wide={wide} tab={tab} onTab={setTab} page={page} onPage={setPage} onClose={onClose} render={body} />
}
