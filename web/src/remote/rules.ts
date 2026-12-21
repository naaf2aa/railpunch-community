// 1.3.0 원격 세션(SSH) 화면 규칙만 모은 순수 파일(node 시험 scripts/remote.test.ts). DESIGN.md 「원격 세션(SSH)」.
// 문구는 키만 돌려준다(i18n은 화면 쪽에서).

/** 원격지 색 열쇠(서버 remoteColors)와 노선 6색(model.ts LINE_COLORS 순서). 빈 값 = 첫 색 */
export const REMOTE_COLORS = ['blue', 'orange', 'teal', 'brown', 'olive', 'purple'] as const
export type RemoteColor = (typeof REMOTE_COLORS)[number]
const HEX: Record<RemoteColor, string> = { blue: '#2c5d9e', orange: '#a05208', teal: '#0f7480', brown: '#8a5a2b', olive: '#5f6a12', purple: '#6b4b8f' }
/** 서버가 아직 옛 이름(red…gray)을 주면 가까운 노선 색으로 */
const OLD: Record<string, RemoteColor> = { red: 'orange', yellow: 'brown', green: 'olive', pink: 'purple', gray: 'blue' }
export function remoteHex(color?: string): string {
  if (color && (REMOTE_COLORS as readonly string[]).includes(color)) return HEX[color as RemoteColor]
  if (color && OLD[color]) return HEX[OLD[color]]
  return HEX.blue
}

/** 「사용자@주소:포트」. 22면 포트를 뺀다. IPv6는 대괄호 */
export function addrText(r: { user?: string; host: string; port?: number }, withPort = true): string {
  const host = r.host.includes(':') && !r.host.startsWith('[') ? `[${r.host}]` : r.host
  const port = withPort && r.port && r.port !== 22 ? `:${r.port}` : ''
  return `${r.user ? `${r.user}@` : ''}${host}${port}`
}

export interface RemoteLike {
  verified?: boolean
  needsHostKey?: boolean
  hostKeyFP?: string
  lastUsed?: string
  /** 마지막 접속 성공·실패 시각과 실패 갈래(서버 remotes_result.go, 다음 판). 옛 서버·옛 기록은 없음 */
  lastOK?: string
  lastFail?: string
  lastFailKind?: string
  /** 점프용 줄 요약(Mac 화면 목록에만 실림) */
  jl?: { pending?: boolean; changed?: boolean; gone?: boolean }
}
/** 마지막 접속 실패 갈래(서버 sshFailKinds와 같은 7개). 목록 밖 값은 other로 읽는다 */
export const FAIL_KINDS = ['auth', 'unreachable', 'hostkey', 'hostkey-wait', 'jump-denied', 'mac-key', 'other'] as const
export type FailKind = (typeof FAIL_KINDS)[number]
export const failKind = (k?: string): FailKind => ((FAIL_KINDS as readonly string[]).includes(k ?? '') ? (k as FailKind) : 'other')
const at = (s?: string) => (s ? Date.parse(s) : NaN)
/** 마지막 접속 실패가 지금 상태인가: lastFail이 있고 lastOK보다 늦다(다시 성공하면 저절로 사라진다) */
export function failedLast(r: RemoteLike): boolean {
  const f = at(r.lastFail)
  if (!Number.isFinite(f)) return false
  const o = at(r.lastOK)
  return !Number.isFinite(o) || f > o
}
/** 「마지막 접속 <시각>」의 시각: lastOK, 없는 옛 기록은 lastUsed */
export const lastOkAt = (r: RemoteLike) => r.lastOK || r.lastUsed

/** 목록 줄 상태(DESIGN 「원격지 상태 점」, 다섯): 바뀐 원격지(서명 안 맞음) → 서버 키 확인 필요 → 마지막 접속 실패 → 접속한 적 있음 → 없음 */
export type RemoteStatus = 'recheck' | 'hostkey' | 'fail' | 'used' | 'never'
export function remoteStatus(r: RemoteLike): RemoteStatus {
  if (r.verified === false) return 'recheck'
  if (r.needsHostKey || !r.hostKeyFP) return 'hostkey'
  if (failedLast(r)) return 'fail'
  return lastOkAt(r) ? 'used' : 'never'
}

/** 상태 점: 할 일(채운 stamp) / 마지막 접속 실패(빈 고리 stamp) / 접속한 적 있음(채운 점) / 없음(빈 고리).
 *  할 일 = 바뀐 원격지·서버 키 확인 필요·점프용 줄(없어짐·바뀜·기다림). 점프용 줄 일은 실패보다 앞선다(할 일이 먼저) */
export type RemoteDotKind = 'todo' | 'fail' | 'used' | 'never'
export function remoteDotKind(st: RemoteStatus, jl: 'pending' | 'changed' | 'gone' | null): RemoteDotKind {
  if (st === 'recheck' || st === 'hostkey' || jl) return 'todo'
  return st === 'fail' ? 'fail' : st === 'used' ? 'used' : 'never'
}
/** 사이드바·휴대폰 거르기 시트·요청 창 「원격지」 탭 줄의 6px 점(DESIGN): 할 일(채운 점)은 바뀐 원격지·서버 키 확인 필요와
 *  Mac 화면이면 목록의 점프용 줄 요약(jl), 마지막 접속 실패는 빈 고리. 그 밖은 없음 */
export type RemoteCare = 'recheck' | 'hostkey' | 'jl-gone' | 'jl-changed' | 'jl-pending' | 'fail'
export function remoteCare(r: RemoteLike): RemoteCare | null {
  const st = remoteStatus(r)
  if (st === 'recheck' || st === 'hostkey') return st
  if (r.jl?.gone) return 'jl-gone'
  if (r.jl?.changed) return 'jl-changed'
  if (r.jl?.pending) return 'jl-pending'
  return st === 'fail' ? 'fail' : null
}
/** 접힌 「원격지」 칸 합계의 점: 할 일이 하나라도 있으면 채운 점, 없고 실패만 있으면 빈 고리 */
export function foldCare(remotes: readonly RemoteLike[]): 'todo' | 'fail' | null {
  const c = remotes.map(remoteCare)
  return c.some((x) => x && x !== 'fail') ? 'todo' : c.includes('fail') ? 'fail' : null
}

/** ssh-agent 점프: 사용자 키 줄 앞에 붙일 복사 글. 끝 빈칸 하나가 꼭 있어야 한다(없으면 「…"ssh-ed25519」로 붙어 sshd가 줄을 버리고, 그 키가 유일하면 서버에서 잠김, 감사) */
export const agentOptsCopy = (opts: string) => `${opts.trimEnd()} `

/** authorized_keys 줄 「[옵션] 키종류 base64 주석」에서 주석만(옵션 글에는 빈칸이 없다). 없으면 빈 값 */
export function keyComment(line?: string): string {
  const w = (line ?? '').trim().split(/\s+/)
  const i = w.findIndex((x) => /^(ssh-|ecdsa-|sk-)/.test(x))
  return i >= 0 ? w.slice(i + 2).join(' ') : ''
}

/** 점프용 줄 상태: 넣어야 함 / 바뀌어 다시 넣어야 함 / 할 일 없음 */
export const jumpLineState = (j?: { pending?: boolean; changed?: boolean; verified?: boolean; permit?: string[]; sum?: string; recheck?: number; badHost?: number }): 'pending' | 'changed' | 'gone' | 'allRecheck' | null =>
  !j || j.verified === false ? null // 서명이 깨진 점프는 줄을 내지 않는다: 「바뀐 원격지」가 맡는다
    : !(j.permit?.length) && !j.sum && (j.recheck ?? 0) > 0 ? 'allRecheck' // 대상이 모두 바뀐 원격지(DESIGN): 넣을 줄이 없다, 목록 상태 글 없음
    : (j.pending || j.changed) && !j.sum && !(j.permit?.length) && !j.recheck && !j.badHost ? 'gone' // 확인했던 점프가 더는 점프가 아님(①): 바로 붙는 줄로 되돌리기
    : j.changed ? 'changed' : j.pending ? 'pending' : null

/** 원격지 화면 줄의 점프용 줄 상태(차례: 바뀐 원격지 > 서버 키 > 점프용 줄). 대상이 모두 바뀐 원격지면 없음(대상들의 「바뀐 원격지」가 말한다) */
export function rowJump(st: RemoteStatus, j?: Parameters<typeof jumpLineState>[0]): 'pending' | 'changed' | 'gone' | null {
  const jl = st === 'recheck' || st === 'hostkey' ? null : jumpLineState(j)
  return jl === 'allRecheck' ? null : jl
}
/** 「원격지」 탭 이름 뒤 점(DESIGN 「설정 탭과 원격지 화면 탭」): 원격지 화면 줄에 stamp(할 일)가 하나라도 있나. 원격지 화면 안이라 점프용 줄도 본다(사이드바 점 remoteCare와 다름) */
export function remotesTodo(remotes: readonly (RemoteLike & { id: string })[], jumps: readonly ({ id: string } & Parameters<typeof jumpLineState>[0] & object)[]): boolean {
  return remotes.some((r) => { const st = remoteStatus(r); return remoteDotKind(st, rowJump(st, jumps.find((x) => x.id === r.id))) === 'todo' })
}

/** 「어디서」 원격지 줄을 고를 수 있나. Mac 화면: 바뀐 원격지만 꺼짐. 휴대폰: 서버 키 승인 전·본인 확인 꺼짐도 꺼짐 */
export function remotePickable(r: RemoteLike, phone: boolean, phoneOpen: boolean): { ok: boolean; why?: 'recheck' | 'hostkey' | 'gateOff' } {
  if (r.verified === false) return { ok: false, why: 'recheck' }
  if (!phone) return { ok: true }
  if (!phoneOpen) return { ok: false, why: 'gateOff' }
  if (r.needsHostKey || !r.hostKeyFP) return { ok: false, why: 'hostkey' }
  return { ok: true }
}

/** 본인 확인 유지 남은 시간(분 단위 올림). 1분 아래는 soon, 끝났으면 null */
export function holdLeft(until: number | undefined, now: number): { min: number } | 'soon' | null {
  if (!until || until <= now) return null
  const ms = until - now
  if (ms < 60_000) return 'soon'
  return { min: Math.ceil(ms / 60_000) }
}

/** PIN 남은 횟수는 3 이하일 때부터 보인다 */
export const showLeft = (left?: number) => typeof left === 'number' && left >= 0 && left <= 3

export const utf8Len = (s: string) => new TextEncoder().encode(s).length

/** 화면 한도(DESIGN ②): 이름 40자, 시작 명령 1KB. 서버 검사(②)와 같은 글자 규칙 */
export const NAME_MAX = 40
/** 「복제」 이름(DESIGN ③): wrap(이름) = 「<이름> 사본」 꼴. 40자(코드 포인트)를 넘으면 이름 쪽을 줄인다 */
export function copyName(name: string, wrap: (n: string) => string, max = NAME_MAX): string {
  const room = max - [...wrap('')].length
  return wrap([...name.trim()].slice(0, Math.max(1, room)).join('').trimEnd())
}
export const CMD_MAX = 1024
export const DIR_MAX = 1024
const HOST_RE = /^(?:\[[0-9A-Fa-f:.]+\]|[0-9A-Fa-f:]*:[0-9A-Fa-f:.]+|[A-Za-z0-9._-]+)$/
const USER_RE = /^[A-Za-z0-9._][A-Za-z0-9._-]*$/
// 제어 문자와 양방향 제어 문자(②가 400으로 거절: 보이는 글과 실행되는 글이 달라 보이게 하는 문자)
const CTL = /[\u0000-\u001f\u007f\u200e\u200f\u202a-\u202e\u2066-\u2069]/ // eslint-disable-line no-control-regex
/** 양방향 제어 문자(②가 이름에서 name-bad-char로 막는 것). ⑤ 전에 저장된 이름에는 남아 있을 수 있다 */
const BIDI = /[\u061c\u200e\u200f\u202a-\u202e\u2066-\u2069]/g
const BIDI1 = /[\u061c\u200e\u200f\u202a-\u202e\u2066-\u2069]/
/** 그릴 때 양방향 문자를 ⟪U+XXXX⟫로(결정 카드 명령 표시와 같은 꼴). 원격지·그룹 이름에 쓴다 */
export const showBidi = (s: string) => s.replace(BIDI, (c) => `⟪U+${c.codePointAt(0)!.toString(16).toUpperCase().padStart(4, '0')}⟫`)

export interface RemoteDraft { name: string; host: string; port: string; user: string; dir: string; cmd: string; tags: string[] }
export type DraftErr = 'name' | 'nameChar' | 'host' | 'port' | 'user' | 'dir' | 'cmd' | 'tags'
/** 저장 전 화면 검사. 첫 틀린 칸만 */
export function draftError(d: RemoteDraft): DraftErr | null {
  const name = d.name.trim()
  if (CTL.test(d.name) || BIDI1.test(d.name)) return 'nameChar' // ②와 같게: 제어·양방향 문자는 name-bad-char
  if (!name || [...name].length > NAME_MAX) return 'name'
  const host = d.host.trim()
  if (!host || host.startsWith('-') || !HOST_RE.test(host)) return 'host'
  const port = d.port.trim() === '' ? 22 : Number(d.port)
  if (!Number.isInteger(port) || port < 1 || port > 65535) return 'port'
  if (!USER_RE.test(d.user.trim())) return 'user'
  if (utf8Len(d.dir) > DIR_MAX || CTL.test(d.dir)) return 'dir'
  if (utf8Len(d.cmd) > CMD_MAX || CTL.test(d.cmd)) return 'cmd'
  if (d.tags.length > 8 || d.tags.some((t) => [...t].length > 24 || CTL.test(t))) return 'tags'
  return null
}

/** 주소나 포트를 바꿨나(바꾸면 다음 접속에서 서버 키를 다시 확인) */
export const addrChanged = (a: { host: string; port: number }, host: string, port: string) =>
  a.host !== host.trim() || a.port !== (port.trim() === '' ? 22 : Number(port))

/** 서버 오류 코드 → 화면 칸 */
export function fieldOfCode(code?: string): DraftErr | null {
  switch (code) {
    case 'remote-name': return 'name'
    case 'name-bad-char': return 'nameChar'
    case 'remote-host': return 'host'
    case 'remote-port': return 'port'
    case 'remote-user': return 'user'
    case 'remote-dir': return 'dir'
    case 'remote-cmd': return 'cmd'
    case 'remote-tags': return 'tags'
    default: return null
  }
}

/** 원격 세션인가(서버 ① Session.Agent "ssh") */
export const isRemoteSession = (t: { agent?: string; remote?: string }) => t.agent === 'ssh' || !!t.remote

/** 서버 키 대기 중에서 이 원격지 것(①: pending[].remotes에 원격지 id) */
export function pendingFor<T extends { remotes?: string[] }>(pending: T[], id: string): T | undefined {
  return pending.find((p) => p.remotes?.includes(id))
}

// ── 1.3.0 점프·그룹·에이전트 바꾸기(② 「설계/1.3.0 점프·그룹」) ──
type JumpLike = { id: string; name?: string; verified?: boolean; jump?: string }
/** 거쳐 갈 원격지로 고를 수 있는 것: 서명이 맞고 jump가 없는 다른 원격지(깊이 1이라 고리가 생기지 않는다) */
export const jumpChoices = <T extends JumpLike>(all: T[], selfId?: string): T[] => all.filter((r) => r.id !== selfId && r.verified !== false && !r.jump)
/** 이 원격지를 거쳐 가는 다른 원격지(있으면 이 원격지에는 jump를 달 수 없고, 지우면 409 remote-in-use) */
export const jumpUsers = <T extends JumpLike>(all: T[], id: string): T[] => all.filter((r) => r.jump === id && r.id !== id)
/** 경로 한 줄의 이름들: [이 Mac, 점프, 대상] */
export const jumpPath = <T extends JumpLike>(all: T[], r: T): string[] => {
  const j = r.jump ? all.find((x) => x.id === r.jump) : undefined
  return j ? [showBidi(j.name ?? j.id), showBidi(r.name ?? r.id)] : [showBidi(r.name ?? r.id)]
}
type EffLike = { agent?: string; cmd?: string; effective?: { cmd?: string; agent?: string } }
/** 그룹에서 물려받은 것까지 합친 에이전트(서버 effective, 옛 서버면 자기 값) */
export const effAgent = (r: EffLike) => r.effective?.agent || r.agent || 'shell'
/** 시작 명령이 비었을 때만 열 때 에이전트를 바꿀 수 있다(있으면 400 remote-agent-cmd) */
export const canSwitchAgent = (r: EffLike) => !(r.effective ? r.effective.cmd : r.cmd)
/** 휴대폰 관문 ref: 에이전트를 바꿔 열면 「<id>/agent=<a>」(관문 문구·서명에 바꾼 값이 들어간다) */
export const gateRef = (id: string, agent?: string) => (agent ? `${id}/agent=${agent}` : id)
/** 그룹째 나누기: 그룹 순서대로, 그룹 없는 것은 맨 뒤(null) */
export function byGroup<R extends { group?: string }, G extends { id: string }>(remotes: R[], groups: G[]): { g: G | null; items: R[] }[] {
  const out: { g: G | null; items: R[] }[] = groups.map((g) => ({ g, items: remotes.filter((r) => r.group === g.id) }))
  const known = new Set(groups.map((g) => g.id))
  const rest = remotes.filter((r) => !r.group || !known.has(r.group))
  if (rest.length) out.push({ g: null, items: rest })
  return out
}

/** 서버 키 대기의 원격지(①): pending.remotes(점프 홉이면 점프 원격지 id)로 찾는다. 이름은 여럿이면 「A·B」 */
export function hkRemotes<T extends { id: string; name: string }>(p: { remotes?: string[] }, list: T[]): { first?: T; name?: string } {
  const rs = list.filter((x) => p.remotes?.includes(x.id))
  return { first: rs[0], name: rs.length ? rs.map((x) => x.name).join('·') : undefined }
}

/** 「더는 점프가 아님」 단추와 누른 뒤 글(DESIGN ⑦). ssh-agent 키는 옵션을 지우라는 글이라 [지웠습니다]·「지웠다고 표시했습니다」로 짝을 맞춘다.
 *  그 밖(점프용 줄을 넣는 때, 바로 붙는 줄로 되돌리는 때)은 [넣었습니다]·「넣었다고 표시했습니다」 그대로. ack(sum "")는 같다 */
export function jumpAckKeys(auth: string | undefined, gone: boolean): { btn: 'remote.jumpAck' | 'remote.jumpAckRemoved'; done: 'remote.jumpAcked' | 'remote.jumpAckedRemoved' } {
  return gone && auth === 'agent' ? { btn: 'remote.jumpAckRemoved', done: 'remote.jumpAckedRemoved' } : { btn: 'remote.jumpAck', done: 'remote.jumpAcked' }
}

/** 새 요청 「원격지」 탭 찾기 칸(DESIGN 「새 요청 Mac·원격지 탭」): 이름·태그·그룹 이름에 글이 들어 있으면 맞음(대소문자 무시). 빈 글이면 모두 */
export function remoteMatch(r: { name: string; tags?: string[]; group?: string }, groups: { id: string; name: string }[], q: string): boolean {
  const s = q.trim().toLowerCase()
  if (!s) return true
  const g = r.group ? groups.find((x) => x.id === r.group)?.name ?? '' : ''
  return [r.name, ...(r.tags ?? []), g].some((v) => v.toLowerCase().includes(s))
}
/** 찾기 칸을 두는 원격지 수(9개 이상) */
export const FIND_AT = 9

/** 원격 세션 끝 이유(Secure Enclave 키) → 끝 줄 글 키(DESIGN 「Secure Enclave 키」, 서버 끝 이유) */
export const SE_END: Record<string, 'remote.endSeUnavailable' | 'remote.endSeNone' | 'remote.endSeHelper' | 'remote.endSeDenied' | 'remote.endSeInvalid' | 'remote.endSeInterrupted'> = {
  'se-unavailable': 'remote.endSeUnavailable', 'se-key-none': 'remote.endSeNone', 'se-helper-missing': 'remote.endSeHelper', 'se-denied': 'remote.endSeDenied', 'se-key-invalid': 'remote.endSeInvalid',
  // 사용자 탓이 아니게 끊긴 Mac 확인(다른 확인 창이 취소했거나 차례를 10분 넘게 기다림, 검토). 다시 열면 되므로 [다시 접속]을 둔다
  'se-interrupted': 'remote.endSeInterrupted',
}

/** 끝 줄에 [다시 접속]을 둘지(기획 결정 12/10): 서버 키가 바뀌거나 취소됐을 때와 SE 키·도우미·Secure Enclave 없음은 다시 붙어도 같은 끝이라 숨긴다.
 *  SE 중 se-denied(Touch ID 취소·시간 지남, 다시 누르면 풀림)와 se-interrupted(다른 확인 창과 겹침)만 보인다 */
export function endShowsReconnect(reason: string | null | undefined): boolean {
  if (reason === 'hostkey-changed' || reason === 'hostkey-revoked') return false
  if (reason && SE_END[reason]) return reason === 'se-denied' || reason === 'se-interrupted'
  return true
}

/** ③ 서버 키 창 띄우기(App HostKeyWatch). 닫은 대기는 그때의 at(서버가 새 접속마다 고침)와 함께 기억한다.
 *  같은 at면 다시 띄우지 않고, at가 달라지면(같은 지문으로 다시 접속해 또 기다림) 다시 띄운다(실기 A1: 한 번 닫으면 새로 고침 전까지 안 뜨던 것) */
type HkWait = { host: string; port: number; fp: string; kind: string; via?: string; hop?: string; at?: string }
export const hkKey = (p: HkWait) => `${p.host}:${p.port}:${p.fp}:${p.kind}:${p.via ?? ''}:${p.hop ?? ''}`
export function hkToShow<T extends HkWait>(pending: T[], closed: ReadonlyMap<string, string>): T | undefined {
  return pending.find((p) => { const at = closed.get(hkKey(p)); return at === undefined || at !== (p.at ?? '') })
}
/** 서버 목록에서 사라진 대기는 기억에서도 뺀다(다음 대기는 처음처럼) */
export function hkPrune(closed: ReadonlyMap<string, string>, pending: HkWait[]): Map<string, string> {
  const live = new Set(pending.map(hkKey))
  return new Map([...closed].filter(([k]) => live.has(k)))
}

/** ⑧ SE 「다시 만들기」 응답의 옛 키에서 지울 authorized_keys 줄만 꺼낸다. 서버는 old를 키 객체로 준다
 *  (문자열로 보고 그대로 그리면 React가 객체를 그리다 예외를 내 화면 전체가 하얘졌다, 12/10 실기 B2·B4) */
export function seOldLine(old: unknown): string {
  if (typeof old === 'string') return old
  if (old && typeof old === 'object' && typeof (old as { line?: unknown }).line === 'string') return (old as { line: string }).line
  return ''
}

/** 원격지·그룹 열기 요청 본문. lang은 지금 화면 언어(ko·en·ja·zh-Hans·zh-Hant·es·fr 글자 그대로)로 늘 넣는다:
 *  서버가 휴대폰 본인 확인 시트의 원격 접속 문장을 이 언어로 만든다(빈 값·모르는 값은 서버가 en). 그룹 열기는 o 없이 */
export function openBody(lang: string, o?: { project?: string; agent?: string }): { lang: string; project?: string; agent?: string } {
  return { ...(o?.project ? { project: o.project } : {}), ...(o?.agent ? { agent: o.agent } : {}), lang }
}
