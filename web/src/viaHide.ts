// 휴대폰 + 다른 Mac 세션(주인 Mac을 거쳐 감, ⑦)에서 서버가 403 not-allowed로 막는 단추는 보이지 않게 한다(개발총괄 12/9, PRODUCT 결정 23).
// 숨긴 단추가 부르는 경로를 여기 모아 두고, scripts/viaHide.test.ts가 서버 허용 목록(검토 via_allow) 밖인지 지킨다.
// 경로는 일꾼 쪽 기준(웹은 앞에 /api/macs/{mac}를 붙여 부름).

/** 휴대폰 + 원격 세션에서 숨기는 단추와 그 단추가 부르는 경로 */
export const VIA_HIDDEN = [
  { where: 'Life archive', method: 'POST', path: '/api/sessions/{id}/archive' },
  { where: 'Life trash', method: 'POST', path: '/api/sessions/{id}/trash' },
  { where: 'list menu archive', method: 'POST', path: '/api/sessions/{id}/archive' },
  { where: 'list menu trash', method: 'POST', path: '/api/sessions/{id}/trash' },
  { where: 'StopBar preview', method: 'GET', path: '/api/sessions/{id}/stopped/preview' },
  { where: 'StopBar resume', method: 'POST', path: '/api/sessions/{id}/stopped/resume' },
  { where: 'StopBar handoff', method: 'POST', path: '/api/sessions/{id}/stopped/handoff' },
  { where: 'StopBar revert', method: 'POST', path: '/api/sessions/{id}/stopped/revert' },
  { where: 'RecoverBar open', method: 'POST', path: '/api/sessions/{id}/recover' },
] as const

/** 그대로 두는 단추가 부르는 경로(허용 목록 안이어야 함) */
export const VIA_KEPT = [
  { where: 'Life end', method: 'POST', path: '/api/sessions/{id}/end' },
  { where: 'answer', method: 'POST', path: '/api/sessions/{id}/answer' },
  { where: 'ask card', method: 'POST', path: '/api/sessions/{id}/ask/answer' },
  { where: 'input / queued send', method: 'POST', path: '/api/sessions/{id}/input' },
  { where: 'rename', method: 'POST', path: '/api/sessions/{id}/title' },
  { where: 'tags', method: 'PUT', path: '/api/sessions/{id}/tags' },
  { where: 'close', method: 'DELETE', path: '/api/sessions/{id}' },
  { where: 'deliver to session', method: 'POST', path: '/api/sessions/{id}/deliver' },
  { where: 'new request', method: 'POST', path: '/api/sessions' },
  { where: 'new request advanced (models)', method: 'GET', path: '/api/models' },
] as const

/** 이 화면이 휴대폰(RTC 데이터 채널)이고 세션이 다른 Mac 것이면 숨긴다 */
export const viaHidden = (phone: boolean, mac: unknown) => phone && !!mac
