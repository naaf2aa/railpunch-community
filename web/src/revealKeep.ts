// 목록이 고른 세션을 따라가는 규칙(1.3.0 실기 a1, 삼성 인터넷 PWA 「목록이 자꾸 밑으로 내려감」).
// 예전에는 순서(id+상태)가 바뀔 때마다 고른 세션을 scrollIntoView로 끌어와서, 사람이 위로 올려 둔 목록이
// 다른 세션이 일하는 중↔쉬는 중으로 바뀔 때마다 고른 줄 쪽(중간~아래)으로 내려갔다. 휴대폰은 목록에서도 고른 세션이 비지 않는다.
// 이제: 고른 세션이 바뀌면 보여 주고, 순서만 바뀌면 고른 줄이 그 전에 보이던 경우에만 따라간다(스크롤로 벗어나 있으면 그대로).
// 순수 판정은 scripts/revealKeep.test.ts
export type Span = { top: number; bottom: number }

/** 줄이 보이는 범위와 겹치나(1px 넘게) */
export const inView = (r: Span, view: Span) => r.bottom > view.top + 1 && r.top < view.bottom - 1

/** 고른 줄을 보이게 끌어올지: 고른 세션이 바뀌었거나, 순서만 바뀐 경우는 그 전에 보이던 때만 */
export const keepReveal = (selChanged: boolean, wasVisible: boolean) => selChanged || wasVisible

/** 실제로 스크롤되는 칸(넓은 화면은 목록 칸, 휴대폰 목록은 .app). 없으면 null(창 기준) */
export function scrollParent(el: HTMLElement | null): HTMLElement | null {
  for (let p = el; p; p = p.parentElement) {
    const o = getComputedStyle(p).overflowY
    if ((o === 'auto' || o === 'scroll') && p.scrollHeight > p.clientHeight) return p
  }
  return null
}

/** 목록 안 key 줄이 지금 화면에 보이나. 줄이 없으면(거르기 등) null: 판단을 바꾸지 않는다 */
export function rowShown(list: HTMLElement | null, key: string | null): boolean | null {
  const el = key ? list?.querySelector<HTMLElement>(`[data-key="${CSS.escape(key)}"]`) : null
  if (!list || !el) return null
  const r = scrollParent(list)?.getBoundingClientRect()
  const view = { top: Math.max(r?.top ?? 0, 0), bottom: Math.min(r?.bottom ?? window.innerHeight, window.innerHeight) }
  return inView(el.getBoundingClientRect(), view)
}
