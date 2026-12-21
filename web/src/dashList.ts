// 대시보드와 목록 같이 보기(1.2.0, DESIGN 「대시보드와 목록 같이 보기」). 판정만 모은 순수 파일(scripts/dashList.test.ts).
// 데스크톱(761px 이상)·이 Mac 화면만. 휴대폰 웹(760px 이하·RTC)과 iOS는 그대로(대시보드가 화면 전체).

/** 대시보드 칸 한 번 누름: 'select' = 목록에서 그 줄을 고름(12/10 새 동작), 'open' = 예전처럼 세션 열기.
 *  행동 변화를 되돌릴 때는 이 값 하나만 'open'으로 바꾼다(기획 12/10) */
export const CELL_CLICK: 'select' | 'open' = 'select'

/** 이 폭 이상이면 대시보드 옆에 목록을 둔다(사이드바 240 + 목록 360 + 대시보드 500). 그 아래(761–1100)는 열 때 접는다 */
export const DASH_LIST_MIN = 1101
export const midWidth = (w: number) => w >= 761 && w < DASH_LIST_MIN

export type View = 'work' | 'dash' | 'shelf' | 'settings' | 'remotes' // remotes(1.3.0 원격지)는 settings처럼 넓은 화면
/** 배치: 목록을 그리나(boardShown), 숨기나(listGone), 대시보드가 목록 옆인가(dashList).
 *  listOff = 저장한 「티켓 목록 숨기기」(rp.hideList), autoFold = 761–1100에서 대시보드를 열 때 접은 것(저장하지 않음) */
export function dashLayout(o: { narrow: boolean; phone: boolean; view: View; listOff: boolean; autoFold: boolean }) {
  const dashList = !o.narrow && !o.phone && o.view === 'dash'
  const boardShown = o.view === 'work' || dashList
  const listGone = !o.narrow && (o.view === 'work' ? o.listOff : dashList ? o.listOff || o.autoFold : false)
  return { dashList, boardShown, listGone }
}

/** 대시보드에 들어갈 때 접을지: 761–1100 폭에서만(저장하지 않는다) */
export const foldOnEnter = (view: View, width: number) => view === 'dash' && midWidth(width)

/** 칸 한 번 누름의 결과: select = 목록에서 고를 id(목록에 없으면 null), mark = 칸 잉크 테두리, open = 세션 열기 */
export function cellPick(id: string, inList: boolean, mode: 'select' | 'open' = CELL_CLICK): { select: string | null; mark: string | null; open: boolean } {
  if (mode === 'open') return { select: id, mark: null, open: true }
  return { select: inList ? id : null, mark: id, open: false }
}

/** 칸 강조(steel-3 + 닿은 선 굵게): 칸 hover가 먼저, 없으면 목록 줄 hover·초점 */
export const hotCell = (cellHover: string | null, listHot: string | null) => cellHover ?? listHot
