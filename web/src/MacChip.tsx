// Mac 칩(여러 Mac, DESIGN.md 「여러 Mac」): 다른 Mac 세션에만 번호 앞에 「M2」. 네모, 색 없음(프로젝트 동그라미와 헷갈리지 않게).
// 연결이 끊기면 고리를 stamp로 바꾸고 오른쪽에 WifiOff. Mac 이름은 툴팁·aria에.
import { useState } from 'react'
import { WifiOff } from 'lucide-react'
import type { MacTag } from './model'
import { api, RTC } from './live'
import { macsChanged } from './macs'
import { t as tr } from './i18n/core'

export function MacChip({ mac, no }: { mac: MacTag; /** 붙는 세션 번호(aria 「<이름> Mac의 R-03」) */ no?: string }) {
  const tip = mac.revoked ? tr('mac.revokedTip', { name: mac.name }) : mac.off ? tr('mac.offTip', { name: mac.name }) : tr('mac.chipTip', { name: mac.name })
  return (
    <span className={`macchip${mac.off ? ' macchip--off' : ''}`} title={tip} aria-label={no ? tr('mac.sessionAria', { name: mac.name, no }) : tip}>
      <span className="macchip__s mono" aria-hidden>{mac.short}</span>
      {mac.off && <WifiOff className="macchip__off" size={12} aria-hidden />}
    </span>
  )
}

/** 다른 Mac 세션 터미널 위 띠(DESIGN 「끊김 문구」). 끊김: 그 Mac 세션은 계속 돌고, 다시 붙으면 이어 보여 줌 + 「다시 연결하는 중…」.
 *  일꾼 쪽에서 끊었으면(revoked): 자동 재시도 없음, 「<이름> 빼기」(DELETE /api/macs/{id}). 휴대폰(⑦)에는 그 단추가 없다(Mac 화면만) */
export function MacBand({ mac, liveToken }: { mac: MacTag; liveToken: string | null }) {
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const drop = async () => {
    if (!liveToken) return
    setBusy(true); setErr('')
    try { await api.macRemove(liveToken, mac.id); macsChanged() } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  return (
    <div className="ext macband" role="status">
      <WifiOff size={15} aria-hidden />
      <p className="macband__text">{mac.revoked ? tr('mac.revokedBand', { name: mac.name }) : tr('mac.offBand', { name: mac.name })}</p>
      {mac.revoked
        ? liveToken !== RTC && <button type="button" className="btn btn--ghost btn--sm macband__go" disabled={busy || !liveToken} onClick={() => void drop()}>{tr('mac.dropWorker', { name: mac.name })}</button>
        : <span className="macband__retry">{tr('mac.reconnecting')}</span>}
      {err && <p className="macband__err" role="alert">{err}</p>}
    </div>
  )
}
