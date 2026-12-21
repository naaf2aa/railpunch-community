// 마지막으로 보던 화면(티켓·상세 탭·보기·필터·프로젝트)을 기기에 기억한다.
// 새로 고침(새 버전 반영 포함)이나 앱을 다시 연 뒤 같은 자리로 돌아오기 위한 편의 상태라,
// 저장소가 막혀 있거나 비어도 화면은 기본값으로 그대로 돈다.

export type Pane = 'term' | 'files' | 'changes'
export type View = 'work' | 'dash' | 'shelf' | 'settings'
export interface LastView {
  ticket?: string | null
  /** 휴대폰에서 상세를 열어 둔 채였는지 */
  detail?: boolean
  pane?: Pane
  /** pane이 어느 티켓의 탭인지(한 쌍으로 저장) */
  paneFor?: string
  view?: View
  filter?: string
  proj?: string | null
  /** 쉬는 중 숨기기(눈 단추, DESIGN 「### 쉬는 중 숨기기」) */
  hideIdle?: boolean
}

const KEY = 'rp.lastView'
const PANES: readonly Pane[] = ['term', 'files', 'changes']

/** 그 티켓의 저장된 상세 탭. 다른 티켓이거나 옛 값·망가진 값이면 터미널 */
export function paneFor(ticket: string): Pane {
  const l = loadLastView()
  return l.paneFor === ticket && PANES.includes(l.pane as Pane) ? (l.pane as Pane) : 'term'
}

export function loadLastView(): LastView {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? '{}') as unknown
    return v && typeof v === 'object' ? (v as LastView) : {}
  } catch {
    return {}
  }
}

export function saveLastView(patch: LastView) {
  try {
    localStorage.setItem(KEY, JSON.stringify({ ...loadLastView(), ...patch }))
  } catch {
    // 개인 정보 보호 모드 등: 기억하지 못해도 괜찮다
  }
}
