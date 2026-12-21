// 위아래 나눠 보기(W63, 데스크톱만). 두 칸에 각자 세션 하나씩, 가운데 선을 끌어 높이를 바꾼다(이 기기에 기억).
//  - 목록에서 누르면 바뀔 칸(side)은 머리줄 아래 굵은 선으로 보인다. 칸 안을 누르거나 초점이 들어가면 그 칸이 side가 된다
//  - 입력은 칸마다 자기 이어 보내기 창을 쓴다(누른 쪽)
import { useRef, useState, type ReactNode } from 'react'
import { t as tr } from './i18n/core'

const KEY = 'rp.splitRatio'
const clamp = (v: number) => Math.max(0.2, Math.min(0.8, v))
const loadRatio = () => { const v = Number(localStorage.getItem(KEY)); return Number.isFinite(v) && v > 0 ? clamp(v) : 0.5 }

export type SplitSide = 'a' | 'b'

/** full: 한 칸 가득 채우기(W64). 다른 칸은 언마운트하지 않고 숨긴다(터미널 연결·입력 초안 유지). 비율은 그대로 두었다가 풀면 돌아온다 */
export function Split({ top, bottom, side, onSide, full = null }: { top: ReactNode; bottom: ReactNode; side: SplitSide; onSide: (s: SplitSide) => void; full?: SplitSide | null }) {
  const [r, setR] = useState(loadRatio)
  const box = useRef<HTMLDivElement>(null)
  const save = (v: number) => { try { localStorage.setItem(KEY, String(v)) } catch { /* 무시 */ } }
  const at = (y: number) => { const b = box.current?.getBoundingClientRect(); return b && b.height > 0 ? clamp((y - b.top) / b.height) : r }
  const pane = (s: SplitSide, node: ReactNode, grow: number) => (
    <div className={`split__pane${side === s ? ' split__pane--on' : ''}${full && full !== s ? ' split__pane--hidden' : ''}${full === s ? ' split__pane--full' : ''}`} style={{ flexGrow: full === s ? 1 : grow }}
      aria-current={side === s ? 'true' : undefined}
      onPointerDownCapture={() => onSide(s)} onFocusCapture={() => onSide(s)}>{node}</div>
  )
  return (
    <div className="split" ref={box}>
      {pane('a', top, r)}
      <div className={`split__bar${full ? ' split__bar--hidden' : ''}`} role="separator" aria-orientation="horizontal" tabIndex={0}
        aria-label={tr('split.resize')} aria-valuemin={20} aria-valuemax={80} aria-valuenow={Math.round(r * 100)}
        onPointerDown={(e) => { e.preventDefault(); e.currentTarget.setPointerCapture(e.pointerId) }}
        onPointerMove={(e) => { if (e.currentTarget.hasPointerCapture(e.pointerId)) setR(at(e.clientY)) }}
        onPointerUp={(e) => { if (e.currentTarget.hasPointerCapture(e.pointerId)) { const v = at(e.clientY); setR(v); save(v) } }}
        onDoubleClick={() => { setR(0.5); save(0.5) }}
        onKeyDown={(e) => {
          const d = e.key === 'ArrowUp' ? -0.05 : e.key === 'ArrowDown' ? 0.05 : 0
          if (d) { e.preventDefault(); const v = clamp(r + d); setR(v); save(v) }
        }} />
      {pane('b', bottom, 1 - r)}
    </div>
  )
}

/** 비어 있는 칸: 목록에서 고르라는 안내 */
export function SplitEmpty() {
  return <section className="detail detail--empty split__empty"><p>{tr('split.pick')}</p></section>
}
