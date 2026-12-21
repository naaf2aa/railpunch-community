import { taskName } from './agentBadge'
// 일괄 창(DESIGN 「### 세션 여러 개 고르기」 같은 글 보내기·보관·끝내기·지우기). 서버 묶음 API 없이 세션별 요청을 하나씩(동시에 4개까지) 부른다.
// 빠지는 세션은 multiPick.bulkPlan이 가르고, 창은 글 칸 아래 12px 줄로 알린다. 일부 실패하면 창을 닫지 않고 그 자리에서 결과로 바꾼다.
import { useMemo, useState } from 'react'
import { KEEP, type Keep } from './Life'
import { shortId, type Ticket } from './model'
import { TriangleAlert } from 'lucide-react'
import { bulkPlan, owedCount, runPool, skipCount, type BulkKind, type SkipWhy } from './multiPick'
import { sanitizePaste } from './pasteSafe'
import { t as tr, type Key } from './i18n/core'

export interface BulkRun {
  send: (t: Ticket, text: string) => Promise<void>
  archive: (t: Ticket, keep: Keep) => Promise<void>
  end: (t: Ticket) => Promise<void>
  trash: (t: Ticket, drop: boolean) => Promise<void>
}

const nameOf = (t: Ticket) => `${shortId(t.taskLife?.ticket ?? t.id)} · ${taskName(t)}`

/** 이름 줄: 4개까지, 넘으면 「외 n개」를 눌러 펼친다 */
function Names({ ts }: { ts: readonly Ticket[] }) {
  const [all, setAll] = useState(false)
  const shown = all ? ts : ts.slice(0, 4)
  return (
    <ul className="bulk__names">
      {shown.map((t) => <li key={t.id} className="bulk__name"><span className="mono">{shortId(t.taskLife?.ticket ?? t.id)}</span> · {taskName(t)}</li>)}
      {!all && ts.length > 4 && <li><button type="button" className="shelp__link" onClick={() => setAll(true)}>{tr('bulk.more', { n: ts.length - 4 })}</button></li>}
    </ul>
  )
}

export function BulkDialog({ kind, tickets, phone, gated, run, onClose, onFinished, toast }: {
  kind: BulkKind
  /** 고른 세션(고른 차례) */
  tickets: readonly Ticket[]
  phone: boolean
  /** 휴대폰 입력 관문이 걸리는 세션(관문 켠 프로젝트) */
  gated: (t: Ticket) => boolean
  run: BulkRun
  onClose: () => void
  /** 끝남: 된 것·안 된 것 id. 된 것은 고름에서 빼고 안 된 것은 남긴다 */
  onFinished: (ok: string[], failed: string[]) => void
  toast: (msg: string) => void
}) {
  const [shellOn, setShellOn] = useState(false)
  const [text, setText] = useState('')
  const [keep, setKeep] = useState<Keep>('both')
  const [drop, setDrop] = useState(false)
  const [busy, setBusy] = useState<{ n: number; of: number } | null>(null)
  const [failed, setFailed] = useState<{ of: number; list: { t: Ticket; err: string }[] } | null>(null)
  const [only, setOnly] = useState<Ticket[] | null>(null) // [실패한 것만 다시]: 이번 대상
  const plan = useMemo(() => bulkPlan(kind, only ?? tickets, { phone, shellOn, gated }), [kind, only, tickets, phone, shellOn, gated])
  // 「셸에도 보내기」를 켰을 때 받는 셸(이름을 모두 보인다)
  const shells = useMemo(() => bulkPlan(kind, only ?? tickets, { phone, shellOn: true, gated }).go.filter((t) => /^(zsh|bash|shell)$/.test(t.agent)), [kind, only, tickets, phone, gated])
  const n = plan.go.length
  // 맡긴 일 경고(DESIGN fcff8cd): 보관·끝내기·지우기에서 대상 가운데 replyTo가 있고 아직 답하지 않은 세션 수. 이름은 늘어놓지 않고 빼지도 않는다
  const owed = kind === 'send' ? 0 : owedCount(plan.go)
  const skipped = skipCount(plan)
  const close = () => { if (!busy) onClose() }

  const title = kind === 'send' ? tr('bulk.sendTitle', { n }) : kind === 'archive' ? tr('bulk.archiveTitle', { n }) : kind === 'end' ? tr('bulk.endTitle', { n }) : tr('bulk.trashTitle', { n })
  const goLabel = kind === 'send' ? tr('bulk.send') : kind === 'archive' ? tr('life.archive2') : kind === 'end' ? tr('life.finish') : tr('life.moveToTrash')
  const ready = n > 0 && !busy && (kind !== 'send' || text.trim().length > 0)

  const go = async () => {
    if (!ready) return
    const say = sanitizePaste(text.trim())
    setBusy({ n: 0, of: n })
    const out = await runPool(plan.go, 4, (t) =>
      kind === 'send' ? run.send(t, say) : kind === 'archive' ? run.archive(t, keep) : kind === 'end' ? run.end(t) : run.trash(t, drop),
    (d) => setBusy({ n: d, of: n }))
    setBusy(null)
    const bad = out.filter((x) => x.err).map((x) => ({ t: x.item, err: x.err! }))
    const ok = out.filter((x) => !x.err).map((x) => x.item.id)
    onFinished(ok, bad.map((x) => x.t.id))
    if (bad.length === 0) {
      const done = kind === 'send' ? tr('bulk.sentToast', { n: ok.length }) : kind === 'archive' ? tr('bulk.archivedToast', { n: ok.length }) : kind === 'end' ? tr('bulk.endedToast', { n: ok.length }) : tr('bulk.trashedToast', { n: ok.length })
      toast(skipped ? `${done}${tr('bulk.skippedTail', { n: skipped })}` : done)
      onClose()
      return
    }
    setFailed({ of: out.length, list: bad })
  }

  const skipLine = (why: SkipWhy, k: Key) => plan.skip[why].length > 0 && <p key={why} className="bulk__skip">{tr(k, { n: plan.skip[why].length })}</p>

  return (
    <div className="scrim wedit__scrim" onClick={(e) => { if (e.target === e.currentTarget) close() }} onKeyDown={(e) => { if (e.key === 'Escape') close() }}>
      <div className="wedit__ask bulk" role="dialog" aria-modal="true" aria-labelledby="bulk-title">
        {failed ? (
          <>
            <p id="bulk-title" className="wedit__askQ">{tr('bulk.failTitle', { of: failed.of, n: failed.list.length })}</p>
            <ul className="bulk__fails">
              {failed.list.map((x) => <li key={x.t.id}><span className="mono">{shortId(x.t.id)}</span> · {taskName(x.t)} — {x.err}</li>)}
            </ul>
            <div className="life__go">
              <button type="button" className="btn btn--ghost btn--sm" onClick={onClose}>{tr('bulk.close')}</button>
              <button type="button" className="btn btn--primary btn--sm" autoFocus onClick={() => { setOnly(failed.list.map((x) => x.t)); setFailed(null) }}>{tr('bulk.retryFailed')}</button>
            </div>
          </>
        ) : (
          <>
            <p id="bulk-title" className="wedit__askQ">{title}</p>
            <Names ts={plan.go} />
            {kind === 'send' && (
              <textarea className="order__text bulk__text" rows={3} value={text} autoFocus aria-label={title}
                placeholder={tr('bulk.textHint')} onChange={(e) => setText(e.target.value)}
                onKeyDown={(e) => { if (e.key === 'Enter' && (e.metaKey || e.ctrlKey) && !e.nativeEvent.isComposing) { e.preventDefault(); void go() } }} />
            )}
            {kind === 'archive' && (
              <>
                <p className="life__q">{tr('life.whatShouldBeKept')}</p>
                <div className="life__keep">
                  {KEEP.map((k) => (
                    <label key={k.id} className={`keep${keep === k.id ? ' keep--on' : ''}`}>
                      <input type="radio" name="bulk-keep" checked={keep === k.id} onChange={() => setKeep(k.id)} />
                      <b>{k.label}</b>
                      <span>{k.hint}</span>
                    </label>
                  ))}
                </div>
                <p className="life__note">{tr('life.savedAsOneMarkdown')}</p>
              </>
            )}
            {kind === 'end' && <p className="life__q">{tr('life.closesTheAgentAnd')}</p>}
            {kind === 'trash' && (
              <>
                <p className="life__q">{tr('life.movesItToThe')}</p>
                {plan.go.some((t) => t.agent === 'claude') && (
                  <label className="life__check"><input type="checkbox" checked={drop} onChange={(e) => setDrop(e.target.checked)} />{tr('life.after7DaysAlso')}</label>
                )}
              </>
            )}
            {/* 빠지는 세션(DESIGN): 셸은 「셸에도 보내기」로 넣을 수 있다. 켜면 받는 셸 이름을 모두 보이고 글을 명령 경고로 */}
            <div className="bulk__skips" aria-live="polite">
              {owed > 0 && <p className="life__warn" role="note"><TriangleAlert size={14} aria-hidden />{tr('bulk.owedWarn', { n: owed })}</p>}
              {kind === 'send' && (plan.skip.shell.length > 0 || shellOn) && (
                <>
                  <p className="bulk__skip">{shellOn ? tr('bulk.shellRuns') : tr('bulk.shellSkip', { n: plan.skip.shell.length })}</p>
                  <label className="life__check bulk__switch"><input type="checkbox" role="switch" checked={shellOn} onChange={(e) => setShellOn(e.target.checked)} />{tr('bulk.shellToo')}</label>
                  {shellOn && <p className="bulk__skip">{shells.map(nameOf).join(', ')}</p>}
                </>
              )}
              {skipLine('decide', 'bulk.decideSkip')}
              {skipLine('done', kind === 'end' ? 'bulk.doneSkipEnd' : 'bulk.doneSkip')}
              {skipLine('gate', 'bulk.gateSkip')}
              {skipLine('via', 'bulk.viaSkip')}
              {skipLine('cant', 'bulk.cantSkip')}
            </div>
            <div className="life__go">
              <button type="button" className="btn btn--ghost btn--sm" disabled={!!busy} onClick={onClose}>{tr('life.cancel')}</button>
              <button type="button" className={`btn btn--sm ${kind === 'trash' || kind === 'end' ? 'btn--danger' : 'btn--primary'}`} disabled={!ready} onClick={() => void go()}>
                {busy ? <span className="num">{busy.n} / {busy.of}</span> : goLabel}
              </button>
            </div>
          </>
        )}
      </div>
    </div>
  )
}
