// 안내 서버에 다시 연결하는 1분 창(1.0.5, 사용자 결정 12/8, server/edge.go).
// 라이선스 요청에 서버가 503 {code:"reconnecting", retryIn, until}을 주면, 같은 요청을 2초마다 다시 보내며 「안내 서버에 다시 연결하는 중… N초」를 그린다.
// 1분이 지나거나 안내 서버가 거절하면 서버가 최종 오류(400 offline, edgeCode 4029·4003)를 준다. 그 문구는 edgeFailText로.
import { useEffect, useState } from 'react'
import { ApiError } from './rtcLink'
import { api, RTC } from './live'
import type { EdgeLink } from './model'
import { t } from './i18n/core'

const EVERY = 2000
/** 서버 창(1분)보다 조금 길게. 서버가 최종 답을 주지 않는 옛 판이어도 끝없이 돌지 않게 */
const GIVE_UP = 80_000

export const isReconnecting = (e: unknown): e is ApiError => e instanceof ApiError && e.status === 503 && e.data?.code === 'reconnecting'

/** fn을 부르고, 다시 연결하는 중이면 남은 초를 onWait로 알리며 2초마다 다시 부른다. 끝나면 onWait(null) */
export async function withReconnect<T>(fn: () => Promise<T>, onWait: (sec: number | null) => void): Promise<T> {
  const start = Date.now()
  try {
    for (;;) {
      try {
        return await fn()
      } catch (e) {
        if (!isReconnecting(e) || Date.now() - start > GIVE_UP) throw e
        const n = Number(e.data?.retryIn)
        onWait(Number.isFinite(n) && n > 0 ? Math.ceil(n) : 1)
        await new Promise((ok) => window.setTimeout(ok, EVERY))
      }
    }
  } finally { onWait(null) }
}

/** 최종 오류 문구: 안내 서버가 닫은 코드(4029 하루 등록 한도, 4003 서명 불일치)는 화면 언어로, 아니면 서버 문장 그대로 */
export function edgeFailText(e: unknown): string {
  const code = e instanceof ApiError ? Number(e.data?.edgeCode ?? 0) : 0
  if (code === 4029) return t('edgeLink.fail4029')
  if (code === 4003) return t('edgeLink.fail4003')
  return (e as Error).message
}

/** 안내 서버 연결(GET /api/system edge). Mac 화면만(휴대폰은 이미 안내 서버를 거쳐 붙어 있음).
 *  fast(짝 번호를 보이는 중)거나 다시 연결하는 중이면 2초마다, 아니면 30초마다. edge가 null(안내 서버를 쓰지 않는 개발판)·옛 서버면 null */
export function useEdgeLink(liveToken: string | null | undefined, fast = false): EdgeLink | null {
  const [edge, setEdge] = useState<EdgeLink | null>(null)
  const on = !!liveToken && liveToken !== RTC
  const quick = fast || !!edge?.reconnecting
  useEffect(() => {
    if (!on) { setEdge(null); return }
    let stop = false
    const load = () => api.system(liveToken!).then((s) => { if (!stop) setEdge(s.edge ?? null) }, () => {})
    load()
    const id = window.setInterval(load, quick ? EVERY : 30_000)
    return () => { stop = true; window.clearInterval(id) }
  }, [on, liveToken, quick])
  return edge
}

/** 연결 줄 문구(검토 12/8): 다시 연결하는 중이면 「… N초」, 끊겼고 이유가 있으면 그 이유(4029·4003은 화면 언어), 이유가 없으면 기본 끊김. 붙어 있거나 모르면 null */
export function edgeLineText(e: EdgeLink | null): { text: string; wait: boolean } | null {
  if (!e || !e.configured || e.connected) return null
  if (e.reconnecting) return { text: t('edgeLink.reconnecting', { n: Math.max(1, Math.ceil(e.retryIn ?? 1)) }), wait: true }
  if (e.code === 4029) return { text: t('edgeLink.fail4029'), wait: false }
  if (e.code === 4003) return { text: t('edgeLink.fail4003'), wait: false }
  return { text: e.message || t('edgeLink.down'), wait: false }
}

/** 짝 번호 아래 한 줄: 안내 서버에 붙어 있지 않으면 휴대폰이 번호로 이 Mac을 찾지 못한다 */
export function EdgeWait({ liveToken, className }: { liveToken: string; className?: string }) {
  const line = edgeLineText(useEdgeLink(liveToken, true))
  if (!line) return null
  return <p className={`${className ?? ''} edgeWait${line.wait ? '' : ' edgeWait--bad'}`} role={line.wait ? 'status' : 'alert'}>{line.text}</p>
}
