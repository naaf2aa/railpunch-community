// 터미널 크기를 서버(pty)에 언제 보낼지(12/12 안드로이드 삼성 인터넷 제보 「화면이 자꾸 밑으로 스크롤됨」).
// 손가락 화면은 주소창·도구막대·자판 추천 줄이 나타났다 사라질 때마다 보이는 높이(--vvh, viewport.ts)가 바뀌어 터미널 줄 수가 바뀐다.
// 그때마다 pty 크기를 보내면 Claude Code 같은 TUI가 화면을 지우고 다시 그리며 스크롤백까지 지워(ED3) 위로 올려 읽던 자리가 맨 아래로 간다.
// 그래서 화면 틀이 바뀌어 생긴 크기(ResizeObserver)는:
//  - 손가락 화면이 아니면 지금처럼 바로 보낸다(Mac 화면은 그대로)
//  - 칸 수가 바뀌었거나(회전·글꼴) 아직 한 번도 안 보냈으면 바로
//  - 줄 수도 칸 수도 그대로면 보내지 않는다
//  - 줄 수만 바뀌었고 위로 올려 읽는 중이면 맨 아래로 돌아올 때까지 미룬다(hold)
//  - 줄 수만 바뀌었고 맨 아래면 짧게 묶어 한 번만 보낸다(soon, 흔들림이 여러 번 와도 TUI 다시 그리기는 한 번)
// 연결이 열림·조작권 받음 같은 명시적 보내기(force)는 이 판정을 거치지 않는다.
export type SizeAct = 'now' | 'soon' | 'hold' | 'skip'
export const SIZE_SOON_MS = 250
export function sizeAct(a: { coarse: boolean; cols: number; rows: number; sentCols: number; sentRows: number; atBottom: boolean }): SizeAct {
  if (!a.coarse || a.sentCols === 0 || a.cols !== a.sentCols) return 'now'
  if (a.rows === a.sentRows) return 'skip'
  return a.atBottom ? 'soon' : 'hold'
}
