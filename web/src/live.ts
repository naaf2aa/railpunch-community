// Railpunch 서버(0단계)와 이야기하는 부분. 서버가 없거나 토큰이 없으면 샘플 데이터로 돌아간다.
import { recoverKey, recoverOf, reviveBase } from './recoverRules.ts'
import { isHooksWait } from './hooksTrust.ts'
import { decideSame } from './gate/decideText.ts'
import type { AskBody, SessionAsk } from './askRules'
import { isShell, splitRemote, type MacInfo, type Level, type PlanInfo, type PushPrefs, type Me, type Need, type PiiInfo, type PiiMark, type Project, type ShelfItem, type Ticket, type WikiComment, type WikiNote, type Msg, type MsgPeer, type SystemStatus, type SystemPrefs, type SetupInfo, type LicenseInfo, type TagInfo, type Subagents, type AgentReason, type DecideTouch } from './model'
import type { Output } from './outputs'
import { suggestLabel, type PermOpt, type Question } from './choices'
import { permOptionsOf, type PermInfo } from './permCard'
import { ApiError, apiError, edgePath, link, loadPaired } from './rtcLink'
export { ApiError } from './rtcLink'
import { getLang, t as tr, type Key } from './i18n/core'
import { handoffRawText, handoffShown } from './handoff'
import { toPermission } from './permission'

const SESSION_KEY = 'rp.session'
export const SESSION = 'session'

let urlToken = (() => {
  const q = new URLSearchParams(location.search)
  const value = q.get('token')
  try { localStorage.removeItem('hatch.token') } catch { /* 저장소 없음 */ }
  if (q.has('token')) {
    q.delete('token')
    history.replaceState(null, '', location.pathname + (q.size ? `?${q}` : '') + location.hash)
  }
  return value
})()
let loggedIn: Promise<void> | null = null

export function loginFromURL() {
  if (urlToken) {
    loggedIn ??= login(urlToken)
    urlToken = null
  }
  return loggedIn
}

async function login(token: string) {
  const r = await fetch('/api/login', { method: 'POST', redirect: 'error', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ token }) })
  if (!r.ok) throw new Error(tr('live.tokenDoesntMatch'))
  const { session } = await r.json()
  if (typeof session !== 'string' || !session) throw new Error(tr('live.tokenDoesntMatch'))
  localStorage.setItem(SESSION_KEY, session)
}

function webSession() {
  try { return localStorage.getItem(SESSION_KEY) } catch { return null }
}

function clearSession(session: string | null) {
  if (session && webSession() === session) localStorage.removeItem(SESSION_KEY)
}

export async function sessionFetch(path: string, init?: RequestInit, reloadOnUnauthorized = false) {
  const session = webSession()
  const headers = new Headers(init?.headers)
  if (session) headers.set('Authorization', `Session ${session}`)
  const r = await fetch(path, { ...init, headers, redirect: 'error' })
  if (r.status === 401) {
    clearSession(session)
    if (reloadOnUnauthorized && !webSession()) location.reload()
  }
  return r
}

export async function logout() {
  const session = webSession()
  const r = await sessionFetch('/api/logout', { method: 'POST' })
  if (!r.ok && r.status !== 401) throw apiError(r.status, await r.text(), tr('live.serverResponded', { status: r.status }))
  clearSession(session)
}

export interface LiveSession {
  id: string
  /** 세션 종류: 없음 = 보통 | assistant(이지 모드 비서, Mac마다 하나, 서버 easy.go). 보통 목록에서는 빠지고 자세히 보기로만 온다 */
  kind?: string
  project: string
  agent: string
  /** lite(1.2.1)에서는 meta.text가 있으면 빠진다. toTicket은 meta.text를 먼저 본다 */
  prompt?: string
  meta?: Partial<Ticket>
  /** 시작점·한도로 멈춤(S39) */
  check?: import('./model').StopCheck
  /** 보관 프로세스를 잃은 세션(서버 recover_session.go): reconnecting | unreachable | gone, gone일 때 방법과 못 여는 까닭 */
  recover?: string
  recoverMode?: string
  recoverWhy?: string
  createdAt: string
  /** lite(1.2.1)에서는 끝나지 않은 세션이면 빠진다(끝난 세션의 doneAt에만 씀) */
  lastOutput?: string
  exited: boolean
  exitCode: number
  artifacts?: string[]
  state?: 'working' | 'waiting' | 'idle'
  wait?: { kind: 'permission' | 'question' | 'trust' | 'hooks' | 'decide'; rules?: { id: string; text: string }[]; note?: string; exp?: string | number; tool?: string; cmd?: string; sub?: string | boolean; cwd?: string; tooLong?: boolean; paths?: { phone: boolean; mac: 'ok' | 'nobar' | 'pending' | 'none' }; touch?: DecideTouch; text: string; options?: string[]; reqId?: string; manual?: boolean; suggest?: PermOpt[]; questions?: Question[]; hooked?: boolean; /** 권한 요청 도구 종류·대상(③, 검토 P2). decide의 tool(도구 이름 글)과 같은 칸이라 permission일 때만 종류로 읽는다 */ target?: string; targets?: number; mcpServer?: string; outside?: boolean; dirs?: { path: string; rememberable?: boolean; reason?: string }[] }
  stateAt?: string
  links?: { to: string; note: string; at: string }[]
  /** 열린 질문(railpunch_ask, 검토)·물어본 듯(askGuess) */
  ask?: SessionAsk
  askGuess?: boolean
  /** 본 세션은 쉬고 서브에이전트만 돈다(state working, 서버 검토 1.2.0) */
  subOnly?: boolean
  /** claude --chrome으로 연 세션(서버 chrome.go, 1.2.0) */
  chrome?: boolean
  /** 1.3.0 원격 세션(agent "ssh"): 원격지 id. 끝 이유는 연결 끊김 등일 때만(원격 셸이 스스로·사람이 끝내면 없음) */
  remote?: string
  endReason?: 'remote-lost' | 'hostkey-wait' | 'hostkey-changed' | 'connect-failed' | string
  /** 원격 상태 신호(1.3.0 OSC 7501, ①): 진행률 0~100(모르면 없음), 끝남·실패(state는 idle), 짐작에서 온 상태 */
  progress?: number
  result?: 'done' | 'error' | string
  stateGuess?: boolean
  /** 중대 결정 관문(⑦): "" 모름 | ok | dead(훅 없이 도구가 돎). dead일 때만 화면에 보인다 */
  gateState?: string
  /** ⑦ 마지막 결정이 끝난 까닭(잠깐 실림) */
  decideEnd?: { id?: string; why?: string }
  pending?: { id: string; from: string; text: string; at: string; auto?: boolean; reason?: 'typing' | 'waiting' | 'quiet' | 'quiet-staged' | string; /** 깨우지 않음으로 쌓임(서버 nowake.go) */ quiet?: boolean; /** lite 목록이 본문을 200자로 자름(전체는 api.message) */ textCut?: boolean; human?: boolean; /** 다른 Mac 세션이 보낸 글(⑧): 보낸 Mac 머리글자·세션 번호. 늘 확인 대기, 자동 전달 없음 */ peerMac?: string; peerFrom?: string }[] // human: 사람이 확인 필요 세션에 보내 줄 선 입력(서버 검토, 1.2.0). auto: 자동 전달인데 치는 중·권한 창이라 세션이 쉴 때까지 기다림(서버 S16)
  createdBy?: string
  ended?: boolean
  claudeSession?: string
  /** Claude에서 /rename으로 붙인 세션 이름(server/sessname.go) */
  name?: string
  /** 세션 태그(S46) */
  tags?: string[]
  mark?: string // 티켓 강조 열쇠(marks.go, 1.2.0)
  /** 산출물(S47) */
  outputs?: Output[]
  /** 맡긴 세션(MCP request·review로 만들어짐): 끝나면 결과를 이 세션에 돌려준다. replied면 이미 돌려줌(W79) */
  replyTo?: string
  taskLife?: Ticket['taskLife']
  subagents?: Subagents
  replied?: boolean
  /** 이 세션 안에서 도는 claude의 세션 간 메시지 주소(예: railpunch-93, server/peers.go) */
  peer?: string
  createdName?: string
  /** 세션을 연 폴더(server/session.go Dir) */
  dir?: string
  /** 메시지함 안 읽음·확인 대기 개수(서버 S20). 옛 서버는 없음 */
  msgUnread?: number
  msgWaiting?: number
  /** 그중 확인 대기(pending)만(서버 S22) */
  msgPending?: number
  /** 입력창에 치던 글이 있나(서버 S24). 옛 서버는 없음 */
  typing?: boolean
  /** 공들이기(M1, server model.go). 칸이 없으면 옛 세션 */
  model?: import('./model').ModelSel
}

export interface DispatchOut {
  tasks: { project: string; text: string; reuse: string; sameTask?: boolean; clear: boolean; why: string; agent?: 'claude' | 'codex'; agentBy?: string; agentWhy?: string; agentReason?: AgentReason; tier?: import('./model').Tier; tierBy?: string; tierWhy?: string; tierReason?: { code: string } }[]
  ask: string
  model: string
  ms: number
  /** 판단한 에이전트(claude|codex), Claude 실패로 Codex가 대신했으면 이유, Codex가 판단했으면 확인받기(S38) */
  by?: string
  fellBack?: string
  confirm?: boolean
}

export type Live = { ok: true; token: string } | { ok: false; reason: 'no-server' | 'no-token' | 'bad-token' | 'unpaired' | 'forgotten' | 'mac-off' | 'pending' }

/** 토큰 대신 쓰는 표시: 휴대폰이 Mac에 직접 연결(WebRTC)로 붙었을 때. 요청은 데이터 채널로 간다. */
export const RTC = 'rtc'

/** 다른 Mac 세션 경로(id가 remoteId 꼴 「@<Mac>:<id>」)를 주인 서버의 일꾼 다리로 돌린다: /api/sessions/<@m:id>… → /api/macs/<m>/api/sessions/<id>…
 *  그래서 세션 하나를 다루는 화면 코드가 그대로 그 Mac 세션에 간다. 이 Mac의 같은 번호 세션을 건드리지 않는다 */
// Mac id는 영숫자·_·-만 받는다(「..」 같은 값이 /api/macs/../api/sessions/…로 정규화되어 이 Mac 세션으로 가지 않게). 꼴이 다르면 돌리지 않는다(서버가 404)
export const macPath = (path: string) => path.replace(/^\/api\/sessions\/%40([A-Za-z0-9_-]+)%3A([^/?]+)/, (_, m, id) => `/api/macs/${encodeURIComponent(m)}/api/sessions/${id}`)

export async function call<T>(tk: string, rawPath: string, init?: RequestInit): Promise<T> {
  const path = macPath(rawPath)
  if (tk === RTC) return link.request<T>(init?.method ?? 'GET', path, typeof init?.body === 'string' ? JSON.parse(init.body) : undefined)
  const headers = new Headers(init?.headers)
  if (!headers.has('Content-Type')) headers.set('Content-Type', 'application/json')
  if (!headers.has('X-Lang')) headers.set('X-Lang', getLang())
  const r = await sessionFetch(path, { ...init, headers }, true)
  if (!r.ok) throw apiError(r.status, await r.text(), tr('live.serverResponded', { status: r.status }))
  return (r.headers.get('Content-Type')?.includes('json') ? r.json() : r.text()) as Promise<T>
}

/** 짝 맺은 휴대폰 하나(server/rtc.go rtcDevice). 시각은 RFC3339, 0001-…은 없음 */
export interface RtcDevice { id: string; name: string; pairedAt?: string; lastSeen?: string; pending?: boolean; kind?: string; origin?: string; pub?: string; /** ⑦ 이 휴대폰이 주인을 거쳐 다른 Mac 세션도 봄(이 Mac 화면에서만 켬) */ viaMacs?: boolean; /** 다루는 Mac(kind 'mac'): 그 Mac을 거친 휴대폰을 받지 않음(via-off, 1.2.0). 바꾸기는 api.peerVia */ noVia?: boolean; /** 기기 지문 「ABCD-EF01」(공개 열쇠 sha256 앞 4바이트, 짝 정리 1.2.0) */ fp?: string; /** 1.3.0 짝 기기 줄: 짝 맺을 때 웹이 보낸 OS·브라우저 이름(옛 기록은 없음) */ client?: { os?: string; browser?: string; home?: boolean }; /** 사용자가 붙인 이름(없으면 name) */ label?: string; /** origin 호스트가 railpun.ch·*.railpun.ch가 아님 */ testOrigin?: boolean }

export async function connect(): Promise<Live> {
  // 안내 서버(Workers)에서 열렸으면 {via:'edge'}, Mac이 꺼져 있으면 503. Mac 서버에서 직접 열렸으면 {stage}.
  let health = false
  let edge = false
  let macOff = false
  // 짝 정보를 먼저 읽는다: Mac별 길(perMac)이면 health도 ?mac=로 물어야 그 Mac을 본다(옛 길 health는 503).
  // iOS 홈 화면 웹 앱은 Safari와 저장소가 따로라 처음엔 짝 정보가 없다(12/6 다시 짝 맺기 날 「PWA에선 Mac 꺼짐」)
  const paired = await loadPaired()
  try {
    const h = await sessionFetch(edgePath('/api/health', paired))
    health = h.ok
    macOff = h.status === 503
    if (h.ok) edge = (await h.json() as { via?: string }).via === 'edge'
  } catch { /* 서버 없음 */ }
  const hadLogin = Boolean(urlToken || loggedIn || webSession())
  if (health && !edge) {
    try {
      await loginFromURL()
      if (webSession() && (await sessionFetch('/api/sessions')).ok) return { ok: true, token: SESSION }
    } catch { /* 아래로 */ }
  }
  // 휴대폰: Mac에 직접 연결(WebRTC)만. 짝은 QR이나 6자리 번호로 맺는다(12/4 Cloudflare 로그인·Tunnel 길 없앰).
  if (paired && (health || macOff)) {
    try {
      await link.start(paired, 8000)
      return { ok: true, token: RTC }
    } catch {
      const pending = /승인/.test(link.state.note ?? '')
      const forgotten = link.lastCode === 'unpaired' // Mac이 이 기기를 모른다(서명 없는 응답이라 짝 정보는 지우지 않았다)
      link.stop()
      if (forgotten) return { ok: false, reason: 'forgotten' }
      if (pending) return { ok: false, reason: 'pending' }
    }
  }
  // 503은 안내 서버에서만 온다. 짝 정보가 없으면 「Mac 꺼짐」이 아니라 짝 맺기 화면
  if (macOff) return { ok: false, reason: paired ? 'mac-off' : 'unpaired' }
  if (edge) return { ok: false, reason: paired ? 'mac-off' : 'unpaired' }
  return { ok: false, reason: health ? (hadLogin ? 'bad-token' : 'no-token') : 'no-server' }
}


/** 휴대폰 입력 관문(⑦ phoneGate): 403 gate-required면 본인 확인(kind input·answer, ref = 세션 id)을 받고 한 번 다시 보낸다.
 *  시트는 App의 GateAskHost가 setGateAsker로 맡는다(live.ts는 화면을 모른다). Mac 화면은 관문을 거치지 않는다 */
const GATE_IN_ERR: Record<string, Key> = { 'decide-pending': 'gate.decidePending', 'gate-none': 'gate.inputNone', 'gate-locked': 'gate.errLocked' }
let gateAsker: ((kind: 'input' | 'answer', ref: string) => Promise<boolean>) | null = null
export function setGateAsker(f: typeof gateAsker) { gateAsker = f }
async function gated<T>(tk: string, kind: 'input' | 'answer', ref: string, fn: () => Promise<T>): Promise<T> {
  try { return await fn() } catch (e) {
    if (e instanceof ApiError && GATE_IN_ERR[e.reason ?? '']) throw new ApiError(tr(GATE_IN_ERR[e.reason!]), e.status, e.reason, e.data)
    if (tk !== RTC || !gateAsker || !(e instanceof ApiError) || e.reason !== 'gate-required') throw e
    // 서버가 403 본문에 kind·ref를 싣는다(⑦). 그대로 begin에 넣는다
    const k = e.data?.kind === 'answer' || e.data?.kind === 'input' ? e.data.kind : kind
    const r = typeof e.data?.ref === 'string' && e.data.ref ? e.data.ref : ref
    if (!r || !(await gateAsker(k, r))) throw e
    return await fn()
  }
}

/** 올린 파일(마지막 조각 응답). 묶음이면 group·groupPath(서버 S31) */
/** phonegate 답: 바로 바뀌면 {ok,on}, Mac 화면의 끄기는 202 신청 {state:"pending", until, ref, nonce, hash}(⑧).
 *  nonce가 있으면 Mac 키가 있어 메뉴바가 Touch ID로 끈다(웹은 서명하지 않음). until이 0001년이면 기다림 효력 없음 */
export interface DecideReq { ref: string; kind: 'phonegate-off' | 'mackey'; name: string; at?: string; until?: string; /** 신청한 Mac 이름(⑦) */ mac?: string; /** mackey: 지문 앞 16자(hex) */ fp?: string }
export interface PhoneGateOut { ok?: boolean; on?: boolean; state?: 'pending'; until?: string; ref?: string; nonce?: string; hash?: string; phone?: boolean; macKey?: boolean }
export interface Uploaded { id: string; path?: string; name?: string; size?: number; group?: string; groupPath?: string }

/** 파일 올리기(server/uploads.go). 휴대폰 데이터 채널의 한 메시지 크기에 걸리지 않게 48KB 조각으로.
 *  묶음(S31): 첫 조각에 group(끌어 놓을 때마다 새 id)과 rel(폴더 안 상대 경로, / 구분) */
async function uploadFull(tk: string, file: Blob, name: string, opt?: { group: string; rel?: string }): Promise<Uploaded> {
  const buf = new Uint8Array(await file.arrayBuffer())
  const CH = 48 * 1024
  let id = ''
  for (let i = 0; i === 0 || i < buf.length; i += CH) {
    let bin = ''
    for (const b of buf.subarray(i, i + CH)) bin += String.fromCharCode(b)
    const last = i + CH >= buf.length
    const first = i === 0 && opt ? { group: opt.group, ...(opt.rel ? { rel: opt.rel } : {}) } : {}
    const out = await call<Uploaded>(tk, '/api/uploads', { method: 'POST', body: JSON.stringify({ id, name, type: file.type, data: btoa(bin), last, ...first }) })
    id = out.id
    if (last) return out
  }
  return { id }
}
/** 새 요청 이미지 올리기: 저장된 경로만 */
async function upload(tk: string, file: Blob, name: string): Promise<string> {
  return (await uploadFull(tk, file, name)).path ?? ''
}

/** 요청 글 끝에 붙이는 첨부 안내(에이전트가 읽는 글이라 한국어 그대로, 앱 Store.swift와 같은 문구) */
export const attachNote = (paths: string[]) => paths.length ? `\n\n첨부 이미지(파일을 열어 보세요):\n${paths.map((p) => `- ${p}`).join('\n')}` : '' // i18n-ok

export const api = {
  upload,
  uploadFull,
  projectEdit: (tk: string, id: string, patch: { name?: string; letter?: string; color?: string }) =>
    call<Project>(tk, `/api/projects/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(patch) }),
  rename: (tk: string, id: string, title: string) => call<{ ok: boolean; title: string; request: string }>(tk, `/api/sessions/${encodeURIComponent(id)}/title`, { method: 'POST', body: JSON.stringify({ title }) }),
  sessions: (tk: string) => call<LiveSession[]>(tk, '/api/sessions'),
  /** 이지 비서 세션까지(서버 ?assistant=1). 보통 목록에 없는 비서 세션을 열 때만(SoloSession useAssistantTicket) */
  sessionsAll: (tk: string) => call<LiveSession[]>(tk, '/api/sessions?assistant=1'),
  /** 줄인 목록(1.2.1 ②): 판이 같으면 {same,v}. 예전 서버는 배열이나 {v,sessions}(전체 모양). sessList.readList로 읽는다 */
  sessionsLite: (tk: string, v: string) => call<unknown>(tk, `/api/sessions?lite=1&v=${encodeURIComponent(v)}`),
  // 여러 Mac(1.2.0, server peers_mac.go). Mac 화면 전용: 휴대폰(RTC)에서는 부르지 않는다
  macs: (tk: string) => call<MacInfo[]>(tk, '/api/macs'),
  macSessions: (tk: string, id: string, v?: string) =>
    call<{ mac?: { id: string; short: string; name: string }; v?: string; same?: boolean; stale?: boolean; sessions?: LiveSession[] }>(tk, `/api/macs/${encodeURIComponent(id)}/sessions${v ? `?v=${encodeURIComponent(v)}` : ''}`),
  /** 일꾼 Mac에 새 세션(지금 새 세션 본문 그대로, 일꾼이 번호를 매김) */
  macCreate: (tk: string, id: string, body: { project: string; agent: string; prompt: string; permission: string; meta: Partial<Ticket>; tier?: string; tierBy?: string }) =>
    call<LiveSession>(tk, `/api/macs/${encodeURIComponent(id)}/api/sessions`, { method: 'POST', body: JSON.stringify(body) }),
  macPair: (tk: string, code: string) => call<{ id: string; name: string; workerFp: string; selfFp: string }>(tk, '/api/macs/pair', { method: 'POST', body: JSON.stringify({ code }) }),
  macConfirm: (tk: string, id: string) => call<{ ok: boolean }>(tk, `/api/macs/${encodeURIComponent(id)}/confirm`, { method: 'POST', body: '{}' }),
  /** 일꾼 쪽: 이 Mac을 다른 Mac에서 다루게 하는 6자리(5분, 한 번). 휴대폰 번호와 따로 */
  workerPairing: (tk: string) => call<{ short: string; fingerprint: string; expires?: number }>(tk, '/api/rtc/pairing?purpose=worker'),
  /** 기기 목록 전체(일꾼 쪽 「이 Mac을 다루는 Mac」: online·activity) */
  /** selfFp: 이 Mac 지문(server keyFP). 일꾼 승인 카드의 「이 Mac」 줄은 이것만 쓴다(창마다 저장소가 달라 기억한 값은 믿지 않음) */
  rtcDevicesFull: (tk: string) => call<{ devices: RtcDevice[]; online?: Record<string, boolean>; activity?: Record<string, { viewing: number; typingAt: number }>; selfFp?: string }>(tk, '/api/rtc/devices'),
  macRemove: (tk: string, id: string) => call<{ ok: boolean }>(tk, `/api/macs/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  /** 다른 Mac 세션에 보내기(⑧, 사람): 일꾼 /input 그대로(200 또는 202 queued). 오류 code too-long·offline·404 */
  /** 질문에 답하기(railpunch_ask): {id, choice?|text?|dismiss?}. 걸리면 hold(waiting·typing·init). 409 stale·404 no-ask·ended */
  askAnswer: (tk: string, id: string, askId: string, body: AskBody) =>
    gated(tk, 'answer', id, () => call<{ ok: boolean; delivered?: boolean; hold?: 'waiting' | 'typing' | 'init'; items?: { ticket: string; result: string; why?: string }[] }>(tk, `/api/sessions/${encodeURIComponent(id)}/ask/answer`, { method: 'POST', body: JSON.stringify({ id: askId, ...body }) })),
  macSessionMessage: (tk: string, id: string, sid: string, text: string) =>
    call<{ ok?: boolean; queued?: boolean; id?: string }>(tk, `/api/macs/${encodeURIComponent(id)}/sessions/${encodeURIComponent(sid)}/message`, { method: 'POST', body: JSON.stringify({ text }) }),
  macChoices: (tk: string, id: string) =>
    call<{ projects: { id: string; name: string; path?: string }[]; agents: { claude?: boolean; codex?: boolean; shell?: boolean } }>(tk, `/api/macs/${encodeURIComponent(id)}/choices`),
  /** 진짜 디스패처: 프로젝트·세션을 Claude가 정한다(server/dispatch.go). */
  /** tier: 요청 창 공들이기(auto면 디스패처가 고름). 비우면 옛 화면처럼 tier를 정하지 않는다 */
  dispatch: (tk: string, text: string, agent?: 'auto' | 'claude' | 'codex', tier?: import('./model').TierPick) => call<DispatchOut>(tk, '/api/dispatch', { method: 'POST', body: JSON.stringify({ text, ...(agent ? { agent } : {}), ...(tier ? { tier } : {}) }) }),
  /** 디스패처 설정(S38): 선호 에이전트와 설치된 CLI */
  dispatchPrefs: (tk: string) => call<{ agent?: string; prefer?: 'claude' | 'codex'; installed?: Partial<Record<'claude' | 'codex', boolean>> }>(tk, '/api/dispatch/prefs'),
  /** 한도로 멈춘 일(S39): resume({cancel?}) · handoff · revert({to: start|undo}) */
  tokenUsage: <T,>(tk: string) => call<T>(tk, '/api/usage/tokens', { cache: 'no-store' }),
  weekUsage: (tk: string) => call<import('./usageWeek').WeekOut>(tk, '/api/usage/week', { cache: 'no-store' }),
  meter: <T,>(tk: string, id: string) =>
    call<T>(tk, '/api/sessions/' + encodeURIComponent(id) + '/context', { cache: 'no-store' }),
  setAutoHandoff: (tk: string, id: string, instance: string, auto: boolean, limit: number) =>
    gated(tk, 'input', id, () => call<{ auto: boolean }>(tk, '/api/sessions/' + encodeURIComponent(id) + '/context', { method: 'POST', body: JSON.stringify({ confirmed: true, auto, instance, limit }) })),
  requestHandoff: (tk: string, id: string, revision: string) =>
    gated(tk, 'input', id, () => call<{ requested: boolean }>(tk, '/api/sessions/' + encodeURIComponent(id) + '/context', { method: 'POST', body: JSON.stringify({ confirmed: true, revision }) })),
  recoveryPreview: <T,>(tk: string, id: string) =>
    call<T>(tk, `/api/sessions/${encodeURIComponent(id)}/stopped/preview`, { cache: 'no-store' }),
  stopped: <T = unknown>(tk: string, id: string, action: 'resume' | 'handoff' | 'revert', body: Record<string, unknown> = {}) => {
    const send = () => call<T>(tk, `/api/sessions/${encodeURIComponent(id)}/stopped/${action}`, { method: 'POST', body: JSON.stringify(body) })
    return action === 'handoff' || (action === 'resume' && !body.cancel) ? gated(tk, 'input', id, send) : send()
  },
  /** 끊긴 세션을 사람이 눌렀을 때만 이어 연다(서버 POST /recover). 명령·못 보낸 입력은 다시 실행하지 않는다 */
  recover: (tk: string, id: string) =>
    call<LiveSession>(tk, `/api/sessions/${encodeURIComponent(id)}/recover`, { method: 'POST', body: '{}' }),
  create: (tk: string, t: Ticket) => {
    const meta: Partial<Ticket> = rawMeta(t)
    return call<LiveSession>(tk, '/api/sessions', {
      method: 'POST',
      body: JSON.stringify({ id: t.id, project: t.projectId, agent: t.agent, prompt: isShell(t.agent) ? (t.cmd ?? '') : t.text, permission: t.permission, compactLimit: t.compactLimit, meta, ...tierBody(t), ...(t.chrome ? { chrome: true } : {}) }),
    })
  },
  input: (tk: string, id: string, text: string, clear = false) =>
    // 확인 필요(권한·질문 창)이거나 앞에 줄 선 입력이 있으면 202 {queued, id}: 키는 들어가지 않고 창이 풀리면 서버가 넣는다. 줄이 차면 429(검토, 1.2.0)
    gated(tk, 'input', id, () => call<{ ok?: boolean; queued?: boolean; id?: string }>(tk, `/api/sessions/${encodeURIComponent(id)}/input`, { method: 'POST', body: JSON.stringify({ text, clear }) })),
  close: (tk: string, id: string) => call<{ ok: boolean }>(tk, `/api/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  projects: (tk: string) => call<Project[]>(tk, '/api/projects'),
  folders: (tk: string) => call<{ root: string; folders: { name: string; dir: string }[] }>(tk, '/api/folders'),
  createProject: (tk: string, body: { name: string; dir?: string; keywords: string[] }) =>
    call<Project>(tk, '/api/projects', { method: 'POST', body: JSON.stringify(body) }),
  answer: (tk: string, id: string, choice: string, index = 0, reqId = '', extra: { message?: string; answers?: Record<string, string | string[]> } = {}) =>
    gated(tk, 'answer', id, () => call<{ ok: boolean }>(tk, `/api/sessions/${encodeURIComponent(id)}/answer`, { method: 'POST', body: JSON.stringify({ choice, index, reqId, ...extra }) })),
  /** Arena 1단계: 다른 에이전트가 읽기만 하며 검토하는 세션을 연다(비우면 반대편 에이전트). */
  review: (tk: string, id: string, agent?: 'claude' | 'codex') =>
    call<LiveSession>(tk, `/api/sessions/${encodeURIComponent(id)}/review`, { method: 'POST', body: JSON.stringify({ agent: agent ?? '' }) }),
  /** 끝내기(END): 프로세스를 닫고 보드에 "끝남"으로 남긴다. */
  end: (tk: string, id: string) => call<{ ok: boolean }>(tk, `/api/sessions/${encodeURIComponent(id)}/end`, { method: 'POST', body: '{}' }),
  /** 보관: 요약·대화 전부·둘 다 */
  archive: (tk: string, id: string, keep: 'both' | 'summary' | 'transcript') =>
    call<ShelfItem>(tk, `/api/sessions/${encodeURIComponent(id)}/archive`, { method: 'POST', body: JSON.stringify({ keep }) }),
  /** 지우기: 휴지통 7일. dropTranscript면 완전 삭제 때 Claude 대화 원문도 지운다. */
  trash: (tk: string, id: string, dropTranscript: boolean) =>
    call<ShelfItem>(tk, `/api/sessions/${encodeURIComponent(id)}/trash`, { method: 'POST', body: JSON.stringify({ dropTranscript }) }),
  /** 산출물 파일을 Mac에서 열기·Finder에서 보기(서버 S50, W80). 403이면 허용 안 됨(실행될 수 있는 파일의 open 등), 404면 없음 */
  openOutput: (tk: string, id: string, path: string, how: 'open' | 'reveal' | 'look') => // look: 훑어보기(Quick Look, 서버 검토 1.4.1, 모르는 서버는 400)
    call<unknown>(tk, `/api/sessions/${encodeURIComponent(id)}/outputs/open`, { method: 'POST', body: JSON.stringify({ path, how }) }),
  /** 산출물 파일이 실제로 있는지 확인(서버 S50, W80). 주소 항목은 묻지 않는다. 서버도 10초 캐시 */
  checkOutputs: (tk: string, id: string) =>
    call<{ missing?: string[]; blocked?: string[] }>(tk, `/api/sessions/${encodeURIComponent(id)}/outputs/check`, { method: 'POST', body: '{}' }),
  /** 산출물 목록에서 빼기(없는 파일 등, W80) */
  removeOutput: (tk: string, id: string, o: { kind: string; path?: string; url?: string }) =>
    call<unknown>(tk, `/api/sessions/${encodeURIComponent(id)}/outputs/remove`, { method: 'POST', body: JSON.stringify(o) }),
  shelf: (tk: string) => call<ShelfItem[]>(tk, '/api/shelf'),
  // 세션 태그(서버 S46 tags.go, W62)
  tags: (tk: string) => call<TagInfo[]>(tk, '/api/tags'),
  sessionTags: (tk: string, id: string, tags: string[]) =>
    call<{ ok: boolean; tags: string[] }>(tk, `/api/sessions/${encodeURIComponent(id)}/tags`, { method: 'PUT', body: JSON.stringify({ tags }) }),
  shelfTags: (tk: string, id: string, tags: string[]) =>
    call<{ ok: boolean; tags: string[] }>(tk, `/api/shelf/${encodeURIComponent(id)}/tags`, { method: 'PUT', body: JSON.stringify({ tags }) }),
  tagRename: (tk: string, name: string, to: string) =>
    call<unknown>(tk, `/api/tags/${encodeURIComponent(name)}`, { method: 'PATCH', body: JSON.stringify({ to }) }),
  // 티켓 강조·프로젝트 종이 색(1.2.0, server/marks.go). 빈 값 = 없음. 사람 화면(이 Mac·짝 맺은 휴대폰)만 바꿀 수 있다
  sessionMark: (tk: string, id: string, mark: string) =>
    call<{ ok: boolean; mark: string }>(tk, `/api/sessions/${encodeURIComponent(id)}/mark`, { method: 'PATCH', body: JSON.stringify({ mark }) }),
  projectTint: (tk: string, project: string, tint: string) =>
    call<{ ok: boolean; tint: string }>(tk, `/api/projects/${encodeURIComponent(project)}/tint`, { method: 'PATCH', body: JSON.stringify({ tint }) }),
  tagDelete: (tk: string, name: string) => call<unknown>(tk, `/api/tags/${encodeURIComponent(name)}`, { method: 'DELETE' }),
  tagOrder: (tk: string, names: string[]) => call<unknown>(tk, '/api/tags/order', { method: 'PUT', body: JSON.stringify({ names }) }),
  shelfDoc: (tk: string, id: string) => call<string>(tk, `/api/shelf/${encodeURIComponent(id)}/doc`),
  /** 「Chrome 켜고 다시 열기」(1.2.0, 검토): 쉬는 중·끝난 세션을 보관하고 같은 대화를 새 번호로. 409 busy·400 no-conversation 등·500 start-failed(+shelf) */
  relaunch: (tk: string, id: string, chrome = true) =>
    call<{ id: string; from: string; shelf?: unknown; session: LiveSession }>(tk, `/api/sessions/${encodeURIComponent(id)}/relaunch`, { method: 'POST', body: JSON.stringify({ chrome }) }),
  shelfAct: (tk: string, id: string, act: 'trash' | 'restore' | 'reopen' | 'rebuild', body: object = {}) =>
    call<ShelfItem & LiveSession>(tk, `/api/shelf/${encodeURIComponent(id)}/${act}`, { method: 'POST', body: JSON.stringify(body) }),
  wiki: (tk: string, project = '', q = '') => call<WikiNote[]>(tk, `/api/wiki?project=${encodeURIComponent(project)}&q=${encodeURIComponent(q)}`),
  wikiRead: (tk: string, project: string, title: string) => call<WikiNote>(tk, `/api/wiki/${encodeURIComponent(project)}/${encodeURIComponent(title)}`),
  wikiWrite: (tk: string, project: string, title: string, body: string) =>
    call<{ ok: boolean; title?: string }>(tk, `/api/wiki/${encodeURIComponent(project)}/${encodeURIComponent(title)}`, { method: 'PUT', body: JSON.stringify({ body }) }),
  /** 위키 고정 켜기·끄기(서버 S12) */
  /** 본문 전체 바꾸기(① 고치기, 서버 검토): body는 머리말 없이, base는 읽을 때 받은 rev. 409 conflict {rev, by, body} */
  wikiReplace: (tk: string, project: string, title: string, body: string, base: string) =>
    call<{ ok: boolean; title?: string; rev?: string }>(tk, `/api/wiki/${encodeURIComponent(project)}/${encodeURIComponent(title)}`, { method: 'PUT', body: JSON.stringify({ body, replace: true, base }) }),
  wikiPin: (tk: string, project: string, title: string, on: boolean) =>
    call<unknown>(tk, `/api/wiki/${encodeURIComponent(project)}/${encodeURIComponent(title)}/pin`, { method: 'POST', body: JSON.stringify({ on }) }),
  wikiReindex: (tk: string, project: string) => call<{ queued: number }>(tk, `/api/wiki-objects?project=${encodeURIComponent(project)}`, { method: 'POST' }),
  wikiMove: (tk: string, project: string, title: string, to: string) =>
    call<{ ok: boolean; title: string }>(tk, `/api/wiki/${encodeURIComponent(project)}/${encodeURIComponent(title)}`, { method: 'PATCH', body: JSON.stringify({ to }) }),
  wikiDelete: (tk: string, project: string, title: string) =>
    call<{ ok: boolean }>(tk, `/api/wiki/${encodeURIComponent(project)}/${encodeURIComponent(title)}`, { method: 'DELETE' }),
  me: (tk: string) => call<Me>(tk, '/api/me'),
  /** 프로젝트 「허용한 폴더」(server/permdirs.go, 12/12 ③). via 403·옛 서버 404면 칸을 숨긴다 */
  projectDirs: (tk: string, id: string) => call<import('./projectDirRules').ProjectDirsOut>(tk, `/api/projects/${encodeURIComponent(id)}/dirs`),
  projectDirRemove: (tk: string, id: string, path: string) => call<unknown>(tk, `/api/projects/${encodeURIComponent(id)}/dirs?path=${encodeURIComponent(path)}`, { method: 'DELETE' }),
  /** Mac 상태(서버 S7) */
  system: (tk: string) => call<SystemStatus>(tk, '/api/system'),
  setup: (tk: string) => call<SetupInfo>(tk, '/api/setup'),
  /** 설치 도우미: 키만 보낸다(서버 고정 명령으로 보이는 셸 세션). reused면 이미 열린 그 셸 */
  /** 목록에서 빼기(1.2.0): 폴더·파일은 그대로. 409 has-sessions면 data.sessions에 살아 있는 세션 번호 */
  projectRemove: (tk: string, id: string) => call<{ id: string; deletedAt: string }>(tk, `/api/projects/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  /** 뺀 프로젝트만(옛 서버는 보통 목록을 주니 deletedAt 있는 것만 쓴다) */
  projectsGone: (tk: string) => call<Project[]>(tk, '/api/projects?deleted=1').then((l) => (Array.isArray(l) ? l.filter((p) => !!p.deletedAt) : [])),
  setupInstall: (tk: string, install: 'claude' | 'codex' | 'git') => call<{ id: string; reused: boolean }>(tk, '/api/setup/install', { method: 'POST', body: JSON.stringify({ install }) }),
  /** 라이선스(W52, 서버 license.go). activate·deactivate는 새 상태를, renew는 결제 주소를 돌려준다 */
  license: (tk: string) => call<LicenseInfo>(tk, '/api/license'),
  licenseActivate: (tk: string, key: string) => call<LicenseInfo>(tk, '/api/license/activate', { method: 'POST', body: JSON.stringify({ key }) }),
  licenseDeactivate: (tk: string) => call<LicenseInfo>(tk, '/api/license/deactivate', { method: 'POST', body: '{}' }),
  relayCheckout: (tk: string) => call<LicenseInfo | { url: string }>(tk, '/api/license/relay-checkout', { method: 'POST', body: '{}' }),
  relaySync: (tk: string) => call<LicenseInfo>(tk, '/api/license/relay-sync', { method: 'POST', body: '{}' }),
  licenseRenew: (tk: string) => call<{ url?: string }>(tk, '/api/license/renew', { method: 'POST', body: '{}' }),
  /** 휴대폰 짝 맺기 QR 자료(설정 휴대폰 연결과 같은 것, W49) */
  /** base가 비면 서버가 아는 공개 주소(기본 railpun.ch)로 QR을 만든다(W47) */
  /** 짝 맺은 기기(server/rtc.go listDevices). 승인·끊기는 이 Mac 화면에서만(W55 짝 창) */
  /** ⑦ 휴대폰마다 「다른 Mac 세션도 보기」(이 Mac 화면만, 실패 code mac-only·bad-request·not-phone) */
  /** via-off(1.2.0, 다뤄지는 Mac 화면): on=다루는 Mac을 거친 휴대폰도 받기. Mac 화면만(403), 다루는 Mac 없으면 404 */
  peerVia: (tk: string, on: boolean) => call<unknown>(tk, '/api/peer/via', { method: 'POST', body: JSON.stringify({ on }) }),
  setDeviceVia: (tk: string, id: string, on: boolean) => call<unknown>(tk, `/api/rtc/devices/${encodeURIComponent(id)}/via`, { method: 'POST', body: JSON.stringify({ on }) }),
  rtcDevices: (tk: string) => call<{ devices: RtcDevice[] }>(tk, '/api/rtc/devices'),
  rtcApprove: (tk: string, id: string) => call<unknown>(tk, `/api/rtc/devices/${encodeURIComponent(id)}/approve`, { method: 'POST', body: '{}' }),
  rtcForget: (tk: string, id: string) => call<unknown>(tk, `/api/rtc/devices/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  /** 1.3.0 짝 기기 이름 바꾸기(Mac 화면만, 빈 문자열이면 원래 이름). 400 label-too-long(max 40)·bad-label, 404 no-device */
  rtcLabel: (tk: string, id: string, label: string) => call<{ ok: boolean; id: string; label: string }>(tk, `/api/rtc/devices/${encodeURIComponent(id)}/label`, { method: 'POST', body: JSON.stringify({ label }) }),
  /** 짝 번호(서버는 살아 있는 번호를 그대로 돌려준다). force는 [새 QR] 손 단추만: 새 번호를 내고 옛 번호는 그 순간 무효. issuedAt·expiresAt은 ms(옛 서버는 없음) */
  pairing: (tk: string, base: string, force = false) => {
    const q = new URLSearchParams()
    if (base) q.set('base', base)
    if (force) q.set('force', '1')
    const qs = q.toString()
    return call<{ url: string; short: string; fingerprint: string; issuedAt?: number; expiresAt?: number }>(tk, `/api/rtc/pairing${qs ? `?${qs}` : ''}`)
  },
  systemPrefs: (tk: string, patch?: Partial<SystemPrefs>) => call<SystemPrefs>(tk, '/api/system/prefs', patch ? { method: 'PATCH', body: JSON.stringify(patch) } : undefined),
  // 세션 메시지함(서버 S12)
  messages: (tk: string, p: { session?: string; peer?: string; project?: string; before?: string; limit?: number }) =>
    call<{ items: Msg[]; next: string }>(tk, `/api/messages?${new URLSearchParams(Object.entries(p).filter(([, v]) => v != null && v !== '').map(([k, v]) => [k, String(v)]))}`),
  messagePeers: (tk: string, session: string) => call<MsgPeer[]>(tk, `/api/messages/peers?session=${encodeURIComponent(session)}`),
  messagesRead: (tk: string, session: string, peer: string) => call<{ ok: boolean; readAt: string }>(tk, '/api/messages/read', { method: 'POST', body: JSON.stringify({ session, peer }) }),
  message: (tk: string, id: string) => call<Msg>(tk, `/api/messages/${encodeURIComponent(id)}`),
  messagePin: (tk: string, session: string, peer: string, on: boolean) => call<unknown>(tk, '/api/messages/peers/pin', { method: 'POST', body: JSON.stringify({ session, peer, on }) }),
  // 보내기는 받는 세션이 휴대폰 입력 본인 확인 프로젝트면 관문(⑦, kind input·ref 받는 세션 id는 403 본문에서)
  messageAct: (tk: string, id: string, act: 'send' | 'drop') => gated(tk, 'input', '', () => call<unknown>(tk, `/api/messages/${encodeURIComponent(id)}/${act}`, { method: 'POST' })),
  /** 「Claude·Codex 세션에도 적용」: 새 Claude 세션을 ANSI 테마로(server/termtheme.go) */
  termPref: (tk: string) => call<{ agents: boolean; claudeTheme?: string }>(tk, '/api/term'),
  setTermPref: (tk: string, agents: boolean, claudeTheme: string) =>
    call<{ agents: boolean; claudeTheme?: string }>(tk, '/api/term', { method: 'PUT', body: JSON.stringify({ agents, claudeTheme }) }),
  /** 간이 IDE */
  tree: (tk: string, project: string, path = '') =>
    call<{ name: string; path: string; dir: boolean; size?: number; secret?: boolean }[]>(tk, `/api/projects/${encodeURIComponent(project)}/fs/tree?path=${encodeURIComponent(path)}`),
  readFile: (tk: string, project: string, path: string) =>
    call<{ path: string; size: number; mtime: number; text?: string; binary?: boolean; tooBig?: boolean }>(tk, `/api/projects/${encodeURIComponent(project)}/fs/file?path=${encodeURIComponent(path)}`),
  saveFile: (tk: string, project: string, path: string, text: string, mtime: number) =>
    call<{ ok: boolean; mtime: number }>(tk, `/api/projects/${encodeURIComponent(project)}/fs/file?path=${encodeURIComponent(path)}`, { method: 'PUT', body: JSON.stringify({ text, mtime }) }),
  diff: (tk: string, project: string) =>
    call<{ git: boolean; status?: string; diff?: string; truncated?: boolean }>(tk, `/api/projects/${encodeURIComponent(project)}/fs/diff`),
  planCreate: (tk: string, project: string, prompt: string) =>
    call<{ plan: PlanInfo; a: LiveSession; b: LiveSession }>(tk, '/api/plans', { method: 'POST', body: JSON.stringify({ project, prompt }) }),
  plan: (tk: string, id: string) => call<PlanInfo>(tk, `/api/plans/${encodeURIComponent(id)}`),
  planPick: (tk: string, id: string, pick: 'A' | 'B') =>
    call<{ prompt: string; agent: 'claude' | 'codex'; project: string }>(tk, `/api/plans/${encodeURIComponent(id)}/pick`, { method: 'POST', body: JSON.stringify({ pick }) }),
  pushPrefs: (tk: string, prefs?: PushPrefs) => call<PushPrefs & { kinds: string[] }>(tk, '/api/push/prefs', prefs ? { method: 'PUT', body: JSON.stringify(prefs) } : undefined),
  presence: (tk: string) => call<string>(tk, '/api/push/presence', { method: 'POST', body: '{}' }),
  pii: (tk: string) => call<PiiInfo>(tk, '/api/pii'),
  piiMark: (tk: string, kind: 'wiki' | 'path', project: string, target: string, level: Level = 'pii') => call<PiiMark>(tk, '/api/pii/marks', { method: 'POST', body: JSON.stringify({ kind, project, target, level }) }),
  piiConfirm: (tk: string, id: string) => call<PiiMark>(tk, `/api/pii/marks/${encodeURIComponent(id)}/confirm`, { method: 'POST', body: '{}' }),
  piiUnmark: (tk: string, id: string) => call<{ ok: boolean }>(tk, `/api/pii/marks/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  comments: (tk: string, project: string, title: string) =>
    call<WikiComment[]>(tk, `/api/wiki/${encodeURIComponent(project)}/${encodeURIComponent(title)}/comments`),
  commentAdd: (tk: string, project: string, title: string, text: string) =>
    call<WikiComment>(tk, `/api/wiki/${encodeURIComponent(project)}/${encodeURIComponent(title)}/comments`, { method: 'POST', body: JSON.stringify({ text }) }),
  commentDelete: (tk: string, project: string, title: string, id: string) =>
    call<{ ok: boolean }>(tk, `/api/wiki/${encodeURIComponent(project)}/${encodeURIComponent(title)}/comments/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  /** 같은 프로젝트 세션끼리 메시지 자동 전달 켜고 끄기 */
  autoSend: (tk: string, project: string, on: boolean) =>
    call<{ ok: boolean }>(tk, `/api/projects/${encodeURIComponent(project)}/autosend`, { method: 'POST', body: JSON.stringify({ on }) }),
  /** 프로젝트 자료 경계 켜고 끄기(새 세션부터) */
  /** 모델 목록(M1 고급, 서버가 railpun.ch/models.json을 하루 한 번 받아 캐시). 다른 Mac은 그 Mac의 목록 */
  models: (tk: string) => call<import('./model').ModelsOut>(tk, '/api/models'),
  /** 에이전트 사용량 「쓴 %」(server/usage.go, 12/12 U3). 옛 서버면 404 → 칸을 숨긴다 */
  usage: (tk: string) => call<import('./usageLine').UsageOut>(tk, '/api/usage'),
  macModels: (tk: string, id: string) => call<import('./model').ModelsOut>(tk, `/api/macs/${encodeURIComponent(id)}/api/models`),
  /** 세 칸 매핑 바꾸기: {claude:{fast:{model,effort}}}. null = 처음 값으로, {} = 인자 없음(검토과 맞춤) */
  setTiers: (tk: string, tiers: Record<string, Record<string, { model?: string; effort?: string } | null>>) =>
    call<unknown>(tk, '/api/dispatch/prefs', { method: 'PATCH', body: JSON.stringify({ tiers }) }),
  /** 프로젝트 기본 공들이기(M1). auto = 기본값 지움 */
  setProjectTier: (tk: string, project: string, tier: import('./model').TierPick) =>
    call<{ ok: boolean; tier: string }>(tk, `/api/projects/${encodeURIComponent(project)}/tier`, { method: 'POST', body: JSON.stringify({ tier }) }),
  /** 휴대폰 입력에도 본인 확인(⑦): 휴대폰은 켜기만(끄기는 403 phonegate-mac-only) */
  phoneGate: (tk: string, project: string, on: boolean) =>
    call<PhoneGateOut>(tk, `/api/projects/${encodeURIComponent(project)}/phonegate`, { method: 'POST', body: JSON.stringify({ on }) }),
  /** 끄기 신청 취소(⑧) */
  phoneGateCancel: (tk: string, project: string) =>
    call<{ ok: boolean; cancelled: boolean }>(tk, `/api/projects/${encodeURIComponent(project)}/phonegate/cancel`, { method: 'POST', body: '{}' }),
  /** 중대 결정 거부(⑦, 관문 없음) */
  /** 대기 중인 신청(⑦): Mac과 짝 휴대폰. 기한이 지난 것은 서버가 먼저 효력을 넣어 빠진다 */
  decideRequests: (tk: string) => call<DecideReq[]>(tk, '/api/decide/requests'),
  macKeyCancel: (tk: string) => call<{ ok: boolean }>(tk, '/api/decide/mackey/cancel', { method: 'POST', body: '{}' }),
  /** 중대 결정 관문 켜짐·꺼짐(decide_switch.go). 바꾸기는 이 Mac 화면만(휴대폰은 403) */
  decideSwitch: (tk: string) => call<{ on: boolean; at?: string; by?: string }>(tk, '/api/decide/switch'),
  decideSwitchSet: (tk: string, on: boolean, client: 'app' | 'browser') => call<{ on: boolean; at?: string; by?: string }>(tk, '/api/decide/switch', { method: 'POST', body: JSON.stringify({ on, client }) }),
  decideDeny: (tk: string, id: string) => call<{ ok: boolean }>(tk, `/api/decide/${encodeURIComponent(id)}/deny`, { method: 'POST' }),
  /** Mac 화면 [Touch ID로 허용]: 메뉴바에 Touch ID 창을 띄우라는 요청일 뿐(허용은 메뉴바 Secure Enclave 서명만). 이 Mac 화면만, 휴대폰은 403 */
  decideTouch: (tk: string, id: string) => call<{ ok: boolean; touch?: DecideTouch; again?: boolean }>(tk, `/api/decide/${encodeURIComponent(id)}/touch`, { method: 'POST' }),
  boundary: (tk: string, project: string, on: boolean) =>
    call<{ ok: boolean }>(tk, `/api/projects/${encodeURIComponent(project)}/boundary`, { method: 'POST', body: JSON.stringify({ on }) }),
  /** 다른 세션이 걸어 둔 메시지를 보내거나 버린다. */
  deliver: (tk: string, id: string, msgId: string, send: boolean) =>
    call<{ ok: boolean }>(tk, `/api/sessions/${encodeURIComponent(id)}/deliver`, { method: 'POST', body: JSON.stringify({ id: msgId, send }) }),
  moveTicket: (tk: string, t: Ticket) =>
    call<{ ok: boolean }>(tk, `/api/sessions/${encodeURIComponent(t.liveId!)}/meta`, {
      method: 'POST', body: JSON.stringify({ project: t.projectId, meta: rawMeta(t) }),
    }),
}

/** 열쇠 지문(server keyFP와 같은 식): SPKI(base64)의 SHA-256 앞 4바이트 「XXXX-XXXX」 */
export async function keyFP(pubB64: string): Promise<string> {
  const bin = Uint8Array.from(atob(pubB64), (c) => c.charCodeAt(0))
  const h = new Uint8Array(await crypto.subtle.digest('SHA-256', bin))
  const hex = (a: Uint8Array) => [...a].map((b) => b.toString(16).padStart(2, '0')).join('').toUpperCase()
  return `${hex(h.slice(0, 2))}-${hex(h.slice(2, 4))}`
}

export async function wsURL(tk: string, id: string) {
  const { ticket } = await call<{ ticket: string }>(tk, '/api/ws-ticket', { method: 'POST' })
  const remote = splitRemote(id)
  const path = remote
    ? `/api/macs/${encodeURIComponent(remote.mac)}/sessions/${encodeURIComponent(remote.id)}/ws`
    : `/api/sessions/${encodeURIComponent(id)}/ws`
  const proto = location.protocol === 'https:' ? 'wss' : 'ws'
  const query = new URLSearchParams({ v: tabID(), ticket })
  return `${proto}://${location.host}${path}?${query}`
}

/** 조작권(server/control.go) 열쇠: 탭마다 하나. 새로 고쳐도 같은 탭이면 그대로. */
function tabID() {
  let v = sessionStorage.getItem('rp.tab')
  if (!v) { v = Math.random().toString(36).slice(2, 10); sessionStorage.setItem('rp.tab', v) }
  return v
}

/** 세션 만들기 본문의 공들이기(M1): tier·tierBy, 고급이면 model·effort와 tierBy user(고급 값이 세 칸 매핑보다 이김). 셸은 없음 */
export function tierBody(t: Pick<Ticket, 'tierMark' | 'agent'>): { tier?: string; tierBy?: string; model?: string; effort?: string } {
  const m = t.tierMark
  if (!m || isShell(t.agent)) return {}
  const adv = !!(m.model || m.effort)
  return { tier: m.tier, tierBy: adv ? 'user' : m.by, ...(m.model ? { model: m.model } : {}), ...(m.effort ? { effort: m.effort } : {}) }
}

/** 서버로 돌려보내는 meta. 화면 언어로 그린 넘겨받음 이름은 서버 원래 글자(「넘겨받음: 요청」)로 되돌린다(W86) */
function rawMeta(t: Ticket): Partial<Ticket> {
  const text = handoffRawText(t, handoffName)
  const request = t.request === t.text ? text : t.request
  return { ...t, chrome: undefined, text, request, output: [], need: undefined, check: undefined, model: undefined }
}
const handoffName = (req: string) => tr('ticket.handoffName', { req })

// 최초 목록·주기 조회·변경 응답에서 같은 표시 규칙을 쓴다. 넘겨받은 제목 복원 시 원문도 함께 번역한다.
export function ticketTitle(m: Partial<Ticket>, prompt?: string) {
  const text = handoffShown(m, handoffName) ?? (m.text || prompt || tr('live.terminal'))
  return { text, request: m.request !== undefined && m.request === (m.text ?? '') ? text : m.request }
}

export function toTicket(s: LiveSession): Ticket {
  // 원격 세션(1.3.0, agent "ssh")은 셸과 같은 규칙(상태를 모름 · 「알아서」 후보 밖). 원격지는 remote 칸으로 따로 든다
  if (s.agent === 'ssh' || s.remote) s = { ...s, agent: 'shell', meta: s.meta ? { ...s.meta, agent: 'shell' } : s.meta }
  const m = s.meta ?? {}
  return {
    id: s.id,
    projectId: m.projectId ?? s.project,
    ...ticketTitle(m, s.prompt),
    createdAt: m.createdAt ?? Date.parse(s.createdAt),
    // 상태를 모르는 셸 세션(손으로 띄운 claude 등)은 '일하는 중'으로 짐작하지 않고 '셸'로 보인다(쉬는 칸에 둔다).
    status: s.exited || s.ended ? 'done' : s.ask ? 'needs' : s.state === 'idle' || (!s.state && isShell((m.agent ?? s.agent) as Ticket['agent'])) ? 'idle' : 'running',
    shellUnknown: !s.exited && !s.ended && !s.state && isShell((m.agent ?? s.agent) as Ticket['agent']) ? true : undefined,
    agent: (m.agent ?? s.agent) as Ticket['agent'],
    permission: toPermission(m.permission), // 없으면 설정 따르기(세션이 연 세션 등은 권한 인자 없이 뜬다, permission.ts)
    attachments: m.attachments ?? [],
    route: m.route,
    dispatched: m.dispatched ?? false,
    dispatch: m.dispatch,
    tierMark: m.tierMark,
    model: s.model,
    handoffFrom: m.handoffFrom,
    handoffReq: m.handoffReq,
    check: s.check,
    recover: recoverOf(s),
    ended: s.ended || undefined,
    why: m.why,
    output: [],
    liveId: s.id,
    artifacts: s.artifacts,
    parentId: m.parentId,
    reopenOf: m.reopenOf,
    reopenAncestors: Array.isArray(m.reopenAncestors) ? m.reopenAncestors.filter((id) => typeof id === 'string') : undefined,
    group: m.group,
    planId: m.planId,
    planSide: m.planSide,
    links: linksOf(s),
    external: s.meta ? undefined : s.createdName || s.createdBy || tr('live.unknown'),
    createdName: s.createdName,
    sessionName: s.name,
    tags: s.tags?.length ? s.tags : undefined,
    mark: s.mark || undefined,
    outputs: s.outputs?.length ? s.outputs : undefined,
    replyTo: s.replyTo || undefined,
    replied: s.replied || undefined,
    taskLife: s.taskLife,
    subagents: s.subagents?.total ? s.subagents : undefined,
    peer: s.peer,
    sessionDir: s.dir,
    pending: s.pending,
    ask: s.ask,
    askGuess: s.askGuess || undefined,
    subOnly: s.subOnly || undefined,
    chrome: s.chrome || undefined,
    remote: s.remote || undefined,
    progress: s.remote ? s.progress : undefined,
    remoteResult: s.remote ? s.result || undefined : undefined,
    stateGuess: s.remote ? s.stateGuess || undefined : undefined,
    endReason: s.endReason || undefined,
    gateDead: s.gateState === 'dead' || undefined,
    decideEnd: s.decideEnd,
    stateAt: Date.parse(s.stateAt ?? '') || undefined,
    msgUnread: s.msgUnread,
    msgWaiting: s.msgWaiting,
    msgPending: s.msgPending,
    typing: s.typing,
    assistant: s.kind === 'assistant' || undefined,
    doneAt: s.exited ? Date.parse(s.lastOutput ?? '') || Date.now() : undefined,
  }
}

/** 훅이 알려 준 세션 상태를 티켓 모양으로. 바꿀 게 없으면 null. */
export function stateToPatch(s: LiveSession, t: Ticket): Partial<Ticket> | null {
  const dead = s.gateState === 'dead' || undefined
  const endKey = (e?: { id?: string; why?: string }) => (e ? `${e.id}:${e.why}` : '')
  const extra: Partial<Ticket> = {}
  const life = s.taskLife
  const previous = t.taskLife
  if (s.replyTo !== t.replyTo) extra.replyTo = s.replyTo
  if (life?.ticket !== previous?.ticket || life?.generation !== previous?.generation || life?.turns !== previous?.turns || life?.outputBytes !== previous?.outputBytes ||
      life?.once !== previous?.once || life?.continuedFrom !== previous?.continuedFrom) {
    extra.taskLife = life
  }
  if (dead !== t.gateDead && !(s.exited || s.ended)) extra.gateDead = dead
  if (recoverKey(recoverOf(s)) !== recoverKey(t.recover)) extra.recover = recoverOf(s)
  if (endKey(s.decideEnd) !== endKey(t.decideEnd)) extra.decideEnd = s.decideEnd
  if (Object.keys(extra).length) return { ...(stateToPatchCore(s, t) ?? {}), ...extra }
  return stateToPatchCore(s, t)
}
/** 복구 성공(서버 recover): 되살린 티켓 바탕(recoverRules.reviveBase)으로 나머지 상태를 다시 계산한다 */
function revivePatch(s: LiveSession, t: Ticket): Partial<Ticket> | null {
  const base = reviveBase(s, t, isShell(t.agent))
  if (!base) return null
  return { ...(stateToPatchCore(s, base) ?? {}), status: base.status, shellUnknown: base.shellUnknown, doneAt: undefined, endReason: undefined, ended: undefined, need: undefined }
}
function stateToPatchCore(s: LiveSession, t: Ticket): Partial<Ticket> | null {
  const revived = revivePatch(s, t)
  if (revived) return revived
  if (s.exited || s.ended) return t.status === 'done' ? (s.endReason && t.endReason !== s.endReason ? { endReason: s.endReason } : (s.ended && !t.ended ? { ended: true } : null)) : { status: 'done', need: undefined, doneAt: Date.parse(s.lastOutput ?? '') || Date.now(), ...(s.endReason ? { endReason: s.endReason } : {}) }
  // 이미 '일하는 중'으로 그려 둔 셸 세션도 상태를 모르면 '셸'로 바꾼다
  if (!s.state) return isShell(t.agent) && !t.shellUnknown && (t.status === 'running' || t.status === 'idle') && !t.need ? { status: 'idle', shellUnknown: true, idleAt: undefined } : null
  const known: Partial<Ticket> = t.shellUnknown ? { shellUnknown: undefined } : {} // 훅이 오기 시작한 셸 세션(대리 파일로 띄운 claude)
  const at = Date.parse(s.stateAt ?? '') || undefined
  if (at !== t.stateAt) known.stateAt = at // 상태 시각만 바뀐 경우(다른 권한 창이 이어 뜸)도 반영
  if (s.msgUnread !== t.msgUnread) known.msgUnread = s.msgUnread // 메시지함 개수(S20)
  if (s.remote) { // 원격 상태 신호(①): 진행률·끝남/실패·짐작
    if (s.progress !== t.progress) known.progress = s.progress
    if ((s.result || undefined) !== t.remoteResult) known.remoteResult = s.result || undefined
    if ((s.stateGuess || undefined) !== t.stateGuess) known.stateGuess = s.stateGuess || undefined
  }
  if (s.msgWaiting !== t.msgWaiting) known.msgWaiting = s.msgWaiting
  if (s.msgPending !== t.msgPending) known.msgPending = s.msgPending
  if (s.typing !== t.typing) known.typing = s.typing
  if (JSON.stringify(s.ask ?? null) !== JSON.stringify(t.ask ?? null)) known.ask = s.ask // 질문이 생김·바뀜·사라짐
  if (!!s.askGuess !== !!t.askGuess) known.askGuess = s.askGuess || undefined
  if (JSON.stringify(s.model ?? null) !== JSON.stringify(t.model ?? null)) known.model = s.model // 첫 턴에 거절되면 fellBack이 뒤에 붙는다
  const p = statePatch(s, t)
  return p ? { ...p, ...known } : Object.keys(known).length ? known : null
}

function statePatch(s: LiveSession, t: Ticket): Partial<Ticket> | null {
  // 열린 질문(railpunch_ask)은 권한 창이 없을 때 「확인 필요」로 보인다. 서버 상태(working·idle)는 바꾸지 않는다
  // Codex 훅 다시 믿기 필요: 확인 필요가 아니라 쉬는 중 + 안내 한 줄(hooksTrust.ts, DESIGN)
  // 훅 기다림이어도 질문이 열려 있으면 질문으로 센다: 서버 askSummary(af93aa3)·iOS와 같은 조건. 훅 안내 줄은 그대로 둔다(검토 nit, 12/13)
  if (isHooksWait(s) && s.ask) return t.status === 'needs' && !t.need && t.hooksTrust ? null : { status: 'needs', need: undefined, hooksTrust: true, doneAt: undefined }
  if (isHooksWait(s)) return t.status === 'idle' && t.hooksTrust && !t.need ? null : { status: 'idle', need: undefined, hooksTrust: true, doneAt: undefined, idleAt: Date.parse(s.stateAt ?? '') || Date.now() }
  const unhook = t.hooksTrust ? { hooksTrust: undefined } : {}
  if (s.ask && !(s.state === 'waiting' && s.wait)) return t.status === 'needs' && !t.need && !t.hooksTrust ? null : { status: 'needs', need: undefined, doneAt: undefined, ...unhook }
  if (s.state === 'waiting' && s.wait) {
    const w = s.wait
    // 화면 글자로 짐작한 상태나 이미 터미널로 넘어간 요청은 버튼 없이 보여 준다(아래 터미널에서 직접 답한다).
    // 원격 세션(①): 원격 글은 믿지 않아 선택지·질문 없이 고정 문구 한 줄(DESIGN ⑤ 「원격에서 입력을 기다립니다」, 빠른 답 없음)
    const need: NonNullable<Ticket['need']> = w.kind === 'decide'
      // 중대 결정(⑦): 빠른 답 단추 없이 결정 카드(규칙·명령·거부·휴대폰 「본인 확인 뒤 허용」)
      ? { kind: 'decide', question: w.text, reqId: w.reqId, rules: w.rules ?? [], note: w.note, exp: w.exp, tool: w.tool, cmd: w.cmd, sub: w.sub, cwd: w.cwd, tooLong: w.tooLong, paths: w.paths, touch: w.touch, options: [] }
      : s.remote
      ? { kind: 'question', question: tr('remote.waiting'), options: [] }
      : w.manual || !w.reqId
      ? { kind: w.kind, question: w.text, options: [] }
      : w.kind === 'permission'
        ? { kind: 'permission', question: w.text, reqId: w.reqId, options: permissionOptions(w.suggest ?? []), perm: permInfo(w) }
        : questionNeed(w)
    // 결정 카드는 같은 결정 안에서도 허용 길·한 줄 안내·Touch ID 창 요청이 바뀐다(decideSame)
    if (t.status === 'needs' && t.need?.question === need.question && t.need.kind === need.kind && t.need.reqId === need.reqId && !t.hooksTrust && (need.kind !== 'decide' || decideSame(t.need, need))) return null
    return { status: 'needs', need, doneAt: undefined, ...unhook }
  }
  if (s.state === 'working') return t.status === 'running' && !t.need && !t.hooksTrust ? null : { status: 'running', need: undefined, doneAt: undefined, idleAt: undefined, ...unhook }
  if (s.state === 'idle') return t.status === 'idle' && !t.need && !t.hooksTrust ? null : { status: 'idle', need: undefined, idleAt: Date.parse(s.stateAt ?? '') || Date.now(), ...unhook }
  return null
}

/** 권한 요청 도구 종류·대상(③ 한 줄 요약). 서버가 종류를 안 주면 없음 */
function permInfo(w: NonNullable<LiveSession['wait']>): PermInfo | undefined {
  const dir = w.suggest?.find((o) => o.kind === 'dirs')?.items?.[0]
  if (!w.tool && !w.dirs?.length && !dir) return undefined
  return { tool: w.tool, target: w.target, targets: w.targets, mcpServer: w.mcpServer, outside: w.outside, dir, dirs: w.dirs }
}

/** 권한 선택지: 허락, (폴더 기억), Claude가 제안한 "다시 묻지 않기"마다 하나, 거절, 이유 적고 거절(permCard.permOptionsOf). */
export function permissionOptions(suggest: PermOpt[]): Need['options'] {
  return permOptionsOf(suggest, { allow: tr('live.allow'), deny: tr('live.deny'), denyWhy: tr('choice.denyWhy'), allowSession: tr('perm.allowSession'), rememberDir: tr('perm.rememberDir'), label: suggestLabel })
}

/** 질문: 하나이고 한 개 고르기면 선택지 버튼(+ 직접 입력). 여러 개·여러 개 고르기면 질문 카드(questions). */
function questionNeed(w: NonNullable<LiveSession['wait']>): Need {
  const qs = w.questions ?? []
  const base = { kind: 'question' as const, question: w.text, reqId: w.reqId }
  if (w.hooked && (qs.length > 1 || qs[0]?.multiSelect)) return { ...base, options: [], questions: qs }
  const opts: Need['options'] = (w.options ?? []).map((label, i) => ({ id: `opt:${i}`, label, primary: i === 0 }))
  if (w.hooked && qs.length === 1) opts.push({ id: 'other', label: tr('choice.typeAnswer') })
  return { ...base, options: opts }
}

/** 세션이 다른 세션에 보낸 메시지(서버 기록)를 대시보드 선으로. */
/** 대시보드 점선으로 그릴 메시지: 보낸 지 2시간 안의 것만(3초마다 다시 계산되니 지나면 저절로 사라진다). */
export const LINK_TTL = 2 * 3600_000
export function linksOf(s: LiveSession): Ticket['links'] {
  const now = Date.now()
  const ls = (s.links ?? []).filter((l) => now - Date.parse(l.at) < LINK_TTL).map((l) => ({ to: l.to, note: l.note, at: l.at }))
  return ls.length ? ls : undefined
}
