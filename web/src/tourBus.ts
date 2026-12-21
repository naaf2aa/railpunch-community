// 첫 실행 둘러보기(T1)가 「직접 해 보기」 단계를 넘기려고 듣는 실제 동작. 화면 코드가 그 일을 할 때 한 줄로 알린다.
// 사용 기록은 서버로 보내지 않는다: 이 알림은 이 탭 안에서만 돈다.
export type TourAct = 'open' | 'menu' | 'split' | 'window' | 'pair'

const ev = 'rp:tour'
export const tourSaw = (act: TourAct) => { window.dispatchEvent(new CustomEvent<TourAct>(ev, { detail: act })) }
export const onTourAct = (fn: (act: TourAct) => void) => {
  const h = (e: Event) => fn((e as CustomEvent<TourAct>).detail)
  window.addEventListener(ev, h)
  return () => window.removeEventListener(ev, h)
}
