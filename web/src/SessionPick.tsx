import { taskName } from './agentBadge'
import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { subOnlyN } from './subOnly.ts'
import { Check, SquareTerminal } from 'lucide-react'
import { lineOf, splitRemote, type Ticket } from './model'
import { MacChip } from './MacChip'
import { StatusIcon } from './StatusIcon'
import { statusLabel } from './cardText'
import { t as tr } from './i18n/core'
import { pickable, pickFilter, SEARCH_FROM } from './pickRules.ts'
import { shellAgent } from './reuseTicket'

/** 목록 한 줄(DESIGN 「있는 세션에 보내기」 한 줄): 상태 정지 그림 · 번호 · 제목 · 노선 점 + 프로젝트 · 셸 표 */
function Row({ t, on }: { t: Ticket; on?: boolean }) {
  const shell = shellAgent(t.agent)
  const l = lineOf(t.projectId)
  return (
    <>
      {shell
        ? <span className="spick__ico" title={tr('quickRequest.pickShellTip')}><SquareTerminal size={16} aria-hidden /></span>
        : <StatusIcon status={t.status} label={statusLabel(t)} className="spick__ico" still sub={subOnlyN(t)} />}
      {/* 다른 Mac 세션(⑧): 번호 앞에 Mac 칩 「M2 R-03」 */}
      {t.mac ? <span className="spick__id spick__id--mac mono"><MacChip mac={t.mac} no={splitRemote(t.id)?.id ?? t.id} />{splitRemote(t.id)?.id ?? t.id}</span> : <span className="spick__id mono">{t.id}</span>}
      <span className="spick__title">{taskName(t)}</span>
      {shell && <span className="spick__tag">{tr('quickRequest.pickShellTag')}</span>}
      <span className="spick__proj"><i className="spick__dot" style={{ background: l.color }} aria-hidden />{l.name}</span>
      {/* Check 자리는 늘 비워 두어 프로젝트 칸 오른쪽 끝이 모든 줄에서 같다(R-58) */}
      <span className="spick__check" aria-hidden>{on && <Check size={14} />}</span>
    </>
  )
}

/**
 * 「있는 세션」 목록 칸(1.2.0): 떠 있는 메뉴가 아니라 요청 창 안의 칸. 위아래 화살표·Return으로 고른다.
 * 고르면 접혀서 고른 한 줄 + 「바꾸기」만 남는다(open=false). 확인 필요도 고르고, 보내면 서버가 줄에 세운다(pickRules.pickable, 1.2.0 검토).
 */
export function SessionPick({ list, value, open, onPick, onReopen, macId = null }: {
  list: Ticket[]
  /** 다른 Mac 세션에 보낼 때 그 일꾼 id(⑧). 줄마다 번호 앞에 Mac 칩 */
  macId?: string | null
  value: string | null
  open: boolean
  onPick: (id: string) => void
  onReopen: () => void
}) {
  const [q, setQ] = useState('')
  const shown = pickFilter(list, q, (id) => lineOf(id).name)
  const choices = shown.filter((t) => pickable(t, macId))
  const [active, setActive] = useState<string | null>(value)
  const box = useRef<HTMLDivElement>(null)
  const search = useRef<HTMLInputElement>(null)
  const picked = value ? list.find((t) => t.id === value) : undefined

  // 펼칠 때 초점: 찾기 입력이 있으면 거기, 없으면 목록
  useEffect(() => {
    if (!open) return
    ;(search.current ?? box.current)?.focus()
  }, [open])
  // 찾기로 줄이 바뀌면 고를 수 있는 첫 줄로
  useEffect(() => { if (!active || !choices.some((t) => t.id === active)) setActive(choices[0]?.id ?? null) }, [q, list.length]) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (active) box.current?.querySelector(`[data-id="${CSS.escape(active)}"]`)?.scrollIntoView({ block: 'nearest' }) }, [active])

  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      if (!choices.length) return
      const i = choices.findIndex((t) => t.id === active)
      const next = e.key === 'ArrowDown' ? Math.min(choices.length - 1, i + 1) : Math.max(0, i < 0 ? 0 : i - 1)
      setActive(choices[next].id)
    } else if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
      e.preventDefault()
      if (active) onPick(active)
    }
  }

  if (!open && picked) {
    return (
      <div className="spick spick--one">
        <div className="spick__row spick__row--on"><Row t={picked} /></div>
        <button type="button" className="spick__change" onClick={onReopen}>{tr('quickRequest.pickChange')}</button>
      </div>
    )
  }
  return (
    <div className="spick">
      {list.length > SEARCH_FROM && (
        <input ref={search} className="spick__search" type="search" value={q} placeholder={tr('quickRequest.pickSearch')} aria-label={tr('quickRequest.pickSearch')}
          aria-controls="spick-list" aria-activedescendant={active ? `spick-${active}` : undefined} onChange={(e) => setQ(e.target.value)} onKeyDown={onKey} />
      )}
      <div ref={box} id="spick-list" className="spick__list" role="listbox" aria-label={tr('quickRequest.pickList')} tabIndex={list.length > SEARCH_FROM ? -1 : 0}
        aria-activedescendant={active ? `spick-${active}` : undefined} onKeyDown={onKey}>
        {shown.length === 0 && <p className="spick__empty">{tr('quickRequest.pickEmpty')}</p>}
        {shown.map((t) => {
          const ok = pickable(t, macId)
          return (
            <div key={t.id} id={`spick-${t.id}`} data-id={t.id} role="option" aria-selected={t.id === value} aria-disabled={!ok || undefined}
              title={ok ? undefined : t.gateDead ? tr('gate.gateDead') : tr('quickRequest.pickNeedsTip', { id: t.id })}
              className={`spick__row${t.id === active ? ' spick__row--act' : ''}${t.id === value ? ' spick__row--on' : ''}${ok ? '' : ' spick__row--off'}`}
              onMouseDown={(e) => e.preventDefault()} onMouseEnter={() => ok && setActive(t.id)} onClick={() => ok && onPick(t.id)}>
              <Row t={t} on={t.id === value} />
            </div>
          )
        })}
      </div>
    </div>
  )
}
