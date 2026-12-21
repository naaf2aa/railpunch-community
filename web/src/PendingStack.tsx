// 세션 화면의 대기 메시지 묶음(W28, DESIGN.md 「대기 메시지는 터미널을 밀어내지 않는다」).
// - 늘 한 줄 묶음: 종류별 개수(보내기 전 확인 N건 · 자동 전달 예정 N건) + 보낸 세션 + 펼치기
// - 1건이면 그 줄에 글 앞부분(말줄임)과 버리기·보내기
// - 펼치면 카드 목록이 화면 높이 1/4 안에서 스크롤. 터미널 높이가 먼저
// - 보내기 실패(409 등)는 접혀 있어도 묶음 아래에 남긴다
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { ChevronDown, ChevronRight, ChevronUp, Clock, TriangleAlert } from 'lucide-react'
import { Hole } from './Ticket'
import { t as tr } from './i18n/core'
import { fromPeer } from './peerSend'
import { HOLD_MS, justShifted, noteShift } from './shiftGuard'

/** 보이는 영역(자판을 뺀 부분) 높이의 1/4. 휴대폰에서 자판이 올라와도 터미널 몇 줄이 남게 */
function useQuarter() {
  const get = () => Math.round((window.visualViewport?.height ?? window.innerHeight) / 4)
  const [h, setH] = useState(get)
  useEffect(() => {
    const vv = window.visualViewport
    const fit = () => setH(get())
    vv?.addEventListener('resize', fit)
    window.addEventListener('resize', fit)
    return () => { vv?.removeEventListener('resize', fit); window.removeEventListener('resize', fit) }
  }, [])
  return h
}

/** 휴대폰 자판이 열렸나: 판단은 viewport.ts 하나로 모았다(W38) */
import { useKeyboardOpen } from './viewport'
export { useKeyboardOpen }

export interface PendItem { id: string; from: string; text: string; at: string; auto?: boolean; reason?: string; /** 깨우지 않음으로 쌓임(서버 nowake.go) */ quiet?: boolean; /** lite 목록이 본문을 200자 미리보기로 자름(서버 sessions_lite.go). 전체는 메시지 상세 조회 */ textCut?: boolean; peerMac?: string; peerFrom?: string }

/** 대기 카드 본문. 서버가 미리보기로 자른 것이면 [펼치기]로 전체를 받아 온다(실패하면 미리보기 그대로) */
export function PendText({ m, load }: { m: PendItem; load?: () => Promise<string> }) {
  const [full, setFull] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  return (
    <p className="pend__text">
      {full ?? m.text}
      {m.textCut && full === null && load && (
        <> <button type="button" className="btn btn--ghost btn--sm" disabled={busy} aria-busy={busy}
          onClick={() => { setBusy(true); load().then(setFull, () => {}).finally(() => setBusy(false)) }}>{tr('detail.pendExpand')}</button></>
      )}
    </p>
  )
}

/** 보낸 이: 다른 Mac 세션이면 Mac 칩 「M1」 + 「세션 R-09에서 보냄」(번호 뒤 조사 없이, ⑧), 아니면 번호 */
export function PendFrom({ m }: { m: PendItem }) {
  if (!fromPeer(m)) return <b className="mono">{m.from}</b>
  return (
    <span className="pend__peer">
      <span className="macchip" title={m.from}><span className="macchip__s mono">{m.peerMac}</span></span>
      <span>{tr('peerSend.fromSession', { no: m.peerFrom ?? '' })}</span>
    </span>
  )
}

export function PendingStack({ items, busy, hint, onSend, onDrop, card, errBox, onInbox, bulk, onSendAll, bulkStop }: {
  /** 모두 보내기 진행(보내는 중 done/n). 없으면 null */
  bulk?: { done: number; n: number } | null
  /** 보내기 전 확인 건이 2건 이상일 때의 「모두 보내기」. 없으면 숨김 */
  onSendAll?: (items: PendItem[]) => void
  /** 모두 보내기가 멈춰 남은 건수(실패한 건 포함). 0이면 숨김 */
  bulkStop?: number
  /** 「메시지함 ›」(휴대폰 전체 화면 메시지함, W32). 없으면 숨김 */
  onInbox?: () => void
  items: PendItem[]
  busy: string | null
  /** 미리 안내(치던 글·권한 창). 없으면 null */
  hint: (m: PendItem) => string | null
  onSend: (id: string) => void
  onDrop: (id: string) => void
  /** 펼쳤을 때의 카드(기존 .pend 카드) */
  card: (m: PendItem) => ReactNode
  /** 실패 상자(없으면 null) */
  errBox: (m: PendItem) => ReactNode
}) {
  const [open0, setOpen] = useState(false)
  const quarter = useQuarter()
  const kb = useKeyboardOpen()
  const open = open0 && !kb // 자판이 열리면 한 줄로(③)
  // 묶음이 사라질 때 자리를 바로 접지 않는다(12/10 R-09: 자동 전달로 사라지자 아래 「끝내기」가 [보내기] 자리로 올라와 눌림).
  // 마지막 높이만큼 빈 자리를 HOLD_MS 두었다가 접고, 생기거나 사라지거나 접힐 때마다 배치 변경을 적는다(shiftGuard: 600ms 누름 무시)
  const boxRef = useRef<HTMLElement>(null)
  const lastH = useRef(0)
  const [hold, setHold] = useState(0)
  const has = items.length > 0
  const had = useRef(has)
  // 그릴 때마다 높이를 잰다. 묶음이 있는 채로 높이가 1px 넘게 바뀌어도(모두 보내기로 건수가 줄어 한 줄이 됨 등) 배치 변경으로 적는다
  useLayoutEffect(() => {
    if (!has || !boxRef.current) return
    const h = boxRef.current.offsetHeight
    if (lastH.current && Math.abs(h - lastH.current) > 1) noteShift()
    lastH.current = h
  })
  useLayoutEffect(() => {
    if (has === had.current) return
    had.current = has
    noteShift()
    setHold(has ? 0 : lastH.current) // eslint-disable-line react-hooks/set-state-in-effect -- 사라진 순간의 높이로 빈 자리를 둔다
  }, [has])
  useEffect(() => {
    if (!hold) return
    const id = window.setTimeout(() => { noteShift(); setHold(0) }, HOLD_MS)
    return () => window.clearTimeout(id)
  }, [hold])
  if (items.length === 0) return hold ? <div className="pends__hold" style={{ height: hold }} aria-hidden /> : null
  const ask = items.filter((m) => !m.auto).length
  const auto = items.length - ask
  const froms = [...new Set(items.map((m) => m.from))]
  const one = items.length === 1 ? items[0] : null
  const h = one ? hint(one) : null
  // 모두 보내기(DESIGN 「대기 메시지는 터미널을 밀어내지 않는다」, 검토 12/10): 보내기 전 확인 2건 이상. 보내는 중에 1건으로 줄어도 진행 표시는 남긴다
  const all = !!onSendAll && (ask >= 2 || !!bulk)
  const firstAsk = items.find((m) => !m.auto)
  const allHint = firstAsk ? hint(firstAsk) : null
  return (
    <section ref={boxRef} className={`pends${open ? ' pends--open' : ''}${ask > 0 ? ' pends--ask' : ''}`} aria-label={tr('detail.pendGroup')} style={{ maxHeight: Math.max(quarter, 40) }}>
      <div className="pends__bar">
        {ask > 0 && <span className="pends__kind"><Hole status="needs" /><span className="pends__kindText">{tr('detail.pendAskN', { n: ask })}</span></span>}
        {auto > 0 && <span className="pends__kind"><Clock size={13} aria-hidden /><span className="pends__kindText">{tr('detail.pendAutoN', { n: auto })}</span></span>}
        {one
          ? <span className="pends__line" title={one.text}><PendFrom m={one} />{fromPeer(one) ? ' · ' : ' '}<span className="pends__txt">{one.text}</span></span>
          : <span className="pends__line mono">{froms.join(', ')}</span>}
        {one && !open && (
          <span className="pends__oneActs">
            {h && <span className="pends__hint">{h}</span>}
            <button type="button" className="btn btn--ghost btn--sm" disabled={!!bulk} onClick={() => onDrop(one.id)}>{tr('detail.discard')}</button>
            <button type="button" className="btn btn--primary btn--sm" title={h ?? undefined} disabled={busy === one.id || !!bulk} aria-busy={busy === one.id} onClick={() => onSend(one.id)}>
              {busy === one.id ? tr('detail.sending') : tr('detail.send')}
            </button>
          </span>
        )}
        {all && (
          <button type="button" className="btn btn--primary btn--sm pends__all" title={allHint ?? undefined} disabled={!!bulk} aria-busy={!!bulk}
            onClick={() => { if (!justShifted()) onSendAll!(items) }}>
            <span aria-live="polite">{bulk ? tr('detail.sendAllProgress', { done: Math.min(bulk.done + 1, bulk.n), n: bulk.n }) : tr('detail.sendAll')}</span>
          </button>
        )}
        {onInbox && <button type="button" className="btn btn--ghost btn--sm pends__inbox" onClick={onInbox}>{tr('inbox.openBox')}<ChevronRight size={14} aria-hidden /></button>}
        <button type="button" className="btn btn--ghost btn--sm pends__toggle" aria-expanded={open} onClick={() => setOpen((v) => !v)}>
          {open ? <ChevronUp size={15} aria-hidden /> : <ChevronDown size={15} aria-hidden />}
          <span className="pends__toggleText">{open ? tr('detail.pendCollapse') : tr('detail.pendExpand')}</span>
        </button>
      </div>
      {!!bulkStop && (
        <div className="pend__err pends__stop" role="alert">
          <TriangleAlert size={14} aria-hidden className="pends__stopIcon" />
          <span className="pend__errText">{tr('detail.sendAllStopped', { n: bulkStop })}</span>
        </div>
      )}
      {open
        ? <div className="pends__list">{items.map((m) => card(m))}</div>
        : <div className="pends__errs">{items.map((m) => errBox(m))}</div>}
    </section>
  )
}
