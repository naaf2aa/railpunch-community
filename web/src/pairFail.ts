// 짝 맺기 실패 응답 읽기(1.2.0): edge·Mac 서버는 {code, error} JSON, 옛 edge는 글만 준다.
// 아는 code는 화면 언어 문구로, 모르는 code는 error 글, JSON이 아니면 본문 글 그대로(검토 12/8).
export type PairFailKey = 'pair_notFound' | 'pair_macOffline' | 'pair_tooMany' | 'pair_limit'

const KEYS: Record<string, PairFailKey> = { 'pair-not-found': 'pair_notFound', 'mac-offline': 'pair_macOffline', 'too-many': 'pair_tooMany', 'pair-limit': 'pair_limit' } // pair-limit: 짝 기기 5대가 참(1.3.0, 409)

export function readPairFail(body: string): { key?: PairFailKey; msg: string } {
  const text = body.trim()
  try {
    const j = JSON.parse(text) as { code?: unknown; error?: unknown }
    if (j && typeof j === 'object') {
      const key = typeof j.code === 'string' && Object.hasOwn(KEYS, j.code) ? KEYS[j.code] : undefined
      return { key, msg: typeof j.error === 'string' && j.error ? j.error : text }
    }
  } catch { /* 옛 edge: 글 */ }
  return { msg: text }
}
