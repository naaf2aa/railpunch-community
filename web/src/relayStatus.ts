import type { RelayInfo } from './model.ts'

// 사용량 소진은 해지가 아니다. 확인된 기간이 지나면 오래된 상태를 확정해 표시하지 않는다.
export function relayStatus(r: RelayInfo | undefined, now = Date.now()) {
  if (r?.tier !== 'paid' && r?.tier !== 'exhausted') return
  const sub = r.subscription
  if (sub?.state === 'processing') return { key: 'license.processing' } as const
  const until = sub?.until
  if (!until || !Number.isFinite(new Date(until).getTime())) return { key: 'license.subscribed' } as const
  if (until <= now) return { key: 'license.recheck' } as const
  const key = sub.state === 'ending' ? 'license.endsOn'
    : sub.state === 'renewing' ? 'license.renewsOn' : 'license.periodEnd'
  return { key, until } as const
}
