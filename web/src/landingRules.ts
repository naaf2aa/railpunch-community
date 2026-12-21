// 첫 실행 랜딩 차례·표정(DESIGN-ld2 표). node 시험이 읽는 파일이라 import 없음
/** [시작부터 ms, 단계] — 0 어둠이 걷힘 · 1 기차 진입 · 2 정차 · 3 문 쪽으로 · 4 문 열림 · 5 차장 내림 · 6 말 걸기 · 7 티켓 */
export const LANDING_STEPS: readonly (readonly [number, number])[] = [[60, 0], [1200, 1], [3800, 2], [4500, 3], [5300, 4], [5800, 5], [6700, 6], [7400, 7]]
/** 차장 표정: base(5) → ask(6) → handoff(9) → done(10) */
export const landingFace = (phase: number): 'base' | 'ask' | 'handoff' | 'done' => (phase >= 10 ? 'done' : phase >= 9 ? 'handoff' : phase >= 6 ? 'ask' : 'base')
/** 이 창에 랜딩을 띄울지: 이지가 켜진 판, Mac 앱 창, 처음 묻기 전(rp.modeAsked 없음). 브라우저 웹·휴대폰은 ModeAsk 그대로 */
export const wantLanding = (o: { enabled: boolean; macApp: boolean; asked: boolean }) => o.enabled && o.macApp && !o.asked
