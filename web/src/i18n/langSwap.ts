// 다음 판 ② 짝 맺기 전 언어 고르기(DESIGN 「짝 맺기 전 언어 고르기」): 다시 불러오지 않는 바꾸기의 순수 부분(node 시험).
// 저장값은 setLang과 같다(rp.lang, 「기기 언어 따르기」면 지움).

export const LANG_KEY = 'rp.lang'

/** 고른 값을 저장한다. auto(기기 언어 따르기)는 저장값을 지운다 */
export function saveChoice(store: Pick<Storage, 'setItem' | 'removeItem'>, l: string) {
  if (l === 'auto') store.removeItem(LANG_KEY)
  else store.setItem(LANG_KEY, l)
}
/** 그릴 언어: auto면 기기 언어 */
export const resolveChoice = <L extends string>(l: L | 'auto', device: L): L => (l === 'auto' ? device : l)

/** 언어가 바뀌었음을 듣는 쪽(짝 화면 두 곳) */
export function langBus() {
  const fns = new Set<() => void>()
  return {
    on: (fn: () => void) => { fns.add(fn); return () => { fns.delete(fn) } },
    emit: () => { for (const fn of [...fns]) fn() },
  }
}

/** 빨리 두 번 고르면 늦게 고른 쪽만 남긴다(사전을 읽는 동안 앞의 것이 끝나도 버린다) */
export function latestOnly() {
  let n = 0
  return { next: () => ++n, stale: (id: number) => id !== n }
}

/** rtc.html 「먼저 홈 화면에 추가」 안내(DOM): 언어가 바뀌면 같은 자리에서 다시 그리고, 「그래도 이 브라우저에서」는 처음 약속 그대로 true로 푼다.
    build는 안내 상자 + 언어 줄을 담은 한 덩이를 만든다(누르면 onAnyway) */
export function gateController<N>(o: {
  build: (onAnyway: () => void) => N
  mount: (n: N) => void
  replace: (old: N, n: N) => void
  remove: (n: N) => void
  onLang: (fn: () => void) => () => void
}): Promise<boolean> {
  return new Promise((done) => {
    let off = () => {}
    let cur: N
    const anyway = () => { off(); o.remove(cur); done(true) }
    cur = o.build(anyway)
    o.mount(cur)
    off = o.onLang(() => { const next = o.build(anyway); o.replace(cur, next); cur = next })
  })
}
