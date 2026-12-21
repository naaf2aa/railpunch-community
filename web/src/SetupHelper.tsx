// 첫 실행 설치 도우미 카드(1.2.0, DESIGN 「첫 실행 설치 도우미」). Mac 화면에만, 막을 덮지 않는 오른쪽 아래 카드.
// - 판정은 setupHelp.ts(순수). 상태는 GET /api/system tools를 읽기만 한다(평소 30초, 설치하는 동안 5초).
// - 설치하기: git → 고른 에이전트 차례로 하나씩 POST /api/setup/install {install}(키만). 받은 셸 세션으로 옮긴다.
// - 「다시 묻지 않기」는 서버 설정(/api/system/prefs setupAsk), 옛 서버면 이 기기 localStorage. 「나중에」는 이번 실행만(sessionStorage).
import { useEffect, useRef, useState } from 'react'
import { CheckCircle2, GitBranch, Loader2, X } from 'lucide-react'
import { api, ApiError, RTC } from './live'
import { t as tr } from './i18n/core'
import { AGENTS, TOOL_NAME, autoShow, installFail, needOf, nextKey, onOpenSetupHelp, queueOf, rowState, type Need, type Pick, type RowState, type Run, type ToolKey, type Tools } from './setupHelp.ts'

const NEVER = 'rp.setupNever'
const LATER = 'rp.setupLater'
const SLOW = 30_000
const FAST = 5_000

export function SetupHelper({ liveToken, blocked, onStart, onOpenSession, onOpen }: {
  liveToken: string | null
  /** 카드가 떠 있는지 알림(⌥Space 처음 안내 카드는 이 카드가 떠 있는 동안 띄우지 않는다, DESIGN ui34) */
  onOpen?: (on: boolean) => void
  /** 둘러보기·첫 실행 안내·요청 창이 떠 있으면 저절로 띄우지 않는다 */
  blocked: boolean
  /** [시작하기]: 카드를 닫고 요청 창을 연다 */
  onStart: () => void
  /** 설치 셸 세션 화면으로 */
  onOpenSession: (id: string) => void
}) {
  const mac = !!liveToken && liveToken !== RTC
  const [tools, setTools] = useState<Tools | null>(null)
  const [never, setNever] = useState(() => { try { return localStorage.getItem(NEVER) === '1' } catch { return false } })
  const [later, setLater] = useState(() => { try { return sessionStorage.getItem(LATER) === '1' } catch { return false } })
  const [shown, setShown] = useState<'auto' | 'manual' | null>(null)
  const [need, setNeed] = useState<Need | null>(null) // 연 때의 모양(설치가 끝나도 줄을 그대로 보이게)
  const [pick, setPick] = useState<Pick>('both')
  const [neverBox, setNeverBox] = useState(false)
  const [queue, setQueue] = useState<ToolKey[] | null>(null)
  const [runs, setRuns] = useState<Partial<Record<ToolKey, Run>>>({})
  const [lastId, setLastId] = useState<string | null>(null)
  const [err, setErr] = useState('')
  const [now, setNow] = useState(() => Date.now())
  const sending = useRef(false)
  const head = useRef<HTMLHeadingElement>(null)

  // 서버 설정의 「다시 묻지 않기」(없는 옛 서버면 localStorage 값 그대로)
  useEffect(() => {
    if (!mac) return
    let stop = false
    api.systemPrefs(liveToken!).then((p) => { if (!stop && p.setupAsk) setNever(!!p.setupAsk.never) }, () => {})
    return () => { stop = true }
  }, [mac, liveToken])

  // tools 읽기: 설치하는 동안(보낸 줄이 아직 안 끝남)은 5초, 평소 30초. 처음 몇 초는 tools가 없을 수 있다(다음에 생김)
  const busy = !!queue && queue.some((k) => rowState(k, tools, runs[k], now) === 'busy')
  useEffect(() => {
    if (!mac) { setTools(null); return }
    let stop = false
    const load = () => api.system(liveToken!).then((s) => { if (!stop) { setTools(s.tools ?? null); setNow(Date.now()) } }, () => {})
    void load()
    const iv = window.setInterval(() => { if (document.visibilityState === 'visible') void load() }, busy ? FAST : SLOW)
    return () => { stop = true; window.clearInterval(iv) }
  }, [mac, liveToken, busy])

  // 손으로 열기(둘러보기·첫 실행 안내·Mac 상태): 「다시 묻지 않기」와 상관없이 늘 열린다
  useEffect(() => onOpenSetupHelp(() => setShown('manual')), [])
  const cur = needOf(tools)
  // 저절로: 이번 실행에 한 번만
  const autoDone = useRef(false)
  useEffect(() => {
    if (autoDone.current || shown) return
    if (autoShow({ phone: !mac, need: cur, never, later, busy: blocked })) { autoDone.current = true; setShown('auto') }
  }, [mac, cur?.kind, never, later, blocked, shown]) // eslint-disable-line react-hooks/exhaustive-deps
  // 열 때의 모양을 잡아 둔다(설치하는 중에는 바꾸지 않는다)
  useEffect(() => {
    if (!shown) return
    if (!queue && cur) setNeed(cur)
  }, [shown, cur?.kind, cur?.git, cur?.missing.join()]) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (shown === 'manual') head.current?.focus() }, [shown])

  // 줄 상태와 셸이 열린 것을 본 기록(installing이 한 번 보이면 seen)
  const states: Record<string, RowState> = {}
  for (const k of queue ?? []) states[k] = rowState(k, tools, runs[k], now)
  useEffect(() => {
    if (!queue) return
    let changed = false
    const next = { ...runs }
    for (const k of queue) { const r = next[k]; if (r && !r.seen && tools?.[k]?.installing) { next[k] = { ...r, seen: true }; changed = true } }
    if (changed) setRuns(next)
  }, [tools]) // eslint-disable-line react-hooks/exhaustive-deps

  // 차례가 된 줄을 보낸다
  const k = queue ? nextKey(queue, states, runs) : null
  useEffect(() => {
    if (!k || !liveToken || sending.current) return
    sending.current = true
    setErr('')
    api.setupInstall(liveToken, k).then(
      (r) => { setRuns((x) => ({ ...x, [k]: { at: Date.now(), seen: false } })); setLastId(r.id); onOpenSession(r.id) },
      (e) => { setRuns((x) => ({ ...x, [k]: { at: 0, seen: true } })); setErr(tr(installFail(e instanceof ApiError ? e.data : undefined))) },
    ).finally(() => { sending.current = false; setNow(Date.now()) })
  }, [k, liveToken]) // eslint-disable-line react-hooks/exhaustive-deps

  const open = !!(mac && shown && need)
  useEffect(() => { onOpen?.(open) }, [open]) // eslint-disable-line react-hooks/exhaustive-deps
  if (!open) return null

  const close = () => {
    setShown(null); setQueue(null); setRuns({}); setErr('')
    if (neverBox) {
      setNever(true)
      try { localStorage.setItem(NEVER, '1') } catch { /* 무시 */ }
      api.systemPrefs(liveToken!, { setupAsk: { never: true } }).catch(() => {})
    } else {
      setLater(true)
      try { sessionStorage.setItem(LATER, '1') } catch { /* 무시 */ }
    }
  }
  const start = () => setQueue(queueOf(need, pick))
  const retry = (key: ToolKey) => setRuns((x) => { const n = { ...x }; delete n[key]; return n })
  const running = !!queue
  const done = running && queue.every((q) => states[q] === 'ready' || states[q] === 'fail')
  const allReady = running && queue.every((q) => states[q] === 'ready')
  const agentReady = AGENTS.some((a) => tools?.[a]?.found) // [시작하기]는 일을 맡길 에이전트가 하나라도 있을 때(git만으로는 안 됨)

  // 설치를 시작하면 물음 대신 지금 상태를 제목으로(검토: 답할 단추가 없는데 물음이 남으면 헷갈림)
  const title = allReady ? tr('setupHelp.doneTitle')
    : done ? tr('setupHelp.partTitle')
    : running ? tr('setupHelp.busyTitle')
    : need.kind === 'none' ? tr('setupHelp.titleNone')
    : need.kind === 'one' ? tr('setupHelp.titleOne', { name: TOOL_NAME[need.missing[0]] })
    : tr('setupHelp.gitTitle')

  return (
    <section className="shelp" role="region" aria-label={tr('setupHelp.region')}>
      <div className="shelp__head">
        <h2 className="shelp__title" ref={head} tabIndex={-1}>{title}</h2>
        <button type="button" className="btn btn--ghost btn--icon shelp__x" onClick={close} aria-label={tr('setupHelp.later')}><X size={14} aria-hidden /></button>
      </div>

      {!running && need.git && need.kind !== 'git' && (
        <div className="shelp__git">
          <p className="shelp__gitTitle"><GitBranch size={14} aria-hidden /> {tr('setupHelp.gitTitle')}</p>
          <p className="shelp__gitBody">{tr('setupHelp.gitBody')}</p>
        </div>
      )}
      {!running && need.kind === 'git' && <p className="shelp__desc">{tr('setupHelp.gitBody')}</p>}

      {!running && need.kind === 'none' && (
        <>
          <p className="shelp__desc">{tr('setupHelp.descNone')}</p>
          <div className="shelp__picks" role="radiogroup" aria-label={tr('setupHelp.titleNone')}>
            {(['both', ...AGENTS] as Pick[]).map((p) => (
              <button key={p} type="button" role="radio" aria-checked={pick === p} className={`shelp__pick${pick === p ? ' shelp__pick--on' : ''}`} onClick={() => setPick(p)}>
                {p === 'both' ? tr('setupHelp.pickBoth') : tr('setupHelp.pickOnly', { name: TOOL_NAME[p] })}
              </button>
            ))}
          </div>
        </>
      )}
      {!running && need.kind === 'one' && (
        <>
          {need.have.map((h) => <p key={h} className="shelp__have"><CheckCircle2 size={14} className="shelp__ok" aria-hidden /> {tr('setupHelp.haveReady', { name: TOOL_NAME[h] })}</p>)}
          <p className="shelp__desc">{tr('setupHelp.reason')}</p>
        </>
      )}

      {running && (
        <ul className="shelp__rows" aria-live="polite">
          {queue.map((q) => {
            const s = states[q]
            const cmd = tools?.[q]?.cmd
            return (
              <li key={q} className="shelp__row">
                <div className="shelp__rowTop">
                  <span className="shelp__name">{TOOL_NAME[q]}</span>
                  <span className={`shelp__st shelp__st--${s}`}>
                    {s === 'busy' && <Loader2 size={14} className="spin" aria-hidden />}
                    {s === 'ready' && <CheckCircle2 size={14} className="shelp__ok" aria-hidden />}
                    {tr(`setupHelp.st_${s}`)}
                  </span>
                </div>
                {cmd && s !== 'wait' && <code className="shelp__cmd" title={cmd}>{cmd}</code>}
                {s === 'fail' && (
                  <div className="shelp__fail">
                    <p>{tr('setupHelp.failHint')}</p>
                    <button type="button" className="btn btn--ghost btn--sm" onClick={() => retry(q)}>{tr('setupHelp.retry')}</button>
                  </div>
                )}
              </li>
            )
          })}
        </ul>
      )}
      {err && <p className="life__err" role="alert">{err}</p>}
      {running && lastId && !allReady && <button type="button" className="shelp__link" onClick={() => onOpenSession(lastId)}>{tr('setupHelp.viewShell')}</button>}

      {!allReady && <p className="shelp__pw">{tr('setupHelp.password')}</p>}

      <div className="shelp__btns">
        {!running && need.kind === 'one' && (
          <label className="shelp__never"><input type="checkbox" checked={neverBox} onChange={(e) => setNeverBox(e.target.checked)} /> {tr('setupHelp.never')}</label>
        )}
        {!running && <button type="button" className="btn btn--ghost btn--sm" onClick={close}>{tr('setupHelp.later')}</button>}
        {!running && <button type="button" className="btn btn--primary btn--sm" onClick={start}>{tr('setupHelp.install')}</button>}
        {running && done && <button type="button" className="btn btn--primary btn--sm" disabled={!agentReady} onClick={() => { close(); onStart() }}>{tr('setupHelp.start')}</button>}
      </div>
    </section>
  )
}
