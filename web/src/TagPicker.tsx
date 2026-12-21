// 태그 붙이기·떼기(W62). 세션 (i) 패널 안(TagEditor), 목록 줄·보관함 오른쪽 클릭 「태그…」(TagMenu, 떠 있는 작은 창),
// 목록 줄 칩(TagChips, 2개 + 「+N」). 색 없는 테두리 칩 「#이름」(DESIGN.md 흑백 원칙)
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Plus, X } from 'lucide-react'
import type { TagInfo } from './model'
import { cleanTag, hasTag, tagKey, TAG_LEN, TAG_MAX } from './tags'
import { t as tr } from './i18n/core'

export function TagChips({ tags, max = 2 }: { tags?: string[]; max?: number }) {
  if (!tags?.length) return null
  const shown = tags.slice(0, max)
  const more = tags.length - shown.length
  return (
    <span className="tagchips" title={tags.map((x) => `#${x}`).join(' ')}>
      {shown.map((x) => <span key={x} className="tagchip tagchip--s">#{x}</span>)}
      {more > 0 && <span className="tagchip tagchip--s tagchip--more">{tr('tags.more', { n: more })}</span>}
    </span>
  )
}

/** 붙은 태그 칩(×로 떼기) + 「+ 태그」(있는 태그 고르기·새로 치기). open이면 처음부터 입력칸을 연다 */
export function TagEditor({ tags, all, onSave, open: open0 = false, disabled }: {
  tags: string[]
  all: TagInfo[] | null
  onSave: (next: string[]) => Promise<void>
  open?: boolean
  disabled?: string
}) {
  const [open, setOpen] = useState(open0)
  const [q, setQ] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  useEffect(() => { if (open) input.current?.focus() }, [open])
  const save = async (next: string[]) => {
    setErr(''); setBusy(true)
    try { await onSave(next) } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  const add = async (raw: string) => {
    const c = cleanTag(raw)
    if (!c) return
    if (hasTag(tags, c)) { setQ(''); return }
    if (tags.length >= TAG_MAX) { setErr(tr('tags.max', { n: TAG_MAX })); return }
    // 있는 태그와 대소문자만 다르면 있는 모양으로 붙인다
    const known = all?.find((x) => tagKey(x.name) === tagKey(c))
    await save([...tags, known ? known.name : c])
    setQ('')
  }
  const k = tagKey(q)
  const sugg = (all ?? []).filter((x) => !hasTag(tags, x.name) && (!k || tagKey(x.name).includes(k))).slice(0, 8)
  const isNew = !!k && !(all ?? []).some((x) => tagKey(x.name) === k) && !hasTag(tags, q)

  return (
    <div className="tagx">
      <ul className="tagx__list">
        {tags.map((x) => (
          <li key={x} className="tagchip">
            #{x}
            {!disabled && (
              <button type="button" className="tagchip__x" disabled={busy} onClick={() => void save(tags.filter((y) => y !== x))} aria-label={tr('tags.remove', { name: x })} title={tr('tags.remove', { name: x })}>
                <X size={12} aria-hidden />
              </button>
            )}
          </li>
        ))}
        {!disabled && !open && tags.length < TAG_MAX && (
          <li><button type="button" className="tagchip tagchip--add" onClick={() => setOpen(true)}><Plus size={12} aria-hidden />{tr('tags.add')}</button></li>
        )}
      </ul>
      {disabled && <p className="tagx__note">{disabled}</p>}
      {!disabled && open && (
        <div className="tagx__pick">
          <form onSubmit={(e) => { e.preventDefault(); void add(q) }}>
            <input ref={input} className="tagx__input" value={q} maxLength={TAG_LEN + 1} disabled={busy}
              onChange={(e) => setQ(e.target.value)} placeholder={tr('tags.placeholder')} aria-label={tr('tags.placeholder')}
              onKeyDown={(e) => { if (e.key === 'Escape' && !q) { e.stopPropagation(); setOpen(open0) } }} />
          </form>
          {(sugg.length > 0 || isNew) && (
            <div className="tagx__sugg" role="group" aria-label={tr('tags.pick')}>
              {sugg.map((x) => <button key={x.name} type="button" className="tagchip tagchip--btn" disabled={busy} onClick={() => void add(x.name)}>#{x.name}</button>)}
              {isNew && <button type="button" className="tagchip tagchip--btn tagchip--new" disabled={busy} onClick={() => void add(q)}><Plus size={12} aria-hidden />{tr('tags.new', { name: cleanTag(q) })}</button>}
            </div>
          )}
        </div>
      )}
      {err && <p className="tagx__err" role="alert">{err}</p>}
    </div>
  )
}

/** 오른쪽 클릭·길게 누른 자리에 뜨는 작은 창. 바깥을 누르거나 Esc면 닫힌다 */
/** align right: x를 오른쪽 끝으로 맞춘다(머리줄 오른쪽 끝 단추 아래 드롭다운, W68) */
/** onEscape: Esc가 닫기 대신 할 일(하위 메뉴에서 목록으로 돌아가기 등, W80) */
/** flipY: 아래로 넘치면 이 높이 위로 뒤집어 붙인다(세션 가리키기 메뉴: 누른 글자 줄 위, 1.4.1). 없으면 화면 안으로 밀기만 */
export function FloatMenu({ x, y, label, onClose, onEscape, children, role = 'dialog', className = '', align = 'left', flipY }: { x: number; y: number; label: string; onClose: () => void; onEscape?: () => void; children: ReactNode; role?: 'dialog' | 'menu'; className?: string; align?: 'left' | 'right'; flipY?: number }) {
  const box = useRef<HTMLDivElement>(null)
  const [pos, setPos] = useState({ left: x, top: y })
  useEffect(() => {
    const el = box.current
    if (!el) return
    const r = el.getBoundingClientRect()
    const want = align === 'right' ? x - r.width : x
    const top = flipY !== undefined && y + r.height > innerHeight - 8 && flipY - r.height >= 8 ? flipY - r.height : y
    setPos({ left: Math.max(8, Math.min(want, innerWidth - r.width - 8)), top: Math.max(8, Math.min(top, innerHeight - r.height - 8)) })
    const first = el.querySelector<HTMLElement>('input, button:not([aria-disabled="true"])')
    first?.focus()
  }, [x, y, align, flipY])
  useEffect(() => {
    const down = (e: PointerEvent) => { if (!box.current?.contains(e.target as Node)) onClose() }
    const key = (e: KeyboardEvent) => { if (e.key === 'Escape') (onEscape ?? onClose)() }
    // 연 누름이 바로 닫지 않게 다음 틱부터
    const h = window.setTimeout(() => { document.addEventListener('pointerdown', down, true) }, 0)
    document.addEventListener('keydown', key)
    return () => { clearTimeout(h); document.removeEventListener('pointerdown', down, true); document.removeEventListener('keydown', key) }
  }, [onClose, onEscape])
  return (
    <div className={`floatmenu${className ? ` ${className}` : ''}`} ref={box} role={role} aria-label={label} style={{ left: pos.left, top: pos.top }}>
      {children}
    </div>
  )
}

export function TagMenu({ x, y, title, tags, all, onSave, onClose, disabled }: {
  x: number; y: number; title: string; tags: string[]; all: TagInfo[] | null
  onSave: (next: string[]) => Promise<void>; onClose: () => void; disabled?: string
}) {
  return (
    <FloatMenu x={x} y={y} label={tr('tags.menuTitle', { title })} onClose={onClose}>
      <p className="floatmenu__head">{tr('tags.menuTitle', { title })}</p>
      <TagEditor tags={tags} all={all} onSave={onSave} open disabled={disabled} />
    </FloatMenu>
  )
}

/** 오른쪽 클릭과 터치 길게 누르기(550ms)를 같은 손잡이로. 길게 누른 뒤의 click은 한 번 무시 */
export function useLongPress(fn: (x: number, y: number) => void) {
  const timer = useRef(0)
  const fired = useRef(false)
  const start = useRef({ x: 0, y: 0 })
  return {
    onContextMenu: (e: React.MouseEvent) => { e.preventDefault(); fn(e.clientX, e.clientY) },
    onPointerDown: (e: React.PointerEvent) => {
      if (e.pointerType === 'mouse') return
      fired.current = false
      const { clientX, clientY } = e
      start.current = { x: clientX, y: clientY }
      clearTimeout(timer.current)
      timer.current = window.setTimeout(() => { fired.current = true; fn(clientX, clientY) }, 550)
    },
    onPointerUp: () => clearTimeout(timer.current),
    onPointerCancel: () => clearTimeout(timer.current),
    // 스크롤하려고 움직이면 길게 누르기가 아니다(iOS 터치는 movementX가 없어 시작점과 비교)
    onPointerMove: (e: React.PointerEvent) => { if (e.pointerType !== 'mouse' && Math.hypot(e.clientX - start.current.x, e.clientY - start.current.y) > 8) clearTimeout(timer.current) },
    onClickCapture: (e: React.MouseEvent) => { if (fired.current) { fired.current = false; e.preventDefault(); e.stopPropagation() } },
  }
}

/** 사이드바 태그 오른쪽 클릭·길게 누르기: 이름 바꾸기, 순서 앞뒤로(키보드로도), 지우기(확인 창) */
export function TagAdminMenu({ x, y, name, canUp, canDown, onRename, onMove, onDelete, onClose }: {
  x: number; y: number; name: string; canUp: boolean; canDown: boolean
  onRename: (to: string) => Promise<void>; onMove: (d: -1 | 1) => void; onDelete: () => Promise<void>; onClose: () => void
}) {
  const [v, setV] = useState(name)
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const run = async (fn: () => Promise<void>) => {
    setErr(''); setBusy(true)
    try { await fn(); onClose() } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  return (
    <FloatMenu x={x} y={y} label={tr('tags.adminTitle', { name })} onClose={onClose}>
      <p className="floatmenu__head">#{name}</p>
      <form className="tagadm__rename" onSubmit={(e) => { e.preventDefault(); const to = cleanTag(v); if (to && to !== name) void run(() => onRename(to)) }}>
        <input className="tagx__input" value={v} maxLength={TAG_LEN + 1} onChange={(e) => setV(e.target.value)} aria-label={tr('tags.rename')} disabled={busy} />
        <button type="submit" className="btn btn--ghost btn--sm" disabled={busy} aria-disabled={!cleanTag(v) || cleanTag(v) === name}>{tr('tags.rename')}</button>
      </form>
      <div className="tagadm__row">
        <button type="button" className="btn btn--ghost btn--sm" disabled={busy || !canUp} onClick={() => onMove(-1)}>{tr('tags.moveUp')}</button>
        <button type="button" className="btn btn--ghost btn--sm" disabled={busy || !canDown} onClick={() => onMove(1)}>{tr('tags.moveDown')}</button>
        <span className="tagadm__sp" />
        <button type="button" className="btn btn--ghost btn--sm tagadm__del" disabled={busy}
          onClick={() => { if (window.confirm(tr('tags.deleteConfirm', { name }))) void run(onDelete) }}>{tr('tags.delete')}</button>
      </div>
      {err && <p className="tagx__err" role="alert">{err}</p>}
    </FloatMenu>
  )
}
