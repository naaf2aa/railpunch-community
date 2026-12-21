// 1.3.0 원격지(SSH) 서버 API. 모양은 ② server/remotes.go·① server/ssh_api.go(12/10 대조, 설계 문서).
// 바꾸기·서버 키·Mac 키는 Mac 화면만(휴대폰은 403 remotes-mac-only / mac-only). 휴대폰은 목록 읽기와 열기만.
import { call } from '../live'
import { getLang } from '../i18n/core'
import { openBody } from './rules'

export type RemoteAgent = 'shell' | 'claude' | 'codex'
export type RemoteAuth = 'railpunch' | 'agent' | 'both' | 'se' | 'file' | `file:SHA256:${string}`

export interface Remote {
  id: string
  name: string
  host: string
  port: number
  user: string
  color?: string
  /** 원격 세션 티켓 종이 색(프로젝트 tint와 같은 다섯 값, 없으면 칸 없음, 검토) */
  tint?: string
  tags?: string[]
  dir?: string
  cmd?: string
  agent: RemoteAgent | string
  auth: RemoteAuth | string
  hostKeyFP?: string
  needsHostKey?: boolean
  source?: string
  createdAt?: string
  lastUsed?: string
  /** 마지막 접속 성공·실패 시각과 실패 갈래(다음 판 서버, 서명 밖). 고치면 서버가 비운다 */
  lastOK?: string
  lastFail?: string
  lastFailKind?: string
  /** 점프용 줄 요약(Mac 화면 목록에만) */
  jl?: { pending?: boolean; changed?: boolean; gone?: boolean }
  /** 서명이 맞나(false면 「바뀐 원격지 — 다시 확인」, 열기 409 remote-recheck) */
  verified: boolean
  /** 접속하면 실행되는 최종 명령(빈 값 = 로그인 셸). 시작 명령과 에이전트 기본값을 서버가 합친 값 */
  runs: string
  /** 거쳐 갈 원격지 id(ProxyJump, 깊이 1). 빈 값이면 바로 */
  jump?: string
  /** 거쳐 갈 원격지 이름(서버가 채움) */
  jumpName?: string
  /** 다시 확인이 필요한 곳: target|jump|group */
  which?: string
  /** 속한 그룹 id(하나만) */
  group?: string
  /** 그룹에서 물려받은 것까지 합친 실제 값(②). runs는 위 runs와 같다 */
  effective?: { dir: string; cmd: string; agent: string; runs: string }
  from?: { dir?: 'self' | 'group'; cmd?: 'self' | 'group'; agent?: 'self' | 'group' }
}

/** 원격지 그룹(② 「설계/1.3.0 점프·그룹」): 시작 폴더·명령·에이전트만 물려준다. 색은 없다 */
export interface RemoteGroup { id: string; name: string; dir?: string; cmd?: string; agent?: string; verified?: boolean }
export interface GroupInput { name: string; dir: string; cmd: string; agent: RemoteAgent | '' }
export type GroupOpenResult = { id: string; result: 'opened' | 'recheck' | 'hostkey-unapproved' | 'gate-required' | 'failed' | string; session?: string }

export interface RemoteList {
  remotes: Remote[]
  groups?: RemoteGroup[]
  /** 서명 열쇠(키체인)를 얻었나. false면 바꾸기가 503 */
  keyOK: boolean
  broken?: boolean
  /** 이 판에 관문(본인 확인) 코드가 있나. 기기마다 켜졌는지는 관문이 안다 */
  phoneOpen: boolean
  /** 이 판에 SSH 접속이 있나(없으면 열기 501) */
  sshReady: boolean
}

export interface RemoteInput {
  name: string
  host: string
  port: number
  user: string
  color: string
  /** 종이 색: yellow·sky·pink·mint·lavender, "" = 없음(목록 밖이면 400 remote-tint) */
  tint: string
  tags: string[]
  dir: string
  cmd: string
  /** "" = 그룹에서 물려받음 */
  agent: RemoteAgent | ''
  auth: RemoteAuth
  jump: string
  group: string
}

/** ⑧ Secure Enclave 키(「설계/1.3.0 Secure Enclave 키」): available=false면 이 Mac에 없음. presence = 서명할 때마다 Touch ID */
export interface SeKey { available: boolean; line?: string; fp?: string; created?: string; presence?: boolean }
/** ① 점프로 쓰이는 원격지의 authorized_keys 줄(대상으로 잇기만 허용하는 permitopen 붙은 줄) */
export interface JumpLine {
  id: string; name: string; auth: string; verified?: boolean
  /** 이 줄이 이어 줄 수 있는 대상 「주소:포트」 */
  permit: string[]
  /** Railpunch 키 줄(auth railpunch·both) */ line?: string
  /** Touch ID 키 줄(auth se) */ seLine?: string
  /** 점프용 옵션 글 전체(줄이 있을 때마다). agent면 사용자 키 줄 맨 앞에 opts + 공백 */ opts?: string
  /** 서명이 깨져 줄에서 뺀 대상 수 */ recheck?: number
  /** 주소에 줄을 깨뜨릴 글자가 있어 뺀 대상 수 */ badHost?: number
  /** 지금 점프용 옵션의 합. 더는 점프가 아니면 빈 값 */ sum?: string
  /** 아직 「넣었음」을 받지 않았거나 줄이 바뀜 */ pending?: boolean
  /** 받은 뒤 대상 주소·포트나 거쳐 가는 원격지가 바뀜 */ changed?: boolean
}
export interface SshKey { line: string; public: string; fp: string; created: string; mac: string; remove: string; se?: SeKey; jumps?: JumpLine[] }
/** ① hop: 점프 호스트 키인지 대상 키인지, via: 점프를 거친 대상이면 점프 원격지 id(바로 붙거나 점프 홉이면 빈 값). approve·forget에 그대로 넘긴다 */
export interface HostKeyPending { host: string; port: number; type: string; fp: string; kind: 'new' | 'changed'; old?: string; conflict?: boolean; remotes?: string[]; at?: string; hop?: 'jump' | 'target'; via?: string }
export interface HostKeys { approved: { host: string; port: number; type: string; fp: string; via?: string }[]; pending: HostKeyPending[] }
export interface AgentKeys { sock: boolean; keys: { comment: string; type: string; fp: string }[]; error?: string }
export interface SshCandidate { alias: string; host: string; user: string; port: number; valid?: boolean; reason?: string; imported?: boolean; jump?: string; jumpProblem?: 'unregistered' | 'complex' | string; proxyCommand?: boolean }
export interface SshConfig { candidates: SshCandidate[]; ignored?: Record<string, number>; other?: number; keyLike?: boolean; missing?: boolean }

const j = (v: unknown) => JSON.stringify(v)
const rid = (id: string) => `/api/remotes/${encodeURIComponent(id)}`
const gid = (id: string) => `/api/remote-groups/${encodeURIComponent(id)}`

export const remoteApi = {
  list: (tk: string) => call<RemoteList>(tk, '/api/remotes'),
  add: (tk: string, r: RemoteInput) => call<Remote>(tk, '/api/remotes', { method: 'POST', body: j(r) }),
  edit: (tk: string, id: string, r: Partial<RemoteInput>) => call<{ remote: Remote; hostKeyReapprove?: boolean }>(tk, rid(id), { method: 'PATCH', body: j(r) }),
  /** 서명이 틀린 항목: 화면에 보인 값 그대로 다시 서명(값이 그사이 바뀌었으면 409) */
  /** ② 아홉 칸: host·port·user·dir·cmd·agent·auth·jump·group */
  confirm: (tk: string, id: string, r: Pick<Remote, 'host' | 'port' | 'user' | 'dir' | 'cmd' | 'agent' | 'auth' | 'jump' | 'group'>) =>
    call<{ remote: Remote; changed: boolean }>(tk, `${rid(id)}/confirm`, { method: 'POST', body: j({ host: r.host, port: r.port, user: r.user, dir: r.dir ?? '', cmd: r.cmd ?? '', agent: r.agent, auth: r.auth, jump: r.jump ?? '', group: r.group ?? '' }) }),
  /** DESIGN: 지우면 저장한 서버 키도 같이 지운다 */
  /** hostKeyShared: 같은 서버(주소·포트·경유)를 다른 원격지가 써서 known_hosts 줄을 남김(forgotHostKey false, 검토) */
  remove: (tk: string, id: string) => call<{ ok: boolean; forgotHostKey?: boolean; hostKeyShared?: boolean }>(tk, rid(id), { method: 'DELETE', body: j({ forgetHostKey: true }) }),
  /** agent: 이번 열기에만 에이전트 바꾸기(유효 시작 명령이 비었을 때만, 아니면 400 remote-agent-cmd) */
  /** lang: 지금 화면 언어. 서버가 휴대폰 본인 확인 시트 문장(gate ref)을 이 언어로 만든다(검토, 12/10) */
  open: (tk: string, id: string, o?: { project?: string; agent?: RemoteAgent }) => call<{ id: string }>(tk, `${rid(id)}/open`, { method: 'POST', body: j(openBody(getLang(), o)) }),
  groupAdd: (tk: string, g: GroupInput) => call<RemoteGroup>(tk, '/api/remote-groups', { method: 'POST', body: j(g) }),
  groupEdit: (tk: string, id: string, g: Partial<GroupInput>) => call<RemoteGroup>(tk, gid(id), { method: 'PATCH', body: j(g) }),
  groupRemove: (tk: string, id: string) => call<{ ok: boolean }>(tk, gid(id), { method: 'DELETE' }),
  groupConfirm: (tk: string, g: RemoteGroup) => call<{ group: RemoteGroup; changed?: boolean }>(tk, `${gid(g.id)}/confirm`, { method: 'POST', body: j({ dir: g.dir ?? '', cmd: g.cmd ?? '', agent: g.agent ?? '' }) }),
  /** 그룹 모두 접속(10곳까지, 넘으면 409 group-too-big). 하나가 실패해도 나머지는 연다 */
  groupOpen: (tk: string, id: string) => call<{ results: GroupOpenResult[] }>(tk, `${gid(id)}/open`, { method: 'POST', body: j(openBody(getLang())) }),
  /** 원격 세션 첨부(③): Mac에 올린 파일·묶음을 SFTP로 원격 /tmp에 → 원격 경로 */
  /** ③ 원격 첨부: /api/uploads 마지막 조각 답의 id·묶음 id(합쳐 200개까지) → 고른 순서대로 원격 경로. 묶음은 맨 위 조각마다 하나 */
  attach: (tk: string, sid: string, uploads: string[], groups: string[]) => call<{ paths: string[] }>(tk, `/api/sessions/${encodeURIComponent(sid)}/remote-attach`, { method: 'POST', body: j({ uploads, groups }) }),
  sshConfig: (tk: string) => call<SshConfig>(tk, '/api/remotes/sshconfig'),
  importHosts: (tk: string, hosts: string[]) => call<{ results: { alias: string; result: string; id?: string }[]; hostKeyReapprove?: boolean }>(tk, '/api/remotes/import', { method: 'POST', body: j({ hosts }) }),
  key: (tk: string) => call<SshKey>(tk, '/api/ssh/key'),
  /** 점프용 줄을 서버에 넣었음(Mac 화면만). 그사이 줄이 바뀌면 409 jumpline-changed */
  jumpAck: (tk: string, id: string, sum: string) => call<unknown>(tk, '/api/ssh/jumplines/ack', { method: 'POST', body: j({ id, sum }) }),
  hostKeys: (tk: string) => call<HostKeys>(tk, '/api/ssh/hostkeys'),
  approve: (tk: string, p: { host: string; port: number; fp: string; via?: string }) => call<{ ok: boolean }>(tk, '/api/ssh/hostkeys/approve', { method: 'POST', body: j({ host: p.host, port: p.port, fp: p.fp, via: p.via ?? '' }) }),
  forget: (tk: string, p: { host: string; port: number; via?: string }) => call<{ ok: boolean }>(tk, '/api/ssh/hostkeys/forget', { method: 'POST', body: j({ host: p.host, port: p.port, via: p.via ?? '' }) }),
  seCreate: (tk: string, presence: boolean) => call<{ se?: SeKey }>(tk, '/api/ssh/se/create', { method: 'POST', body: j({ presence }) }),
  /** 서버 응답은 { se: 새 키, old?: 옛 키(SeKey 꼴, 공개키가 바뀌었을 때만) } */
  seRegenerate: (tk: string, presence: boolean) => call<{ se?: SeKey; old?: SeKey }>(tk, '/api/ssh/se/regenerate', { method: 'POST', body: j({ presence }) }),
  agentKeys: (tk: string) => call<AgentKeys>(tk, '/api/ssh/agentkeys'),
}
