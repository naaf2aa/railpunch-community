// 원격지 메뉴(DESIGN ③ 「원격지 메뉴」, Mac 화면): 사이드바 「원격지」 줄·① 목록 줄의 오른쪽 클릭(메뉴 키·⇧F10)과 ⋯가 같은 메뉴.
// 차례: 새로 접속 · 새 요청… · 이 원격지 세션만 보기(거르기 풀기) — 고치기… · 복제 — 지우기…(danger).
// 바뀐 원격지는 「새로 접속」·「새 요청…」이 꺼짐이고 까닭은 상태 글과 같다. 휴대폰은 「새로 접속」 하나만(나머지 손잡이를 넘기지 않음).
import type { MenuGroup, MenuItem } from '../ActionMenu'
import { t as tr } from '../i18n/core'
import type { Remote } from './api'
import { remotePickable, remoteStatus } from './rules'

export interface RemoteMenuActs {
  connect: () => void
  newReq?: () => void
  /** 사이드바 거르기: on이면 「거르기 풀기」 */
  filter?: { on: boolean; flip: () => void }
  edit?: () => void
  copy?: () => void
  remove?: () => void
  /** false면 이 판에 SSH 접속이 없다(열기 꺼짐) */
  sshReady?: boolean
  /** 휴대폰: 열 수 없는 까닭(서버 키 확인 필요·본인 확인 꺼짐 등, phoneOpenWhy). 있으면 「새로 접속」이 꺼진다 */
  connectWhy?: string
}

export function remoteMenu(r: Remote, a: RemoteMenuActs): MenuGroup[] {
  const recheck = remoteStatus(r) === 'recheck'
  const whyOpen = recheck ? tr('remote.stRecheck') : a.sshReady === false ? tr('remote.sshUnavailable') : a.connectWhy
  const top: MenuItem[] = [{ key: 'conn', label: tr('remote.newConn'), disabled: !!whyOpen, why: whyOpen, onSelect: a.connect }]
  if (a.newReq) top.push({ key: 'req', label: tr('remote.newReq'), disabled: recheck, why: recheck ? tr('remote.stRecheck') : undefined, onSelect: a.newReq })
  if (a.filter) { const f = a.filter; top.push({ key: 'only', label: f.on ? tr('remote.unfilter') : tr('remote.onlyThis'), onSelect: f.flip }) }
  const out: MenuGroup[] = [top]
  const mid: MenuItem[] = []
  if (a.edit) mid.push({ key: 'edit', label: tr('remote.edit'), onSelect: a.edit })
  // 바뀐 원격지의 복제는 「다시 확인」(읽기 전용 + [확인하고 저장])을 돌아 밖에서 바뀐 값을 새로 서명하게 되므로 끈다(감사)
  if (a.copy) mid.push({ key: 'copy', label: tr('remote.duplicate'), disabled: recheck, why: recheck ? tr('remote.stRecheck') : undefined, onSelect: a.copy })
  if (mid.length) out.push(mid)
  if (a.remove) out.push([{ key: 'del', label: tr('remote.remove'), danger: true, onSelect: a.remove }])
  return out
}

/** 휴대폰에서 이 원격지를 열 수 없는 까닭 글(요청 창 원격지 줄·메뉴가 같은 글을 쓴다). 열 수 있으면 undefined */
export function phoneOpenWhy(r: Remote, phone: boolean, phoneOpen: boolean): string | undefined {
  const p = remotePickable(r, phone, phoneOpen)
  return p.why === 'recheck' ? tr('remote.stRecheck') : p.why === 'hostkey' ? tr('remote.phoneHostKey') : p.why === 'gateOff' ? tr('gate.offHint') : undefined
}

/** 메뉴 키·⇧F10(포커스가 줄 안에 있을 때): 줄 오른쪽 아래에 연다 */
export const isMenuKey = (e: { key: string; shiftKey: boolean }) => e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10')
