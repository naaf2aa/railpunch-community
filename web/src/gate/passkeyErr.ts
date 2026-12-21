// 패스키 실패 나누기(브라우저 API 없이, node 시험이 그대로 읽는다, 실기 C1·후보 4)
// SecurityError = rpId가 지금 주소와 맞지 않음: 다시 눌러도 안 되니 「짝 맺은 주소로 열기」 안내.
// InvalidStateError = 등록 중 이 기기(같은 iCloud 키체인 포함)에 이 Mac용 패스키가 이미 있음(excludeCredentials): 다시 눌러도 같다.
// NotSupportedError = 이 브라우저·인증기가 패스키(이 알고리즘)를 못 씀: 다시 눌러도 같다.
// NotAllowedError·AbortError = 사용자가 OS 창을 닫음·시간 초과(확인 때는 이 기기에 패스키 없음도): cancel. 등록 화면은 오류 없이 버튼만 남기고(w10), 확인 시트는 다시 누르기.
// 그 밖은 다시 누르기.
export type PasskeyErrKind = 'origin' | 'dup' | 'unsupported' | 'cancel' | 'retry'
export const passkeyErrKind = (e: unknown): PasskeyErrKind => {
  const n = (e as { name?: unknown } | null)?.name
  return n === 'SecurityError' ? 'origin' : n === 'InvalidStateError' ? 'dup' : n === 'NotSupportedError' ? 'unsupported' : n === 'NotAllowedError' || n === 'AbortError' ? 'cancel' : 'retry'
}
