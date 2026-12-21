import { useEffect, useRef, type ReactNode, type PointerEvent as RPointerEvent } from 'react'
import { X } from 'lucide-react'
import { t as tr } from './i18n/core'
import { useBackLayer } from './backStack'

/**
 * 휴대폰 「거르기」 시트(1.2.0, DESIGN 「휴대폰 위쪽 줄과 보조 키」 ①): 아래에서 올라오는 시트.
 * 칸(프로젝트·태그)은 App이 사이드바와 같은 단추로 채운다. 누르는 즉시 걸리고 적용 단추는 없다.
 * 닫기: 아래로 쓸기(손잡이·머리) · 바깥 누르기 · [닫기] · Esc.
 */
export function FilterSheet({ on, onClear, onClose, children }: { on: number; onClear: () => void; onClose: () => void; children: ReactNode }) {
  useBackLayer(true, onClose) // 휴대폰 시스템 뒤로 가기는 시트를 닫는다(⑤)
  const sheet = useRef<HTMLDivElement>(null)
  const drag = useRef<{ y: number; dy: number } | null>(null)
  useEffect(() => {
    sheet.current?.focus()
    const k = (e: KeyboardEvent) => { if (e.key === 'Escape') onClose() }
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }, [onClose])
  const down = (e: RPointerEvent) => { drag.current = { y: e.clientY, dy: 0 }; (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId) }
  const move = (e: RPointerEvent) => {
    if (!drag.current || !sheet.current) return
    drag.current.dy = Math.max(0, e.clientY - drag.current.y)
    sheet.current.style.transform = `translateY(${drag.current.dy}px)`
  }
  const up = () => {
    const d = drag.current
    drag.current = null
    if (!sheet.current) return
    if (d && d.dy > 80) { onClose(); return }
    sheet.current.style.transform = ''
  }
  return (
    <div className="fsheet__scrim" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div ref={sheet} className="fsheet" role="dialog" aria-modal="true" aria-labelledby="fsheet-title" tabIndex={-1}>
        <div className="fsheet__grab" onPointerDown={down} onPointerMove={move} onPointerUp={up} onPointerCancel={up}>
          <span className="fsheet__handle" aria-hidden />
          <div className="fsheet__head">
            <h2 id="fsheet-title">{tr('filterSheet.title')}</h2>
            {on > 0 && <button type="button" className="fsheet__clear" onPointerDown={(e) => e.stopPropagation()} onClick={onClear}>{tr('filterSheet.clearAll')}</button>}
            <button type="button" className="btn btn--ghost btn--icon" onPointerDown={(e) => e.stopPropagation()} onClick={onClose} aria-label={tr('filterSheet.close')}><X size={18} aria-hidden /></button>
          </div>
        </div>
        <div className="fsheet__body">{children}</div>
      </div>
    </div>
  )
}
