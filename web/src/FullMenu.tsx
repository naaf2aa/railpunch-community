import { useEffect, useRef, useState, type PointerEvent as RPointerEvent } from 'react'
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, ClipboardPaste, Copy, Keyboard, Minimize2, SlidersHorizontal, X } from 'lucide-react'
import type { TermKey } from './Terminal'
import { t } from './i18n/core'

/** 전체화면의 떠 있는 버튼과 메뉴: 전체화면 끝내기, 방향키(누르고 있으면 반복), 이어 보내기 입력칸 열기. */
export function FullMenu({ canType, onKey, onPaste, onType, onExit, onCopy, decide = false }: {
  canType: boolean
  /** 중대 결정 대기 중(DESIGN): Esc·Ctrl-C만 켜진다. Tab 자리에 ^C */
  decide?: boolean
  onKey: (k: TermKey) => void
  /** 「붙여넣기」(1.2.0): 누른 그 자리에서 클립보드를 읽는다(사용자 동작 안) */
  onPaste: () => void
  onType: () => void
  onExit: () => void
  onCopy: () => void
}) {
  const [open, setOpen] = useState(false)
  const rep = useRef<{ t: number; i: number }>({ t: 0, i: 0 })
  const stopRep = () => { window.clearTimeout(rep.current.t); window.clearInterval(rep.current.i) }
  useEffect(() => stopRep, [])
  // 방향키: 누르는 순간 한 번, 0.4초 넘게 누르고 있으면 계속. 입력 포커스를 뺏지 않게 기본 동작은 막는다.
  const hold = (k: TermKey) => ({
    onPointerDown: (e: RPointerEvent) => {
      e.preventDefault()
      stopRep()
      onKey(k)
      rep.current.t = window.setTimeout(() => { rep.current.i = window.setInterval(() => onKey(k), 70) }, 400)
    },
    onPointerUp: stopRep,
    onPointerLeave: stopRep,
    onPointerCancel: stopRep,
    onClick: (e: React.MouseEvent) => { if (e.detail === 0) onKey(k) }, // 키보드로 누를 때
    onContextMenu: (e: React.MouseEvent) => e.preventDefault(),
  })
  return (
    <>
      {open && (
        <div className="fmenu" role="dialog" aria-label={t('fullMenu.fullScreenMenu')}>
          <div className="fmenu__keys" role="group" aria-label={t('fullMenu.arrowKeys')}>
            <button className="fkey fkey--txt" style={{ gridArea: 'esc' }} {...hold('esc')} aria-label="Esc">Esc</button>
            <button className="fkey" style={{ gridArea: 'up' }} disabled={decide} {...hold('up')} aria-label={t('fullMenu.up')}><ArrowUp size={20} aria-hidden /></button>
            {decide ? <button className="fkey fkey--txt" style={{ gridArea: 'tab' }} {...hold('ctrlc')} aria-label="Ctrl-C">^C</button>
              : <button className="fkey fkey--txt" style={{ gridArea: 'tab' }} {...hold('tab')} aria-label="Tab">Tab</button>}
            <button className="fkey" style={{ gridArea: 'left' }} disabled={decide} {...hold('left')} aria-label={t('fullMenu.left')}><ArrowLeft size={20} aria-hidden /></button>
            <button className="fkey fkey--txt" style={{ gridArea: 'enter' }} disabled={decide} {...hold('enter')} aria-label="Enter">↵</button>
            <button className="fkey" style={{ gridArea: 'right' }} disabled={decide} {...hold('right')} aria-label={t('fullMenu.right')}><ArrowRight size={20} aria-hidden /></button>
            <button className="fkey" style={{ gridArea: 'down' }} disabled={decide} {...hold('down')} aria-label={t('fullMenu.down')}><ArrowDown size={20} aria-hidden /></button>
            <button className="fkey fkey--paste" style={{ gridArea: 'paste' }} onPointerDown={(e) => e.preventDefault()} disabled={decide} onClick={onPaste} aria-label={t('fullMenu.paste')} title={t('fullMenu.paste')}><ClipboardPaste size={18} aria-hidden /></button>
          </div>
          <div className="fmenu__acts">
            <button className="fact" disabled={!canType} onClick={() => { setOpen(false); onType() }}><Keyboard size={18} aria-hidden /> {t('fullMenu.sendFollowUp')}</button>
            <button className="fact" onClick={() => { setOpen(false); onCopy() }}><Copy size={18} aria-hidden /> {t('fullMenu.copyShellText')}</button>
            <button className="fact" onClick={onExit}><Minimize2 size={18} aria-hidden /> {t('fullMenu.exitFullScreen')}</button>
          </div>
        </div>
      )}
      <button className={`ffab${open ? ' ffab--open' : ''}`} onClick={() => setOpen((v) => !v)} aria-expanded={open} aria-label={open ? t('fullMenu.closeMenu') : t('fullMenu.fullScreenMenu')}>
        {open ? <X size={22} aria-hidden /> : <SlidersHorizontal size={20} aria-hidden />}
      </button>
    </>
  )
}
