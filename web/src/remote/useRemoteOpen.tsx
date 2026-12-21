// 원격지 열기 흐름 하나(Mac 화면 [접속]·「어디서」 [보내기]·끝남 줄 [다시 접속]·그룹 [모두 접속]이 모두 이 길).
//  POST /api/remotes/{id}/open {agent?} → {id} → (첨부가 있으면 Mac에 올리고 remote-attach로 원격 /tmp에) → (글이 있으면) /input → 그 세션을 고른다.
//  휴대폰: 403 gate-required → 본인 확인 시트 → 통과하면 open을 한 번 더. 403 phone-ssh-off → 꺼짐 표시. 409 hostkey-unapproved → Mac 화면에서 확인 안내.
//  그룹: POST /api/remote-groups/{id}/open → 결과 토스트. 휴대폰 15분 유지 밖이면 403 gate-required(첫 구성원 ref·members) → 시트 → 다시.
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { api, RTC } from '../live'
import { ApiError } from '../rtcLink'
import { t as tr } from '../i18n/core'
import { remoteApi, type Remote, type RemoteAgent, type RemoteList } from './api'
import { GateSheet } from '../gate/GateSheet'
import { markGateOff } from '../gate/gate'
import { setRemoteInfo } from './registry'
import { gateRef, showBidi } from './rules'
import { openAllToast } from './groupOpen'
import { pathLine, pool } from '../termDrop'

const EV = 'rp:remote-open'
const GEV = 'rp:remote-group-open'
const CHANGED = 'rp:remotes-changed'
export interface OpenOpts { text?: string; agent?: RemoteAgent; files?: File[] }
/** 어디서든 원격지 열기를 부탁한다(App의 useRemoteOpen이 받는다) */
export function openRemote(id: string, text?: string, o?: Omit<OpenOpts, 'text'>) { window.dispatchEvent(new CustomEvent(EV, { detail: { id, text, ...o } })) }
/** 그룹 모두 접속(휴대폰 「어디서」 그룹 머리). Mac 화면 설정은 RemoteSettings가 직접 부른다 */
export function openGroup(id: string) { window.dispatchEvent(new CustomEvent(GEV, { detail: { id } })) }
/** 원격지 목록이 바뀌었음(설정에서 더하기·고치기·지우기) */
export function remotesChanged() { window.dispatchEvent(new Event(CHANGED)) }

/** 원격지 목록(「어디서」·사이드바·세션 줄 이름). 바뀌면 다시, 그 밖에는 30초마다 */
export function useRemotes(liveToken: string | null | undefined): RemoteList | null {
  const [d, setD] = useState<RemoteList | null>(null)
  useEffect(() => {
    if (!liveToken) { setD(null); return }
    let stop = false
    const load = () => remoteApi.list(liveToken).then((x) => { if (!stop) { setD({ ...x, remotes: x.remotes ?? [] }); setRemoteInfo(x.remotes ?? []) } }, () => { if (!stop) setD((v) => v ?? null) })
    void load()
    window.addEventListener(CHANGED, load)
    const id = window.setInterval(() => { if (document.visibilityState === 'visible') void load() }, 30_000)
    return () => { stop = true; window.removeEventListener(CHANGED, load); clearInterval(id) }
  }, [liveToken])
  return d
}

/** 원격 세션에 파일 붙이기(③): Mac에 올리고 → SFTP로 원격 /tmp → 따옴표 경로 한 줄. 실패하면 던진다 */
export async function remoteAttach(tk: string, sid: string, files: File[]): Promise<string> {
  const up = await pool(files, 4, (f) => api.uploadFull(tk, f, f.name))
  const r = await remoteApi.attach(tk, sid, up.map((u) => u.id).filter(Boolean), [])
  return pathLine(r.paths ?? [])
}
/** 원격 첨부 오류 → 화면 글 */
export function attachErrText(e: unknown): string {
  const code = e instanceof ApiError ? e.reason : undefined
  const msg = e instanceof ApiError && typeof e.data?.error === 'string' ? e.data.error : ''
  if (code === 'remote-attach-failed' && msg) return msg // 원격에 tar·mktemp가 없을 때 등: 서버 안내 문구
  return code === 'attach-too-big' ? tr('terminal.attachTooMany') : code === 'remote-offline' ? tr('remote.attachOffline') : code === 'remote-attach-busy' ? tr('remote.attachBusy') : tr('remote.attachFailed')
}

export function useRemoteOpen(liveToken: string | null | undefined, list: RemoteList | null, onOpened: (sessionId: string) => void, toast: (msg: string) => void): ReactNode {
  const [sheet, setSheet] = useState<{ ref: string; r: Remote; title?: string; kind?: 'ssh-open' | 'ssh-open-group'; retry: () => void } | null>(null)
  const busy = useRef(false)
  const ref = useRef({ list, onOpened, toast })
  ref.current = { list, onOpened, toast }

  const fail = useCallback((e: unknown) => {
    const code = e instanceof ApiError ? e.reason : undefined
    const say = ref.current.toast
    if (code === 'phone-ssh-off') { markGateOff(true); say(tr('gate.offHint')); return }
    const which = e instanceof ApiError ? (e.data?.which as string | undefined) : undefined
    say(code === 'hostkey-unapproved' ? (which === 'jump' ? tr('remote.phoneHostKeyJump') : tr('remote.phoneHostKey'))
      : code === 'remote-recheck' ? (which === 'group' ? tr('remote.recheckGroupToast') : which === 'jump' ? tr('remote.recheckJumpToast') : tr('remote.recheckToast'))
      : code === 'ssh-unavailable' ? tr('remote.sshUnavailable')
      : code === 'remotes-forbidden' ? tr('remote.forbidden')
      : code === 'remote-agent-cmd' ? tr('remote.errAgentCmd')
      : code === 'group-too-big' ? tr('remote.groupTooBig')
      : code === 'group-empty' ? tr('remote.groupEmpty')
      : code === 'gate-label-too-long' ? tr('gate.errLabelLong')
      : code === 'name-bad-char' ? tr('gate.errNameOpen')
      : tr('remote.openFailed', { message: (e as Error).message }))
  }, [])

  const go = useCallback(async (id: string, o: OpenOpts = {}) => {
    if (!liveToken || busy.current) return
    busy.current = true
    const { list: l, onOpened: opened, toast: say } = ref.current
    try {
      const s = await remoteApi.open(liveToken, id, o.agent ? { agent: o.agent } : undefined)
      remotesChanged()
      let line = ''
      if (o.files?.length) {
        // 열자마자는 SSH가 아직 붙는 중일 수 있다(409 remote-offline): 「접속 뒤 올립니다」를 보이고 20초까지 다시 해 본다
        for (let i = 0; ; i++) {
          try { line = await remoteAttach(liveToken, s.id, o.files); break } catch (e) {
            const off = e instanceof ApiError && e.reason === 'remote-offline'
            if (off && i < 13) { if (i === 0) say(tr('remote.attachAfter')); await new Promise((res) => setTimeout(res, 1500)); continue }
            say(attachErrText(e)); break
          }
        }
      }
      const t = [line.trim(), o.text?.trim()].filter(Boolean).join(' ')
      if (t) await api.input(liveToken, s.id, t).catch(() => {})
      opened(s.id)
    } catch (e) {
      const code = e instanceof ApiError ? e.reason : undefined
      const r = l?.remotes.find((x) => x.id === id)
      const sref = e instanceof ApiError && typeof e.data?.ref === 'string' && e.data.ref ? e.data.ref : gateRef(id, o.agent) // ②가 실어 준 ref 그대로
      if (code === 'gate-required' && liveToken === RTC && r) { setSheet({ ref: sref, r, retry: () => void go(id, o) }); return }
      fail(e)
    } finally { busy.current = false }
  }, [liveToken, fail])

  const goGroup = useCallback(async (gid: string) => {
    if (!liveToken || busy.current) return
    busy.current = true
    const { list: l, toast: say } = ref.current
    try {
      const r = await remoteApi.groupOpen(liveToken, gid)
      remotesChanged()
      say(openAllToast(r.results))
      const first = r.results.find((x) => x.result === 'opened' && x.session)
      if (first?.session) ref.current.onOpened(first.session)
    } catch (e) {
      const code = e instanceof ApiError ? e.reason : undefined
      const g = l?.groups?.find((x) => x.id === gid)
      // ②: {kind:"ssh-open-group", ref:그룹 id, members:n}. 그 kind·ref를 ③ begin에 그대로
      const ref1 = e instanceof ApiError ? String(e.data?.ref ?? '') : ''
      const n = e instanceof ApiError ? Number(e.data?.members ?? 0) : 0
      const r = l?.remotes.find((x) => x.group === gid)
      if (code === 'gate-required' && liveToken === RTC && g && r) {
        setSheet({ ref: ref1 || gid, kind: 'ssh-open-group', r, title: tr('remote.groupGateTitle', { name: showBidi(g.name), n: n || l!.remotes.filter((x) => x.group === gid).length }), retry: () => void goGroup(gid) })
        return
      }
      fail(e)
    } finally { busy.current = false }
  }, [liveToken, fail])

  useEffect(() => {
    const on = (e: Event) => { const d = (e as CustomEvent<{ id: string } & OpenOpts>).detail; if (d?.id) void go(d.id, d) }
    const onG = (e: Event) => { const d = (e as CustomEvent<{ id: string }>).detail; if (d?.id) void goGroup(d.id) }
    window.addEventListener(EV, on)
    window.addEventListener(GEV, onG)
    return () => { window.removeEventListener(EV, on); window.removeEventListener(GEV, onG) }
  }, [go, goGroup])

  if (!sheet) return null
  return (
    <GateSheet kind={sheet.kind} remoteId={sheet.ref} name={showBidi(sheet.r.name)} title={sheet.title} color={sheet.r.color}
      onClose={() => setSheet(null)}
      onPassed={() => { const s = sheet; setSheet(null); s.retry() }} />
  )
}
