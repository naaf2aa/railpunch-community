// 오른쪽 클릭·길게 누르기 메뉴(W65). 묶음 사이에 구분선, 위아래 화살표로 옮겨 다니고 Enter로 고른다, Esc·바깥 누르기로 닫힌다.
// 상태에 맞지 않는 항목은 숨기거나(hidden) 흐리게(disabled + 이유 툴팁). 위험한 것(지우기)은 danger
import { useEffect, useRef, type KeyboardEvent, type ReactNode } from 'react'
import { ChevronLeft, Check } from 'lucide-react'
import { FloatMenu } from './TagPicker'
import { t as tr } from './i18n/core'
import { useBackLayer } from './backStack'

export interface MenuItem {
  key: string
  label: string
  icon?: ReactNode
  onSelect: () => void
  danger?: boolean
  disabled?: boolean
  /** 흐린 까닭(툴팁) */
  why?: string
  shortcut?: string
  /** 이름 뒤 흐린 글자(파일의 폴더 등) */
  sub?: string
  /** 마우스를 올렸을 때 설명(꺼진 항목은 why가 먼저) */
  tip?: string
  /** sub가 경로가 아니라 이유 글자(앞을 자르지 않는다) */
  subNote?: boolean
  /** sub가 항목을 알아보는 열쇠(산출물 제목이 있을 때): sub는 줄지 않고 제목이 먼저 줄어든다 */
  subKey?: boolean
  /** 누른 뒤 메뉴를 닫지 않는다(결과를 메뉴 안에 보일 때, W80) */
  keepOpen?: boolean
  /** 위 항목에 딸린 하위 행(작은 글자, 이름 글자 시작에 들여씀, W80 「목록에서 빼기」) */
  child?: boolean
  hidden?: boolean
  /** 고르는 하위 메뉴(강조 등)에서 지금 고른 것: 끝에 Check, menuitemradio */
  checked?: boolean
}

/** 묶음: 항목 배열, 또는 머리 글자가 있는 묶음(산출물 종류별 W69) */
export type MenuGroup = MenuItem[] | { title: string; items: MenuItem[]; back?: () => void; note?: string }

/** head: 묶음 위 머리(세션 가리키기 메뉴의 상태·번호·작업 이름, 1.4.1). flipY: FloatMenu와 같음 */
export function ActionMenu({ x, y, label, groups, onClose, onEscape, align, className = '', head, flipY }: { x: number; y: number; label: string; groups: MenuGroup[]; onClose: () => void; onEscape?: () => void; align?: 'left' | 'right'; className?: string; head?: ReactNode; flipY?: number }) {
  useBackLayer(true, onClose) // 휴대폰 시스템 뒤로 가기는 메뉴를 닫는다(⑤)
  const shown = groups.map((g) => (Array.isArray(g) ? { title: '', items: g } as { title: string; items: MenuItem[]; back?: () => void; note?: string } : g)).map((g) => ({ ...g, items: g.items.filter((i) => !i.hidden) })).filter((g) => g.items.length > 0)
  // 세로로 넘칠 때만 넘치는 쪽 끝 24px을 흐리게(끝까지 넘기면 뺀다, 사이드바 .filters--more와 같은 방식)
  const box = useRef<HTMLDivElement>(null)
  const mark = () => {
    const el = box.current
    if (!el) return
    el.classList.toggle('amenu__box--down', el.scrollTop + el.clientHeight < el.scrollHeight - 2)
    el.classList.toggle('amenu__box--up', el.scrollTop > 2)
  }
  useEffect(mark)
  const move = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp' && e.key !== 'Home' && e.key !== 'End') return
    e.preventDefault()
    const items = [...e.currentTarget.querySelectorAll<HTMLButtonElement>('[role^="menuitem"]:not([aria-disabled="true"])')]
    if (!items.length) return
    const i = items.indexOf(document.activeElement as HTMLButtonElement)
    const next = e.key === 'Home' ? 0 : e.key === 'End' ? items.length - 1 : e.key === 'ArrowDown' ? (i + 1) % items.length : (i - 1 + items.length) % items.length
    items[next].focus()
    items[next].scrollIntoView({ block: 'nearest' }) // 흐린 띠에 걸리지 않게
  }
  return (
    <FloatMenu x={x} y={y} label={label} onClose={onClose} onEscape={onEscape} role="menu" className={`amenu${className ? ` ${className}` : ''}`} align={align} flipY={flipY}>
      <div className="amenu__box" ref={box} onKeyDown={move} onScroll={mark}>
        {head}
        {shown.map((g, gi) => (
          <div key={gi} className="amenu__group" role="group" aria-label={g.title || undefined}>
            {g.title && (g.back
              // 하위 메뉴 머리 = 뒤로 가기 단추(W80): 「‹ 이름」, 누르면 윗 목록으로
              ? <button type="button" className="amenu__back" onClick={g.back} aria-label={tr('menu.backTo', { name: g.title })}><ChevronLeft size={14} aria-hidden /><span>{g.title}</span></button>
              : <p className="amenu__head" aria-hidden>{g.title}</p>)}
            {g.note && <p className="amenu__note" role="status">{g.note}</p>}
            {g.items.map((i) => (
              <button key={i.key} data-key={i.key} type="button" role={i.checked === undefined ? 'menuitem' : 'menuitemradio'} aria-checked={i.checked} className={`amenu__item${i.child ? ' amenu__item--child' : ''}${i.danger ? ' amenu__item--danger' : ''}${i.sub ? (i.subKey ? ' amenu__item--key' : ' amenu__item--sub') : ''}`}
                aria-disabled={i.disabled || undefined} title={i.disabled ? i.why : i.tip}
                onClick={() => { if (i.disabled) return; if (!i.keepOpen) onClose(); i.onSelect() }}>
                <span className="amenu__icon" aria-hidden>{i.icon}</span>
                <span className="amenu__label">{i.label}</span>
                {i.sub && <span className={`amenu__sub${i.subNote ? ' amenu__sub--note' : ''}`}><bdi>{i.sub}</bdi></span>}
                {i.shortcut && <kbd className="amenu__kbd">{i.shortcut}</kbd>}
                {i.checked && <Check size={14} className="amenu__check" aria-hidden />}
              </button>
            ))}
          </div>
        ))}
      </div>
    </FloatMenu>
  )
}
