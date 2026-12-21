// 대시보드 사용량 받기(GET /api/usage, 60초마다 화면이 보일 때만)와 툴팁 글. 항목 계산은 usageLine.ts(순수 함수).
// 마지막으로 받은 값은 접속 토큰별로 모듈에 둔다: 대시보드가 다시 그려져도(설정 → 대시보드) 첫 응답 전까지 빈 칸이 되지 않고,
// 받기가 잠깐 실패해도(usageFailHides) 그대로 보인다(12/13 A4).
import { useEffect, useState } from 'react'
import { api } from './live'
import { ApiError } from './rtcLink'
import { clock } from './model'
import { locale, t as tr } from './i18n/core'
import { usageFailHides, usageItems, usageTooOld, type UsageItem, type UsageOut } from './usageLine'

const POLL = 60_000
let last: { tk: string; out: UsageOut | null; at: number } | null = null

export function useUsage(liveToken: string | null | undefined): UsageItem[] | null {
  const [out, setOut] = useState<UsageOut | null>(() => (liveToken && last?.tk === liveToken ? last.out : null))
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!liveToken) return
    let dead = false
    setOut(last?.tk === liveToken ? last.out : null) // 같은 화면에서 토큰이 바뀌면 옛 토큰 값을 두지 않는다
    const keep = (o: UsageOut | null) => { last = { tk: liveToken, out: o, at: Date.now() }; setOut(o) }
    const load = () => api.usage(liveToken).then(
      (o) => { if (!dead) { keep(o); setNow(Date.now()) } },
      (e) => {
        if (dead) return
        const t = Date.now()
        setNow(t)
        // 옛 서버(404)·토큰 무효(401)·6시간 넘게 못 받음이면 숨기고, 잠깐의 실패는 마지막 값을 둔다
        if (usageFailHides(e instanceof ApiError ? e.status : undefined) || (last?.tk === liveToken && usageTooOld(last.at, t))) keep(null)
      },
    )
    void load()
    const iv = window.setInterval(() => { if (document.visibilityState === 'visible') void load() }, POLL)
    return () => { dead = true; window.clearInterval(iv) }
  }, [liveToken])
  return liveToken ? usageItems(out, now) : null // 토큰이 없으면(집중이 아님·예시) 옛 값을 보이지 않는다
}

/** 풀리는 시각: 하루 안이면 「15:00」, 넘으면 날짜와 함께 */
function when(ms: number): string {
  if (ms - Date.now() < 24 * 3600_000) return clock(ms)
  return new Date(ms).toLocaleString(locale(), { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false })
}

/** 툴팁·읽기 이름: 「Claude · 5시간 62% 사용, 15:00에 풀림 · 7일 41% 사용, 12. 15. 09:00에 풀림」 */
export function usageTip(it: UsageItem): string {
  const parts = it.windows.map((w) => {
    const win = tr(w.kind === '5h' ? 'dashboard.usage5h' : 'dashboard.usage7d', { pct: w.pct })
    return w.resetsAt ? tr('dashboard.usageResets', { win, time: when(w.resetsAt) }) : win
  })
  if (it.limitedUntil) parts.push(tr('dashboard.usageLimited', { time: when(it.limitedUntil) }))
  return [it.name, ...parts].join(' · ')
}
