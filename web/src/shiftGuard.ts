// 배치가 밀린 직후의 잘못 누름 막기(1.2.0, 12/10 R-09 의도치 않은 끝내기).
// 대기 메시지 묶음이 자동 전달로 사라지자 그 아래 「끝내기」 줄이 [보내기]·[버리기] 자리로 올라와 1초 안에 눌렸다.
// 묶음이 생기거나 사라지면(또는 단추 줄 위치가 바뀌면) 그때부터 SHIFT_MS 동안 그 줄의 누름을 무시한다.
export const SHIFT_MS = 600
/** 묶음이 사라진 뒤 자리를 접기 전까지 그대로 두는 시간 */
export const HOLD_MS = 900

let last = -Infinity
/** 배치가 바뀌었다고 적는다 */
export function noteShift(now = Date.now()) { last = now }
/** 막 밀렸나: 마지막 배치 변경에서 SHIFT_MS가 지나지 않았으면 true */
export function justShifted(now = Date.now(), at = last) { return now - at < SHIFT_MS }
/** 시험용 */
export function resetShift() { last = -Infinity }
