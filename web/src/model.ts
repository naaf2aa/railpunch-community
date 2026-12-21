import type { Output } from './outputs'
// 서버가 생기기 전까지 화면을 움직이는 예시 데이터와 가짜 디스패처.
// 실제 Railpunch 서버가 붙으면 이 파일의 dispatch()가 서버 호출로 바뀐다.
import { locale, t as tr } from './i18n/core'
import type { Question } from './choices'
import type { SessionAsk } from './askRules'
import type { PermInfo } from './permCard'

export type Agent = 'claude' | 'codex' | 'zsh' | 'bash' | 'shell' // shell = 예전 티켓(기본 셸)
export type Status = 'dispatching' | 'needs' | 'queued' | 'running' | 'idle' | 'done'
import { permissionKey, type Permission } from './permission'
import { agentChoicesOf, defaultShellOf, hostNameOf, hostOSOf, type HostOS } from './hostOS'
export type { Permission } from './permission'
/** picked: 사람이 「있는 세션」에서 직접 고름(1.2.0) — 보낼 수 없게 됐으면 새 세션으로 돌리지 않고 보내지 않는다 */
export type Target = 'auto' | 'new' | { continueId: string; picked?: boolean }

/** 공들이기(M1, 설계 「설계/모델 선택 M1」). 서버 tier는 셋이고, 화면 칸은 알아서·빠르게·꼼꼼하게 셋(normal은 「알아서」가 판단·기본값이 없을 때 가는 곳, 기획 12/8) */
export type Tier = 'fast' | 'normal' | 'thorough'
export type TierPick = 'auto' | 'fast' | 'thorough'
export const TIER_PICKS: TierPick[] = ['auto', 'fast', 'thorough']
/** 이 세션의 공들이기를 누가 왜 정했나(meta에 남아 (i)에 그린다). by: user | project | auto, code: 서버 tierReason.code(model이면 why를 그대로) */
export interface TierMark { tier: Tier; by: 'user' | 'project' | 'auto' | string; why?: string; code?: string; /** 고급에서 고른 모델 id·강도(1.1.0) */ model?: string; effort?: string }
/** 세션 상태 model 칸(서버가 실제로 넣은 값). 칸이 없으면 옛 세션이거나 tier를 보내지 않음.
 *  by: user(고급에서 직접 고름) | tier(세 칸 매핑). name·short는 서버 모델 목록에서(화면은 이 값을 그대로 쓴다, 모델 이름을 코드에 두지 않음) */
export interface ModelSel {
  tier?: Tier; tierBy?: string; by?: 'user' | 'tier' | string; model?: string; effort?: string; name?: string; short?: string
  fellBack?: { code: 'rejected' | 'remembered' | 'effort-rejected' | 'effort-remembered' | string; from?: string; at?: string }
}
/** 모델 목록 한 항목(GET /api/models, 원본 railpun.ch/models.json). 순서가 화면 순서 */
export interface ModelInfo { id: string; name: string; short?: string; efforts?: string[]; defaultEffort?: string; source?: string; hidden?: boolean }
export interface AgentModels { installed?: boolean; models: ModelInfo[]; efforts: string[]; tiers?: Partial<Record<Tier, { model?: string; effort?: string }>> }
export interface ModelsOut {
  claude?: AgentModels; codex?: AgentModels
  list?: { version: number; updated?: string; from?: string }
  rejected?: { agent: string; model?: string; effort?: string; until: string }[]
}
/** 모델 하나의 강도 목록: 모델 것이 없으면 에이전트 것(서버 규칙) */
export const effortsOf = (a: AgentModels | undefined, modelId?: string): string[] => {
  const m = modelId ? a?.models.find((x) => x.id === modelId) : undefined
  return m?.efforts?.length ? m.efforts : a?.efforts ?? []
}
export const shownModels = (a: AgentModels | undefined): ModelInfo[] => (a?.models ?? []).filter((m) => !m.hidden)

export interface Project {
  id: string
  /** 다른 Mac(일꾼)의 프로젝트면 그 Mac(여러 Mac, 1.2.0). 대시보드가 묶음 머리 끝에 Mac 칩을 붙인다. id는 remoteId 꼴 */
  mac?: MacTag
  letter: string
  name: string
  keywords: string[]
  dir?: string
  /** 목록에서 뺀 때(?deleted=1 목록에만 있음) */
  deletedAt?: string
  /** 프로젝트를 못 정한 요청이 가는 곳. 언제나 하나 있다. */
  default?: boolean
  /** 이 프로젝트의 에이전트 세션끼리 메시지를 확인 없이 바로 전달 */
  autoSend?: boolean
  /** 자료 경계: 켜면 이 프로젝트 세션은 Railpunch 위키·Git에만 기록(사용자 MCP·커넥터 끔). 기본 꺼짐, 새 세션부터 적용 */
  boundary?: boolean
  /** 휴대폰 입력에도 본인 확인(⑦ phoneGate). 없으면 자료 경계 값을 따른다. 휴대폰에서는 켜기만 */
  phoneGate?: boolean
  /** 노선 동그라미 색(서버가 겹치지 않게 정하고, 사람이 바꿀 수 있다) */
  color?: string
  /** 기본 공들이기(M1). 없으면 「알아서」 */
  tier?: Tier
  /** 종이 색 열쇠(marks.ts TINTS, 1.2.0). 없으면 「없음」. 노선 색 color와 따로 */
  tint?: string
}

export const DEFAULT_ID = 'default'

export interface Route {
  session: string
  reused: boolean
  cleared: boolean
}

/** 서버 Wait.touch(decide_touch.go): 결정마다 열린 Touch ID 창 요청 하나. at은 유닉스 ms */
export interface DecideTouch { seq: number; at: number; why?: 'cancel' | 'fail' | 'timeout' }

export interface Need {
  kind: 'permission' | 'dispatch' | 'dispatchConfirm' | 'question' | 'trust' | 'hooks' | 'decide'
  question: string
  /** 중대 결정(⑦ decide): 걸린 규칙들. question은 서버가 준 명령 본문, reqId는 결정 id */
  rules?: { id: string; text: string }[]
  /** ⑦ 결정: 저절로 거부되는 때(RFC3339·unix ms), 도구 이름 줄, 서브에이전트가 부름. 없으면 그 줄을 숨긴다 */
  exp?: string | number
  tool?: string
  /** ⑦ 명령 원문 전체(8192바이트까지, 제어·양방향 문자만 ⟪U+XXXX⟫). 없으면 text에서 머리를 떼어 쓴다 */
  cmd?: string
  /** 서브에이전트가 부름: agent_type(없으면 agent_id) */
  sub?: string | boolean
  /** ⑦ 그 도구가 도는 작업 폴더(서버 Wait.cwd, 12/11 큰 카드). 옛 서버는 없음 */
  cwd?: string
  /** ⑦: 명령이 너무 길어 허용할 수 없음(허용 단추 숨김) */
  tooLong?: boolean
  /** ⑦ 지금 허용할 수 있는 길(서버 Wait.paths, 안내용): phone=휴대폰 본인 확인 등록 있음, mac=메뉴바 Touch ID(ok·nobar 메뉴바 앱 응답 없음·pending 키 등록 대기·none 키 없음). 옛 서버는 없음 */
  paths?: { phone: boolean; mac: 'ok' | 'nobar' | 'pending' | 'none' }
  /** Mac 화면 [Touch ID로 허용]이 남긴 창 요청(서버 Wait.touch). why 없음 = 메뉴바가 Touch ID 창을 띄우는 중, 있으면 다시 누를 수 있음 */
  touch?: DecideTouch
  /** ⑦ 결정 카드 아래 한 줄(휴대폰 통과가 끝난 연결에서 와서 버려졌을 때 등) */
  note?: string
  /** sub: 단추 아래 줄(「이번 요청 동안 계속 허용」이 무엇을 허용하는지, 규칙·폴더). remember: 「이 프로젝트에서 계속 허용」(폴더 권한 기억, permCard.ts) */
  options: { id: string; label: string; primary?: boolean; sub?: string; remember?: boolean }[]
  /** 서버가 기다리는 요청 번호. 답에 함께 보내야 받아 준다. */
  reqId?: string
  /** 질문이 여러 개이거나 여러 개 고르기면: 버튼 대신 질문 카드로 답한다(choices.ts). */
  questions?: Question[]
  /** 권한 요청의 도구 종류·대상(③ 한 줄 요약, permCard.PermInfo). 옛 서버는 없음 */
  perm?: PermInfo
}

/** 에이전트를 고른 이유(서버 S52 agentReason). until은 ISO 시각(한도가 풀리는 때) */
export interface AgentReason { code: 'pref' | 'limit' | 'model' | string; agent?: 'claude' | 'codex'; until?: string }

/** 디스패처가 에이전트를 고른 기록(세션 meta.dispatch, 서버 S38). by가 auto면 「디스패처: Codex에게 맡김 · why」 */
export interface DispatchMark {
  agent: 'claude' | 'codex'
  by: 'auto' | 'user' | string
  why?: string
  /** 이유 구조(서버 S52). pref·limit이면 화면 언어로 그리고, model이나 없음(옛 서버)이면 why 글자 그대로 */
  reason?: AgentReason
  /** 판단한 에이전트(claude|codex)와 모델 */
  dispatcher?: string
  model?: string
}

/** 요청 시작점과 한도로 멈춤(서버 S39 session.check). 시각은 ISO 문자열, Go 빈 시각(0001-…)은 없음으로 본다 */
export interface StopCheck {
  start?: string
  none?: boolean
  skipped?: number
  stopped?: { reason: string; at: string; until: string; changed: number; files?: string[]; lastMsg?: string }
  resumeAt?: string
  reverted?: string
  handedTo?: string
}
/** 티켓 카드 아래 한 줄용. 멈춘 일·넘긴 일만(시작점 없음 같은 것은 상세 정보에서) */
export function checkLine(c?: StopCheck): string | null {
  if (!c) return null
  if (c.handedTo) return tr('stopped.handedTo', { session: c.handedTo })
  if (!c.reverted && !c.stopped) return null
  const base = c.reverted ? tr('stopped.reverted')
    : !c.stopped || c.stopped.changed < 0 ? tr('stopped.lineNoStart') : tr('stopped.line', { n: c.stopped.changed })
  const at = isoTime(c.resumeAt)
  return at ? `${tr('stopped.resumeAt', { time: clock(at) })} · ${base}` : base
}

/** Go 빈 시각·잘못된 값이면 null */
export const isoTime = (s?: string): number | null => {
  const n = s ? Date.parse(s) : NaN
  return Number.isFinite(n) && n > 946684800000 ? n : null
}

/** 다른 Mac(일꾼) 세션·프로젝트 표시(여러 Mac, DESIGN.md 「여러 Mac」). off = 연결 끊김(마지막 목록), revoked = 일꾼이 끊음 */
export interface MacTag { id: string; short: string; name: string; off?: boolean; revoked?: boolean }
/** GET /api/macs 한 줄(server peers_mac.go macView) */
export interface MacInfo {
  id: string; name: string; short: string
  state: 'confirm' | 'pending' | 'online' | 'offline' | 'revoked' | 'license'
  since?: string; relay?: boolean; rttMs?: number; workerFp?: string; selfFp?: string
}
/** 다른 Mac 세션·프로젝트의 화면 id: 「@<Mac id>:<그 Mac의 id>」. 이 Mac의 같은 번호와 섞이지 않고,
 *  live.ts call·wsURL이 이 꼴을 /api/macs/<Mac id>/… 로 돌린다(이 Mac 세션을 잘못 건드리지 않게) */
export const remoteId = (mac: string, id: string) => `@${mac}:${id}`
export const splitRemote = (id: string | null | undefined): { mac: string; id: string } | null => {
  const m = id ? /^@([A-Za-z0-9_-]+):(.+)$/.exec(id) : null
  return m ? { mac: m[1], id: m[2] } : null
}
/** 다른 Mac 프로젝트 이름(GET /api/macs/{id}/choices). lineOf가 읽는다 */
const REMOTE_PROJ = new Map<string, string>()
export const setRemoteProjectName = (rid: string, name: string) => { REMOTE_PROJ.set(rid, name) }

export interface Ticket {
  id: string
  /** 다른 Mac 세션이면 그 Mac(id·liveId는 remoteId 꼴) */
  mac?: MacTag
  /** 세션 태그(서버 S46 tags.go, W62). 보관해도 남는다 */
  tags?: string[]
  /** 티켓 강조 열쇠(marks.ts MARKS, 1.2.0). 보관해도 남는다 */
  mark?: string
  /** 산출물(서버 S47, W69): 아티팩트·PR·배포·파일 */
  outputs?: Output[]
  /** 이 세션에 일을 맡긴 세션 번호와, 결과를 이미 돌려줬는지(W79: 보관·지우기 경고) */
  replyTo?: string
  /** 서브에이전트(서버 S51, W82): Claude 세션이 한 번이라도 띄웠을 때만. items는 최근 20개, 오래된 것부터 */
  taskLife?: { ticket?: string; history?: string[]; generation?: number; once?: boolean; turns: number; outputBytes: number; continuedFrom?: string }
  subagents?: Subagents
  replied?: boolean
  projectId: string | null
  text: string
  /** 이름을 바꿨으면 처음 요청문 */
  request?: string
  /** Claude 세션 이름(/rename, 예: dg01). 티켓 번호는 식별 코드로 그대로 두고 옆에 보인다 */
  sessionName?: string
  /** Claude 세션 간 메시지 주소(SendMessage의 to, 예: railpunch-93). 세션 안에 claude가 돌 때만 */
  peer?: string
  /** 세션이 실제로 열린 폴더. 프로젝트 폴더가 없어져 서버가 홈으로 대신 열면 다르다 */
  sessionDir?: string
  createdAt: number
  status: Status
  agent: Agent
  /** 디스패처가 에이전트를 고른 기록(W50) */
  dispatch?: DispatchMark
  /** 공들이기를 정한 기록(M1, meta로 저장) */
  tierMark?: TierMark
  /** 서버가 실제로 쓴 공들이기·기본 모델로 돌아감(세션 상태 model, meta에 넣지 않음). 배지는 이것만 본다 */
  model?: ModelSel
  /** 넘겨받은 세션(서버 S39·S52): 원래 세션 번호와 원래 요청(80자). 이름이 「넘겨받음: 요청」 그대로면 화면 언어로 그린다 */
  handoffFrom?: string
  handoffReq?: string
  /** 시작점·한도로 멈춤(서버가 줌, meta에 넣지 않음) */
  check?: StopCheck
  /** 보관 프로세스를 잃은 세션의 복구 상태(서버가 줌, meta에 넣지 않음) */
  /** 사람이 명시로 끝낸 세션(서버 ended). 복구 안내를 숨긴다 */
  ended?: boolean
  recover?: { state: 'reconnecting' | 'unreachable' | 'gone'; mode?: 'agent' | 'shell' | 'none'; why?: string }
  /** 셸 티켓이 처음 실행할 명령. 비면 셸만 연다. */
  cmd?: string
  compactLimit?: number
  permission: Permission
  attachments: string[]
  route?: Route
  need?: Need
  /** Codex 훅 다시 믿기 필요(서버 waiting+hooks). 상태는 쉬는 중으로 두고 한 줄 안내만(hooksTrust.ts) */
  hooksTrust?: boolean
  output: string[]
  doneAt?: number
  /** 훅 없이 셸만 열린 세션이라 일하는지 쉬는지 모름(화면에는 '셸') */
  shellUnknown?: boolean
  dispatched: boolean
  /** 진짜 디스패처가 이 프로젝트·세션으로 보낸 이유(한 문장). */
  why?: string
  /** 이 세션을 만든 세션(맡긴 일·검토 등). 없으면 대시보드 맨 위 칸(뿌리, 1.2.0 dashTree.ts) */
  parentId?: string
  /** 보관함에서 다시 연 세션이면 옛 번호(서버 reopen meta.reopenOf, 1.2.0). 대시보드 나무가 옛 번호의 자식을 이 세션 밑에 붙인다(dashTree.ts) */
  reopenOf?: string
  reopenAncestors?: string[] // reopenOf보다 앞선 번호, 오래된 순
  /** 디스패처가 한 요청을 여러 프로젝트로 나눴을 때 같은 값을 가진다. */
  group?: string
  /** Arena 2단계 계획 비교의 한 안(planSide A=Claude, B=Codex) */
  planId?: string
  planSide?: 'A' | 'B'

  /** 다른 세션에 보낸 메시지. 디스패처 도구가 붙으면 서버가 기록한다. */
  links?: { to: string; note: string; at?: string }[]
  /** 세션 출력에 나온 Claude 아티팩트 주소. */
  artifacts?: string[]
  /** 서버 세션 id. 있으면 진짜 터미널을 띄운다. */
  liveId?: string
  /** 만든 구성원 이름(팀) */
  createdName?: string
  /** 쉬기 시작한 때(IDLE). 24시간 넘으면 끝낼지 제안한다. */
  idleAt?: number
  /** 지금 상태가 된 시각(서버 stateAt, S13부터 상태가 바뀔 때만 적힘). 대시보드 「확인 필요 6분」·확인 필요 순서 */
  stateAt?: number
  /** 메시지함 안 읽음·확인 대기 개수(서버 S20, 없으면 숨김) */
  msgUnread?: number
  msgWaiting?: number
  /** 그중 사람이 눌러야 하는 확인 대기 개수(서버 S22, 없으면 중립 표시) */
  msgPending?: number
  /** 입력창에 치던 글이 있나(서버 S24, 없으면 모름) */
  typing?: boolean
  /** 이지 모드 비서 세션(서버 kind assistant): 보관·지우기·다시 열기를 서버가 409 assistant로 막으므로 메뉴를 숨긴다(끝내기만, 검토 F1) */
  assistant?: boolean
  /** 웹 화면이 아닌 곳(스크립트, 다른 세션)에서 만든 세션이면 만든 쪽(서버가 확인한 값). */
  external?: string
  /** 다른 세션이 이 세션에 보내려고 걸어 둔 메시지(사람이 보내기를 눌러야 전달). */
  /** 세션이 사람에게 연 질문(railpunch_ask, 서버 검토). 있으면 확인 필요 */
  ask?: SessionAsk
  /** 물음표로 끝내고 3분 조용(약한 표시, 확인 필요 아님) */
  askGuess?: boolean
  /** 서브에이전트만 일하는 중(상태는 running, 아이콘·이름만 「두 줄」, subOnly.ts) */
  subOnly?: boolean
  /** 「Chrome 켜기」로 연 세션(서버 chrome: true, chromeRules.ts). 만들 때는 이 값을 실어 보낸다 */
  chrome?: boolean
  /** 1.3.0 원격 세션: 원격지 id(프로젝트 자리에 원격지 동그라미·이름). endReason은 연결 끊김 등 */
  remote?: string
  endReason?: string
  /** 원격 상태 신호(1.3.0): 진행률 0~100, 끝남·실패(done·error), 짐작에서 온 상태(「추정」) */
  progress?: number
  remoteResult?: string
  stateGuess?: boolean
  /** 중대 결정 확인 꺼짐(⑦ gateState dead): 목록·대시보드 한 줄, 세션 띠, 「알아서」·요청 창에서 빠짐 */
  gateDead?: boolean
  /** ⑦ 마지막 결정이 끝난 까닭(allowed|denied|expired|elsewhere|too-long). 카드 자리 4초 줄 */
  decideEnd?: { id?: string; why?: string }
  pending?: { id: string; from: string; text: string; at: string; auto?: boolean; reason?: 'typing' | 'waiting' | 'quiet' | 'quiet-staged' | string; /** 깨우지 않음으로 쌓임(서버 nowake.go) */ quiet?: boolean; /** lite 목록이 본문을 200자로 자름(전체는 api.message) */ textCut?: boolean; human?: boolean; /** 다른 Mac 세션이 보낸 글(⑧): 보낸 Mac 머리글자·세션 번호. 늘 확인 대기, 자동 전달 없음 */ peerMac?: string; peerFrom?: string }[] // human: 사람이 줄 세운 입력. auto: 자동 전달인데 치는 중·권한 창이라 세션이 쉴 때까지 기다림(서버 S16)
}

export const SAMPLE_PROJECTS: Project[] = [
  { id: DEFAULT_ID, letter: tr('model.x'), name: tr('model.default'), keywords: [], default: true },
  // i18n-ok-begin 예시 프로젝트 키워드: 사용자의 한국어 요청과 맞춰 보는 낱말
  { id: 'demo-crm', letter: 'D', name: 'demo-crm', keywords: ['crm', '회원', '예약', '알림톡', '출석', '수강권', '결제'] },
  { id: 'demo-site', letter: 'S', name: 'demo-site', keywords: ['홈페이지', '가격표', '사이트', '랜딩', '소개 페이지'] },
  { id: 'planner', letter: 'P', name: 'planner', keywords: ['플래너', '캘린더', '할 일', '운동', '출퇴근', '위키'] },
  { id: 'sample-blog', letter: 'B', name: 'sample-blog', keywords: ['블로그', '글', '발행', '포스트'] },
  { id: 'gallery-site', letter: 'G', name: 'gallery-site', keywords: ['gallery', '까마귀', '포트폴리오'] },
  // i18n-ok-end
]

export const AGENT_LABEL: Record<Agent, string> = { claude: 'Claude Code', codex: 'Codex', zsh: tr('model.terminalZsh'), bash: tr('model.terminalBash'), shell: tr('model.terminal') }
// 호스트 OS(R35 B7): 시험판 빌드 속성으로 시작하고, /api/me의 os가 오면(setMe) 그 값으로 바꾼다. 휴대폰·허브 화면도 서버 값으로 맞는다.
const builtOS = typeof document === 'undefined' ? '' : document.documentElement.dataset.hostPreview
/** 시험판 빌드(호스트에서 바로 연 화면)인지: 원격·소프트웨어 GPU 대비 그리기 선택용. OS 문구에는 hostName()을 쓴다 */
export const PREVIEW_BUILD = builtOS === 'windows' || builtOS === 'linux'
let HOST_OS: HostOS = 'mac'
function applyHostOS(os: HostOS) {
  HOST_OS = os
  AGENT_LABEL.shell = os === 'windows' ? 'PowerShell' : tr('model.terminal')
}
applyHostOS(hostOSOf(undefined, builtOS))
export const getHostOS = () => HOST_OS
/** 화면에 붙일 호스트 OS 이름(Mac은 빈 문자열 → 「이 Mac」 문구) */
export const hostName = () => hostNameOf(HOST_OS)
export const agentChoices = (): Agent[] => agentChoicesOf(HOST_OS)
export const defaultShell = (): Agent => defaultShellOf(HOST_OS)
/** 요청 창 에이전트 고르기: 「알아서」면 디스패처가 Claude·Codex 중에서 고른다(W50, 서버 S38) */
export type AgentPick = Agent | 'auto'
export const agentPickLabel = (a: AgentPick) => (a === 'auto' ? tr('model.agentAuto') : AGENT_LABEL[a])
export const isShell = (a: AgentPick) => a === 'zsh' || a === 'bash' || a === 'shell'
/** 권한 칸 이름(permission.ts). 「설정 따르기」는 에이전트에 따라 「Claude 설정 따르기」·「Codex 설정 따르기」 */
export const permissionLabel = (p: Permission, agent?: string) => tr(permissionKey(p, agent))

// 프로젝트 목록: 서버가 있으면 서버(~/.hatch/projects.json). 서버가 없을 때만 예시(시연용)를 쓴다.
// 처음엔 '기본'만 두어, 새로고침 때 예시 프로젝트가 잠깐 보이지 않게 한다.
let PROJECTS: Project[] = [SAMPLE_PROJECTS[0]]
const subs = new Set<() => void>()
export const getProjects = () => PROJECTS
export function setProjects(list: Project[]) {
  PROJECTS = list.some((p) => p.default) ? list : [{ id: DEFAULT_ID, letter: tr('model.x'), name: tr('model.default'), keywords: [], default: true }, ...list]
  subs.forEach((f) => f())
}
export function addProject(p: Project) {
  setProjects([...PROJECTS.filter((x) => x.id !== p.id), p])
}
export function subscribeProjects(f: () => void) {
  subs.add(f)
  return () => { subs.delete(f) }
}
export const defaultProject = () => PROJECTS.find((p) => p.default)!

export const project = (id: string | null) => PROJECTS.find((p) => p.id === id)

// 목록에서 뺀 프로젝트(1.2.0, GET /api/projects?deleted=1): 고르기 목록에는 없고, 보관함의 지난 세션 이름·글자·색에만 쓴다
const GONE = new Map<string, Project>()
export function setGoneProjects(list: Project[]) {
  for (const p of list) if (p.deletedAt) GONE.set(p.id, p)
  subs.forEach((f) => f())
}
export const goneProject = (id: string | null) => (id ? GONE.get(id) : undefined)

// 프로젝트마다 지하철 노선처럼 색과 글자 하나를 준다. 빨강(확인 필요)·초록(행동)·보라(대기)는 피한다.
const LINE_COLORS = ['#2c5d9e', '#a05208', '#0f7480', '#8a5a2b', '#5f6a12', '#6b4b8f']
const LINE_OF: Record<string, number> = { 'demo-crm': 0, 'demo-site': 1, planner: 2, 'sample-blog': 3, 'gallery-site': 4 }
export function lineOf(id: string | null): { letter: string; color: string; name: string } {
  if (!id) return { letter: '?', color: '#6b7177', name: tr('model.deciding') }
  const rp = splitRemote(id)
  if (rp) { const l = lineOf(rp.id); return { ...l, name: REMOTE_PROJ.get(id) ?? l.name } }
  const p = project(id) ?? GONE.get(id)
  if (p?.color) return { letter: p.letter, color: p.color, name: p.name }
  if (p?.default) return { letter: p.letter, color: '#5b6268', name: p.name }
  let i = LINE_OF[id]
  if (i === undefined) {
    let h = 0
    for (const c of id) h = (h * 31 + c.charCodeAt(0)) >>> 0
    i = h % LINE_COLORS.length
  }
  return { letter: p?.letter ?? (id.replace(/[^a-z0-9]/gi, '')[0] ?? '?').toUpperCase(), color: LINE_COLORS[i], name: p?.name ?? id }
}

const min = 60_000
const now = Date.now()

export const SAMPLE: Ticket[] = [
  {
    id: 'D-03', projectId: 'demo-crm', text: tr('model.rewriteTheBookingReminder'),
    createdAt: now - 4 * min, status: 'needs', agent: 'claude', permission: 'ask', attachments: [], dispatched: false,
    route: { session: 'D-03', reused: false, cleared: false },
    links: [{ to: 'S-02', note: tr('model.askedToPolishThe') }],
    need: {
      kind: 'permission', question: tr('model.editSrcNotifyTemplates'),
      options: [{ id: 'allow', label: tr('model.allow'), primary: true }, { id: 'allow-all', label: tr('model.allowForThisRequest') }, { id: 'deny', label: tr('model.deny') }],
    },
    output: [tr('model.found3MessageTemplates'), '  src/notify/templates/reservation.ts', '  src/notify/templates/reminder.ts', '  src/notify/templates/cancel.ts', tr('model.rewroteTheClassTomorrow'), tr('model.youHaveAClass'), tr('model.seeYouTomorrowAt')],
  },
  {
    id: 'D-02', projectId: 'demo-crm', text: tr('model.runQaOnThe'),
    createdAt: now - 14 * min, status: 'running', agent: 'claude', permission: 'auto-edit', attachments: [], dispatched: false,
    route: { session: 'D-02', reused: false, cleared: false },
    output: [tr('model.found12Tests'), tr('model.n9Passed3Running')],
  },
  {
    id: 'P-04', projectId: 'planner', text: tr('model.buildAFeatureThat'),
    createdAt: now - 5 * min, status: 'running', agent: 'codex', permission: 'auto-edit', attachments: [], dispatched: true, group: 'g1',
    route: { session: 'P-04', reused: false, cleared: false },
    output: [tr('model.readingTheCalendarIntegration')],
  },
  {
    id: 'S-01', projectId: 'demo-site', text: tr('model.organizeThe30Homepage'),
    createdAt: now - 26 * 60 * min, status: 'done', agent: 'claude', permission: 'ask', attachments: [tr('model.priceListPng')], dispatched: false,
    route: { session: 'S-01', reused: false, cleared: false }, doneAt: now - 25 * 60 * min,
    output: [tr('model.putThePricesInto')],
  },
  {
    id: 'B-07', projectId: 'sample-blog', text: tr('model.resizeTheImagesIn'),
    createdAt: now - 70 * min, status: 'done', agent: 'claude', permission: 'auto-edit', attachments: [], dispatched: true, group: 'g1',
    route: { session: 'B-07', reused: false, cleared: false }, doneAt: now - 58 * min,
    output: [tr('model.resized6ImagesTo')],
  },
]

const EXTRA_SAMPLE: Ticket[] = [
  {
    id: 'D-01', projectId: 'demo-crm', text: tr('model.startTheCrmProject'),
    createdAt: now - 6 * 60 * min, status: 'done', agent: 'claude', permission: 'ask', attachments: [], dispatched: false,
    route: { session: 'D-01', reused: false, cleared: false }, doneAt: now - 5 * 60 * min,
    output: [tr('model.createdTheMemberBooking')],
  },
  {
    id: 'D-04', projectId: 'demo-crm', text: tr('model.addAScreenFor'),
    createdAt: now - 2 * min, status: 'queued', agent: 'claude', permission: 'ask', attachments: [], dispatched: true, parentId: 'D-03',
    route: { session: 'D-04', reused: false, cleared: false },
    output: [tr('useDispatcher.savedOnThisDevice')],
  },
  {
    id: 'S-02', projectId: 'demo-site', text: tr('model.polishThePriceList'),
    createdAt: now - 3 * min, status: 'running', agent: 'claude', permission: 'auto-edit', attachments: [], dispatched: false, parentId: 'S-01',
    route: { session: 'S-01', reused: true, cleared: false },
    links: [{ to: 'D-03', note: tr('model.sentThe3Rewritten') }],
    output: [tr('model.pickedUpFromSession')],
  },
]
SAMPLE.push(...EXTRA_SAMPLE)

export function matchProjects(text: string): Project[] {
  const t = text.toLowerCase()
  return PROJECTS.filter((p) => !p.default && [p.name, ...p.keywords].some((k) => k.length > 1 && t.includes(k.toLowerCase())))
}

// 파생 주소의 숫자는 원본 번호다. 기본번호를 발급할 때는 세지 않는다.
function baseNumber(id: string, letter: string): number {
  const prefix = letter + '-'
  const num = id.slice(prefix.length)
  return id.startsWith(prefix) && /^\d+$/.test(num) ? Number(num) : 0
}

export function nextId(tickets: Ticket[], p: Project): string {
  const nums = tickets.map((t) => baseNumber(t.id, p.letter)).filter((n) => n > 0)
  // 화면 목록에서 빠진 티켓(다른 세션에 이어 보낸 티켓 등)의 번호도 다시 내주지 않는다(12/4 R-03이 여러 장 생긴 사고).
  const n = Math.max(nums.length ? Math.max(...nums) : 0, issued.get(p.letter) ?? 0) + 1
  return `${p.letter}-${String(n).padStart(2, '0')}`
}

const issued = new Map<string, number>() // 글자 → 이 화면에서 내준 가장 큰 번호
/** 티켓 번호를 실제로 썼을 때 부른다. */
export function noteIssued(id: string) {
  const [letter] = id.split('-')
  const n = baseNumber(id, letter)
  if (letter && n > 0 && n > (issued.get(letter) ?? 0)) issued.set(letter, n)
}

/** 쓸 수 있는 시각인가: 0·빈 값·0001년(서버 빈 시각) 같은 2000년 이전 값은 아니다(W41 ②) */
export const realTime = (ms: number | undefined): ms is number => typeof ms === 'number' && Number.isFinite(ms) && ms > 946684800000

export function elapsed(from: number, to = Date.now()): string {
  if (!realTime(from)) return '—'
  const m = Math.max(0, Math.round((to - from) / min))
  if (m < 1) return tr('model.justNow')
  if (m < 60) return tr('model.m', { m })
  const h = Math.round(m / 60)
  if (h < 24) return tr('model.h', { h })
  return tr('model.d', { v: Math.round(h / 24) })
}

export const clock = (ms: number) => !realTime(ms) ? '—' :
  new Date(ms).toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit', hour12: false })

// 기본 프로젝트에 같은 주제의 요청이 쌓이면 프로젝트로 올리자고 제안한다.
// 지금은 낱말을 세는 흉내. 진짜 디스패처가 붙으면 에이전트가 판단한다.
// i18n-ok-begin 사용자의 한국어 요청에서 거르는 낱말
const STOP = new Set(['해줘', '만들어줘', '바꿔줘', '정리해줘', '고쳐줘', '추가해줘', '알려줘', '보여줘', '정리', '수정', '추가', '확인', '그리고', '이거', '저거', '그거', '오늘', '내일', '하나', '같이', '이번', '다시', '전부', '모두', '관련', '파일', '기능', '화면'])
// i18n-ok-end
const TAIL = /(으로|에서|에게|까지|부터|이랑|하고|처럼|보다|을|를|이|가|은|는|에|의|도|로|와|과|랑|만)$/
export function topicWords(text: string): string[] {
  const out = new Set<string>()
  for (const raw of text.toLowerCase().split(/[\s.,!?;:()\[\]{}"'`~·…/]+/)) {
    let w = raw.trim()
    if (w.length > 2) w = w.replace(TAIL, '')
    if (w.length < 2 || STOP.has(w) || /^\d+$/.test(w) || /(해줘|줘|하자|할까)$/.test(w)) continue
    out.add(w)
  }
  return [...out]
}

export interface Promotion { word: string; ticketIds: string[] }
export function suggestPromotion(tickets: Ticket[], dismissed: string[]): Promotion | null {
  const def = defaultProject()
  // 셸 명령은 주제가 아니니 뺀다.
  const pool = tickets.filter((t) => t.projectId === def.id && t.status !== 'dispatching' && !isShell(t.agent))
  const by = new Map<string, string[]>()
  for (const t of pool) for (const w of topicWords(t.text)) by.set(w, [...(by.get(w) ?? []), t.id])
  let best: Promotion | null = null
  for (const [word, ids] of by) {
    if (ids.length < 2 || dismissed.includes(word) || PROJECTS.some((p) => p.name.toLowerCase() === word)) continue
    if (!best || ids.length > best.ticketIds.length) best = { word, ticketIds: ids }
  }
  return best
}

/** 화면에 찍는 티켓 번호. 서버가 자동으로 붙인 긴 번호(s-1796303779919660000)는 앞뒤만 남겨 줄인다. */
export const shortId = (raw: string): string => { const id = splitRemote(raw)?.id ?? raw; return /^s-\d{10,}$/.test(id) ? `s-…${id.replace(/0+$/, '').slice(-4)}` : id }

/** 태그 목록 한 줄(GET /api/tags): live = 세션 목록, shelf = 보관함(휴지통 빼고) 수 */
export interface TagInfo { name: string; order: number; live: number; shelf: number }

export interface ShelfItem {
  generation?: number
  id: string
  /** 세션 종류(서버 easy-F1): "assistant"면 이지 비서. 다시 열기를 숨긴다(shelfReopen.ts). 보통 항목에는 없다 */
  kind?: string
  /** Chrome 켜고 연 세션이었음(서버 chrome.go, 1.2.0). 다시 열 때 그대로 */
  chrome?: boolean
  ticket: string
  project: string
  agent: string
  title: string
  createdAt: string
  endedAt: string
  createdBy?: string
  artifacts?: string[]
  status: 'archived' | 'trash'
  keep?: 'summary' | 'transcript' | 'both'
  building?: boolean
  /** 요약을 시작한 때(3분 넘으면 멈춘 것으로 보고 다시 만들기 버튼) */
  buildAt?: string
  error?: string
  summary?: string
  doc?: string
  claudeSession?: string
  /** Codex 대화 번호(uuid, 12/10부터 서버가 남김). 있으면 「다시 열기」(shelfReopen.ts) */
  codexSession?: string
  deletedAt?: string
  dropTranscript?: boolean
  /** 세션 태그(보관할 때 복사, S46) */
  tags?: string[]
  /** 티켓 강조(보관할 때 복사, 1.2.0) */
  mark?: string
  /** 산출물(S47, 보관할 때 이어짐) */
  outputs?: Output[]
}

export interface WikiNote { project: string; title: string; author: string; updated: string; size: number; /** 본문 판(서버 검토, ① 고치기의 base) */ rev?: string; /** 위키 고정(서버 S12) */ pinned?: boolean; pinnedAt?: string; body?: string; /** 찾기 결과: 맞은 줄 조각과 맞은 자리(코드 포인트 [시작,끝), 서버 S9) */ snippet?: string; hits?: [number, number][]; backlinks?: string[]; pii?: string; piiSuggest?: string; level?: Level }

/** 세션 메시지(서버 S12 messages.go). from·to는 티켓 번호 */
/** 서브에이전트 한 줄(서버 S51). startAt = 맡김, endAt = 결과 돌아옴 */
export interface Subagent { id: string; desc?: string; type?: string; state: 'running' | 'done'; async?: boolean; startAt: string; endAt?: string }
export interface Subagents { running: number; total: number; items: Subagent[] }
export interface Msg {
  id: string; project?: string; from: string; to: string; fromSession?: string; toSession?: string
  text: string; textCut?: boolean; textLen: number; lines: number; at: string; deliveredAt?: string
  /** 입력 맨 앞 표식(결과·끝남 알림). text는 표식 줄 + 본문(서버 messages.go) */
  head?: string
  /** 그 세션의 서브에이전트가 보낸 것이면 서브에이전트 설명(서버 S51, W82) */
  fromAgent?: string
  status: 'pending' | 'auto' | 'delivered' | 'dropped' | 'expired'; via?: 'auto' | 'manual' | 'result'; /** quiet: 깨우지 않음으로 쌓임, quiet-staged: 쌓였던 것을 넣다 Enter가 보류돼 사람 확인으로(서버 nowake.go) */ reason?: 'typing' | 'waiting' | 'quiet' | 'quiet-staged'; level?: string; locked?: boolean
}
/** Mac 상태(서버 S7 GET /api/system). state: ok | warn | bad */
export interface SystemStatus {
  at: string; state: 'ok' | 'warn' | 'bad'
  /** 위키 열쇠 키체인 문제(⑨): denied·waiting·error. 문제가 없으면 없음. 사람 화면에만 */
  wikiKey?: { state: string; msg?: string }
  /** 중대 결정 관문 꺼짐(decide_switch.go): 있으면 서버 상태 상자에 띠. 켜짐이면 없음 */
  decideOff?: { at: string }
  metrics: {
    memPressure?: { v: number; state: string }
    swap?: { used: number; total: number; state: string }
    disk?: { path: string; freeGB: number; pct: number; state: string }[]
    load?: { v: number; cores: number; state: string }
    battery?: { pct: number; charging: boolean; onAC: boolean; state: string }
  }
  sessions: { id: string; ticket: string; rssMB: number; cpu: number }[]
  /** 감춘 기능(server health.go features). multiMac이 true일 때만 여러 Mac 입구를 그린다 */
  features?: { multiMac?: boolean }
  /** 이 휴대폰의 「다른 Mac 세션도 보기」(⑦, 휴대폰에게만). Mac 화면에는 없음(늘 됨) */
  viaMacs?: boolean
  history: { at: string; memPressure: number; swapPct?: number; load?: number }[]
  /** 안내 서버 연결(1.0.5, server/edge.go edgeLink). 안내 서버를 쓰지 않으면 null, 옛 서버는 없음 */
  edge?: EdgeLink | null
  /** 설치 도우미(1.2.0, server setup_install.go): Claude Code·Codex·git 찾은 상태. 사람 화면만, 옛 서버·첫 찾기 전에는 없음 */
  tools?: import('./setupHelp.ts').Tools
}
/** 안내 서버 연결 상태(server/edge.go edgeLink). code는 안내 서버가 닫은 코드(4000·4003·4008·4029), 그 밖의 끊김은 0 */
export interface EdgeLink {
  configured: boolean; connected: boolean; code?: number; reason?: string; message?: string; detail?: string; since?: string
  refused?: boolean; retryAt?: string; reconnecting?: boolean; retryIn?: number; until?: string
}
/** 라이선스·체험 상태(서버 GET /api/license, W52). 시각은 밀리초 */
export interface LicenseInfo {
  direct?: boolean
  edition: 'dev' | 'release' | string
  state: 'dev' | 'licensed' | 'trial' | 'expired' | 'update-expired' | string
  blocked: boolean
  msg?: string
  trialStart?: number
  trialEnd?: number
  daysLeft?: number
  lid?: string
  kind?: string
  updatesUntil?: number
  validUntil?: number
  refresh?: number
  /** 다시 받기 예정이 지나도록 안내 서버에 확인하지 못한 날 수(서버 S56). 0이거나 없으면 표시하지 않음 */
  uncheckedDays?: number
  problem?: string
  /** 구매 주소(서버가 줄 때만, Mac 화면에서만 보임) */
  buyUrl?: string
  /** 휴대폰 중계 사용량·한도(서버 S55, 안내 서버 plan을 받은 뒤만). tier가 없으면(옛 안내 서버) 경우를 가리지 않는다 */
  relay?: RelayInfo
}

/** 이번 달 휴대폰 중계(TURN·안내 서버 중계) 사용량. 바이트. 한도를 넘으면 throttle(끊지 않고 느려짐) */
export interface RelayInfo {
  subscription?: { state: 'renewing' | 'ending' | 'active' | 'processing'; until?: number }
  complimentaryUntil?: number; checkout?: boolean; month: string; used: number; limit: number; throttle: boolean; tier?: 'trial' | 'licensed' | 'expired' | string }

/** 첫 실행 안내용 설치 상태(서버 S37 GET /api/setup, W49) */
export interface SetupInfo {
  edition: 'dev' | 'release' | string
  web: boolean
  envFile: 'missing' | 'ok' | 'unsafe' | 'bad' | string
  cli: Partial<Record<'claude' | 'codex', { found: boolean; path?: string; from?: string }>>
  state?: string
}
/** Mac 상태 기준(서버 S28 GET/PATCH /api/system/prefs, W37). 이름은 서버 확정 전 가정 */
export interface SystemPrefs { recoverNotify: boolean; batteryPct: number; diskPct: number; diskGB: number; /** 첫 실행 둘러보기 기록(서버 T1s). 없으면 아직 안 봄, PATCH null이면 지움 */ tour?: { done: boolean; step: number } | null; /** 설치 도우미 「다시 묻지 않기」(서버 검토). 저장한 적이 없으면 없음 */ setupAsk?: { never: boolean } | null; /** ⌥Space 처음 안내 끝냄(서버 검토, DESIGN ui34). 새 서버는 GET에 늘 실음, 없으면 옛 서버. PATCH는 {done:true}만(되돌리기 없음, 다른 꼴은 400) */ summonTip?: { done: boolean } }
/** 메시지함 상대 묶음 */
export interface MsgPeer { peer: string; last: string; lastText: string; locked?: boolean; unread: number; pending: number; auto: number; readAt?: string; total: number; /** 고정(서버 S27). 옛 서버는 없음 → 고정 단추를 숨긴다 */ pinned?: boolean }

export interface Me { name: string; owner?: boolean; /** 이 Mac의 홈 폴더(끝 / 없음, 서버 P3). via에는 없음 — 경로를 ~로 줄일 때만 쓴다 */ home?: string; /** 호스트 OS(darwin|linux|windows, R35 B7). 옛 서버는 없음 */ os?: string }
/** 4.6 민감도 등급(표시 없음 = 일반) */
export type Level = 'internal' | 'restricted' | 'pii'
export const LEVELS: Level[] = ['internal', 'restricted', 'pii']
export interface PiiMark { id: string; kind: 'wiki' | 'path'; project: string; target: string; by: string; at: string; suggested?: boolean; why?: string; level?: Level }
export interface PiiInfo { marks: PiiMark[] }
export interface WikiComment { id: string; author: string; authorId: string; role: string; text: string; at: string }

// 주인 이름: 서버에 붙은 뒤 /api/me로 채운다(연결 정보 풍선·위키 글쓴이 자리에 보인다).
let ME: Me = { name: tr('model.me') }
const meSubs = new Set<() => void>()
export const getMe = () => ME
export function setMe(m: Me) { ME = m; applyHostOS(hostOSOf(m.os, builtOS)); meSubs.forEach((f) => f()) }
export const subscribeMe = (f: () => void) => { meSubs.add(f); return () => { meSubs.delete(f) } }

export interface PushPrefs { off: Record<string, boolean>; deskOn: boolean }

// Arena 2단계 계획 비교(arena_plan.go)
export interface PlanSide { title: string; gist: string; steps: string[]; risks: string[]; size: string }
export interface PlanInfo {
  id: string; project: string; prompt: string; a: string; b: string; createdName?: string
  status: 'planning' | 'comparing' | 'ready' | 'failed'; error?: string; chosen?: 'A' | 'B'
  card?: { a: PlanSide; b: PlanSide; diffs: string[]; pick: 'A' | 'B' | 'either'; why: string }
}
