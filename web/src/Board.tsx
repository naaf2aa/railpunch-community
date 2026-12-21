import { useEffect, useRef, type ReactNode } from 'react'
import type { ShelfItem, Ticket } from './model'
import { lineOf } from './model'
import { Archive } from 'lucide-react'
import { Line, TicketCard } from './Ticket'
import { StatusIcon } from './StatusIcon'
import { EmptyRail } from './EmptyRail'
import { t as tr } from './i18n/core'
import { useStableOrder } from './stableOrder'
import { keepReveal, rowShown } from './revealKeep'
import { stateUnknown } from './reuseTicket'
import { idleHidden, type IdleHide } from './idleHide'

/** 목록을 상태별로 나눈다. 순서는 App의 정렬(답할 것 → 일하는 중 → 대기 → 쉬는 중 → 끝남)을 따른다. */
const GROUP: Record<Ticket['status'], { key: string; label: string; status: Ticket['status'] }> = {
  needs: { key: 'needs', label: tr('board.needsReply'), status: 'needs' },
  dispatching: { key: 'running', label: tr('board.working'), status: 'running' },
  running: { key: 'running', label: tr('board.working'), status: 'running' },
  queued: { key: 'queued', label: tr('board.queued'), status: 'queued' },
  idle: { key: 'idle', label: tr('board.idle'), status: 'idle' },
  done: { key: 'done', label: tr('board.done'), status: 'done' },
}

const SHELL_GROUP = { key: 'shell', label: tr('board.shell'), status: 'idle' as const, unknown: true }
const REMOTE_GROUP = { key: 'remote', label: tr('remote.group'), status: 'idle' as const, unknown: true, remote: true }

/** 보이는 범위 밖에 있으면 목록의 스크롤만 움직인다(페이지는 건드리지 않는다). */
function reveal(list: HTMLElement | null, key: string) {
  const el = list?.querySelector<HTMLElement>(`[data-key="${CSS.escape(key)}"]`)
  if (!el) return
  const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches
  el.scrollIntoView({ block: 'nearest', behavior: reduced ? 'auto' : 'smooth' })
}

/** 티켓 목록: 늘 펼친 세로 목록(12/4 개편). 상태가 바뀌는 자리에 작은 머리글. */
export function Board({ tickets, none, selected, onPick, onAnswer, filterLabel, tools, banner, onMenu, shelf, onOpenShelf, onHot, hide, picks, onListKey, viewing }: {
  /** 고르기 모드(세션 여러 개 고르기)면 고른 세션. 모드가 아니면 null. 모드 동안 순서를 얼린다 */
  picks?: ReadonlySet<string> | null
  /** 지금 보고 있는 세션(고를 수 없음, App viewing) */
  viewing?: ReadonlySet<string>
  /** 세션이 하나도 없음(거르기 전): 빈 화면 48 그림 + 범례(④) */
  none?: boolean
  /** 목록 안 키(⌘A·⇧↑↓·Esc, App이 맡음) */
  onListKey?: (e: React.KeyboardEvent<HTMLElement>) => void
  tickets: Ticket[]
  /** 쉬는 중 숨기기(idleHide.ts). 자리 잡은 상태로 판정해 묶음 이동처럼 천천히 숨는다 */
  hide?: IdleHide | null
  /** 목록 위 한 줄(여러 프로젝트 고름·보관 포함 스위치, W62) */
  banner?: ReactNode
  onMenu?: (t: Ticket, x: number, y: number) => void
  /** 「보관 포함」을 켰을 때 섞어 보이는 보관 세션(흐린 줄, 누르면 보관 문서) */
  shelf?: ShelfItem[]
  onOpenShelf?: (id: string) => void
  /** 목록 맨 위 단추 줄(메인 메뉴 살리기, 목록 숨기기) */
  tools?: ReactNode
  selected: string | null
  onPick: (id: string, e?: React.MouseEvent) => void
  onAnswer?: (t: Ticket, optionId: string) => void
  filterLabel: string
  /** 줄 hover·키보드 초점(:focus-visible) 중인 티켓(대시보드 옆 목록, dashList.ts). 벗어나면 null */
  onHot?: (id: string | null) => void
}) {
  const box = useRef<HTMLElement>(null)
  // 손이 닿아 있는 동안 순서를 얼리고, 상태 묶음은 3초 이어진 뒤 옮긴다(stableOrder.ts)
  const { list, recentlyMoved } = useStableOrder(tickets, box, !!picks)
  const order = list.map((x) => x.t.id + x.status).join('|')
  // 고른 세션이 바뀌면 보여 주고, 순서만 바뀌면 그 전에 보이던 때만 따라간다(a1, revealKeep.ts)
  const keep = useRef<{ sel: string | null; vis: boolean }>({ sel: null, vis: true })
  const selRef = useRef(selected)
  selRef.current = selected
  useEffect(() => {
    // 휴대폰 목록은 .app이 스크롤되므로 문서에서 capture로 받는다
    const f = () => { const v = rowShown(box.current, selRef.current ?? null); if (v !== null) keep.current.vis = v }
    document.addEventListener('scroll', f, { capture: true, passive: true })
    return () => document.removeEventListener('scroll', f, { capture: true })
  }, [])
  useEffect(() => {
    if (!selected) return
    const k = keep.current
    if (keepReveal(k.sel !== selected, k.vis)) { reveal(box.current, selected); k.vis = true }
    else { const v = rowShown(box.current, selected); if (v !== null) k.vis = v }
    k.sel = selected
  }, [selected, order])
  // 빠른 답: 누르기 직전 0.3초 안에 카드가 움직였으면 다른 카드를 누른 것일 수 있어 무시한다
  const answer = onAnswer && ((t: Ticket, o: string) => { if (!recentlyMoved()) onAnswer(t, o) })

  const groups: { key: string; label: string; status: Ticket['status']; unknown?: boolean; remote?: boolean; items: Ticket[] }[] = []
  let hidden = 0
  for (const { t, status } of list) {
    if (idleHidden(t, hide, status)) { hidden++; continue }
    // 상태를 알 수 없는 셸은 상태 묶음에 넣지 않고 「셸」 묶음으로(끝남 앞, stableOrder가 그 자리로 정렬)
    const unk = stateUnknown({ shellUnknown: t.shellUnknown, status })
    const g = unk ? (t.remote ? REMOTE_GROUP : SHELL_GROUP) : GROUP[status]
    const last = groups[groups.length - 1]
    if (last && last.key.startsWith(`${g.key}-`)) last.items.push(t)
    else groups.push({ ...g, key: `${g.key}-${groups.length}`, items: [t] }) // 같은 묶음이 갈라져도 key는 늘 유일하게(W41 ①)
  }

  return (
    <section className="board" aria-label={tr('board.tickets')} ref={box} onKeyDown={onListKey}
      onMouseOver={onHot && ((e) => onHot((e.target as Element).closest<HTMLElement>('[data-key]')?.dataset.key ?? null))}
      onMouseLeave={onHot && (() => onHot(null))}
      onFocus={onHot && ((e) => { const el = e.target as HTMLElement; onHot(el.matches(':focus-visible') ? el.closest<HTMLElement>('[data-key]')?.dataset.key ?? null : null) })}
      onBlur={onHot && (() => onHot(null))}>
      {tools && <div className="board__tools">{tools}</div>}
      {banner}
      {groups.length === 0 && !shelf?.length ? (
        // 숨겨서 비었으면 세션이 없다는 글로 읽히지 않게 따로(DESIGN 「쉬는 중 숨기기」 빈 목록). 단추는 없다(바로 위 눈 단추)
        none && !shelf?.length ? <EmptyRail><p className="board__empty">{tr('board.noTickets', { filterLabel })}</p></EmptyRail>
        : <p className="board__empty">{hidden > 0 ? tr('board.idleHidden') : tr('board.noTickets', { filterLabel })}</p>
      ) : (
        groups.map((g) => (
          <div className="board__group" key={g.key} role="group" aria-labelledby={`bg-${g.key}`}>
            <h2 className="board__head" id={`bg-${g.key}`}>
              {/* 칸 머리는 상태 표시가 아니라 칸 제목이라 글자를 남긴다(W70b 기획 확정, D 권고). 아이콘은 aria-hidden */}
              <StatusIcon key={g.status} status={g.status} size={20} unknown={g.unknown} still={g.unknown} remote={g.remote} />
              <span>{g.label}</span>
              <span className="num">{g.items.length}</span>
            </h2>
            <ol className="board__list">
              {g.items.map((t) => (
                <TicketCard key={t.id} t={t} size="l" selected={t.id === selected} onPick={onPick} onAnswer={answer} onMenu={onMenu} pick={picks ? picks.has(t.id) : undefined} viewing={picks ? viewing?.has(t.id) : undefined} />
              ))}
            </ol>
          </div>
        ))
      )}
      {!!shelf?.length && (
        <div className="board__group board__group--shelf" role="group" aria-labelledby="bg-shelf">
          <h2 className="board__head" id="bg-shelf">
            <Archive size={13} aria-hidden />
            <span>{tr('tags.archived')}</span>
            <span className="num">{shelf.length}</span>
          </h2>
          <ol className="board__list">
            {shelf.map((x) => (
              <li key={x.id} className="tk tk--l tk--shelf">
                <button className="tk__hit" onClick={() => onOpenShelf?.(x.id)} aria-label={tr('tags.openArchived', { title: x.title })}>
                  {/* 12/12 줄 차례: 작업명 → 메타(프로젝트 · 번호). 태그는 보관 문서에서 */}
                  <span className="tk__main">
                    <span className="tk__text">{x.title}</span>
                    <span className="tk__meta">
                      <Line projectId={x.project || null} size="s" />
                      <span className="tk__proj">{lineOf(x.project || null).name}</span>
                      <span className="tk__dot" aria-hidden>·</span>
                      <span className="tk__no mono">{x.ticket}</span>
                    </span>
                  </span>
                </button>
              </li>
            ))}
          </ol>
        </div>
      )}
    </section>
  )
}
