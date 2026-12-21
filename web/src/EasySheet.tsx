// Mac 이지 승인 시트(웹 시트, DESIGN ui16b 「이지 2차 화면 규칙」). 사람이 누를 때만 연다(저절로 뜨지 않음, ?ask=는 초점만).
// 꼴: 가운데 떠 있는 창 min(520, 100vw−32), 머리(차장 40 · 「답을 기다리는 중」 · 1/3 · 상태 아이콘 32) → 질문 → 설명 → 사실 셋 → 단추 → 「원문과 바뀐 파일」.
// 키: 열면 초점은 질문 제목(치던 ↵가 답이 되지 않게), ⇥는 시트 안만, esc 닫기, ⌘↵는 권한 허용만. 답하면 다음 것, 마지막이면 닫고 연 자리로.
import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode, type RefObject } from 'react'
import { Check, CircleAlert, Eye, Undo2, X } from 'lucide-react'
import { StatusIcon } from './StatusIcon'
import { t as tr } from './i18n/core'
import { applyLine, batchBody, batchItems, batchManyProjects, batchOutcome, decideAll, fitCols, nextAfter, sheetAct, undoText, type BatchResult, type EasyBatchItem } from './easyRules'
import { ApiError } from './rtcLink'
import type { EasyReviewRow } from './Easy'

/** 동사 단추를 같은 폭 칸으로: 글 폭(Range, 칸 폭과 상관없이) + 좌우 안쪽·테두리 중 가장 넓은 것으로 칸 수를 정해 --cols에 넣는다 */
export function useEqualCols(ref: RefObject<HTMLElement | null>, deps: unknown[]) {
  useLayoutEffect(() => {
    const box = ref.current
    if (!box) return
    const fit = () => {
      const btns = [...box.querySelectorAll<HTMLElement>(':scope > .btn')]
      if (!btns.length) return
      const range = document.createRange()
      const widest = Math.max(...btns.map((b) => {
        range.selectNodeContents(b)
        const cs = getComputedStyle(b)
        return Math.ceil(range.getBoundingClientRect().width + parseFloat(cs.paddingLeft) + parseFloat(cs.paddingRight) + parseFloat(cs.borderLeftWidth) + parseFloat(cs.borderRightWidth))
      }))
      const gap = parseFloat(getComputedStyle(box).columnGap) || 0
      box.style.setProperty('--cols', String(fitCols(btns.length, widest, box.clientWidth, gap)))
      box.style.setProperty('--btnw', `${widest}px`)
    }
    fit()
    const ro = new ResizeObserver(fit)
    ro.observe(box)
    void document.fonts?.ready.then(fit)
    return () => ro.disconnect()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps)
}

export interface SheetAnswer {
  allow: (r: EasyReviewRow, yes: boolean) => Promise<void>
  /** body.items: 묶음 결정에서 고른 티켓(빼면 전부). 돌려주는 값은 서버 응답 items(묶음일 때) */
  choose: (r: EasyReviewRow, index: number, body?: { items?: string[] }) => Promise<BatchResult[] | void>
  option: (r: EasyReviewRow, index: number) => Promise<void>
}

export function EasySheet({ rows, start, onClose, answer, onDetails, onItem, picks, cardOf, onStale }: {
  rows: EasyReviewRow[]
  start: number
  onClose: () => void
  answer: SheetAnswer
  /** 「원문과 바뀐 파일」·「자세히 보기」: 그 세션을 연다(돌아오면 시트를 이 자리로 다시 연다) */
  onDetails: (r: EasyReviewRow, at: number, rows: EasyReviewRow[]) => void
  /** 묶음 항목의 Eye: 그 일의 자세히 보기(돌아오면 시트를 이 자리로, 고름 그대로) */
  onItem?: (x: EasyBatchItem, title: string, at: number, rows: EasyReviewRow[]) => void
  /** 묶음 고름(askId → 고른 티켓): 시트를 닫았다 다시 열어도(Eye → 돌아오기) 그대로 남게 부르는 쪽이 붙든다 */
  picks?: Map<string, Set<string>>
  /** 항목 티켓의 카드(제목·프로젝트) */
  cardOf?: (ticket: string) => { title?: string; project?: string } | undefined
  /** 400 bad-items(그 사이 질문이 바뀜): 목록을 새로 받는다 */
  onStale?: () => void
}) {
  const [queue, setQueue] = useState(rows) // 연 때의 차례를 붙든다(서버 목록이 바뀌어도 세는 수가 흔들리지 않게)
  const [at, setAt] = useState(Math.min(start, rows.length - 1))
  const [failed, setFailed] = useState(false)
  const [busy, setBusy] = useState(false)
  const [changed, setChanged] = useState(false) // 400 bad-items: 「질문이 바뀌었습니다」(iOS와 같음, 검토)
  const [done, setDone] = useState<{ label: string; res: BatchResult[] } | null>(null) // 묶음 답에 막힌 항목이 있어 넘기지 않고 보이는 결과
  const [ownPicks] = useState(() => new Map<string, Set<string>>())
  const [, bump] = useState(0)
  const boxRef = useRef<HTMLDivElement>(null)
  const titleRef = useRef<HTMLHeadingElement>(null)
  const btnsRef = useRef<HTMLDivElement>(null)
  const r = queue[at]
  useEqualCols(btnsRef, [r, at])

  useEffect(() => { titleRef.current?.focus() }, [at])
  useEffect(() => { if (!r) onClose() }, [r, onClose])
  if (!r) return null

  const advance = () => {
    const n = nextAfter(at, queue.length - 1)
    if (n === null) { onClose(); return }
    setQueue((q) => q.filter((_, i) => i !== at)); setAt(n); setDone(null); setChanged(false)
  }
  // 자세히 보기에서 돌아올 자리: 연 때의 rows가 아니라 지금 queue(답한 줄은 이미 빠짐). 결과 화면(이미 답한 묶음)에서 갔으면 그 묶음을 빼고 다음 줄로
  const backTo = (): [EasyReviewRow[], number] => {
    if (!done) return [queue, at]
    const rest = queue.filter((_, i) => i !== at)
    return [rest, nextAfter(at, rest.length) ?? 0]
  }
  const details = (row: EasyReviewRow) => { const [rows, i] = backTo(); onDetails(row, i, rows) }
  /** stay: 답 결과를 보고 넘기지 않을지(묶음에 막힌 항목이 있을 때) */
  const run = async (f: () => Promise<unknown>, stay?: (v: unknown) => boolean) => {
    if (busy) return
    setBusy(true); setFailed(false); setChanged(false)
    try {
      const v = await f()
      if (stay?.(v)) return
      advance()
    } catch (e) {
      // 묶음 400 bad-items: 고른 목록이 지금 질문과 맞지 않음(그 사이 질문이 바뀜) → 시트를 두고 한 줄 + 목록 새로(DESIGN 「답 보내기가 실패하면」, 검토와 같음)
      if (e instanceof ApiError && e.status === 400 && e.reason === 'bad-items') { setChanged(true); onStale?.(); return }
      // 400(여러 질문·여러 고르기 등 화면에서 골라야 함)·409(화면에서 직접 답할 요청)는 다시 눌러도 같다 → 세션 화면으로
      // 다른 기기에서 이미 답함(409 answered)은 이 줄이 끝난 것이라 다음 것으로(검토 12/12)
      if (e instanceof ApiError && e.status === 409 && e.reason === 'answered') { advance(); return }
      if (e instanceof ApiError && (e.status === 400 || e.status === 409)) { setBusy(false); details(r); return }
      setFailed(true)
    } finally { setBusy(false) }
  }

  const act = sheetAct(r)
  const d = r.decision
  const q = d?.question || r.text || r.title
  const files = d?.files?.length ?? 0
  const facts = d?.facts
  const items = act === 'decide' ? batchItems(d) : null
  const pickMap = picks ?? ownPicks
  const picked = items ? (pickMap.get(r.askId ?? d?.id ?? '') ?? new Set(items.map((x) => x.ticket))) : new Set<string>() // 처음에는 모두 고름(계약: 빼지 않으면 전부)
  const setPicked = (s: Set<string>) => { pickMap.set(r.askId ?? d?.id ?? '', s); bump((v) => v + 1) }
  const toggle = (t: string) => { if (done) return; const s = new Set(picked); if (s.has(t)) s.delete(t); else s.add(t); setPicked(s) }
  const m = items ? items.filter((x) => picked.has(x.ticket)).length : 0
  const many = items ? batchManyProjects(items, (t) => cardOf?.(t)?.project) : false
  const undo = !items && facts?.undo ? undoText(facts.undo, { yes: tr('easy.undo.yes'), no: tr('easy.undo.no'), yesWith: (what) => tr('easy.undo.yesWith', { what }) }) : null

  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'Escape') { e.preventDefault(); onClose(); return }
    if (e.key === 'Enter' && e.metaKey && act === 'allowDeny') { e.preventDefault(); void run(() => answer.allow(r, true)); return }
    if (e.key === 'Tab') { // 시트 안만 돈다
      const f = [...(boxRef.current?.querySelectorAll<HTMLElement>('button:not([disabled]), [tabindex="0"]') ?? [])]
      if (!f.length) return
      const i = f.indexOf(document.activeElement as HTMLElement)
      if (e.shiftKey && i <= 0) { e.preventDefault(); f[f.length - 1].focus() } else if (!e.shiftKey && i === f.length - 1) { e.preventDefault(); f[0].focus() }
    }
  }

  let btns: ReactNode
  if (act === 'allowDeny') btns = <><button type="button" className="btn btn--primary" disabled={busy} onClick={() => void run(() => answer.allow(r, true))}>{tr('live.allow')}<kbd className="easy__sheetKbd" aria-hidden>⌘↵</kbd></button><button type="button" className="btn" disabled={busy} onClick={() => void run(() => answer.allow(r, false))}>{tr('live.deny')}</button></>
  else if (act === 'decide' && d && items) {
    btns = done
      ? <button type="button" className="btn btn--primary" onClick={advance}>{tr('easy.batch.ok')}</button>
      : decideAll(d).map((b) => <button key={b.id} type="button" className={`btn${b.primary ? ' btn--primary' : ''}`} disabled={busy || m === 0} onClick={() => {
        const body = batchBody(items, picked)
        if (!body) return // 빈 목록은 보내지 않는다(서버도 400 bad-items)
        void run(() => answer.choose(r, b.index, body), (v) => { const res = (v || undefined) as BatchResult[] | undefined; if (!batchOutcome(res).stay) return false; setDone({ label: b.label, res: res! }); return true })
      }}>{b.label}</button>)
  } else if (act === 'decide' && d) btns = decideAll(d).map((b) => <button key={b.id} type="button" className={`btn${b.primary ? ' btn--primary' : ''}`} disabled={busy} onClick={() => void run(() => answer.choose(r, b.index))}>{b.label}</button>)
  else if (act === 'options') btns = (r.options ?? []).map((o, i) => <button key={i} type="button" className="btn easy__opt" disabled={busy} onClick={() => void run(() => answer.option(r, i))}><span className="easy__optN">{i + 1}</span>{o}</button>)
  else btns = <button type="button" className="btn btn--primary" onClick={() => details(r)}>{tr('easy.details')}</button>

  return (
    <div className="easy__scrim" onMouseDown={(e) => { if (e.target === e.currentTarget) onClose() }}>
      <div className="easy__sheetBox">{/* PaperTickets 그림자·테두리 자리(파임 mask가 시트의 box-shadow를 잘라 바깥에 둔다) */}
      <div className={`easy__sheet${items ? ' easy__sheet--batch' : ''}`} ref={boxRef} role="dialog" aria-modal="true" aria-label={q} onKeyDown={onKey}>
        <div className="easy__sheetHead">
          <span className="easy__sheetWait" title={tr('easy.waitingAnswer')}>{tr('easy.waitingAnswer')}</span>{/* PaperTickets에서 줄임표가 붙으면 전체 글은 툴팁으로(DESIGN 「이지 승인 시트」, 화면 읽기는 늘 전체 글) */}
          <span className="easy__sheetEnd">
            {queue.length > 1 && <span className="easy__sheetPos" aria-label={tr('easy.posOf', { total: queue.length, n: at + 1 })}>{at + 1}/{queue.length}</span>}
            <StatusIcon status="needs" size={32} />
          </span>
          <button type="button" className="btn btn--ghost btn--icon btn--sm easy__sheetX" onClick={onClose} aria-label={tr('summon.close')}><X size={16} aria-hidden /></button>
        </div>
        <h2 className="easy__sheetQ" ref={titleRef} tabIndex={-1}>{q}</h2>
        {(d?.detail || (r.title && r.title !== q)) && <p className="easy__sheetDetail">{d?.detail || r.title}</p>}
        {facts && (facts.where || facts.who || undo) && (
          <dl className="easy__facts">
            {facts.where && <><dt>{tr('easy.fact.where')}</dt><dd>{facts.where}</dd></>}
            {facts.who && <><dt>{tr('easy.fact.who')}</dt><dd>{facts.who}</dd></>}
            {undo && <><dt>{tr('easy.fact.undo')}</dt><dd className="easy__undo"><Undo2 size={14} aria-hidden /> <span className={undo.strong ? 'easy__strong' : ''}>{undo.text}</span></dd></>}
          </dl>
        )}
        {items && <BatchList items={items} picked={picked} done={done} many={many} cardOf={cardOf} onToggle={toggle}
          onAll={() => setPicked(m === items.length ? new Set() : new Set(items.map((x) => x.ticket)))} onItem={(x, title) => { const [rows, i] = backTo(); onItem?.(x, title, i, rows) }} />}
        {items ? (
          <div className="easy__bfoot">
            {failed && <p className="easy__sheetFail" role="alert"><CircleAlert size={14} aria-hidden /> {tr('easy.sendRetry')}</p>}
            {changed && <p className="easy__sheetFail" role="alert"><CircleAlert size={14} aria-hidden /> {tr('ask.changed')}</p>}
            {done
              ? <p className="easy__bdone" role="status">{(() => { const c = batchOutcome(done.res).chosen; return c ? tr('easy.batch.answered', { label: done.label, m: c }) : tr('easy.batch.nothing') })()}</p>
              : <p className="easy__bapply">{(() => { const a = applyLine(items.length, m); return tr(a.key, a.vars) })()}</p>}
            <div ref={btnsRef} className="easy__sheetBtns">{btns}</div>
          </div>
        ) : <>
        {failed && <p className="easy__sheetFail" role="alert"><CircleAlert size={14} aria-hidden /> {tr('easy.sendRetry')}</p>}
        <div ref={btnsRef} className={`easy__sheetBtns${act === 'options' ? ' easy__sheetBtns--list' : ''}`}>{btns}</div>
        </>}
        {!items && (files > 0 || act !== 'details') && (
          <button type="button" className="easy__sheetFiles" onClick={() => details(r)}>
            <Eye size={14} aria-hidden /> {files > 0 ? tr('easy.filesN', { n: files }) : tr('easy.details')}
          </button>
        )}
      </div>
      </div>
    </div>
  )
}

/** 묶음 결정 항목 목록(DESIGN ui21 「묶음 결정」 승인 시트): 머리(「{n}개 중 {m}개 고름」 + 모두 빼기·고르기) → 항목 줄(체크 칸 · 제목 · 메타 · Eye). 줄을 누르면 체크가 바뀐다 */
function BatchList({ items, picked, done, many, cardOf, onToggle, onAll, onItem }: {
  items: EasyBatchItem[]; picked: Set<string>; done: { res: BatchResult[] } | null; many: boolean
  cardOf?: (ticket: string) => { title?: string; project?: string } | undefined
  onToggle: (ticket: string) => void; onAll: () => void; onItem: (x: EasyBatchItem, title: string) => void
}) {
  const blockedT = new Set(done?.res.filter((y) => y.result === 'blocked').map((y) => y.ticket))
  const m = items.filter((x) => picked.has(x.ticket) && !blockedT.has(x.ticket)).length // 결과 화면에서는 막힌 항목(빈 칸)을 세지 않는다
  return (
    <div className="easy__batch">
      <div className="easy__bhead">
        <span className="easy__bcount" aria-live="polite">{tr('easy.batch.pickedOf', { n: items.length, m })}</span>
        {!done && <button type="button" className="easy__ball" onClick={onAll}>{m === items.length ? tr('easy.batch.deselectAll') : tr('easy.batch.selectAll')}</button>}
      </div>
      <ul className="easy__bitems">
        {items.map((x) => {
          const card = cardOf?.(x.ticket)
          const title = x.title || card?.title || x.ticket
          const res = done?.res.find((y) => y.ticket === x.ticket)
          const blocked = res?.result === 'blocked'
          const on = picked.has(x.ticket) && !blocked
          const u = x.undo ? undoText(x.undo, { yes: tr('easy.undo.yes'), no: tr('easy.undo.no'), yesWith: (what) => tr('easy.undo.yesWith', { what }) }) : null
          const meta = [x.closed ? tr('easy.batch.closed') : '', many ? card?.project ?? '' : '', x.files?.length ? tr('easy.batch.filesN', { n: x.files.length }) : ''].filter(Boolean)
          const flip = () => onToggle(x.ticket)
          return (
            <li key={x.ticket} className={`easy__bitem${on ? '' : ' easy__bitem--off'}`}>
              <div className="easy__bmain" role="checkbox" aria-checked={on} aria-disabled={done ? true : undefined} tabIndex={done ? -1 : 0} onClick={flip}
                onKeyDown={(e) => { if (e.key === ' ' || e.key === 'Enter') { e.preventDefault(); flip() } }}>
                <span className={`easy__bcheck${on ? ' easy__bcheck--on' : ''}${done ? ' easy__bcheck--dim' : ''}`} aria-hidden>{on && <Check size={12} strokeWidth={3} />}</span>
                <span className="easy__btext">
                  <span className="easy__btitle">{title}</span>
                  {blocked
                    ? <span className="easy__bmeta easy__bmeta--blocked"><CircleAlert size={12} aria-hidden /><span>{res?.why === 'gone' ? tr('easy.batch.whyGone') : tr('easy.batch.whyGate')}</span></span>
                    : (meta.length > 0 || u) && <span className="easy__bmeta">{meta.join(' · ')}{meta.length > 0 && u ? ' · ' : ''}{u && <span className="easy__bundo"><Undo2 size={12} aria-hidden /> <span className={u.strong ? 'easy__strong' : ''}>{u.text}</span></span>}</span>}
                </span>
              </div>
              <button type="button" className="btn btn--ghost btn--icon btn--sm easy__beye" aria-label={tr('easy.batch.view', { title })} onClick={() => onItem(x, title)}><Eye size={14} aria-hidden /></button>
            </li>
          )
        })}
      </ul>
    </div>
  )
}
