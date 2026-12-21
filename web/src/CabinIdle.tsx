import { useLayoutEffect, useRef } from 'react'
import { cabinFrame } from './cabinMotion'

export default function CabinIdle({ paused }: { paused: boolean }) {
  const drawing = useRef<HTMLImageElement>(null)
  const elapsed = useRef(0)

  useLayoutEffect(() => {
    const image = drawing.current!
    const reduced = window.matchMedia('(prefers-reduced-motion: reduce)')
    const root = document.documentElement
    let timer: number | undefined
    let start = 0

    function draw(ms: number) {
      const frame = cabinFrame(ms, root.dataset.theme === 'dark')
      const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 240 300">${frame.svg}</svg>`
      image.src = 'data:image/svg+xml,' + encodeURIComponent(svg)
      return frame.delay
    }

    function tick() {
      elapsed.current = performance.now() - start
      timer = window.setTimeout(tick, draw(elapsed.current))
    }

    function sync() {
      window.clearTimeout(timer)
      if (paused || reduced.matches || document.hidden) {
        draw(0)
        return
      }
      start = performance.now() - elapsed.current
      tick()
    }

    const theme = new MutationObserver(sync)
    theme.observe(root, { attributes: true, attributeFilter: ['data-theme'] })
    reduced.addEventListener('change', sync)
    document.addEventListener('visibilitychange', sync)
    sync()
    return () => {
      window.clearTimeout(timer)
      theme.disconnect()
      reduced.removeEventListener('change', sync)
      document.removeEventListener('visibilitychange', sync)
    }
  }, [paused])

  return <img ref={drawing} alt="" aria-hidden="true" draggable={false}
    style={{ display: 'block', width: '100%', height: '100%', objectFit: 'contain' }} />
}
