import { useLayoutEffect, useEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react'

// 전광판 줄(첫 커밋부터 있던 것을 W73에서 고침, 사용자 결정 12/7 「티켓 안의 모든 내용, 넘치면 흐름, 마우스 오버 했을 때만」).
// 평소에는 말줄임이고 움직이지 않는다. 티켓(.tk) 위에 마우스가 있거나 키보드 초점이 있는 동안만 넘치는 줄이
// 왼쪽으로 한 방향 흐르는 무한 띠(왕복 아님)가 되고, 떠나면 처음 자리의 말줄임으로 돌아간다.
// 매 바퀴 처음 자리에서 2.66초(상태 아이콘 박자 1.33초 × 2) 멈춘다. 움직임 줄이기면 흐르지 않는다.
// 터치 기기(마우스 오버 없음)에서는 touchAuto 줄(세션 제목)만, 넘칠 때만, 화면에 보이는 동안 저절로 흐른다(사용자 12/7).
// 복제 띠는 aria-hidden + inert라 화면 읽기에는 한 번만 읽힌다. 넘침은 ResizeObserver로 다시 잰다.
const SPEED = 24 // 초당 px(D 판정: 한글 태그가 읽히게)
const GAP = 32 // 띠 사이 빈칸
const PAUSE = 2660 // 매 바퀴 처음 자리 멈춤 ms(박자 2번)

const mm = (q: string) => typeof matchMedia === 'function' && matchMedia(q).matches
const hoverable = () => mm('(hover: hover) and (pointer: fine)')
const calm = () => mm('(prefers-reduced-motion: reduce)')

/** 칸보다 긴 내용만 마우스 오버 동안 전광판처럼 흘린다. 짧으면 그대로. text를 주면 title에도 넣는다 */
export function Marquee({ text, children, className, touchAuto }: { text?: string; children?: ReactNode; className?: string; touchAuto?: boolean }) {
  const box = useRef<HTMLSpanElement>(null)
  const item = useRef<HTMLSpanElement>(null)
  const track = useRef<HTMLSpanElement>(null)
  const [over, setOver] = useState(false)
  const [run, setRun] = useState(false)

  useLayoutEffect(() => {
    const it = item.current
    if (!it) return
    const check = () => setOver(it.scrollWidth > it.clientWidth + 1) // 말줄임 상태에서 잰다(흐르는 동안은 다시 재지 않음)
    check()
    const ro = new ResizeObserver(() => { if (!it.closest('.mq--run')) check() })
    ro.observe(it)
    return () => ro.disconnect()
  }, [text, children])

  // 터치 기기: touchAuto 줄만, 화면에 보이는 동안 저절로(안 보이면 멈춰 배터리 아낌)
  useEffect(() => {
    const b = box.current
    if (!b || !over || !touchAuto || hoverable() || calm() || typeof IntersectionObserver !== 'function') return
    const io = new IntersectionObserver(([e]) => setRun(e.isIntersecting))
    io.observe(b)
    return () => { io.disconnect(); setRun(false) }
  }, [over, touchAuto])

  // 데스크톱: 티켓 위 마우스·초점 동안만 흐른다
  useEffect(() => {
    const host = box.current?.closest('.tk, .mq-host') // 티켓, 또는 메시지함 머리처럼 흐름 기준이 되는 칸(W78)
    if (!host || !over || !hoverable()) return
    let inside = false, focused = false
    const set = () => setRun((inside || focused) && !calm())
    const enter = () => { inside = true; set() }
    const leave = () => { inside = false; set() }
    const fin = () => { focused = host.matches(':focus-within'); set() }
    const fout = () => setTimeout(fin) // 초점이 티켓 안에서 옮겨 가는 중일 수 있어 한 박자 뒤에 본다
    host.addEventListener('pointerenter', enter)
    host.addEventListener('pointerleave', leave)
    host.addEventListener('focusin', fin)
    host.addEventListener('focusout', fout)
    return () => {
      host.removeEventListener('pointerenter', enter)
      host.removeEventListener('pointerleave', leave)
      host.removeEventListener('focusin', fin)
      host.removeEventListener('focusout', fout)
      setRun(false)
    }
  }, [over])

  useLayoutEffect(() => {
    const tr = track.current, it = item.current
    if (!run || !tr || !it) return
    const dist = Math.ceil(it.getBoundingClientRect().width) // 흐를 때 한 띠 폭(간격 포함)
    const move = (dist / SPEED) * 1000
    const total = PAUSE + move
    const a = tr.animate(
      [{ transform: 'translateX(0)', offset: 0 }, { transform: 'translateX(0)', offset: PAUSE / total }, { transform: `translateX(-${dist}px)`, offset: 1 }],
      { duration: total, iterations: Infinity },
    )
    return () => a.cancel()
  }, [run])

  return (
    <span ref={box} className={`mq${over ? ' mq--over' : ''}${run ? ' mq--run' : ''}${className ? ' ' + className : ''}`} title={text} style={{ '--mq-gap': `${GAP}px` } as CSSProperties}>
      <span ref={track} className="mq__track">
        <span ref={item} className="mq__item">{text ?? children}</span>
        {run && <span className="mq__item" aria-hidden inert>{text ?? children}</span>}
      </span>
    </span>
  )
}
