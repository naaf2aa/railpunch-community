// 원격지 화면 글 도우미(화면 언어로)
import { locale, t as tr } from '../i18n/core'
import { failKind, remoteCare, type FailKind, type RemoteCare, type RemoteLike } from './rules'

export const agentName = (a: string) => a === 'claude' ? 'Claude Code' : a === 'codex' ? 'Codex' : tr('remote.agentShell')

/** 「3시간 전」(화면 언어로) */
export function agoText(iso?: string, now = Date.now()): string {
  const ms = iso ? Date.parse(iso) : NaN
  if (!Number.isFinite(ms)) return ''
  const s = Math.round((ms - now) / 1000)
  const f = new Intl.RelativeTimeFormat(locale(), { numeric: 'auto' })
  const a = Math.abs(s)
  return a < 60 ? f.format(0, 'second') : a < 3600 ? f.format(Math.round(s / 60), 'minute') : a < 86400 ? f.format(Math.round(s / 3600), 'hour') : f.format(Math.round(s / 86400), 'day')
}

const FAIL_KEY = {
  auth: 'remote.failAuth', unreachable: 'remote.failUnreachable', hostkey: 'remote.failHostKey', 'hostkey-wait': 'remote.failHostKeyWait',
  'jump-denied': 'remote.failJumpDenied', 'mac-key': 'remote.failMacKey', other: 'remote.failOther',
} as const satisfies Record<FailKind, string>
/** 마지막 접속 실패 갈래 글(목록 밖 값은 「그 밖의 까닭」) */
export const failText = (k?: string) => tr(FAIL_KEY[failKind(k)])
/** 원격지 화면 줄 「마지막 접속 실패」 툴팁: 「<갈래> · 3시간 전」 */
export const failTip = (r: RemoteLike, now = Date.now()) => tr('remote.failTip', { kind: failText(r.lastFailKind), ago: agoText(r.lastFail, now) })
/** 사이드바·시트·요청 창 줄 6px 점의 글(툴팁·화면 읽기 이름). 실패면 「마지막 접속 실패 · <갈래>」 */
export function careText(r: RemoteLike, c: RemoteCare | null = remoteCare(r)): string {
  switch (c) {
    case 'recheck': return tr('remote.stRecheck')
    case 'hostkey': return tr('remote.stHostKey')
    case 'jl-gone': return tr('remote.stLineBack')
    case 'jl-changed': return tr('remote.stJumpChanged')
    case 'jl-pending': return tr('remote.stJumpPending')
    case 'fail': return `${tr('remote.stFail')} · ${failText(r.lastFailKind)}`
    default: return ''
  }
}
