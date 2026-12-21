// 프로젝트 종이 색(tint)·티켓 강조(mark) (1.2.0, 12/8 사용자 결정, DESIGN 「프로젝트 종이 색과 티켓 강조」).
// 서버는 이름 열쇠만 저장한다(server/marks.go tintKeys·markKeys). 색 값은 styles.css의 --tint-*·--mark-* 한 곳.
// 상태 색과 섞이지 않게: 종이 색은 티켓 본문에만(떼는 칸은 paper), 강조는 빨강·초록·보라·노랑 계열을 쓰지 않는다.
export const TINTS = ['yellow', 'sky', 'pink', 'mint', 'lavender'] as const
export const MARKS = ['orange', 'teal', 'blue', 'navy', 'ink'] as const
export type TintKey = (typeof TINTS)[number]
export type MarkKey = (typeof MARKS)[number]
export const isTint = (k: string | undefined | null): k is TintKey => !!k && (TINTS as readonly string[]).includes(k)
export const isMark = (k: string | undefined | null): k is MarkKey => !!k && (MARKS as readonly string[]).includes(k)

/** 카드에 붙일 class 끝말과 CSS 변수. 끝남은 종이 색을 빼고(paper-2 그대로) 강조만 남긴다. 모르는 열쇠는 없음으로 */
export function paint(tint: string | undefined, mark: string | undefined, done: boolean, base: string): { cls: string; vars: Record<string, string> } {
  const vars: Record<string, string> = {}
  let cls = ''
  if (!done && isTint(tint)) { cls += ` ${base}--tint`; vars['--tint'] = `var(--tint-${tint})` }
  if (isMark(mark)) { cls += ` ${base}--mark`; vars['--mark'] = `var(--mark-${mark})`; vars['--mark-ink'] = `var(--mark-${mark}-ink)` }
  return { cls, vars }
}
