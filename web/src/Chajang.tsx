// 차장 그림 하나(DESIGN ⑥, 1.4.1 펜 선 차장). 장식이라 화면 읽기에서 숨기고, 그림을 못 읽으면 자리를 접는다(빈 칸·자리 표시 그림 없음, fallback이 있으면 그것).
// 그림은 brand 빌드가 web/public/character/pen/에 뽑는다(@1x·@2x 멈춘 그림, @2x APNG). 자리에 맞춰 CSS로 줄인다.
// 움직임(DESIGN 「움직임」, iOS A4와 같은 규칙): 처음 보일 때와 표정이 바뀔 때 그 표정의 APNG(l·m)를 한 번 재생하고 마지막 장에서 멈춘다(반복 없음).
//   - 다시 같은 표정이 와도 처음부터 돌도록 재생마다 새 blob 주소를 쓴다(같은 주소는 브라우저가 애니메이션 상태를 함께 써서 다시 돌지 않음).
//   - 안전장치: 동작 길이(MOTION_MS)가 지나면 @2x 멈춘 그림으로 바꾼다(APNG 마지막 장과 픽셀까지 같아 튀지 않음, plays 1을 안 지키는 브라우저 대비).
//   - 「동작 줄이기」·다크 전환·움직임 없는 판(s)·APNG를 못 읽으면 멈춘 그림.
// 숨쉬기(DESIGN ⑥ 「일하는 중에는 숨쉬기」, breathe): 한 번 동작이 끝나 멈춘 그림일 때 그 표정의 숨쉬기 반복 APNG(되풀이)로 바꾼다.
//   - 첫 장·마지막 장이 멈춘 그림과 픽셀이 같아 이음매가 없다. 멈출 때는 숨의 바퀴 끝(BREATHE_MS 배수)까지 기다렸다 멈춘 그림으로 바꿔 끼운다.
//   - 동작 줄이기·s 판·반복 장을 못 읽으면 숨쉬지 않는다(멈춘 그림 그대로).
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { BREATHE_MS, charSrc, hasMotion, MOTION_MS, PLATE_BOX, type Face, type Plate } from './easyRules'

const isDark = () => document.documentElement.dataset.theme === 'dark'
function useDark() {
  const [dark, setDark] = useState(isDark)
  useEffect(() => {
    const mo = new MutationObserver(() => setDark(isDark()))
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
    return () => mo.disconnect()
  }, [])
  return dark
}
const reducedMotion = () => typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches

// 그림을 읽을 수 있는지(같은 그림 길마다 한 번만 받아 봄). 못 읽는 판에서는 그림 옆 빈 자리도 함께 접으려고 쓴다(대화 지난 비서 말 32, DESIGN ui29·「그림이 없을 때」)
const known = new Map<string, boolean>()
export function useCharOk(face: Face, plate: Plate): boolean {
  const src = charSrc(face, plate, useDark())
  const [, bump] = useState(0)
  useEffect(() => {
    if (known.has(src)) return
    let live = true
    const img = new Image()
    img.onload = () => { known.set(src, true); if (live) bump((n) => n + 1) }
    img.onerror = () => { known.set(src, false); if (live) bump((n) => n + 1) }
    img.src = src
    return () => { live = false }
  }, [src])
  return known.get(src) ?? true
}

// APNG는 한 번 받아 두고(같은 길), 재생마다 새 blob 주소를 만든다
const motionBlobs = new Map<string, Promise<Blob | null>>()
function motionBlob(src: string): Promise<Blob | null> {
  let p = motionBlobs.get(src)
  if (!p) {
    p = fetch(src).then((r) => (r.ok ? r.blob() : null)).catch(() => null)
    p.then((b) => { if (!b) motionBlobs.delete(src) }) // 못 받았으면 다음에 다시 해 봄
    motionBlobs.set(src, p)
  }
  return p
}

/** 자리 크기 → 그림 칸: 온몸(l)은 너비, 상반신(s·m)은 높이로 잰다(DESIGN 「자리 크기는 높이로」) */
export function charBox(plate: Plate, size: number): { w: number; h: number } {
  const b = PLATE_BOX[plate]
  const k = plate === 'l' ? size / b.w : size / b.h
  return { w: Math.round(b.w * k), h: Math.round(b.h * k) }
}

// 보이는 그림: 멈춘 그림(src·srcSet을 그때 값으로 담음) 또는 재생 중인 APNG blob 주소
type Shown = { kind: 'still'; src: string; srcSet?: string } | { kind: 'motion'; url: string } | { kind: 'breathe'; url: string; at: number }
const stillOf = (face: Face, plate: Plate, dark: boolean): Shown => ({ kind: 'still', src: charSrc(face, plate, dark), srcSet: `${charSrc(face, plate, dark, 'still', 2)} 2x` })

export function Chajang({ face, plate, size, className = '', fallback = null, still = false, breathe = false }: { face: Face; plate: Plate; size: number; className?: string; fallback?: ReactNode; /** 재생하지 않고 멈춘 그림만(대화 차장이 새 말로 옮겨 갈 때, DESIGN 「동작하는 자리」) */ still?: boolean; /** 일하는 중 숨쉬기(DESIGN 「일하는 중에는 숨쉬기」): 동작이 끝나 멈춘 그림일 때만. 반복 APNG 전에는 CSS 1px 흉내 */ breathe?: boolean }) {
  const dark = useDark()
  const src = charSrc(face, plate, dark)
  const [bad, setBad] = useState<string | null>(null)
  // 처음: 재생할 판이면 동작이 출발하는 기본 자세, 아니면 그 표정의 멈춘 그림(APNG가 오기 전 마지막 자세가 먼저 보이지 않게)
  const [shown, setShownState] = useState<Shown>(() => stillOf(hasMotion(plate) && !reducedMotion() && !still ? 'base' : face, plate, dark))
  // 앞 blob 주소는 새 것으로 바꿀 때·그림이 사라질 때 놓는다(바뀌는 사이에 앞 그림이 깜빡이지 않게)
  const held = useRef<string | null>(null)
  const setShown = (s: Shown) => {
    const url = s.kind === 'still' ? null : s.url
    if (held.current && held.current !== url) URL.revokeObjectURL(held.current)
    held.current = url
    setShownState(s)
  }
  useEffect(() => () => { if (held.current) URL.revokeObjectURL(held.current) }, [])
  const lastDark = useRef(dark)
  // 한 번 동작이 도는 중(blob을 기다리는 동안 포함): 숨쉬기는 이것이 끝난 뒤에만 건다(다시 마운트 때 숨쉬기 blob이 먼저 와도 동작을 건너뛰지 않게, 검토)
  const motionPending = useRef(false)
  useEffect(() => {
    const darkChanged = lastDark.current !== dark
    lastDark.current = dark
    // 다크 전환은 다시 재생하지 않고 그 표정의 멈춘 그림으로. 동작 줄이기·움직임 없는 판도 멈춘 그림
    if (darkChanged || still || !hasMotion(plate) || reducedMotion()) { motionPending.current = false; setShown(stillOf(face, plate, dark)); return }
    motionPending.current = true
    let live = true
    let timer = 0
    // APNG가 올 때까지는 앞 그림을 그대로 둔다
    motionBlob(charSrc(face, plate, dark, 'motion')).then((b) => {
      if (!live) return
      if (!b) { motionPending.current = false; setShown(stillOf(face, plate, dark)); return }
      setShown({ kind: 'motion', url: URL.createObjectURL(b) })
      // 안전장치: 동작이 끝나면 @2x 멈춘 그림(APNG 마지막 장과 같음)
      const end = charSrc(face, plate, dark, 'still', 2)
      timer = window.setTimeout(() => { if (live) { motionPending.current = false; setShown({ kind: 'still', src: end }) } }, MOTION_MS[face] + 200)
    })
    return () => { live = false; clearTimeout(timer) }
  }, [face, dark, plate]) // eslint-disable-line react-hooks/exhaustive-deps -- setShown은 ref만 만짐
  // 숨쉬기: 멈춘 그림이 된 뒤 반복 장으로, 끄면 바퀴 끝에서 멈춘 그림으로
  const breathing = breathe && hasMotion(plate) && !reducedMotion()
  useEffect(() => {
    if (!breathing || shown.kind !== 'still') return
    let live = true
    motionBlob(charSrc(face, plate, dark, 'breathe')).then((b) => { if (live && b && !motionPending.current) setShown({ kind: 'breathe', url: URL.createObjectURL(b), at: performance.now() }) })
    return () => { live = false }
  }, [breathing, shown.kind, face, plate, dark]) // eslint-disable-line react-hooks/exhaustive-deps -- setShown은 ref만 만짐
  useEffect(() => {
    if (breathing || shown.kind !== 'breathe') return
    const wait = BREATHE_MS - ((performance.now() - shown.at) % BREATHE_MS)
    const t = window.setTimeout(() => setShown(stillOf(face, plate, dark)), wait)
    return () => clearTimeout(t)
  }, [breathing, shown, face, plate, dark]) // eslint-disable-line react-hooks/exhaustive-deps -- setShown은 ref만 만짐
  if (bad === src) return <>{fallback}</>
  const { w, h } = charBox(plate, size)
  return (
    <span className={`chajang${className ? ` ${className}` : ''}`} style={{ width: w, height: h }} aria-hidden>
      {shown.kind !== 'still'
        ? <img className="chajang__img" src={shown.url} width={w} height={h} alt="" draggable={false} onError={() => setShown(stillOf(face, plate, dark))} />
        : <img className="chajang__img" src={shown.src} srcSet={shown.srcSet} width={w} height={h} alt="" draggable={false} onError={() => setBad(src)} />}
    </span>
  )
}
