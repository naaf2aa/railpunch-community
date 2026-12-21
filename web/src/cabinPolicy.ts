// 이 브라우저의 요청 문구만 바꾼다. 서버·에이전트의 권한과 승인 절차에는 손대지 않는다.
const key = 'rp.cabin.askEdits'
export function askEdits() {
  try { return localStorage.getItem(key) === '1' } catch { return false }
}
export function saveAskEdits(value: boolean) {
  try { localStorage.setItem(key, value ? '1' : '0') } catch { return false }
  return true
}
export function approvalText(text: string, instruction: string) {
  return askEdits() ? text + '\n\n' + instruction : text
}
