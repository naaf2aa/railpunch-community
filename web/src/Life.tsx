import { taskName } from './agentBadge'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { AlertTriangle, GitCompareArrows, Power, Trash2 } from 'lucide-react'
import { RpIcon } from './RpIcon'
import { api, RTC } from './live'
import { viaHidden } from './viaHide.ts'
import { shortId, type Ticket } from './model'
import { t as tr } from './i18n/core'
import { justShifted, noteShift } from './shiftGuard'

export type Keep = 'both' | 'summary' | 'transcript'
export const KEEP: { id: Keep; label: string; hint: string }[] = [
  { id: 'both', label: tr('life.both'), hint: tr('life.oneSummaryPageThe') },
  { id: 'summary', label: tr('life.summaryOnly'), hint: tr('life.whatWasDoneDecisions') },
  { id: 'transcript', label: tr('life.conversationOnly'), hint: tr('life.theConversationLogAs') },
]
const DAY = 24 * 3600_000

/** 세션 생애: 일하는 중·쉬는 중 → 끝내기 → 보관(요약·대화) 또는 지우기(휴지통 7일). */
export function Life({ t, liveToken, onRemoved, onOpened, ask, off }: { t: Ticket; liveToken: string; onRemoved: (id: string) => void; onOpened: (sessionId: string) => void
  /** 다른 Mac 세션 연결 끊김: 끝내기·보관·지우기를 모두 끈다(DESIGN 「여러 Mac」) */
  off?: boolean
  /** 목록 오른쪽 클릭 메뉴에서 보관·지우기를 고르면 그 패널을 연다(W65, 확인 규칙은 같음) */
  ask?: { mode: 'archive' | 'trash'; n: number } | null }) {
  const [mode, setMode] = useState<'' | 'archive' | 'trash' | 'end'>('')
  useEffect(() => { if (ask) setMode(ask.mode) }, [ask?.n]) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (off) setMode('') }, [off])
  const [keep, setKeep] = useState<Keep>('both')
  const [drop, setDrop] = useState(false)
  const [busy, setBusy] = useState(false)
  const dis = busy || !!off
  // 휴대폰 + 다른 Mac 세션: 보관·지우기는 서버가 막는다(403). 단추를 그리지 않는다(viaHide.ts)
  const noKeep = viaHidden(liveToken === RTC, t.mac) || !!t.assistant // 비서 세션은 보관·지우기 없음(서버 409 assistant)
  const [err, setErr] = useState('')
  const id = t.liveId!
  const ended = t.status === 'done'
  const longIdle = t.status === 'idle' && t.idleAt && Date.now() - t.idleAt > DAY
  // 맡긴 일이 아직 끝나지 않음(W79): 보관·지우기 확인창에 경고 한 줄. 확인 단추 문구는 그대로
  const owed = t.replyTo && !t.replied ? <p className="life__warn" role="note"><AlertTriangle size={14} aria-hidden />{tr('life.owedWork', { by: t.replyTo })}</p> : null

  // 단추 줄이 막 밀렸으면(대기 메시지 묶음이 사라짐 등) 600ms 동안 누름을 무시한다(shiftGuard.ts, 12/10 R-09 잘못 끝냄)
  const rowRef = useRef<HTMLDivElement>(null)
  const topRef = useRef<number | null>(null)
  useLayoutEffect(() => {
    const top = rowRef.current?.getBoundingClientRect().top ?? null
    if (top !== null && topRef.current !== null && Math.abs(top - topRef.current) > 1) noteShift()
    topRef.current = top
  })
  const safe = (fn: () => void) => () => { if (!justShifted()) fn() }

  const run = async (fn: () => Promise<unknown>, remove: boolean) => {
    setBusy(true)
    setErr('')
    try {
      await fn()
      setMode('')
      if (remove) onRemoved(t.id)
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="life">
      <div className="life__row" ref={rowRef}>
        {longIdle && !ended && <span className="life__hint" title={tr('life.idleForOverA')}>{tr('life.idleForOverA2')}</span>}
        {!ended && (
          // 끝내기는 늘 확인 창을 거친다(다른 Mac 세션은 설계 13절, 이 Mac 세션도 1.2.0 — 밀린 자리에서 한 번 눌려 끝난 12/10 R-09)
          <button className="btn btn--ghost btn--sm" disabled={dis} aria-expanded={mode === 'end'} onClick={safe(() => setMode(mode === 'end' ? '' : 'end'))} title={tr('life.closesTheAgentAnd')}>
            <Power size={15} aria-hidden /> {tr('life.finish')}
          </button>
        )}
        {(t.agent === 'claude' || t.agent === 'codex') && (t.status === 'idle' || t.status === 'done') && !t.mac && (
          <button className="btn btn--ghost btn--sm" disabled={busy}
            title={tr('life.reviewsWhatThisSession', { v: t.agent === 'claude' ? 'Codex' : 'Claude Code' })}
            onClick={safe(() => void run(async () => { const s = await api.review(liveToken, t.liveId!); onOpened(s.id) }, false))}>
            <GitCompareArrows size={15} aria-hidden /> {t.agent === 'claude' ? tr('life.reviewWithCodex') : tr('life.reviewWithClaude')}
          </button>
        )}
        {!noKeep && <>
          <button className={`btn btn--sm${ended ? ' btn--primary' : ' btn--ghost'}`} disabled={dis} aria-expanded={mode === 'archive'} title={tr('life.archive')} onClick={safe(() => setMode(mode === 'archive' ? '' : 'archive'))}>
            <RpIcon name="tickets" size={15} aria-hidden /> {tr('life.archive')}
          </button>
          <button className="btn btn--ghost btn--sm" disabled={dis} aria-expanded={mode === 'trash'} title={tr('life.delete')} onClick={safe(() => setMode(mode === 'trash' ? '' : 'trash'))}>
            <Trash2 size={15} aria-hidden /> {tr('life.delete')}
          </button>
        </>}
      </div>
      {mode === 'end' && !ended && (
        <div className="life__panel life__panel--trash" role="group" aria-label={tr('life.finish')} onKeyDown={(e) => { if (e.key === 'Escape') setMode('') }}>
          {/* 원격 세션(1.3.0, DESIGN 「끊김과 끝」): 「원격 셸을 끝낼까요? 원격에서 돌던 명령도 멈춥니다.」 */}
          <p className="life__q">{t.mac
            ? tr('mac.endConfirm', { short: t.mac.short, no: shortId(t.taskLife?.ticket ?? t.id), title: t.text, name: t.mac.name })
            : t.remote
              ? tr('remote.endAsk')
              : tr('life.endConfirm', { no: shortId(t.taskLife?.ticket ?? t.id), title: taskName(t) })}</p>
          <div className="life__go">
            <button className="btn btn--ghost btn--sm" onClick={() => setMode('')}>{tr('life.cancel')}</button>
            <button className="btn btn--sm btn--danger" disabled={dis} onClick={safe(() => void run(() => api.end(liveToken, id), false))}>{tr('life.finish')}</button>
          </div>
        </div>
      )}
      {mode === 'archive' && !noKeep && (
        <div className="life__panel" role="group" aria-label={tr('life.archiveOptions')} onKeyDown={(e) => { if (e.key === 'Escape') setMode('') }}>
          <p className="life__q">{tr('life.whatShouldBeKept')} {ended ? '' : tr('life.theAgentWillBe')}</p>
          {owed}
          <div className="life__keep">
            {KEEP.map((k) => (
              <label key={k.id} className={`keep${keep === k.id ? ' keep--on' : ''}`}>
                <input type="radio" name={`keep-${id}`} checked={keep === k.id} onChange={() => setKeep(k.id)} />
                <b>{k.label}</b>
                <span>{k.hint}</span>
              </label>
            ))}
          </div>
          <p className="life__note">{tr('life.savedAsOneMarkdown')}{t.agent === 'claude' ? tr('life.youCanReopenIt') : ''}</p>
          <div className="life__go">
            <button className="btn btn--ghost btn--sm" onClick={() => setMode('')}>{tr('life.cancel')}</button>
            <button className="btn btn--primary btn--sm" disabled={busy} onClick={() => void run(() => api.archive(liveToken, id, keep), true)}>
              {busy ? tr('life.archiving') : tr('life.archive2')}
            </button>
          </div>
        </div>
      )}
      {mode === 'trash' && !noKeep && (
        <div className="life__panel life__panel--trash" role="group" aria-label={tr('life.delete')} onKeyDown={(e) => { if (e.key === 'Escape') setMode('') }}>
          <p className="life__q">{tr('life.movesItToThe')}</p>
          {owed}
          {t.agent === 'claude' && (
            <label className="life__check">
              <input type="checkbox" checked={drop} onChange={(e) => setDrop(e.target.checked)} />
              {tr('life.after7DaysAlso')}
            </label>
          )}
          <div className="life__go">
            <button className="btn btn--ghost btn--sm" onClick={() => setMode('')}>{tr('life.cancel')}</button>
            <button className="btn btn--sm btn--danger" disabled={busy} onClick={() => void run(() => api.trash(liveToken, id, drop), true)}>
              {busy ? tr('life.moving') : tr('life.moveToTrash')}
            </button>
          </div>
        </div>
      )}
      {err && <p className="life__err" role="alert">{err}</p>}
    </div>
  )
}
