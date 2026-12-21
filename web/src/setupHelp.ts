// 첫 실행 설치 도우미(1.2.0, DESIGN 「첫 실행 설치 도우미」, 서버 setup_install.go). 판정만 모은 순수 파일(node 시험).
// 서버: GET /api/system tools {claude|codex|git: {found, path, installing?, cmd?}, checkedAt}(사람 화면만, 옛 서버·첫 찾기 전에는 없음)
//       POST /api/setup/install {install} → {id, reused}. 웹은 키만 보낸다(명령 글은 보내지 않음).

export type ToolKey = 'claude' | 'codex' | 'git'
export type AgentKey = 'claude' | 'codex'
export interface ToolState { found: boolean; path?: string; from?: string; installing?: string; cmd?: string }
export type Tools = Partial<Record<ToolKey, ToolState>> & { checkedAt?: string }
export type Pick = 'both' | AgentKey
export type RowState = 'wait' | 'busy' | 'ready' | 'fail'

export const AGENTS: AgentKey[] = ['claude', 'codex']
export const TOOL_NAME: Record<ToolKey, string> = { claude: 'Claude Code', codex: 'Codex', git: 'git' } // i18n-ok 제품 이름

/** 카드 모양: none = 둘 다 없음, one = 하나만 없음, git = 에이전트는 다 있고 git만 없음. 다 있으면(또는 tools 없음) null */
export interface Need { kind: 'none' | 'one' | 'git'; missing: AgentKey[]; have: AgentKey[]; git: boolean }
export function needOf(tools: Tools | null | undefined): Need | null {
  if (!tools || !tools.claude || !tools.codex || !tools.git) return null // 옛 서버·첫 찾기 전: 띄우지 않는다
  const missing = AGENTS.filter((k) => !tools[k]!.found)
  const have = AGENTS.filter((k) => tools[k]!.found)
  const git = !tools.git.found
  if (!missing.length && !git) return null
  return { kind: missing.length === 2 ? 'none' : missing.length === 1 ? 'one' : 'git', missing, have, git }
}

/** 설치 차례: git이 없으면 먼저, 그다음 고른 에이전트(이미 있는 것은 뺀다) */
export function queueOf(need: Need, pick: Pick): ToolKey[] {
  const agents = need.kind === 'none' ? (pick === 'both' ? AGENTS : [pick]) : need.missing
  return [...(need.git ? ['git' as const] : []), ...agents]
}

/** 설치 셸을 보낸 뒤 이만큼 지나도 installing이 한 번도 안 보이고 찾지도 못하면 「마치지 못함」(셸이 바로 끝난 경우) */
export const SEEN_GRACE_MS = 20_000

export interface Run { at: number; seen: boolean }
/** 줄 상태: 찾으면 준비됨, 셸이 열려 있으면 설치하는 중, 보냈는데 셸이 닫혔고 못 찾으면 마치지 못함 */
export function rowState(k: ToolKey, tools: Tools | null | undefined, run: Run | undefined, now: number): RowState {
  const t = tools?.[k]
  if (t?.found) return 'ready'
  if (!run) return t?.installing ? 'busy' : 'wait'
  if (t?.installing) return 'busy'
  if (run.seen || now - run.at > SEEN_GRACE_MS) return 'fail'
  return 'busy'
}

/** 다음에 보낼 것: 앞 줄이 모두 끝났을 때(준비됨·마치지 못함) 아직 안 보낸 첫 줄 */
export function nextKey(queue: ToolKey[], states: Record<string, RowState>, runs: Record<string, Run | undefined>): ToolKey | null {
  for (const k of queue) {
    if (states[k] === 'ready' || states[k] === 'fail') continue
    if (states[k] === 'busy' || runs[k]) return null
    return k
  }
  return null
}

/** 저절로 띄울지: Mac 화면, 빠진 것이 있음, 「다시 묻지 않기」가 아님(둘 다 없으면 그 칸이 없어 무시), 이번 실행에서 「나중에」 안 함, 둘러보기·창이 안 떠 있음 */
export function autoShow(o: { phone: boolean; need: Need | null; never: boolean; later: boolean; busy: boolean }): boolean {
  if (o.phone || !o.need || o.later || o.busy) return false
  return o.need.kind === 'none' || !o.never
}

/** POST 실패 code → 문구 키 */
export function installFail(data: Record<string, unknown> | undefined): 'setupHelp.errMacOnly' | 'setupHelp.errStart' {
  const c = data?.code
  return c === 'mac-only' ? 'setupHelp.errMacOnly' : 'setupHelp.errStart'
}

// 손으로 여는 길(둘러보기·첫 실행 안내·Mac 상태): 화면 어디서나 이 이벤트로 App의 카드를 연다
const OPEN = 'rp:setup-help'
export const openSetupHelp = () => { window.dispatchEvent(new Event(OPEN)) }
export const onOpenSetupHelp = (f: () => void) => { window.addEventListener(OPEN, f); return () => window.removeEventListener(OPEN, f) }
