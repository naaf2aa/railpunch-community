// 휴대폰 두 Mac 한 목록(⑦ 1.2.0, 설계 문서 8절). 판정만 모은 순수 파일(node 시험).
// 휴대폰은 주인 Mac을 거쳐 Mac 화면과 같은 /api/macs* 경로를 부른다. 터미널은 데이터 채널 s="<일꾼 Mac id>/<세션 id>".
// 오류 글은 서버가 그 언어로 준다(phone-macs-off·not-allowed·via-off·offline). 웹은 code로 갈래만 나눈다.

/** 여러 Mac 입구를 켤지: 감춤 스위치(features.multiMac) + 휴대폰이면 이 기기의 viaMacs */
export function macsOn(s: { features?: { multiMac?: boolean }; viaMacs?: boolean } | null | undefined, phone: boolean): boolean {
  return s?.features?.multiMac === true && (!phone || s.viaMacs === true)
}

/** 데이터 채널 구독 키: 다른 Mac 세션(「@<mac>:<id>」)이면 「<mac>/<id>」, 이 Mac 세션은 그대로 */
export function phoneSubKey(id: string): string {
  const m = /^@([A-Za-z0-9_-]+):(.+)$/.exec(id)
  return m ? `${m[1]}/${m[2]}` : id
}

/** 휴대폰 단추가 꺼졌다는 거절인지(그러면 목록을 바로 숨긴다) */
export const phoneOff = (data: Record<string, unknown> | undefined) => data?.code === 'phone-macs-off'

/** ⑦ 일꾼 세션 알림(1.2.0, 검토): 서비스 워커가 푼 안쪽 ticket이 「<mac>/<sid>」면 일꾼 세션(@mac:sid)을 연다.
 *  이 Mac 세션 ticket은 그대로. 일꾼 세션인데 입구(macsOn)가 꺼졌으면 null — 목록만 연다 */
export function noteTicket(ticket: string, macsEnabled: boolean): { id: string; remote: boolean } | null {
  const m = /^([A-Za-z0-9_-]+)\/([^/]+)$/.exec(ticket)
  if (!m) return { id: ticket, remote: false }
  return macsEnabled ? { id: `@${m[1]}:${m[2]}`, remote: true } : null
}
