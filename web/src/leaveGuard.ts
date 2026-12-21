// 보기(작업·보관함·설정)를 바꾸기 전에 물을 곳(① 노트 고치기): 등급 노트를 고치는 중이면 위키 화면이 「고친 내용을 버릴까요?」를 띄운다.
// 등급 노트의 고치던 글은 브라우저 저장소에 두지 않으므로(봉인), 나가기 전에 물어야 한다.
let handler: ((go: () => void) => void) | null = null
export const setLeaveHandler = (h: typeof handler) => { handler = h }
export const guardLeave = (go: () => void) => { if (handler) handler(go); else go() }
