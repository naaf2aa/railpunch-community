// 세션 질문 카드(railpunch_ask, 1.2.0, DESIGN 「세션 질문 카드 railpunch_ask」·12/12 ③): 확인 필요 띠(.ask) 자리, 터미널 아래.
// 고르기는 번호 붙은 줄, 한 번 누르면 바로 답이 간다(초점이 카드 안이면 1~4 키). 고르기가 있으면 「직접 답 쓰기」 글자 단추로 입력칸을 연다.
// 「답 없이 닫기」는 dismiss.
import { useEffect, useRef, useState } from 'react'
import { ChevronDown, ChevronUp } from 'lucide-react'
import { BandHead, BandWait, PickRows, pickKey } from './NeedBand'
import { t as tr } from './i18n/core'
import { ASK_COUNT_FROM, ASK_LOCK_MS, ASK_MAX, askLocked, type AskBody, type SessionAsk } from './askRules'

/** 답하기 결과: ok(들어감·줄에 섬) · stale(질문이 바뀜, 카드는 새 질문으로) · fail(토스트로 알림) */
export type AskResult = 'ok' | 'stale' | 'fail'

export function AskCard({ ask, onAnswer, off, readOnly, focusN }: {
  ask: SessionAsk
  onAnswer: (askId: string, body: AskBody) => Promise<AskResult>
  /** 답할 수 없는 까닭(다른 Mac 끊김 등): 단추·입력을 끄고 이 글을 보인다 */
  off?: string
  /** 휴대폰에 그 세션 답할 권한이 없음: 질문만 읽기로 + 이 글 */
  readOnly?: string
  /** 목록 「답하기」로 왔을 때 자유 답 칸에 초점(바뀔 때마다) */
  focusN?: number
}) {
  const [text, setText] = useState('')
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [stale, setStale] = useState(false)
  const [own, setOwn] = useState(false) // 고르기가 있을 때 「직접 답 쓰기」를 열었나
  const [picked, setPicked] = useState<number | null>(null) // 보내는 동안 누른 줄 표시
  const box = useRef<HTMLInputElement>(null)
  const card = useRef<HTMLDivElement>(null)
  // 질문이 바뀐 직후 600ms는 고르기·[보내기]를 잠근다: 옛 단추 자리에 있던 마우스·두 번 누르기가 읽지 않은 새 질문에 답하지 않게. 초점은 새 질문 카드로
  const [lock, setLock] = useState(false)
  const seen = useRef(ask.id)
  const lockUntil = useRef(0)
  useEffect(() => {
    if (seen.current === ask.id) return
    seen.current = ask.id
    lockUntil.current = Date.now() + ASK_LOCK_MS
    setLock(true); setPicked(null); card.current?.focus()
    const id = window.setTimeout(() => setLock(false), ASK_LOCK_MS)
    return () => clearTimeout(id)
  }, [ask.id])
  const opts = ask.options ?? []
  const can = !off && !readOnly && !busy
  // 목록 「답하기」로 왔으면 입력칸을 열고 초점
  useEffect(() => { if (focusN) { setOwn(true); requestAnimationFrame(() => box.current?.focus()) } }, [focusN])
  const go = async (body: AskBody) => {
    if (!can || lock || askLocked(Date.now(), lockUntil.current)) return // 키보드도 막는다(pointer-events는 마우스·터치만)
    setBusy(true)
    try {
      const r = await onAnswer(ask.id, body)
      if (r === 'stale') setStale(true) // 새 질문으로 바뀐다. 쓰던 글은 그대로(옮겨 쓸 수 있게)
      else if (r === 'ok') { setStale(false); if (body.text) setText('') }
    } finally { setBusy(false); setPicked(null) }
  }
  const len = [...text].length
  const sendText = () => { const v = text.trim(); if (v) void go({ text: v }) }
  const pick = (i: number) => { if (!can || lock) return; setPicked(i); void go({ choice: i }) }
  const since = ask.at && Date.parse(ask.at) ? { status: 'needs' as const, createdAt: Date.parse(ask.at) } : null
  const showFree = opts.length === 0 || own || !!text
  return (
    <div className="ptcard">{/* PaperTickets 카드 그림자 자리 */}<div ref={card} tabIndex={-1} className={`ask band askq${lock ? ' askq--lock' : ''}`} role="group" aria-label={ask.question}
      onKeyDown={!readOnly && opts.length ? (e) => pickKey(e, opts.length, pick) : undefined}>
      {stale && <p className="askq__stale" role="status">{tr('ask.changed')}</p>}
      <BandHead label={tr('ask.kind')} since={null} />
      <p className="askq__q">{ask.question}</p>
      {ask.detail && (
        <>
          <button type="button" className="linkbtn askq__more" aria-expanded={open} onClick={() => setOpen((v) => !v)}>
            {tr('ask.detail')} {open ? <ChevronUp size={12} aria-hidden /> : <ChevronDown size={12} aria-hidden />}
          </button>
          {open && <div className="askq__detail">{ask.detail}</div>}
        </>
      )}
      {readOnly ? <p className="askq__note">{readOnly}</p> : (
        <>
          {opts.length > 0 && <PickRows opts={opts} picked={picked} disabled={!can} lock={lock} onPick={pick} />}
          {!showFree && <button type="button" className="linkbtn band__own" onClick={() => { setOwn(true); requestAnimationFrame(() => box.current?.focus()) }}>{tr('ask.free')}</button>}
          {showFree && (
          <form className="askq__free" onSubmit={(e) => { e.preventDefault(); sendText() }}>
            <input ref={box} className="askq__in" value={text} disabled={!!off} maxLength={ASK_MAX} placeholder={tr('ask.free')} aria-label={tr('ask.free')}
              onChange={(e) => setText([...e.target.value].slice(0, ASK_MAX).join(''))} />
            {len > ASK_COUNT_FROM && <span className="askq__count" aria-live="polite">{len}/{ASK_MAX}</span>}
            <button type="submit" className={`btn btn--sm${opts.length === 0 ? ' btn--primary' : ''}`} disabled={!can || !text.trim()} aria-disabled={lock || undefined} aria-busy={busy}>{tr('ask.send')}</button>
          </form>
          )}
          {off && <p className="askq__note">{off}</p>}
        </>
      )}
      {(since || !readOnly) && <div className="askq__foot">
        {since && <BandWait since={since} />}
        {!readOnly && <button type="button" className="linkbtn askq__dismiss" disabled={!can || lock} title={tr('ask.dismissTip')} onClick={() => void go({ dismiss: true })}>{tr('ask.dismiss')}</button>}
      </div>}
    </div></div>
  )
}
