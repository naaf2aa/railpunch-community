// 휴대폰 중계 한도에 닿아 느려졌을 때 안내(W88, PRODUCT.md 결정 22, 서버 S55 /api/license relay).
//  - 막는 화면·반복 팝업 없이 사이드바 연결 줄 아래 작은 안내 하나. 한 번 닫으면 그 달(relay.month)에는 다시 띄우지 않는다(기기에 기억)
//  - 첫 줄은 늘 「한도에 닿아 느려졌다, 같은 와이파이는 그대로 빠르다」. 둘째 줄은 경우(tier)에 따라: 업데이트 기간 끝남 → 갱신하면 30GB, 체험 → 구매.
//    라이선스(30GB)를 넘었거나 tier가 없으면(옛 안내 서버) 둘째 줄 없음
//  - 10분마다 다시 묻는다(느려짐은 달 단위라 자주 볼 필요 없음)
import { useEffect, useState } from 'react'
import { X } from 'lucide-react'
import { api } from './live'
import type { Live } from './live'
import type { RelayInfo } from './model'
import { t } from './i18n/core'

const KEY = 'rp.relayNoteClosed'

export function RelayNote({ live, onSettings }: { live: Live | null; onSettings: () => void }) {
  const [direct, setDirect] = useState(false)
  const [relay, setRelay] = useState<RelayInfo | null>(null)
  const [closed, setClosed] = useState(() => { try { return localStorage.getItem(KEY) ?? '' } catch { return '' } })
  const token = live?.ok ? live.token : null
  useEffect(() => {
    if (!token) return
    let stop = false
    const load = () => api.license(token).then((l) => { if (!stop) { setDirect(!!l.direct); setRelay(l.relay ?? null) } }, () => {})
    load()
    const id = window.setInterval(load, 10 * 60_000)
    return () => { stop = true; window.clearInterval(id) }
  }, [token])
  if (!relay?.throttle || closed === relay.month) return null
  const more = direct ? '' : relay.tier === 'expired' ? t('relay.renewHint') : relay.tier === 'trial' ? t('relay.buyHint') : ''
  const close = () => { try { localStorage.setItem(KEY, relay.month) } catch { /* 무시 */ } setClosed(relay.month) }
  return (
    <div className="relayNote" role="status">
      <p className="relayNote__text">{t('relay.slow')}</p>
      {more && <p className="relayNote__more">{more} <button type="button" className="relayNote__link" onClick={() => { onSettings(); window.setTimeout(() => document.getElementById('set-license')?.scrollIntoView({ block: 'start' }), 60) }}>{t('relay.openLicense')}</button></p>}
      <button type="button" className="relayNote__x" onClick={close} aria-label={t('relay.close')} title={t('relay.close')}><X size={14} aria-hidden /></button>
    </div>
  )
}

/** 설정 「라이선스」에 붙는 이번 달 사용량 한 줄. 서버 한도(2**30 단위, edge macplan.ts RELAY_LIMIT)와 같은 GB라 5GB·30GB가 그대로 보인다. 10GB 아래는 소수 한 자리 */
export function relayUsage(r: RelayInfo): string {
  if (r.tier === 'paid') return t('license.period', { used: (Math.floor(r.used / 1e7) / 100).toFixed(2) })
  if (r.tier === 'exhausted') return t('license.exhausted')
  if (r.tier === 'unavailable') return t('license.unavailable')
  const gb = (b: number) => (b / 1024 ** 3).toFixed(b < 10 * 1024 ** 3 ? 1 : 0)
  return t(r.throttle ? 'relay.usageSlow' : 'relay.usage', { used: gb(r.used), limit: gb(r.limit) })
}
