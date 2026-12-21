// 위키 둘러보기(1.2.0, DESIGN 「위키 둘러보기」, 문안 설계 문서).
//  - 위키를 처음 열 때 한 번. 모양은 첫 실행 둘러보기(T1, Tour.tsx)의 막·구멍·말풍선 그대로(.tour 클래스).
//  - 읽는 단계만: 「다음」, 마지막 「닫기」, 「나중에 보기」는 1단계부터, 끝 말풍선 없음. s4(여러 Mac)는 일꾼이 있을 때만 → 「1/4」 또는 「1/3」.
//  - Mac 화면만(휴대폰 웹·좁은 화면 X, 쓰는 쪽이 판단). 기록은 이 기기 localStorage(밖으로 보내지 않음).
//    나중에 보기 = 이 탭에서는 다시 안 띄우고, 다음에 열 때 그 단계부터. 다시 보기는 설정 「도움말」(againWikiTour).
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type CSSProperties } from 'react'
import { createPortal } from 'react-dom'
import { t, type Key } from './i18n/core'

const KEY = 'rp.wikiTour'
const LATER = 'rp.wikiTourLater'
const GO = 'rp.wikiTourGo'
type Saved = { done: boolean; step: number }

const load = (): Saved => {
  try { const v = JSON.parse(localStorage.getItem(KEY) ?? 'null'); if (v && typeof v.step === 'number') return { done: !!v.done, step: v.step } } catch { /* 처음 */ }
  return { done: false, step: 1 }
}
const save = (s: Saved) => { try { localStorage.setItem(KEY, JSON.stringify(s)) } catch { /* 저장 못 하면 이번만 */ } }

/** 설정 「도움말」 → 「위키 둘러보기」: 기록을 지우고 위키로 간다(App이 rp:wikitour를 받아 보관함 위키 칸을 연다) */
export function againWikiTour() {
  try { localStorage.removeItem(KEY); sessionStorage.removeItem(LATER); sessionStorage.setItem(GO, '1') } catch { /* 저장소 없음 */ }
  window.dispatchEvent(new Event('rp:wikitour'))
}
/** 다시 보기로 왔나(한 번만 true) */
export function takeWikiTourGo(): boolean {
  try { const g = sessionStorage.getItem(GO) === '1'; sessionStorage.removeItem(GO); return g } catch { return false }
}

type Step = { title: Key; body: Key; target: () => Element | null }
const q = (s: string) => document.querySelector(s)
const STEPS: Step[] = [
  { title: 'wikiTour.s1Title', body: 'wikiTour.s1Body', target: () => q('.wiki__new') },
  // 노트를 열어 두었으면 그 편집의 등급 고르기, 아니면 「새 노트」 단추에 말풍선만 바꿔 단다(새 노트를 열지 않음)
  { title: 'wikiTour.s2Title', body: 'wikiTour.s2Body', target: () => q('.shelf__body .lvlpick') ?? q('.wiki__new') },
  { title: 'wikiTour.s3Title', body: 'wikiTour.s3Body', target: () => q('.shelf__list') },
  { title: 'wikiTour.s4Title', body: 'wikiTour.s4Body', target: () => q('.tabs--mac') },
]
/** 단계 수(시험용): 일꾼이 있으면 4, 없으면 3 */
export const wikiTourSteps = (multi: boolean) => (multi ? 4 : 3)

type Box = { x: number; y: number; w: number; h: number; r: number }
const PAD = 6, GAP = 12, BW = 320

export function WikiTour({ multi }: { multi: boolean }) {
  const total = wikiTourSteps(multi)
  const [st, setSt] = useState<Saved>(() => {
    const s = load()
    let later = false
    try { later = sessionStorage.getItem(LATER) === '1' } catch { /* 없음 */ }
    return later ? { done: true, step: s.step } : { done: s.done, step: Math.min(Math.max(1, s.step), total) }
  })
  const show = !st.done
  const step = Math.min(st.step, total)
  const cur = STEPS[step - 1]
  const next = () => {
    if (step >= total) { const s = { done: true, step: total }; save(s); setSt(s); return }
    const s = { done: false, step: step + 1 }
    save(s); setSt(s)
  }
  const postpone = useCallback(() => {
    try { sessionStorage.setItem(LATER, '1') } catch { /* 없음 */ }
    save({ done: false, step })
    setSt({ done: true, step })
  }, [step])

  const [box, setBox] = useState<Box | null>(null)
  useEffect(() => {
    if (!show || !cur) { setBox(null); return }
    let raf = 0
    const tick = () => {
      const e = cur.target()
      const r = e?.getBoundingClientRect()
      if (e && r && r.width > 0 && r.height > 0) {
        const rad = Math.max(8, (parseFloat(getComputedStyle(e).borderTopLeftRadius) || 0) + 4)
        const x0 = Math.max(2, r.left - PAD), y0 = Math.max(2, r.top - PAD)
        const x1 = Math.min(window.innerWidth - 2, r.right + PAD), y1 = Math.min(window.innerHeight - 2, r.bottom + PAD)
        const b = { x: x0, y: y0, w: x1 - x0, h: y1 - y0, r: rad }
        setBox((o) => (o && o.x === b.x && o.y === b.y && o.w === b.w && o.h === b.h && o.r === b.r ? o : b))
      } else setBox(null)
      raf = requestAnimationFrame(tick)
    }
    tick()
    return () => cancelAnimationFrame(raf)
  }, [show, cur])

  const bub = useRef<HTMLDivElement>(null)
  const head = useRef<HTMLHeadingElement>(null)
  const [bh, setBh] = useState(200)
  useLayoutEffect(() => { if (bub.current) setBh(bub.current.offsetHeight) })
  useEffect(() => { if (show) head.current?.focus() }, [show, step])
  // Esc = 나중에 보기. Tab은 말풍선 단추 안에서만 돈다(읽는 단계라 구멍 안을 누를 일이 없다)
  useEffect(() => {
    if (!show) return
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); postpone(); return }
      if (e.key !== 'Tab' || !bub.current) return
      const ring = [...bub.current.querySelectorAll<HTMLElement>('button')]
      if (!ring.length) return
      const i = ring.indexOf(document.activeElement as HTMLElement)
      e.preventDefault()
      ring[(i + (e.shiftKey ? -1 : 1) + ring.length) % ring.length].focus()
    }
    document.addEventListener('keydown', key, true)
    return () => document.removeEventListener('keydown', key, true)
  }, [show, postpone])

  if (!show || !cur) return null
  const vw = window.innerWidth, vh = window.innerHeight
  const bw = Math.min(BW, vw - 32)
  let pos: CSSProperties = { left: (vw - bw) / 2, top: Math.max(16, (vh - bh) / 2), width: bw }
  let side: 'r' | 'b' | 'l' | 't' | null = null
  if (box) {
    const cy = Math.min(Math.max(16, box.y + box.h / 2 - bh / 2), vh - bh - 16)
    const cx = Math.min(Math.max(16, box.x + box.w / 2 - bw / 2), vw - bw - 16)
    if (box.x + box.w + GAP + bw <= vw - 16) { side = 'r'; pos = { left: box.x + box.w + GAP, top: cy, width: bw } }
    else if (box.y + box.h + GAP + bh <= vh - 16) { side = 'b'; pos = { left: cx, top: box.y + box.h + GAP, width: bw } }
    else if (box.x - GAP - bw >= 16) { side = 'l'; pos = { left: box.x - GAP - bw, top: cy, width: bw } }
    else { side = 't'; pos = { left: cx, top: Math.max(16, box.y - GAP - bh), width: bw } }
  }
  const tail: CSSProperties | undefined = box && side ? (side === 'r' || side === 'l'
    ? { top: Math.min(Math.max(14, box.y + box.h / 2 - (pos.top as number)), bh - 14) }
    : { left: Math.min(Math.max(14, box.x + box.w / 2 - (pos.left as number)), bw - 14) }) : undefined
  const last = step >= total

  return createPortal(
    <div className="tour">
      {box ? (
        <>
          <div className="tour__block" style={{ left: 0, top: 0, width: vw, height: Math.max(0, box.y) }} />
          <div className="tour__block" style={{ left: 0, top: box.y + box.h, width: vw, height: Math.max(0, vh - box.y - box.h) }} />
          <div className="tour__block" style={{ left: 0, top: box.y, width: Math.max(0, box.x), height: box.h }} />
          <div className="tour__block" style={{ left: box.x + box.w, top: box.y, width: Math.max(0, vw - box.x - box.w), height: box.h }} />
          <div className="tour__hole" style={{ left: box.x, top: box.y, width: box.w, height: box.h, borderRadius: box.r }} />
        </>
      ) : <div className="tour__block tour__block--dim" style={{ inset: 0 }} />}
      <div ref={bub} key={step} className={`tour__bub${side ? ` tour__bub--${side}` : ''}`} style={pos} role="dialog" aria-modal="true" aria-labelledby="wtour-title">
        {side && <span className="tour__tail" style={tail} aria-hidden />}
        <div className="tour__top">
          <span className="tour__count">{`${step}/${total}`}</span>
          <button type="button" className="tour__later" onClick={postpone}>{t('tour.later')}</button>
        </div>
        <h2 className="tour__title" id="wtour-title" ref={head} tabIndex={-1}>{t(cur.title)}</h2>
        <p className="tour__body">{t(cur.body)}</p>
        <div className="tour__btns"><button type="button" className="btn btn--primary btn--sm" onClick={next}>{t(last ? 'wikiTour.close' : 'tour.next')}</button></div>
      </div>
    </div>,
    document.body,
  )
}
