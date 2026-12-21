/**
 * TURN 자격 보관(rtcLink). edge가 주는 자격은 ttl(TURN_TTL 4시간)이 지나면 relay 후보를 못 얻는다(12/10, 검토와 같은 규칙).
 * - 보관은 응답 ttl에서 10분을 뺀 때까지만. 응답에 ttl이 없으면(옛 edge) 4시간으로 본다.
 * - 채널을 못 열고 실패했는데 받은 지 10분이 넘었으면 버려서 다음 시도에서 새로 받는다.
 *   실패할 때마다 받지 않는 것은 하루 발급 한도(TURN_PER_DAY 48) 때문이다.
 */
export const ICE_MARGIN_MS = 10 * 60_000
const DEFAULT_TTL_S = 4 * 3600

export type IceCache<S> = { servers: S; got: number; until: number }

export const iceKeep = <S>(servers: S, now: number, ttlS?: number): IceCache<S> => {
  const ttl = typeof ttlS === 'number' && ttlS > 0 ? ttlS : DEFAULT_TTL_S
  return { servers, got: now, until: now + Math.max(0, ttl * 1000 - ICE_MARGIN_MS) }
}

export const iceFresh = <S>(c: IceCache<S> | null, now: number): c is IceCache<S> => !!c && c.until > now

export const iceAfterOpenFail = <S>(c: IceCache<S> | null, now: number): IceCache<S> | null => (c && now - c.got > ICE_MARGIN_MS ? null : c)
