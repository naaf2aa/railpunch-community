/**
 * 다시 잇기 타이머 하나(rtcLink). 새로 걸면 예전 것을 지우고, 터질 때 이미 열려 있으면 아무것도 하지 않는다.
 * LTE↔5G 전환 때 예전 타이머가 늦게 터져 멀쩡한 연결을 닫고 다시 붙던 것(12/10, 검토 iOS와 같은 원인)
 */
export class RetryTimer {
  private id: ReturnType<typeof setTimeout> | undefined
  private readonly isOpen: () => boolean
  constructor(isOpen: () => boolean) { this.isOpen = isOpen }
  arm(ms: number, fn: () => void) {
    this.clear()
    this.id = setTimeout(() => { this.id = undefined; if (!this.isOpen()) fn() }, ms)
  }
  clear() {
    if (this.id !== undefined) clearTimeout(this.id)
    this.id = undefined
  }
}

/**
 * 무응답 판단: 마지막으로 인증된 Mac 프레임을 받은 지 5초가 넘었으면 끊긴 것으로 본다(0이면 아직 모름).
 * 다만 전송 계층이 그사이 바이트를 더 받았으면(grew: 선택된 candidate-pair bytesReceived가 지난 확인보다 늘어남)
 * 큰 메시지가 오는 중이라 30초까지는 기다린다. 느린 망에서 Mac의 큰 /api 응답 하나가 5초 넘게 걸려 끊기던 것(12/10 rp-link3, iOS 검토와 같은 규칙)
 */
export const RX_DEAD_MS = 5000
export const RX_HARD_MS = 30000
/**
 * 규약 2(ping1): lastPong(rp-ping pong 도착)도 살아 있음으로 본다. 다만 rp(lastRx)가 30초 넘게 조용하면 pong이 와도 끊긴 것
 * (서버가 ping1 연결에 rp가 10초 조용하면 tick을 보낸다). lastPong 0이면 예전과 같다.
 */
export const rxDead = (lastRx: number, now: number, grew = false, lastPong = 0) =>
  lastRx > 0 && (now - lastRx > RX_HARD_MS || (now - Math.max(lastRx, lastPong) > RX_DEAD_MS && !grew))

/** ping1인데 rp-ping pong이 4초 넘게 없음(켠 때부터 셈): rp ping으로 돌아간다. 서버가 ping1을 껐거나 채널이 막힌 경우 */
export const PING_STALE_MS = 4000
export const pingStale = (since: number, lastPong: number, now: number) => since > 0 && now - Math.max(since, lastPong) > PING_STALE_MS
