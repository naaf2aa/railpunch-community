// 에이전트 배지(W71, 디자인 D17, DESIGN.md 「에이전트 배지」): 누가 일하는지 글자 배지로.
// claude → CC, codex → CDX, zsh → ZSH, bash → BASH, 그 밖의 셸은 실행 파일 이름 대문자 4글자까지(넘으면 앞 3글자), 모르면 SH.

export type BadgeTone = 'cc' | 'cdx' | 'ink' | 'etc'

/** 실행 파일 이름만(경로·앞 -·뒤 버전 꼬리 없이) */
const exeName = (a: string) => (a.split('/').pop() ?? '').replace(/^-+/, '').replace(/[^A-Za-z0-9].*$/, '')

export function badgeText(agent: string | undefined): string {
  const a = (agent ?? '').trim().toLowerCase()
  if (a === 'claude') return 'CC'
  if (a === 'codex') return 'CDX'
  const n = exeName(a).toUpperCase()
  if (!n || n === 'SHELL') return 'SH'
  return n.length <= 4 ? n : n.slice(0, 3)
}

export function badgeTone(agent: string | undefined): BadgeTone {
  const a = (agent ?? '').trim().toLowerCase()
  if (a === 'claude') return 'cc'
  if (a === 'codex') return 'cdx'
  const n = exeName(a)
  return n === 'zsh' || n === 'bash' ? 'ink' : 'etc'
}

/** 12/12 「색은 프로젝트와 상태에만」: 카드·목록·대시보드·머리줄의 에이전트는 회색 글자.
 *  claude → Claude, codex → Codex, 셸은 실행 파일 이름 그대로(zsh). 이름을 모르는 셸은 ''(화면 언어의 「터미널」을 부르는 쪽이 쓴다) */
export function agentText(agent: string | undefined): string {
  const a = (agent ?? '').trim().toLowerCase()
  if (a === 'claude') return 'Claude'
  if (a === 'codex') return 'Codex'
  const n = exeName(a)
  return !n || n === 'shell' ? '' : n
}

type Title = { text: string; request?: string }

/** 직접 붙인 티켓 이름을 우선한다. 원문으로 되돌리면 다시 /rename 이름을 따른다. */
export const taskName = (t: Title & { sessionName?: string }) =>
  t.request !== undefined && t.text !== t.request ? t.text : t.sessionName?.trim() || t.text

/** 다른 창의 이름 변경을 반영하되 조회 도중 직접 바꾼 제목은 이전 응답으로 되돌리지 않는다. */
export function titlePatch(before: Title | undefined, current: Title, next: Title) {
  if (!before || before.text !== current.text || before.request !== current.request) return null
  if (next.request === undefined || (next.request === current.request && next.text === current.text)) return null
  return { text: next.text, request: next.request }
}
