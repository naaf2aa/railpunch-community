// 중대 결정 카드(DESIGN 「중대 결정 관문·휴대폰 입력 관문」, ⑦ Wait {kind:"decide", text, rules, reqId, note, exp?, tool?, sub?}).
// 권한 요청 줄 집안(paper·danger-line 8px). 머리 ShieldAlert + 「중대 결정」 + 규칙 이름 태그 + 남은 시간, 본문 도구 이름 + 명령 원문(말줄임 없음).
// Mac 화면은 [거부] · [Touch ID로 허용](12/11: 메뉴바에 Touch ID 창을 띄우라는 요청일 뿐, 허용은 메뉴바 Secure Enclave 서명만 — 서명 없는 허용 단추는 여전히 없다),
// 휴대폰은 [거부] · [본인 확인 뒤 허용](③ begin{kind:"decide", ref:<id>}, 유지 없음).
import { useCallback, useEffect, useRef, useState } from 'react'
import { ChevronDown, ChevronUp, GitFork, ShieldAlert } from 'lucide-react'
import { api, RTC } from '../live'
import { t as tr, type Key } from '../i18n/core'
import type { Need } from '../model'
import { GateSheet } from './GateSheet'
import { autoTouch, cmdSummary, decideParts, focusPlace, pathKeys, touchView, type FocusPlace } from './decideText.ts'
import { ruleName } from './ruleName.ts'
export { ruleName }
import './gate.css'

/** 목록·대시보드 한 줄(DESIGN): ShieldAlert + 규칙 이름(「, 」) + 「 · 」 + 명령 첫 줄 Mono. 툴팁은 서버 text 전부 */
export function DecideLine({ need, className = '' }: { need: Need; className?: string }) {
  const names = (need.rules ?? []).map((r) => ruleName(r.id))
  const first = decideParts(need).cmd.split('\n').find((l) => l.trim()) ?? ''
  return (
    <span className={`dline ${className}`} title={need.question}>
      <ShieldAlert size={12} aria-hidden className="dline__icon" />
      <span className="dline__rules">{names.length ? names.join(', ') : tr('gate.decideHead')}</span>
      {first && <> · <span className="dline__cmd mono">{first}</span></>}
    </span>
  )
}
/** 규칙 쉬운 설명(큰 카드). 모르는 id는 서버 한 줄 설명 없이 빈칸 */
const RULE_WHY = new Set(['del', 'force', 'push-main', 'deploy', 'db', 'secret-read', 'secret-out', 'mail', 'pay', 'sudo', 'gate', 'unparsed'])
const ruleWhy = (id: string) => (RULE_WHY.has(id) ? tr(`gate.ruleWhy.${id}` as Key) : '')
/** 지금 초점 자리(box: 이 카드). 이 세션 작업 칸 = 카드가 든 .work */
function placeOf(box: HTMLElement | null): FocusPlace {
  const a = document.activeElement as HTMLElement | null
  if (!a || a === document.body) return 'none'
  const here = box?.closest('.work') ?? null
  const inHere = !!here && here.contains(a)
  const w = a.closest('.work')
  const editable = a.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(a.tagName)
  return focusPlace(inHere, !!w && w !== here, editable)
}
const expAt = (v?: string | number) => (typeof v === 'number' ? v : v ? Date.parse(v) : NaN)
const mmss = (ms: number) => { const s = Math.max(0, Math.ceil(ms / 1000)); return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}` }
/** 서버가 ⟪U+XXXX⟫로 바꾼 보이지 않는 문자는 stamp-ink로 */
function Cmd({ text }: { text: string }) {
  const parts = text.split(/(⟪U\+[0-9A-F]{4,6}⟫)/)
  return <pre className="decide__cmd mono">{parts.map((p, i) => (i % 2 ? <span key={i} className="decide__inv">{p}</span> : p))}</pre>
}

/** big(12/11, Mac 화면만): 터미널 위에 겹치는 큰 카드. 사람이 판단할 것(세션·규칙과 쉬운 설명·작업 폴더·도구·명령 전체·허용할 방법)을 다 보이고(한 줄 요약은 접힌 줄에만),
 *  세션을 보는 중이면 Touch ID 창을 저절로 한 번 띄운다(autoTouch). [접기]·Esc는 접기만(허용·거부 아님) — 접힌 줄에는 [거부]·[펼치기]만 두어
 *  내용을 안 보고 허용하는 길을 만들지 않는다. 휴대폰(liveToken RTC)은 예전 카드 그대로.
 *  부르는 쪽은 key를 세션·결정마다 다르게 준다(새로 열면 새 마운트 = 「한 번 더」). */
export function DecideCard({ need, liveToken, sessionId, ticket, name, big = false }: { need: Need; liveToken: string; sessionId: string; ticket?: string; name?: string; big?: boolean }) {
  const [gate, setGate] = useState(false)
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState('')
  const [now, setNow] = useState(() => Date.now())
  const [sent, setSent] = useState<number | null>(null) // [Touch ID로 허용]을 누를 때 본 요청 번호(서버 Wait가 새 요청을 보일 때까지 기다림 표시)
  const phone = liveToken === RTC
  const id = need.reqId ?? ''
  const isBig = big && !phone
  const [folded, setFolded] = useState(false)
  const [auto, setAuto] = useState(false) // 이번 마운트에서 저절로 띄웠음(안내 글을 바꾸는 데만)
  const fired = useRef(false) // 이번 마운트에서 창 요청을 냈음(저절로든 단추든) — 「한 번만」
  const baseSeq = useRef(need.touch?.seq ?? 0) // 연 순간 본 요청 번호. 그 뒤 누가 새 요청을 냈으면 저절로 띄우지 않음
  const box = useRef<HTMLDivElement>(null)
  const exp = expAt(need.exp)
  useEffect(() => {
    if (!Number.isFinite(exp)) return
    const h = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(h)
  }, [exp])
  const deny = async () => {
    setBusy(true); setMsg('')
    try { await api.decideDeny(liveToken, id) } catch (e) { setMsg((e as Error).message) } finally { setBusy(false) }
  }
  // 보낸 뒤 15초가 지나도 서버 Wait가 안 바뀌면 다시 누를 수 있게(연결이 끊겼던 경우 등)
  useEffect(() => {
    if (sent === null) return
    const h = window.setTimeout(() => setSent(null), 15000)
    return () => window.clearTimeout(h)
  }, [sent])
  const touch = async () => {
    fired.current = true
    setSent(need.touch?.seq ?? 0); setMsg('')
    try { await api.decideTouch(liveToken, id) } catch (e) { setSent(null); setMsg((e as Error).message) }
  }
  // 저절로 띄우기(12/11): 지금 조건을 보고, 창이 보이게·초점이 올 때마다 다시 본다. 띄우는 것도 요청일 뿐(허용은 메뉴바 서명)
  const touchRef = useRef(touch)
  touchRef.current = touch
  const tryAuto = useCallback(() => {
    if (!id || !isBig) return
    const go = autoTouch({ phone, need, visible: document.visibilityState === 'visible', focused: document.hasFocus(), place: placeOf(box.current), fired: fired.current, baseSeq: baseSeq.current })
    if (!go) return
    setAuto(true)
    void touchRef.current()
  }, [id, isBig, phone, need])
  useEffect(() => {
    tryAuto()
    const on = () => tryAuto()
    document.addEventListener('visibilitychange', on)
    window.addEventListener('focus', on)
    document.addEventListener('focusin', on)
    return () => { document.removeEventListener('visibilitychange', on); window.removeEventListener('focus', on); document.removeEventListener('focusin', on) }
  }, [tryAuto])
  // 큰 카드가 뜰 때 바로 전 초점이 이 세션 작업 칸(터미널) 안이었을 때만 카드로 옮긴다(Esc가 카드를 접게, 검토).
  // 다른 세션·입력칸에 치던 중이면 그대로 둔다 — 그때 터미널 Esc는 예전처럼 도구 호출을 끊는다(안전한 쪽). 단추에는 주지 않는다(Enter로 허용되지 않게)
  useEffect(() => { if (isBig && placeOf(box.current) === 'here') box.current?.focus({ preventScroll: true }) }, [isBig])
  const onKey = (e: React.KeyboardEvent) => {
    if (!isBig || e.key !== 'Escape') return
    e.preventDefault(); e.stopPropagation()
    setFolded(true)
    box.current?.focus({ preventScroll: true })
  }
  const names = (need.rules ?? []).map((r) => ruleName(r.id))
  const head = names[0] ?? tr('gate.decideHead')
  const { tool, cmd } = decideParts(need)
  const tooLong = !!need.tooLong // ⑦: 명령이 너무 길어 허용할 수 없음 → 허용 단추를 숨긴다
  const left = Number.isFinite(exp) ? exp - now : NaN
  // Mac 화면 안내(12/11): 서버가 알려 준 허용 길로 고른다. 옛 서버(paths 없음)·Touch ID 키 있음은 예전 한 줄
  const paths = need.paths
  const macNote: Key = !paths || paths.mac === 'ok' ? 'gate.decideMacNote'
    : paths.mac === 'nobar' ? 'gate.decideMacNoBar' : paths.mac === 'pending' ? 'gate.decideMacPending' : 'gate.decideMacNone'
  const altNote: Key | null = !paths || paths.mac === 'ok' || tooLong ? null : paths.phone ? 'gate.decidePhoneAlt' : 'gate.decideNoPath'
  const tv = touchView(need, phone, sent)
  const AGAIN: Record<string, Key> = { cancel: 'gate.decideTouchCancel', fail: 'gate.decideTouchFail', timeout: 'gate.decideTouchTimeout' }
  // 안내 줄: 단추가 켜져 있으면(ok) 단추가 스스로 말하므로 예전 「허용은 메뉴바 Touch ID로」 줄은 두지 않는다. 기다림·다시 누르기는 그 상태 글
  // 너무 긴 명령은 위 「명령이 너무 길어 허용할 수 없습니다」 한 줄만(허용 안내와 어긋나지 않게)
  const goNote: string | null = phone || tooLong ? null
    : tv.s === 'wait' ? tr(auto && isBig ? 'gate.decideAutoNote' : 'gate.decideTouchWait')
    : tv.s === 'ready' ? (tv.again ? tr(AGAIN[tv.again]) : null)
    : tr(macNote) + (altNote ? ' ' + tr(altNote) : '')
  const denyBtn = <button type="button" className="btn btn--sm" disabled={busy || !id} onClick={() => void deny()}>{tr('gate.decideDeny')}</button>
  const touchBtn = tv.s !== 'hide' && (
    <button type="button" className="btn btn--sm btn--primary" disabled={busy || !id || tv.s !== 'ready'} aria-busy={tv.s === 'wait'}
      title={tv.s === 'off' ? tr(macNote) : undefined} onClick={() => void touch()}>{tr('gate.decideTouch')}</button>
  )
  const timer = Number.isFinite(left) && <span className="decide__left mono" aria-label={mmss(left)}>{mmss(left)}</span>
  if (isBig) {
    const summary = cmdSummary(cmd)
    const who = [ticket, name].filter(Boolean).join(' · ')
    return (
      <div ref={box} tabIndex={-1} className={`ask decide decide--big${folded ? ' decide--folded' : ''}`} role="region" aria-label={tr('gate.decideHead')} data-session={sessionId} onKeyDown={onKey}>
        <div className="decide__head">
          <ShieldAlert size={18} aria-hidden className="decide__icon" />
          <strong className="ask__kind decide__title">{tr('gate.decideHead')}</strong>
          {need.sub && <span className="tk__tag decide__sub" title={typeof need.sub === 'string' ? need.sub : undefined}><GitFork size={12} aria-hidden /> {tr('gate.decideSub')}</span>}
          {names.map((n, i) => <span key={i} className="tk__tag">{n}</span>)}
          {timer}
          <button type="button" className="btn btn--sm btn--ghost decide__fold" aria-expanded={!folded} onClick={() => setFolded((f) => !f)}>
            {folded ? <ChevronUp size={14} aria-hidden /> : <ChevronDown size={14} aria-hidden />} {tr(folded ? 'gate.decideUnfold' : 'gate.decideFold')}
          </button>
        </div>
        {folded ? (
          <div className="decide__go">
            <p className="decide__note decide__sum mono" title={cmd}>{who && <>{who} · </>}{summary}</p>
            {denyBtn}
          </div>
        ) : (<>
          <dl className="decide__facts">
            {who && <div><dt>{tr('gate.decideBigSession')}</dt><dd>{who}</dd></div>}
            <div><dt>{tr('gate.decideBigRules')}</dt><dd><ul className="decide__rules">{(need.rules ?? []).map((r, i) => (
              <li key={i}><strong>{ruleName(r.id)}</strong> — {ruleWhy(r.id)}</li>
            ))}</ul></dd></div>
            {need.cwd && <div><dt>{tr('gate.decideBigCwd')}</dt><dd className="mono decide__path">{need.cwd}</dd></div>}
            {tool && <div><dt>{tr('gate.decideBigTool')}</dt><dd className="decide__path">{tool}</dd></div>}
            <div className="decide__full"><dt>{tr('gate.decideBigCmd')}</dt><dd><Cmd text={cmd} /></dd></div>
            {pathKeys(paths).length > 0 && <div><dt>{tr('gate.decideBigPaths')}</dt><dd>{pathKeys(paths).map((k) => <span key={k} className="decide__pathline">{tr(k as Key)}</span>)}</dd></div>}
          </dl>
          {need.note && <p className="decide__note" title={need.note}>{need.note}</p>}
          {tooLong && <p className="decide__note">{tr('gate.decideTooLong')}</p>}
          {msg && <p className="life__err" role="alert">{msg}</p>}
          <div className="decide__go">
            <p className={`decide__note${altNote === 'gate.decideNoPath' && tv.s !== 'ready' && tv.s !== 'wait' ? ' decide__note--nopath' : ''}`} role="status" aria-live="polite">{goNote}</p>
            {denyBtn}
            {touchBtn}
          </div>
          <p className="decide__esc">{tr('gate.decideEscHint')}</p>
        </>)}
      </div>
    )
  }
  return (
    <div className="ask decide" role="group" aria-label={tr('gate.decideHead')} data-session={sessionId}>
      <div className="decide__head">
        <ShieldAlert size={16} aria-hidden className="decide__icon" />
        <strong className="ask__kind">{tr('gate.decideHead')}</strong>
        {need.sub && <span className="tk__tag decide__sub" title={typeof need.sub === 'string' ? need.sub : undefined}><GitFork size={12} aria-hidden /> {tr('gate.decideSub')}</span>}
        {names.map((n, i) => <span key={i} className="tk__tag">{n}</span>)}
        {timer}
      </div>
      {tool && <p className="decide__tool">{tool}</p>}
      <Cmd text={cmd} />
      {need.note && <p className="decide__note decide__note--clamp" title={need.note}>{need.note}</p>}
      {tooLong && <p className="decide__note">{tr('gate.decideTooLong')}</p>}
      {msg && <p className="life__err" role="alert">{msg}</p>}
      <div className="decide__go">
        {!phone && <p className={`decide__note${altNote === 'gate.decideNoPath' && tv.s !== 'ready' && tv.s !== 'wait' ? ' decide__note--nopath' : ''}`} role="status" aria-live="polite">{goNote}</p>}
        {denyBtn}
        {touchBtn}
        {phone && !tooLong && <button type="button" className="btn btn--sm btn--primary" disabled={busy || !id} onClick={() => setGate(true)}>{tr('gate.decideAllow')}</button>}
      </div>
      {gate && <GateSheet kind="decide" remoteId={id} title={ticket ? `${ticket} · ${tr('gate.decideHead')}` : undefined} name={`${tr('gate.decideHead')} · ${head}`} onClose={() => setGate(false)} onPassed={() => setGate(false)} />}
    </div>
  )
}

/** 카드가 사라진 자리에 4초 한 줄. 까닭은 서버 값(⑦ decideEnd.why)으로만 고른다(휴대폰 시계로 짐작하지 않는다, 검토) */
const END: Record<string, Key> = { denied: 'gate.decideDenied', expired: 'gate.decideTimedOut', elsewhere: 'gate.decideElsewhere', 'too-long': 'gate.decideTooLong' }
export function DecideEnd({ end }: { end?: { id?: string; why?: string } }) {
  const [text, setText] = useState('')
  const key = end?.why && END[end.why] ? `${end.id ?? ''}:${end.why}` : ''
  useEffect(() => {
    if (!key) return
    setText(tr(END[end!.why!]))
    const h = window.setTimeout(() => setText(''), 4000)
    return () => window.clearTimeout(h)
  }, [key]) // eslint-disable-line react-hooks/exhaustive-deps
  return text ? <p className="decide__end" role="status">{text}</p> : null
}
