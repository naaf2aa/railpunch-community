import type { Terminal } from '@xterm/xterm'

/**
 * 휴대폰에서 터미널 화면을 손가락으로 끌면 지난 출력이 스크롤되게 한다.
 * xterm은 터치 스크롤을 제대로 받지 않아서, 세로로 끈 거리를 줄 수로 바꿔 터미널 기록을 스크롤하거나(scrollLines)
 * 앱이 마우스 신호를 받는 중이면 휠 신호로 넘긴다.
 * 살짝 누르기(탭)는 그대로 두어 키보드가 뜨게 하고, 손을 떼면 관성으로 조금 더 흐른다.
 */
export function touchScroll(term: Terminal, el: HTMLElement): () => void {
  let y0 = 0
  let x0 = 0
  let rest = 0 // 한 줄이 안 된 남은 거리(px)
  let dragging = false
  let lastY = 0
  let lastT = 0
  let v = 0 // px/ms, 위로 끌면 +
  let raf = 0

  const lineH = () => {
    const rows = el.querySelector('.xterm-rows') as HTMLElement | null
    return rows && term.rows ? rows.clientHeight / term.rows : 18
  }
  const move = (dy: number) => {
    rest += dy
    const h = lineH()
    const n = Math.trunc(rest / h)
    if (!n) return
    rest -= n * h
    if (term.modes.mouseTrackingMode !== 'none' && term.element) {
      // Claude Code처럼 화면을 직접 그리는 앱은 터미널 기록이 없고 휠 신호로 자기 화면을 스크롤한다.
      // 휠 이벤트를 xterm에 넘기면 xterm이 앱이 원하는 마우스 신호로 바꿔 보낸다.
      const r = el.getBoundingClientRect()
      const ev = { deltaY: n > 0 ? h : -h, deltaMode: 0, clientX: r.left + r.width / 2, clientY: r.top + r.height / 2, bubbles: true, cancelable: true }
      const target = term.element.querySelector('.xterm-screen') ?? term.element
      for (let i = 0; i < Math.abs(n); i++) target.dispatchEvent(new WheelEvent('wheel', ev))
    } else term.scrollLines(n)
  }
  const start = (e: TouchEvent) => {
    if (e.touches.length !== 1) return
    cancelAnimationFrame(raf)
    y0 = lastY = e.touches[0].clientY
    x0 = e.touches[0].clientX
    lastT = performance.now()
    rest = 0
    v = 0
    dragging = false
  }
  const onMove = (e: TouchEvent) => {
    if (e.touches.length !== 1) return
    const y = e.touches[0].clientY
    if (!dragging) {
      if (Math.abs(y - y0) < 6 || Math.abs(y - y0) < Math.abs(e.touches[0].clientX - x0)) return
      dragging = true
    }
    e.preventDefault() // 페이지 대신 터미널이 스크롤된다
    const now = performance.now()
    const dy = lastY - y
    v = 0.8 * (dy / Math.max(1, now - lastT)) + 0.2 * v
    lastY = y
    lastT = now
    move(dy)
  }
  const end = () => {
    if (!dragging) return
    dragging = false
    let t = performance.now()
    const glide = () => {
      const now = performance.now()
      const dt = now - t
      t = now
      v *= Math.pow(0.995, dt) // 서서히 멈춘다
      if (Math.abs(v) < 0.02) return
      move(v * dt)
      raf = requestAnimationFrame(glide)
    }
    if (Math.abs(v) > 0.2) raf = requestAnimationFrame(glide)
  }
  el.addEventListener('touchstart', start, { passive: true, capture: true })
  el.addEventListener('touchmove', onMove, { passive: false, capture: true })
  el.addEventListener('touchend', end, true)
  el.addEventListener('touchcancel', end, true)
  return () => {
    cancelAnimationFrame(raf)
    el.removeEventListener('touchstart', start, true)
    el.removeEventListener('touchmove', onMove, true)
    el.removeEventListener('touchend', end, true)
    el.removeEventListener('touchcancel', end, true)
  }
}
