// 자동 재사용은 디스패처가 같은 과제의 후속이라고 확인한 경우만 허용한다.
import type { Ticket } from './model'

/** 확인 필요(권한·질문·폴더 믿기 등)인가: 서버 /input은 붙여넣기 + Enter를 바로 넣어, 마지막 Enter가 권한 메뉴의 강조된 선택(보통 1. Yes)을
 *  고를 수 있다(1.1.4, 검토 확인). 그래서 알아서·이어서 모두 이 세션에는 보내지 않는다 */
export const waiting = (t: Ticket) => t.status === 'needs' || !!t.need
/** 상태를 알 수 없는 세션(12/8 기획, DESIGN 「상태를 알 수 없는 세션」): 훅이 없는 셸은 서버가 쉬는지 일하는지 모른다.
 *  아이콘은 SquareTerminal, 상태 칩에는 세지 않고 「전체」에만, 「전체」 목록에서는 맨 끝 「셸」 묶음(끝남 앞) */
export const stateUnknown = (t: Pick<Ticket, 'shellUnknown' | 'status'>) => !!t.shellUnknown && t.status !== 'done' && t.status !== 'dispatching'

/** model.isShell과 같은 규칙(시험에서 model을 불러오지 않으려고 여기 둔다) */
export const shellAgent = (a: string) => a === 'zsh' || a === 'bash' || a === 'shell'

/** 같은 종류인가: 셸 명령이 에이전트 대화로, 에이전트 요청이 셸로 들어가면 안 된다(12/4 R-03 사고). 에이전트끼리는 같은 에이전트만 */
export const sameKind = (sessionAgent: string, agent: string) =>
  shellAgent(sessionAgent) === shellAgent(agent) && (shellAgent(agent) || sessionAgent === agent)

/** 구형 응답·대화 비움·불확실한 판단이면 새로 연다. 한 번 배정된 번호도 pool에 새 티켓이 붙어 중복으로 걸러진다. */
export function reusable(pool: Ticket[], hint: { reuse: string; sameTask?: boolean; clear: boolean } | undefined, projectId: string, agent: string, live: boolean): Ticket | undefined {
  if (!hint?.reuse || hint.sameTask !== true || hint.clear !== false) return undefined
  const matches = pool.filter((x) => x.id === hint.reuse || x.liveId === hint.reuse)
  const t = matches[0]
  if (matches.length !== 1 || !t || t.mac || t.gateDead || t.replyTo || t.subOnly || t.projectId !== projectId || t.status !== 'idle' || waiting(t)) return undefined
  if (shellAgent(t.agent) || shellAgent(agent) || !sameKind(t.agent, agent)) return undefined
  if (live && !t.liveId) return undefined
  if (pool.some((x) => x !== t && (x.id === t.id || (!!t.liveId && x.liveId === t.liveId)))) return undefined
  return t
}

/** 「이 티켓에 이어서」(continueId)로 보내도 되는가: 사용자가 고른 세션이라 에이전트 이름은 따지지 않고 종류만 본다.
 *  에이전트 요청(「알아서」·Claude·Codex)은 셸에, 셸 명령은 에이전트 대화에 들어가지 않는다. 이 Mac 세션만, 끝난 세션은 안 되고, 확인 필요는 queue(사람이 고른 「있는 세션」, 서버가 줄에 세움 검토)일 때만.
 *  요청 창 목록도 이것으로 거르고, 보내기 직전에 다시 본다(그 사이 확인 필요로 바뀌면 「알아서」로 떨어진다) */
export const canContinue = (t: Ticket | undefined, agent: string, queue = false): t is Ticket =>
  !!t && !t.mac && !!t.projectId && t.status !== 'dispatching' && t.status !== 'done' && (queue || !waiting(t)) && shellAgent(t.agent) === shellAgent(agent)

/** 새 요청·이어 보내기의 처음 상태: Mac에 닿으면 바로 일하는 중. 대기(queued)는 이 기기에 보관할 때(오프라인)만.
 *  동시에 도는 세션 수로 대기에 세우지 않는다(서버 한도 없음, 개인용 — 예전 흉내 값 4개 때문에 5번째 요청이 영원히 대기였던 1.2.0 기-06) */
export const arrivalStatus = (online: boolean): 'running' | 'queued' => (online ? 'running' : 'queued')

/** 옛 티켓에 이어 붙일 바뀐 값: 번호·liveId·parentId는 그대로, 글을 덧붙이고 일하는 중으로 */
export function continuePatch(old: Ticket, lines: string[], online: boolean): Partial<Ticket> {
  return { status: arrivalStatus(online), need: undefined, doneAt: undefined, output: [...old.output, ...lines] }
}
