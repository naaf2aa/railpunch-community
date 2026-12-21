// Codex 훅 다시 믿기 필요(1.2.0, DESIGN 같은 이름 칸, 서버 c72a0e9). 순수 판정(scripts/hooksTrust.test.ts)
// 서버는 state "waiting" + wait.kind "hooks"(manual, reqId 없음)로 준다. 신뢰 화면에 키가 들어가지 않게 막으려는 것이다.
// 화면은 확인 필요가 아니라 쉬는 중으로 그리고(묶음·숫자·탭 배지·대시보드·소리에서 뺌), 사람이 터미널에서 믿을 일만 적는다
export const isHooksWait = (s: { state?: string; wait?: { kind?: string } }) => s.state === 'waiting' && s.wait?.kind === 'hooks'

/** 글 속 Codex 화면 글(「1. Review hooks」·「Review hooks」, 7개 언어 영어 그대로)과 `HATCH_HOOK`을 떼어 줄바꿈 없이 묶는다.
 *  [글, 묶을 말, 글, …] 홀수 자리가 묶을 말 */
export const splitBound = (text: string) => text.split(/(1\. Review hooks|Review hooks|HATCH_HOOK)/)
export const isMono = (part: string) => part === 'HATCH_HOOK'
