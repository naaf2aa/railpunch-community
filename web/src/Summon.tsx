// ⌥Space 부르기 창 안 화면(#/summon, UI 개편 ⑤ 1차). 줄 차례: 입력 → 미리보기 → 확인할 것 → 진행 → 바닥(DESIGN 「Mac: ⌥Space 부르기 창」).
// 창 틀·초점·Touch ID·닫기 움직임은 메뉴바 앱이 맡는다. 앱과 주고받는 말은 summonRules.ts 맨 아래.
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { ChevronDown, CircleAlert } from 'lucide-react'
import { Chajang } from './Chajang'
import { StatusIcon } from './StatusIcon'
import { RpIcon } from './RpIcon'
import { api, call, ApiError } from './live'
import { postApp, openSessionWindow } from './appBridge'
import { syncTheme, themePref, resolvedTheme } from './theme'
import { EASY_ENABLED } from './features'
import { SUMMON_TIP_SEEN } from './summonTipRules'
import { t as tr, type Key } from './i18n/core'
import { permSummary } from './permCard'
import { taskName } from './agentBadge'
import { useProjects } from './useProjects'
import type { Ticket } from './model'
import { batchItems, batchMeta, type EasyBatchItem } from './easyRules'
import {
  PREVIEW_IDLE_MS, SUMMON_MODE_KEY, summonModeOf, cmdEnterAllows, errKey, exampleLines, type Example, keyAct, previewParts, progressLine, rowAct, selAfterAnswer, visibleRows,
  type PreviewOut, type ReviewKind, type SummonMode, type SummonRow,
} from './summonRules'

/** GET /api/easy/today 한 줄(E1′·E2) */
interface EasyReview { kind: ReviewKind; ticket: string; sessionId?: string; title: string; text?: string; reqId?: string; askId?: string; manual?: boolean; decision?: { items?: EasyBatchItem[] } }
interface EasyCard { ticket: string; project?: string; agent: string; title: string; state: string; code?: string; line?: { agent?: string; text: string }; status?: { lines?: { agent?: string; text: string }[] } }
export interface EasyToday { review: EasyReview[]; working: EasyCard[]; queued: EasyCard[]; /** 지금 비서 대화가 있음(서버 검토, 없으면 「새 대화로」. 칸이 없으면 이어서로 봄) */ chat?: boolean }

const sid = (t: Ticket) => t.liveId ?? t.id
/** 서버가 거절한 까닭 한 줄: 자주 나오는 code는 웹 문구(7개 언어), 모르는 code는 서버 글 */
const errLine = (e: ApiError) => { const k = errKey(e.status, e.reason); return k === 'badText' ? tr('peerSend.err_tooLong') : k ? tr(`summon.err.${k}` as Key) : e.message } // 4000자 한도는 있는 문장을 다시 씀
const AGENT = (a?: string) => (a === 'codex' ? 'Codex' : a === 'claude' ? 'Claude' : '')

/** 세션의 질문 한 줄: 권한은 ③ 한 줄 요약, 없으면 서버 글 */
function needLine(t: Ticket | undefined, raw = ''): string {
  const need = t?.need
  if (!need) return raw
  const sum = need.kind === 'permission' ? permSummary(need.perm) : null
  return sum ? tr(`perm.sum.${sum.key}` as Key, sum.vars) : need.question || raw
}

export function rowsFromTickets(tickets: Ticket[]): SummonRow[] {
  return tickets.filter((t) => t.status === 'needs' && (t.need || t.ask)).map((t) => {
    const k = (t.need?.kind ?? 'ask') as string
    const kind: ReviewKind = k === 'decide' ? 'gate' : k === 'permission' || k === 'question' || k === 'trust' || k === 'hooks' ? k : 'ask'
    return { key: t.id, sessionId: sid(t), kind, text: t.need ? needLine(t) : t.ask?.question ?? '', task: taskName(t), reqId: t.need?.reqId, askId: t.ask?.id }
  })
}

export function rowsFromToday(today: EasyToday, tickets: Ticket[]): SummonRow[] {
  return today.review.map((r) => {
    const id = r.sessionId || r.ticket
    const t = tickets.find((x) => sid(x) === id || x.id === r.ticket)
    const batch = r.kind === 'decide' ? batchItems(r.decision) : null
    const projectOf = (tk: string) => [...today.working, ...today.queued].find((c) => c.ticket === tk)?.project ?? tickets.find((x) => x.id === tk || sid(x) === tk)?.projectId ?? undefined
    const meta = batch ? batchMeta(batch, projectOf, (n) => tr('easy.batch.tasksN', { n })) : undefined
    return { key: `${r.kind}:${id}:${r.reqId ?? r.askId ?? ''}`, sessionId: id, kind: r.kind, text: needLine(t, r.text ?? ''), task: r.title, reqId: r.reqId, askId: r.askId, manual: r.manual, meta }
  })
}

function cardSay(c: EasyCard): string {
  const ln = c.status?.lines?.[0] ?? c.line
  if (ln?.text) return ln.agent ? `${AGENT(ln.agent)} ${ln.text}` : ln.text
  const a = AGENT(c.agent)
  return c.code === 'waiting' ? tr('summon.cardWaiting', { agent: a }) : tr('summon.cardWorking', { agent: a })
}

/** 예시 모드(서버 없음): 세션 목록으로 이지 today 꼴을 흉내(시험·캡처용) */
export function sampleToday(tickets: Ticket[], batch = false): EasyToday {
  const rows: EasyReview[] = rowsFromTickets(tickets).map((r) => ({ kind: r.kind, ticket: r.key, sessionId: r.sessionId, title: r.task, text: r.text, reqId: r.reqId, askId: r.askId }))
  // 묶음 결정 예시(#batch=1): 확인할 것 맨 앞에 「일 3개」 한 줄
  if (batch) rows.unshift({ kind: 'decide', ticket: 'A-1', sessionId: 'A-1', title: tr('easy.name'), text: tr('easy.demo.decideQ'), askId: 'd1', decision: { items: [{ ticket: 'R-12' }, { ticket: 'R-11' }, { ticket: 'R-13' }] } })
  return {
    review: rows,
    working: tickets.filter((t) => t.status === 'running').map((t) => ({ ticket: t.id, agent: t.agent, title: taskName(t), state: 'working', code: 'working' })),
    queued: [],
  }
}
export const SAMPLE_PREVIEW: PreviewOut = { project: 'demo-site', projectName: 'demo-site', agent: 'claude', reviewer: 'codex', mac: null }

export interface SummonProps {
  mode: SummonMode
  tickets: Ticket[]
  liveToken: string | null
  /** 서버에 닿음(아니면 확인할 것·진행 줄을 숨기고 실패 줄) */
  reachable: boolean
  /** 일반 모드 ↵: 지금 「알아서」 새 요청 길(App onSubmit). 프로젝트·에이전트는 ⇥ 칩에서 고른 값 */
  onRequest: (text: string, projectId: string | 'auto', agent: 'auto' | 'claude' | 'codex') => void
  /** 일반 모드 허용·거절: App answerAll(지금 목록 단추와 같은 길) */
  onAnswer: (t: Ticket, option: string) => void
  /** 예시 모드(서버 없음): 시험·캡처용 가짜 응답 */
  sample?: { preview?: PreviewOut; today?: EasyToday; failSend?: boolean; examples?: Example[] }
}

export function Summon({ mode, tickets, liveToken, reachable, onRequest, onAnswer, sample }: SummonProps) {
  // 창 안 이지·일반(DESIGN-sm2b): 이 창의 꼴·받는 곳만 바꾸고 앱 모드는 그대로. 기억한 값이 없으면 앱 모드를 따른다
  const [saved, setSaved] = useState<string | null>(() => { try { return localStorage.getItem(SUMMON_MODE_KEY) } catch { return null } })
  const sm = summonModeOf(saved, mode, EASY_ENABLED)
  const easy = sm === 'easy'
  const switchMode = (to: SummonMode) => { setSaved(to); try { localStorage.setItem(SUMMON_MODE_KEY, to) } catch { /* 사생활 모드 */ } setChips(false); setPreview(null); inputRef.current?.focus() }
  const [text, setText] = useState('')
  const [sel, setSel] = useState(-1)
  const [chips, setChips] = useState(false)
  const [pick, setPick] = useState<{ project: string | 'auto'; agent: 'auto' | 'claude' | 'codex' }>({ project: 'auto', agent: 'auto' })
  const [preview, setPreview] = useState<PreviewOut | null>(null)
  const [liveToday, setToday] = useState<EasyToday | null>(null)
  const today = sample ? sample.today ?? null : liveToday // 예시 모드는 세션 목록이 늦게 와도 따라가게 늘 새로
  const [failed, setFailed] = useState<false | true | string>(false) // true = 닿지 않음, 글 = 서버가 거절한 까닭(409·429·403 등)
  const [gone, setGone] = useState<Set<string>>(() => new Set()) // 답한 줄(다음 읽기 전까지 숨김)
  const [said, setSaid] = useState('')
  const [liveExamples, setExamples] = useState<Example[] | null>(null)
  // 예시(E3): 이지 모드에서 창을 열 때 한 번. 실패·빈 목록이면 고정 문장
  useEffect(() => {
    if (!easy || !liveToken || sample) return
    call<{ examples?: Example[] }>(liveToken, '/api/easy/examples').then((d) => setExamples(d.examples ?? []), () => setExamples([]))
  }, [easy, liveToken, sample]) // VoiceOver 고름 안내
  const inputRef = useRef<HTMLTextAreaElement>(null)
  const rootRef = useRef<HTMLDivElement>(null)
  const projects = useProjects()

  useEffect(() => { document.documentElement.classList.add('summon-page'); return () => document.documentElement.classList.remove('summon-page') }, [])
  // 이지 모드 확인할 것·진행: GET /api/easy/today(창이 보일 때와 5초마다)
  const loadToday = useCallback(() => {
    if (!easy || !liveToken || sample) return
    call<EasyToday>(liveToken, '/api/easy/today').then((d) => { setToday(d); setGone(new Set()) }, () => {})
  }, [easy, liveToken, sample])
  useEffect(() => { loadToday(); const h = window.setInterval(loadToday, 5000); return () => clearInterval(h) }, [loadToday])

  // 앱이 패널을 보일 때: 초점은 입력칸, 고름 풀기, 새로 읽기. 입력 글은 남긴다(보내면 비움)
  // ⌥Space 처음 안내 끝냄(DESIGN ui34): 패널이 처음 보일 때(앱이 켤 때 숨긴 채 미리 읽으므로 열릴 때가 아니라 shown 때) 서버 prefs에 적는다.
  // 칸을 모르는 옛 서버면 적지 않는다. 적었으면(또는 이미 끝났으면) 이 Mac 표시를 남겨 전용 창의 카드가 storage 이벤트로 닫힌다
  const tipMarked = useRef(false)
  const markTip = useCallback(() => {
    if (tipMarked.current || !liveToken || sample) return
    try { if (localStorage.getItem(SUMMON_TIP_SEEN)) { tipMarked.current = true; return } } catch { /* 무시 */ }
    tipMarked.current = true
    const seen = () => { try { localStorage.setItem(SUMMON_TIP_SEEN, '1') } catch { /* 무시 */ } }
    api.systemPrefs(liveToken).then((p) => {
      if (!p.summonTip) return
      if (p.summonTip.done) { seen(); return }
      return api.systemPrefs(liveToken, { summonTip: { done: true } }).then(seen)
    }).catch(() => { tipMarked.current = false }) // 실패하면 다음 shown에 다시
  }, [liveToken, sample])
  // 앱 창 틀(테두리·바탕, Summon.swift SummonFrameView)도 웹 테마를 따르게 알린다: 「시스템」이면 system(앱은 시스템을 따름), 아니면 light·dark
  const tell = useCallback(() => { const p = themePref(); postApp({ type: 'summonTheme', theme: p === 'system' ? 'system' : resolvedTheme() }) }, [])
  // 보일 때마다 테마를 맞춘다: 앱이 켜질 때 미리 불러 둔 화면이라 전용 창에서 바꾼 테마를 놓칠 수 있다(A15, 12/13)
  // tell을 먼저: 패널 모양이 밝게·어둡게로 고정돼 있으면 matchMedia도 그 값이라 「시스템」으로 돌아온 걸 syncTheme만으로는 못 알아챈다.
  // system을 보내면 앱이 모양을 풀고(nil) → matchMedia change → again → syncTheme으로 맞춰진다(감사 ①)
  const shown = useCallback(() => { tell(); syncTheme(); setSel(-1); setChips(false); loadToday(); inputRef.current?.focus(); markTip() }, [tell, loadToday, markTip])
  useEffect(() => {
    tell()
    window.addEventListener('rp-theme', tell)
    return () => window.removeEventListener('rp-theme', tell)
  }, [tell])
  useEffect(() => {
    const w = window as unknown as { rpSummon?: { shown: () => void } }
    w.rpSummon = { shown }
    inputRef.current?.focus()
    return () => { delete w.rpSummon }
  }, [shown])

  // 입력칸 높이: 6줄까지 늘고 그 뒤 안에서 스크롤
  useLayoutEffect(() => {
    const el = inputRef.current
    if (!el) return
    el.style.height = 'auto'
    const line = parseFloat(getComputedStyle(el).lineHeight) || 26
    el.style.height = `${Math.min(el.scrollHeight, line * 6)}px`
  }, [text])

  // 보이는 높이를 앱에 알림(앱이 화면 높이 60%에서 자르고, 넘으면 확인할 것 칸이 스크롤)
  useEffect(() => {
    const el = rootRef.current
    if (!el || typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(() => postApp({ type: 'summonSize', height: Math.ceil(el.getBoundingClientRect().height) }))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  // 미리보기(E3): 치다가 400ms 멈추면. 실패하면 줄 없이 ↵가 그대로 보낸다
  useEffect(() => {
    setPreview(null)
    const q = text.trim()
    if (!q || chips) return
    if (sample) { if (sample.preview) { const h = window.setTimeout(() => setPreview(sample.preview!), PREVIEW_IDLE_MS); return () => clearTimeout(h) } return }
    if (!liveToken) return
    let live = true
    const h = window.setTimeout(() => {
      call<PreviewOut>(liveToken, '/api/dispatch/preview', { method: 'POST', body: JSON.stringify({ text: q }) }).then((p) => { if (live) setPreview(p) }, () => {})
    }, PREVIEW_IDLE_MS)
    return () => { live = false; clearTimeout(h) }
  }, [text, chips, liveToken, sample])

  const rows = useMemo(() => {
    const all = easy ? (today ? rowsFromToday(today, tickets) : []) : rowsFromTickets(tickets)
    return all.filter((r) => !gone.has(r.key))
  }, [easy, today, tickets, gone])
  const { shown: shownRows, more } = visibleRows(rows)
  useEffect(() => { if (sel >= shownRows.length) setSel(-1) }, [sel, shownRows.length])

  const close = () => { postApp({ type: 'summonClose' }) }

  const send = async () => {
    const q = text.trim()
    if (!q) return
    setFailed(false)
    if (easy) {
      try {
        if (sample) { if (sample.failSend) throw new Error('sample'); } else if (liveToken) await call(liveToken, '/api/easy/message', { method: 'POST', body: JSON.stringify({ text: q }) })
        else throw new Error('offline')
      } catch (e) { setFailed(e instanceof ApiError ? errLine(e) : true); return }
    } else {
      if (!reachable || sample?.failSend) { setFailed(true); return }
      onRequest(q, pick.project, pick.agent)
    }
    setText(''); setChips(false); setPick({ project: 'auto', agent: 'auto' })
    postApp({ type: 'summonSent', mode })
  }

  const answer = async (r: SummonRow, allow: boolean) => {
    setGone((g) => new Set(g).add(r.key))
    setSel(selAfterAnswer())
    inputRef.current?.focus()
    const t = tickets.find((x) => sid(x) === r.sessionId)
    if (!easy && t) { onAnswer(t, allow ? 'allow' : 'deny'); return }
    if (sample || !liveToken) return
    try { await api.answer(liveToken, r.sessionId, allow ? 'allow' : 'deny', 0, r.reqId ?? '') } catch (e) {
      setGone((g) => { const n = new Set(g); n.delete(r.key); return n })
      setFailed(e instanceof ApiError ? errLine(e) : true)
    }
  }
  const openRow = (r: SummonRow) => {
    if (postApp({ type: 'summonOpen', id: r.sessionId, mode: sm })) return // 줄이 나온 창 모드의 화면으로(이지 줄 → ?ask=, 일반 줄 → 세션 창, 검토 nit)
    openSessionWindow(r.sessionId)
  }
  const decide = (r: SummonRow) => { if (!postApp({ type: 'summonDecide', id: r.sessionId })) openSessionWindow(r.sessionId) }
  const progress = () => { postApp({ type: 'summonProgress', mode }) }

  const choose = (n: number) => {
    setSel(n)
    if (n >= 0) { setSaid(tr('summon.selectedHint')); rootRef.current?.querySelector<HTMLElement>(`[data-row="${n}"]`)?.focus() }
    else { setSaid(''); inputRef.current?.focus() }
  }

  const onKey = (e: KeyboardEvent) => {
    // 줄 단추·예시 줄에 초점이 있을 때의 ↵·Space는 그 단추를 누른다(⌘↵·esc·⌘K 같은 창 키만 아래로)
    if (e.target !== inputRef.current && (e.key === 'Enter' || e.key === ' ') && !e.metaKey && !e.altKey) return
    const el = inputRef.current
    const caretAtEnd = !text || (!!el && el.selectionStart === el.selectionEnd && el.selectionStart === text.length)
    const a = keyAct({ key: e.key, shift: e.shiftKey, meta: e.metaKey, alt: e.altKey, composing: e.nativeEvent.isComposing, keyCode: e.keyCode }, { sel, rows: shownRows.length, chips, caretAtEnd, text, easy, canSwitch: EASY_ENABLED })
    if (a.do === 'pass') return
    e.preventDefault()
    if (a.do === 'send') void send()
    else if (a.do === 'select') choose(a.sel)
    else if (a.do === 'allow') { const r = shownRows[a.row]; if (r && cmdEnterAllows(r.kind, { easy, manual: r.manual, reqId: r.reqId })) void answer(r, true) }
    else if (a.do === 'chips') { setChips(a.open); if (!a.open) inputRef.current?.focus() } // 이지 모드 ⇥는 keyAct가 pass(고르기 없음, 12/12 개발총괄)
    else if (a.do === 'progress') progress()
    else if (a.do === 'switch') switchMode(easy ? 'normal' : 'easy')
    else if (a.do === 'close') close()
  }

  const parts = preview ? previewParts(preview, { start: tr('summon.previewStart'), review: tr('summon.previewReview') }, easy ? tr('summon.previewAutoEasy') : tr('summon.previewAutoNormal')) : null
  const working = easy ? (today?.working ?? []) : tickets.filter((t) => t.status === 'running' || t.status === 'dispatching')
  const names = easy ? (today?.working ?? []).map(cardSay) : (working as Ticket[]).map((t) => taskName(t))
  const progLine = progressLine(working.length, names, { working: (n) => tr('summon.workingN', { n }), more: (n) => tr('summon.moreN', { n }), sep: tr('summon.listSep') })
  const off = !reachable && !sample
  // 보낼 곳 칩: 고른 값 > 미리보기가 고른 값 > 「알아서」
  const destProject = pick.project !== 'auto' ? projects.find((p) => p.id === pick.project)?.name ?? tr('summon.auto') : preview?.projectName || tr('summon.auto')
  const destAgent = pick.agent !== 'auto' ? AGENT(pick.agent) : preview?.agent ? AGENT(preview.agent) : tr('summon.auto')
  const examples = exampleLines(sample ? sample.examples : liveExamples, { kind: (k, project) => tr(`easy.example.${k}` as Key, { project }), fixed: [tr('easy.example.fixed1'), tr('easy.example.fixed2'), tr('easy.example.fixed3')] })
  const showExamples = easy && !off && !text.trim() && rows.length === 0 && working.length === 0

  return (
    <div className={`summon${easy ? ' summon--easy' : ''}`} ref={rootRef} role="dialog" aria-label={tr('summon.windowName')} onKeyDown={onKey}>
      <div className="summon__row summon__input">
        {/* 입력 줄 왼쪽: 일반은 제품 아이콘 ticket 20, 이지는 차장 m 64(12/13 밤 DESIGN 7c93e38, 창을 열 때 동작 한 번) */}
        <span className="summon__lead" aria-hidden>
          {easy ? <Chajang face="base" plate="m" size={64} fallback={<RpIcon name="ticket" size={20} />} /> : <RpIcon name="ticket" size={20} />}
        </span>
        <textarea ref={inputRef} className="summon__text" rows={1} value={text} onChange={(e) => setText(e.target.value)}
          placeholder={easy ? tr('easy.handOff', { name: tr('easy.name') }) : tr('summon.newRequest')} aria-label={easy ? tr('easy.handOff', { name: tr('easy.name') }) : tr('summon.newRequest')} />
      </div>
      {/* 받는 곳·보낼 곳 줄(늘, DESIGN 7c93e38): 이지 「받는 곳 · 차장 · 지금 대화에 이어서」, 일반 「보낼 곳」 칩 셋 + ⇥ 바꾸기. 오른쪽 끝 창 안 전환 seg(DESIGN-sm2b) */}
      <div className={`summon__row summon__dest${easy ? ' summon__dest--easy' : ''}`}>
        {easy ? (
          <span className="summon__destText">{tr('summon.toLabel')} · <strong>{tr('easy.name')}</strong> · {today?.chat === false ? tr('summon.toNew') : tr('summon.toContinue')}</span>
        ) : (
          <>
            <span className="summon__lead summon__who">{tr('summon.sendTo')}</span>
            <span className="summon__destChips">
              <span className="summon__dchip summon__dchip--fixed">{tr('summon.newSession')}</span>
              <button type="button" className="summon__dchip" aria-expanded={chips} onClick={() => setChips((c) => !c)}>{destProject}<ChevronDown size={12} aria-hidden /></button>
              <button type="button" className="summon__dchip" aria-expanded={chips} onClick={() => setChips((c) => !c)}>{destAgent}<ChevronDown size={12} aria-hidden /></button>
            </span>
            <button type="button" className="summon__hint summon__progBtn" aria-pressed={chips} onClick={() => setChips((c) => !c)}><kbd>⇥</kbd> {tr('summon.change')}</button>
          </>
        )}
        {EASY_ENABLED && (
          <span className="seg seg--sm summon__seg" role="radiogroup" aria-label={tr('summon.modeName')}>
            {(['easy', 'normal'] as const).map((m) => <button key={m} type="button" role="radio" aria-checked={sm === m} className={`seg__opt${sm === m ? ' seg__opt--on' : ''}`} onClick={() => { if (sm !== m) switchMode(m) }}>{tr(m === 'easy' ? 'easy.modeEasy' : 'easy.modeStandard')}{m === 'easy' && <small className="cabinBeta">{tr('easy.beta')}</small>}</button>)}
          </span>
        )}
      </div>
      {(failed || off) && (
        <p className="summon__fail" role="alert"><CircleAlert size={14} aria-hidden /> {typeof failed === 'string' && !off ? failed : tr('summon.unreachable')}</p>
      )}
      <div className="summon__live" aria-live="polite">
        {chips ? (
          <div className="summon__row summon__chips">
            <span className="summon__lead summon__who">{easy ? tr('easy.name') : tr('summon.auto')}</span>
            <div className="summon__chipset" role="radiogroup" aria-label={tr('summon.where')}>
              {[{ id: 'auto', name: tr('summon.auto') }, ...projects.map((p) => ({ id: p.id, name: p.name }))].slice(0, 4).map((p) => (
                <button key={p.id} type="button" role="radio" aria-checked={pick.project === p.id} className={`chip${pick.project === p.id ? ' chip--on' : ''}`} onClick={() => setPick((x) => ({ ...x, project: p.id }))}>{p.name}</button>
              ))}
              <span className="summon__chipgap" aria-hidden />
              {(['auto', 'claude', 'codex'] as const).map((a) => (
                <button key={a} type="button" role="radio" aria-checked={pick.agent === a} className={`chip${pick.agent === a ? ' chip--on' : ''}`} onClick={() => setPick((x) => ({ ...x, agent: a }))}>{a === 'auto' ? tr('summon.auto') : AGENT(a)}</button>
              ))}
            </div>
          </div>
        ) : parts && text.trim() ? (
          <div className="summon__row summon__preview">
            <span className="summon__lead summon__who">{easy ? tr('easy.name') : tr('summon.auto')}</span>
            <span className="summon__say">{parts.map((p, i) => (p.strong ? <strong key={i}>{p.text}</strong> : <span key={i}>{p.text}</span>))}</span>
            <span className="summon__hint"><kbd>↵</kbd> {tr('summon.handOffKey')}</span>
          </div>
        ) : null}
      </div>
      {!off && shownRows.length > 0 && (
        <ul className="summon__asks" role="listbox" aria-label={easy ? tr('easy.toReview') : tr('ticket.needsYou')}>
          {shownRows.map((r, i) => {
            const act = rowAct(r.kind, { easy, manual: r.manual, reqId: r.reqId })
            const on = sel === i
            return (
              <li key={r.key} role="option" data-row={i} tabIndex={-1} className={`summon__row summon__ask${on ? ' summon__ask--on' : ''}`} aria-selected={on}
                aria-label={tr('summon.rowLabel', { q: r.meta ? `${r.text}, ${r.meta}` : r.text, task: r.task })} onClick={() => choose(i)}>
                <span className="summon__lead" aria-hidden><StatusIcon status="needs" size={20} /></span>
                <span className="summon__askHead">{i === 0 ? (easy ? tr('summon.toReviewN', { n: rows.length }) : tr('summon.needsYouN', { n: rows.length })) : ''}</span>
                <span className="summon__q" title={r.text}>{r.meta && <span className="summon__meta">{r.meta}</span>}{r.text}</span>
                <span className="summon__btns" onClick={(e) => e.stopPropagation()}>
                  {act === 'allowDeny' && <>
                    <button type="button" className="btn btn--primary btn--sm" onClick={() => void answer(r, true)}>{tr('live.allow')}{on && <kbd className="summon__kbd">⌘↵</kbd>}</button>
                    <button type="button" className="btn btn--sm" onClick={() => void answer(r, false)}>{tr('live.deny')}</button>
                  </>}
                  {act === 'answer' && <button type="button" className="btn btn--sm" onClick={() => openRow(r)}>{tr('summon.answer')}</button>}
                  {act === 'touchId' && <button type="button" className="btn btn--primary btn--sm" onClick={() => decide(r)}>{tr('summon.touchId')}</button>}
                </span>
              </li>
            )
          })}
          {more > 0 && <li className="summon__more" role="presentation">{tr('summon.moreN', { n: more })}</li>}
        </ul>
      )}
      {showExamples && (
        <ul className="summon__examples" aria-label={tr('easy.example.title')}>
          {examples.map((x) => (
            <li key={x}><button type="button" className="summon__row summon__example" onClick={() => { setText(x); inputRef.current?.focus() }}>
              <span className="summon__lead" aria-hidden />{x}
            </button></li>
          ))}
        </ul>
      )}
      {!off && progLine && (
        <div className="summon__row summon__prog">
          <span className="summon__lead" aria-hidden><StatusIcon status="running" size={20} /></span>
          <span className="summon__progText" title={progLine}>{progLine}</span>
          <button type="button" className="summon__hint summon__progBtn" onClick={progress}><kbd>⌘K</kbd> {tr('summon.viewProgress')}</button>
        </div>
      )}
      <div className="summon__foot">
        <button type="button" className="summon__key" onClick={close}><kbd>esc</kbd> {tr('summon.close')}</button>
        {/* ⇥ 「어디서 할지 바꾸기」는 위 「보낼 곳」 줄로, 모드 이름은 seg로 옮김. 이지 모드가 꺼진 판(1.4.0)에는 ⌘E 안내도 없음(DESIGN-sm2b) */}
        {EASY_ENABLED && <button type="button" className="summon__key summon__mode" onClick={() => switchMode(easy ? 'normal' : 'easy')}><kbd>⌘E</kbd> {tr('summon.modeSwitch')}</button>}
      </div>
      <span className="sr" aria-live="polite">{said}</span>
    </div>
  )
}
