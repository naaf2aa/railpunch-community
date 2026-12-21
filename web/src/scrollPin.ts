// 세션 화면을 위로 올려 읽는 동안 새 출력이 오면 읽던 자리를 잃던 것(12/13 사용자 「새 내용이 나오면 자꾸 화면이 새로고침되고 맨 밑으로 온다」).
// Claude Code는 이미 스크롤백으로 올라간 줄이 바뀌면 화면과 스크롤백을 모두 지우고(ED2 + ED3 `\x1b[3J`) 대화 전체를 처음부터 다시 쓴다.
// xterm은 ED3에서 보던 위치(viewportY)를 0으로 버리므로, 다시 쓰인 뒤에는 읽던 줄과 상관없는 곳(맨 위·맨 아래)에 서게 된다.
// 그래서 읽는 중에 ED3가 오면 보던 줄 번호와 그 줄들의 글을 기억해 두고(pin), 다시 쓰인 출력에서 같은 글을 찾아 그 자리로 돌려놓는다.
// 맨 아래에서 따라가던 중이면 아무것도 하지 않는다(보통 터미널처럼 계속 따라 내려감).
// 일반 버퍼의 세션별 상한. 80열 기준 셀 데이터(셀당 12바이트)는 약 9.2 MiB + 줄 객체 등.
// 재접속 때 서버가 보내는 바이트 수와 대체 화면의 자체 기록은 이 값과 별개다.
export const SCROLLBACK_LINES = 10_000

export function atBufferBottom(b: { viewportY: number; baseY: number }): boolean {
  return b.viewportY >= b.baseY
}

// 짧게 다시 그려 원래 번호가 사라지면 끝에서 읽던 거리만큼 올린다.
// base 자체로 이동하면 다음 출력부터 다시 맨 아래를 따라간다.
export function pinFallback(y: number, oldBase: number, base: number): number {
  return y < base ? y : Math.max(0, base - Math.max(1, oldBase - y))
}

export type Pin = { y: number; key: string[] }

// 다시 쓰기가 여러 묶음으로 나뉘어 와도 기다리는 시간. 이 안에 같은 글이 안 나오면 기억한 줄 번호나 끝에서의 거리로 돌아간다
export const PIN_MS = 1500
// 같은 글을 찾는 범위(기억한 줄 번호 위아래). 다시 쓴 대화가 앞에서 몇 줄 늘거나 줄어도 찾는다
export const PIN_SPAN = 400
const KEY_ROWS = 3

type LineAt = (i: number) => string | undefined

export function pinAt(line: LineAt, y: number): Pin {
  const key: string[] = []
  for (let i = 0; i < KEY_ROWS; i++) key.push(line(y + i) ?? '')
  return { y, key }
}

// 돌아갈 자리. 같은 글을 찾으면 sure(여기서 끝), 못 찾았지만 기억한 줄 번호 아래까지 다시 쓰였으면 그 번호로 두고 더 찾음(sure 아님),
// 아직 거기까지 안 왔으면 null(더 기다림).
// 돌아갈 줄은 늘 base보다 위다: xterm은 viewportY가 baseY에 닿으면 맨 아래로 보고 다시 따라가기 시작한다
// (다시 쓰기 묶음이 마침 기억한 줄에서 끊기면 그 순간 base === y라 따라가기로 바뀌던 것, 12/13 실제 화면 시험 5번 중 1번)
export function findPin(line: LineAt, pin: Pin, base: number, span = PIN_SPAN): { y: number; sure: boolean } | null {
  const blank = pin.key.every((s) => s.trim() === '')
  if (!blank) {
    const same = (y: number) => y >= 0 && y < base && pin.key.every((s, i) => (line(y + i) ?? '') === s)
    for (let d = 0; d <= span; d++) {
      if (same(pin.y + d)) return { y: pin.y + d, sure: true }
      if (d && same(pin.y - d)) return { y: pin.y - d, sure: true }
    }
  }
  return base > pin.y ? { y: pin.y, sure: blank } : null
}

// 대체 화면에 머문 시간은 일반 화면의 재출력 대기 시간에 넣지 않는다.
export function pinDeadline(term: import('@xterm/xterm').Terminal, restore: () => void, ms = PIN_MS) {
  let timer: ReturnType<typeof setTimeout> | undefined
  function arm() {
    clearTimeout(timer)
    if (term.buffer.active.type === 'normal') timer = setTimeout(restore, ms)
  }
  const sub = term.buffer.onBufferChange(arm)
  arm()
  return () => { clearTimeout(timer); sub.dispose() }
}
