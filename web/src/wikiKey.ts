// 위키 열쇠 키체인 상태(⑨, 서버 keychain.go wikiKeyState → /api/system wikiKey). 사람 화면에만 온다.
// 문구는 서버 msg가 아니라 state로 고른다(7개 언어). 모르는 state면 서버 msg 그대로. 순수 함수라 node 시험이 읽는다.
export type WikiKeyState = { state: string; msg?: string }
export type WikiKeyKey = 'wikiKey.denied' | 'wikiKey.waiting' | 'wikiKey.error' | 'wikiKey.missing'

const KEYS: Record<string, WikiKeyKey> = { denied: 'wikiKey.denied', waiting: 'wikiKey.waiting', error: 'wikiKey.error', missing: 'wikiKey.missing' }

/** 보일 글: 아는 state면 문구 키, 모르면 서버 msg, 둘 다 없으면 null(띠를 그리지 않음) */
export function wikiKeyLine(k: WikiKeyState | null | undefined): { key: WikiKeyKey } | { msg: string } | null {
  if (!k || !k.state) return null
  if (Object.hasOwn(KEYS, k.state)) return { key: KEYS[k.state] }
  return k.msg ? { msg: k.msg } : null
}

/** 봉인 노트 GET 실패(검토: 403 {code:"no-key", reason: missing|denied|waiting})를 같은 띠 모양으로.
 *  code가 없으면(옛 서버) null → 부른 쪽이 /api/system wikiKey로 떨어진다 */
export function keyFromFail(data: Record<string, unknown> | undefined): WikiKeyState | null {
  if (!data || data.code !== 'no-key') return null
  const r = typeof data.reason === 'string' ? data.reason : ''
  return { state: r === 'denied' || r === 'waiting' || r === 'missing' ? r : 'error', msg: typeof data.error === 'string' ? data.error : undefined }
}
