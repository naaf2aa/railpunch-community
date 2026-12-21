// 시스템 뒤로 가기(1.2.x, DESIGN 「휴대폰 홈 화면에 추가와 Android PWA」 ⑤-3)
// 휴대폰 폭에서 시트·메뉴·요청 창·세션 상세가 열리면 history에 한 칸을 쌓고, 뒤로 가기는 맨 위 하나를 닫는다.
// 목록 맨 위(쌓인 칸 없음)에서만 브라우저 기본대로 앱을 나간다.
// 화면 단추로 닫으면 그 칸은 「죽은 칸」이 된다. 같은 순간 다른 층이 열리면(메뉴 → 상세) 그 층이 죽은 칸을 replaceState로 다시 쓰고,
// 아니면 다음 틱에 history.back()으로 걷어 낸다(그 popstate는 건너뜀). 그래도 남은 죽은 칸에 뒤로 가기로 닿으면 한 번 더 넘긴다.
import { useEffect, useRef } from 'react'

const KEY = 'rpLayer'
const narrow = () => typeof window !== 'undefined' && window.matchMedia('(max-width: 760px)').matches

interface Layer { id: number; close: () => void }
const stack: Layer[] = []
let eat = 0 // 단추로 닫은 층의 칸을 걷어 내며 생긴 popstate 수
let seq = Number(((typeof history !== 'undefined' && history.state) as Record<string, unknown> | null)?.[KEY]) || 0

const stateId = (s: unknown) => { const v = (s as Record<string, unknown> | null)?.[KEY]; return typeof v === 'number' ? v : 0 }
const live = (id: number) => stack.some((l) => l.id === id)

/** popstate 뒤 처리(순수 판정): 닫을 층과 죽은 칸을 넘길지 */
export function onBack(target: number, ids: readonly number[]) {
  const close = ids.filter((id) => id > target)
  const skip = target > 0 && !ids.includes(target)
  return { close, skip }
}

if (typeof window !== 'undefined') {
  window.addEventListener('popstate', (e) => {
    if (eat > 0) { eat--; return }
    const { close, skip } = onBack(stateId(e.state), stack.map((l) => l.id))
    for (const id of close.reverse()) {
      const i = stack.findIndex((l) => l.id === id)
      if (i >= 0) { const [l] = stack.splice(i, 1); l.close() }
    }
    if (skip) history.back()
  })
}

/** open인 동안 뒤로 가기 한 칸을 차지한다. close는 뒤로 가기를 눌렀을 때 부른다 */
export function useBackLayer(open: boolean, close: () => void) {
  const ref = useRef(close)
  ref.current = close
  useEffect(() => {
    if (!open || !narrow()) return
    const me: Layer = { id: ++seq, close: () => ref.current() }
    const cur = stateId(history.state)
    const next = { ...(history.state ?? {}), [KEY]: me.id }
    if (cur > 0 && !live(cur)) history.replaceState(next, '')
    else history.pushState(next, '')
    stack.push(me)
    return () => {
      const i = stack.indexOf(me)
      if (i < 0) return // 뒤로 가기로 닫힘: 칸은 이미 빠졌다
      stack.splice(i, 1)
      // 단추로 닫힘: 다른 층이 이 칸을 다시 쓰지 않았고 지금 이 칸 위에 있으면 걷어 낸다
      window.setTimeout(() => { if (stateId(history.state) === me.id) { eat++; history.back() } }, 0)
    }
  }, [open])
}
