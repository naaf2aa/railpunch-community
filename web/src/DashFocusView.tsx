// 대시보드 「집중」(12/12 DESIGN 「대시보드: 「지금 나를 기다리는 것」 하나에 답한다」).
// 위에서 아래로: 집계 줄 → 확인 필요 띠(있을 때만) → 세 칸(일하는 중 · 대기[+ 오늘 쉬는 중] · 오늘 끝남) → 조용한 프로젝트 한 줄.
// 같은 세션은 대시보드 안에서 한 번만(확인 필요는 띠, 나머지는 칸 하나). 칸 나누기는 dashFocus.ts(순수 함수).
import { Fragment, useEffect, useMemo, useState, type CSSProperties, type RefObject } from 'react'
import { ChevronDown, ChevronRight } from 'lucide-react'
import { DecideLine } from './gate/DecideCard'
import { DONE_SHOWN, NEEDS_SHOWN, splitFocus, stateSince } from './dashFocus.ts'
import { elapsed, lineOf, shortId, type Project, type Ticket } from './model'
import { AgentText, AnswerButtons, Line } from './Ticket'
import { cardLabel, cardTime, cardWhere, hasAnswer, STATUS_LABEL, statusLabel } from './cardText'
import { taskName } from './agentBadge'
import { StatusIcon } from './StatusIcon'
import { EmptyRail } from './EmptyRail'
import { MetaStateName } from './StateName'
import { stateUnknown } from './reuseTicket'
import { subOnlyN } from './subOnly.ts'
import { useStableOrder } from './stableOrder'
import { t as tr } from './i18n/core'
import { usageGroups, type UsageItem } from './usageLine'
import { usageTip } from './useUsage'

type Col = 'work' | 'wait' | 'done'

export function DashFocus({ tickets, projects, orphans, hideIdle, selected, listMode, listHot, mark, onOpen, onCell, onAnswer, onShowDone, onQuietProject, bandRef, onNeeds, usage = null }: {
  tickets: Ticket[]
  /** 집계 줄 오른쪽 끝 사용량(useUsage). null이면 칸을 그리지 않는다 */
  usage?: UsageItem[] | null
  /** 보이는 프로젝트(사이드바 프로젝트 거르기를 따른 것, 차례 그대로) */
  projects: Project[]
  /** 프로젝트 거르기가 없을 때: 프로젝트 없는 세션(목적지 고르는 중·원격)도 넣는다 */
  orphans: boolean
  /** 「쉬는 중 숨기기」(12/10)가 켜져 있으면 대기 칸의 쉬는 중 묶음을 그리지 않는다 */
  hideIdle: boolean
  selected: string | null
  /** 목록 옆 대시보드(dashList.ts): 한 번 누름 = onCell(목록에서 고름), 두 번 누름·Enter = onOpen */
  listMode: boolean
  listHot: string | null
  mark: string | null
  onOpen: (id: string) => void
  onCell?: (id: string) => void
  onAnswer?: (t: Ticket, optionId: string) => void
  /** 「끝남 모두 보기」: 사이드바 상태 거르기를 끝남으로 */
  onShowDone?: () => void
  /** 조용한 프로젝트 줄: 사이드바 프로젝트 거르기를 그 프로젝트로 */
  onQuietProject?: (id: string) => void
  /** 확인 필요 띠(휴대폰 아래 줄 「확인 필요」 단추가 여기로 스크롤) */
  bandRef: RefObject<HTMLElement | null>
  /** 띠의 확인 필요 수가 바뀌면 알림(휴대폰 아래 줄 「확인 필요 N」이 띠와 같은 값을 쓰게) */
  onNeeds?: (n: number) => void
}) {
  // 「오늘」과 상태 시간은 1분마다 다시 잰다
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => { const id = setInterval(() => setNow(Date.now()), 60_000); return () => clearInterval(id) }, [])
  const f = useMemo(() => splitFocus(tickets, projects.map((p) => ({ id: p.id, dflt: p.default })), now, orphans), [tickets, projects, now, orphans])
  // 확인 필요 띠: 손이 닿아 있는 동안 순서를 얼리고, 0.3초 안에 움직였으면 답 누름을 무시한다(목록과 같은 규칙, stableOrder.ts)
  const { list: needsStable, recentlyMoved } = useStableOrder(f.needs, bandRef)
  const needs = needsStable.map((x) => x.t)
  useEffect(() => { onNeeds?.(f.needs.length) }, [f.needs.length, onNeeds])
  useEffect(() => () => onNeeds?.(0), [onNeeds]) // 전체로 바꾸면 0
  const answer = onAnswer && ((t: Ticket, o: string) => { if (!recentlyMoved()) onAnswer(t, o) })
  const [moreNeeds, setMoreNeeds] = useState(false)
  const [quietOpen, setQuietOpen] = useState(false)
  const [doneOpen, setDoneOpen] = useState(false) // 휴대폰(≤760px)에서만 접힘이 기본, 넓으면 CSS가 늘 펼친다
  // 지금 상태가 된 뒤 기다린 시간. 1분이 안 됐으면 null(「방금부터 기다리는 중」·「방금」)
  const waited = (t: Ticket): string | null => { const s = stateSince(t); return elapsed(s, now) === elapsed(now, now) ? null : elapsed(s, now) }
  const pick = (id: string) => (listMode && onCell ? onCell(id) : onOpen(id))
  const isSel = (id: string) => (listMode ? mark === id : selected === id)

  const row = (t: Ticket, col: Col) => (
    <li key={t.id} className={`frow frow--${col}${isSel(t.id) ? ' frow--sel' : ''}${listHot === t.id ? ' frow--hot' : ''}${t.mac?.off ? ' frow--off' : ''}`} data-key={t.id}>
      <button type="button" className="frow__hit" onClick={() => pick(t.id)} onDoubleClick={listMode ? () => onOpen(t.id) : undefined}
        onKeyDown={listMode ? (e) => { if (e.key === 'Enter') { e.preventDefault(); onOpen(t.id) } } : undefined}
        aria-pressed={isSel(t.id)} aria-label={cardLabel(t)} title={cardLabel(t)}>
        <span className="frow__icon">
          {/* 일하는 중 칸은 움직이는 아이콘(지금 이 세션의 상태), 오늘 끝남은 정지 그림. 이름은 aria-label에 */}
          <StatusIcon key={t.status} status={t.status} size={24} still={col === 'done' || t.mac?.off} sub={subOnlyN(t)} remote={!!t.remote} />
        </span>
        {col === 'done' ? (
          <span className="frow__main frow__main--done">
            <span className="frow__name">{taskName(t)}</span>
            <span className="frow__meta">
              <MetaStateName status={t.status} on={!stateUnknown(t)} group="frow__part" />
              <span className="frow__part frow__part--where"><Line projectId={t.projectId} size="s" remote={t.remote} /><span className="frow__where">{cardWhere(t)}</span><span className="tk__dot" aria-hidden>·</span></span>
              <span className="frow__time num">{cardTime(t)}</span>
            </span>
          </span>
        ) : (
          <span className="frow__main">
            <span className="frow__name">{taskName(t)}</span>
            <span className="frow__meta">
              <MetaStateName status={t.status} on={!stateUnknown(t)} group="frow__part" />
              <span className="frow__part frow__part--where"><Line projectId={t.projectId} size="s" remote={t.remote} /><span className="frow__where">{cardWhere(t)}</span><span className="tk__dot" aria-hidden>·</span></span>
              <span className="frow__part"><AgentText agent={t.agent} /><span className="tk__dot" aria-hidden>·</span></span>
              {/* 대기 칸은 상태 이름(「대기」, 칸 머리와 같은 말) 대신 기다린 시간 */}
              <span className="frow__time num">{t.status === 'queued' ? waited(t) ?? tr('ticket.justNow') : cardTime(t)}</span>
            </span>
          </span>
        )}
      </button>
    </li>
  )

  const head = (status: Ticket['status'], name: string, n: number, id: string) => (
    <h3 className="fcol__head" id={id}>
      <span className="fcol__icon"><StatusIcon status={status} size={20} still /></span>
      <span className="fcol__name">{name}</span>
      <span className="fcol__n num">{n}</span>
    </h3>
  )
  const none = <p className="fcol__none">{tr('dashboard.noneNow')}</p>
  const idleShown = !hideIdle && f.idle.length > 0
  const sum: [Ticket['status'], string, number][] = [
    ['needs', STATUS_LABEL.needs, f.needs.length],
    ['running', STATUS_LABEL.running, f.work.length],
    ['queued', STATUS_LABEL.queued, f.wait.length],
    ['done', tr('dashboard.todayDone'), f.done.length],
  ]
  const shownNeeds = moreNeeds ? needs : needs.slice(0, NEEDS_SHOWN)

  return (
    <div className="dfocus">
      {/* 집계 줄 하나(누르는 기능 없음, 거르기는 사이드바가 한다). 사용량은 서버가 값을 줄 때만 오른쪽 끝에(5시간 쓴 %, 7일·풀리는 시각은 툴팁·읽기 이름), 없으면 칸을 그리지 않는다 */}
      <p className="fsum">
        {sum.map(([st, name, n]) => (
          <span key={st} className={`fsum__item${n === 0 ? ' fsum__item--zero' : ''}`}>
            <StatusIcon status={st} size={18} still />
            <span className="fsum__name">{name}</span>
            <b className="fsum__n num">{n}</b>
          </span>
        ))}
        {usage && (
          <span className="fsum__use">
            {/* 「이번 5시간」 묶음 다음 「이번 주」 묶음(5시간 창이 없고 7일 창만 있는 에이전트, 12/13 Q14), 사이는 ink-2 「/」 */}
            {usageGroups(usage).map((g, gi) => (
              <Fragment key={g.win}>
                {gi > 0 && <span className="fsum__name" aria-hidden>/</span>}
                <span className="fsum__name">{tr(g.win === '5h' ? 'dashboard.usageNow' : 'dashboard.usageWeek')}</span>
                {g.items.map((u) => {
                  const tip = usageTip(u)
                  return (
                    <span key={u.agent} className="fsum__item" role="img" title={tip} aria-label={tip}>
                      <span className="fsum__name" aria-hidden>{u.name}</span>
                      <b className="fsum__n num" aria-hidden>{u.pct}%</b>
                    </span>
                  )
                })}
              </Fragment>
            ))}
          </span>
        )}
      </p>

      {tickets.length === 0 && <EmptyRail />}

      {needs.length > 0 && (
        <section className="fband" ref={bandRef} aria-labelledby="fband-head">
          <h2 className="fband__head" id="fband-head"><StatusIcon status="needs" size={20} still /><span>{STATUS_LABEL.needs}</span><span className="num">{needs.length}</span></h2>
          <ol className="fband__list">
            {shownNeeds.map((t) => {
              const q = t.need?.kind === 'decide' ? null : t.need?.question ?? t.ask?.question
              return (
                <li key={t.id} className={`fneed${isSel(t.id) ? ' fneed--sel' : ''}${listHot === t.id ? ' fneed--hot' : ''}`} data-key={t.id}>
                  <div className="fneed__main">
                    <div className="fneed__head">
                      {/* 32×32 자리(④ 큰 아이콘 자리), 지금은 20px 아이콘 */}
                      <span className="fneed__icon"><StatusIcon key={t.status} status="needs" size={32} label={statusLabel(t)} /></span>
                      <span className="fneed__wait num">{(() => { const w = waited(t); return w ? tr('dashboard.waitingFor', { elapsed: w }) : tr('dashboard.waitingNow') })()}</span>
                    </div>
                    <button type="button" className="fneed__name" onClick={() => pick(t.id)} onDoubleClick={listMode ? () => onOpen(t.id) : undefined}
                      onKeyDown={listMode ? (e) => { if (e.key === 'Enter') { e.preventDefault(); onOpen(t.id) } } : undefined} aria-pressed={isSel(t.id)} aria-label={cardLabel(t)} title={cardLabel(t)}>{taskName(t)}</button>
                    <span className="fneed__meta">
                      <Line projectId={t.projectId} size="s" remote={t.remote} />
                      <span className="frow__where">{cardWhere(t)}</span>
                      <span className="tk__dot" aria-hidden>·</span>
                      <AgentText agent={t.agent} />
                    </span>
                    {t.need?.kind === 'decide' ? <p className="fneed__q"><DecideLine need={t.need} /></p> : q && <p className="fneed__q">{q}</p>}
                  </div>
                  <div className="fneed__acts" role="group" aria-label={tr('ticket.replyTo', { shortId: shortId(t.taskLife?.ticket ?? t.id) })}>
                    {answer && hasAnswer(t)
                      ? <AnswerButtons t={t} onAnswer={answer} onOpen={onOpen} sm={false} />
                      : <button type="button" className="btn btn--primary" onClick={() => onOpen(t.id)}>{tr('choice.openToAnswer')}</button>}
                  </div>
                </li>
              )
            })}
          </ol>
          {needs.length > NEEDS_SHOWN && !moreNeeds && (
            <button type="button" className="btn btn--ghost btn--sm fband__more" aria-expanded={false} onClick={() => setMoreNeeds(true)}>{tr('dashboard.moreNeeds', { n: needs.length - NEEDS_SHOWN })}</button>
          )}
        </section>
      )}

      <div className="fcols">
        <section className="fcol fcol--work" aria-labelledby="fcol-work">
          {head('running', STATUS_LABEL.running, f.work.length, 'fcol-work')}
          {f.work.length ? <ol className="fcol__list">{f.work.map((t) => row(t, 'work'))}</ol> : none}
        </section>
        <section className="fcol fcol--wait" aria-labelledby="fcol-wait">
          {head('queued', STATUS_LABEL.queued, f.wait.length, 'fcol-wait')}
          {f.wait.length ? <ol className="fcol__list">{f.wait.map((t) => row(t, 'wait'))}</ol> : !idleShown && none}
          {idleShown && (
            <>
              <h4 className="fcol__sub" id="fcol-idle">{STATUS_LABEL.idle} <span className="num">{f.idle.length}</span></h4>
              <ol className="fcol__list" aria-labelledby="fcol-idle">{f.idle.map((t) => row(t, 'wait'))}</ol>
            </>
          )}
        </section>
        <section className={`fcol fcol--done${doneOpen ? ' fcol--open' : ''}`} aria-labelledby="fcol-done">
          {/* 넓은 화면은 다른 칸과 같은 머리 글자, 휴대폰(≤760px)만 머리를 누르면 펼치는 단추(감출 쪽은 display:none이라 화면 읽기에도 하나만) */}
          <h3 className="fcol__head fcol__head--wide" id="fcol-done">
            <span className="fcol__icon"><StatusIcon status="done" size={20} still /></span>
            <span className="fcol__name">{tr('dashboard.todayDone')}</span>
            <span className="fcol__n num">{f.done.length}</span>
          </h3>
          <h3 className="fcol__head fcol__head--phone">
            <button type="button" className="fcol__toggle" aria-expanded={doneOpen} onClick={() => setDoneOpen((v) => !v)}>
              <span className="fcol__icon"><StatusIcon status="done" size={20} still /></span>
              <span className="fcol__name">{tr('dashboard.todayDone')}</span>
              <span className="fcol__n num">{f.done.length}</span>
              {doneOpen ? <ChevronDown size={16} className="fcol__chev" aria-hidden /> : <ChevronRight size={16} className="fcol__chev" aria-hidden />}
            </button>
          </h3>
          <div className="fcol__body">
            {f.done.length ? <ol className="fcol__list">{f.done.slice(0, DONE_SHOWN).map((t) => row(t, 'done'))}</ol> : none}
            {f.done.length > DONE_SHOWN && onShowDone && (
              <button type="button" className="btn btn--ghost btn--sm fcol__all" onClick={onShowDone}>{tr('dashboard.allDone')}</button>
            )}
          </div>
        </section>
      </div>

      {f.quiet.length > 0 && (
        <section className="fquiet">
          <button type="button" className="fquiet__head" aria-expanded={quietOpen} onClick={() => setQuietOpen((v) => !v)}>
            {quietOpen ? <ChevronDown size={16} aria-hidden /> : <ChevronRight size={16} aria-hidden />}
            <strong>{tr('dashboard.quietN', { n: f.quiet.length })}</strong>
            <span className="fquiet__names">{f.quiet.map((q) => lineOf(q.id).name).join(' · ')}</span>
            <span className="fquiet__why"> — {tr('dashboard.quietWhy')}</span>
          </button>
          {quietOpen && (
            <ul className="fquiet__list">
              {f.quiet.map((q) => (
                <li key={q.id}>
                  <button type="button" className="fquiet__row" style={{ '--line': lineOf(q.id).color } as CSSProperties} onClick={() => onQuietProject?.(q.id)}>
                    <Line projectId={q.id} size="s" />
                    <span className="fquiet__name">{lineOf(q.id).name}</span>
                    <span className="fquiet__last num">{q.last ? tr('ticket.ago', { elapsed: elapsed(q.last) }) : tr('dashboard.noSessions')}</span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </section>
      )}
    </div>
  )
}
