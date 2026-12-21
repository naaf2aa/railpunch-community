import { useEffect, useRef, useState } from 'react'
import { api, ApiError, RTC, type PhoneGateOut } from './live'
import { getMe, lineOf, setGoneProjects, setProjects, TIER_PICKS, type Project, type Ticket, type TierPick } from './model'
import { ProjectDirs } from './ProjectDirs'
import { blockers, removeFail, shortList } from './projectRemove.ts'
import { tierName, tierTip } from './Ticket'
import { t } from './i18n/core'
import { TINTS, isTint } from './marks'
import './gate/gate.css'

// 서버(projects.go projectColors)와 같은 색들: 흰 글자가 잘 읽히고 서로 헷갈리지 않는다.
export const PROJECT_COLORS = ['#2c5d9e', '#b4560b', '#0f7480', '#6b4b8f', '#ad2f52', '#2f7a35', '#7c4a2a', '#4646a8', '#6b6a12']

/** 프로젝트 아이콘(노선 동그라미) 글자·색 바꾸기. 글자는 새로 만드는 티켓 번호 앞 글자도 된다. */
export function ProjectStyle({ project, liveToken, onClose, tickets = [], canRemove = false, onRemoved, onGoSession, onNotice, focus }: {
  project: Project; liveToken: string; onClose: () => void
  /** 토스트(허용한 폴더 지우기 등) */
  onNotice?: (msg: string) => void
  /** 토스트 「프로젝트 설정」을 누를 때마다 1씩 오르는 값: 바뀌면 「허용한 폴더」 칸으로(이미 열린 창에서 다시 눌러도) */
  focus?: number
  /** 목록에서 빼기(1.2.0): 끝나지 않은 세션을 보이려고 */
  tickets?: Ticket[]
  /** Mac 화면이고 기본 프로젝트가 아닐 때만 */
  canRemove?: boolean
  onRemoved?: (p: Project) => void
  onGoSession?: (id: string) => void
}) {
  const cur = lineOf(project.id)
  const dirsRef = useRef<HTMLDivElement | null>(null)
  useEffect(() => { if (focus) window.setTimeout(() => dirsRef.current?.scrollIntoView({ block: 'nearest' }), 0) }, [focus])
  const [letter, setLetter] = useState(project.letter)
  const [color, setColor] = useState(project.color || cur.color)
  const [boundary, setBoundary] = useState(!!project.boundary)
  // 휴대폰 입력에도 본인 확인(⑦): 따로 정하지 않았으면 자료 경계를 따른다. 휴대폰에서는 켜기만(끄기는 Mac 화면)
  const pgWas = project.phoneGate ?? !!project.boundary
  const [pgSet, setPgSet] = useState<boolean | null>(project.phoneGate ?? null)
  const phoneGate = pgSet ?? boundary
  const pgLocked = liveToken === RTC && pgWas
  // 끄기 신청(⑧ 202): 메뉴바 Touch ID·휴대폰 확인·10분 기다림 가운데 하나로 꺼진다. 꺼졌는지는 프로젝트 목록을 다시 읽어 본다
  const [pgReq, setPgReq] = useState<PhoneGateOut | null>(null)
  const [now, setNow] = useState(() => Date.now())
  // 창을 다시 열어도 「끄기 대기」가 보이게: Mac 화면은 대기 중인 신청 목록(⑦ GET /api/decide/requests)에서 이 프로젝트를 찾는다
  useEffect(() => {
    if (liveToken === RTC || !project.phoneGate) return
    let stop = false
    api.decideRequests(liveToken).then((l) => {
      const q = l.find((x) => x.ref === `phonegate-off:${project.id}`)
      if (!stop && q) setPgReq({ state: 'pending', ref: q.ref, until: q.until })
    }, () => {})
    return () => { stop = true }
  }, [liveToken, project.id, project.phoneGate])
  // 자료 경계를 켜서 함께 켜졌을 때 4초 한 줄(DESIGN)
  const [pgWith, setPgWith] = useState(false)
  useEffect(() => {
    if (!pgWith) return
    const h = window.setTimeout(() => setPgWith(false), 4000)
    return () => window.clearTimeout(h)
  }, [pgWith])
  useEffect(() => {
    if (!pgReq) return
    let stop = false
    const tick = async () => {
      setNow(Date.now())
      try {
        const ps = await api.projects(liveToken)
        if (stop) return
        if (ps.find((p) => p.id === project.id)?.phoneGate === false) { setProjects(ps); onClose(); return }
        // 다른 곳(휴대폰·메뉴바)에서 취소되면 대기를 지운다(검토 nit)
        if (liveToken !== RTC) { const l = await api.decideRequests(liveToken); if (!stop && !l.some((x) => x.ref === `phonegate-off:${project.id}`)) setPgReq(null) }
      } catch { /* 다음 차례에 다시 */ }
    }
    const h = window.setInterval(() => void tick(), 3000)
    return () => { stop = true; window.clearInterval(h) }
  }, [pgReq, liveToken, project.id, onClose])
  const pgUntil = pgReq?.until ? Date.parse(pgReq.until) : NaN
  const pgMin = pgUntil > Date.UTC(2000, 0, 1) ? Math.max(1, Math.ceil((pgUntil - now) / 60_000)) : 0
  const cancelReq = async () => {
    setBusy(true); setErr('')
    try { await api.phoneGateCancel(liveToken, project.id); setPgReq(null); setPgSet(null); setProjects(await api.projects(liveToken)) }
    catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  // 종이 색(1.2.0): 티켓 본문 바탕. 노선 색과 따로, 기본 「없음」
  const tintWas = isTint(project.tint) ? project.tint : ''
  const [tint, setTint] = useState<string>(tintWas)
  // 기본 공들이기(M1): 보통으로 저장된 옛 값은 「알아서」로 보인다(화면 칸은 셋, 기획 12/8)
  const was: TierPick = project.tier === 'fast' || project.tier === 'thorough' ? project.tier : 'auto'
  const [tier, setTier] = useState<TierPick>(was)
  // 1.1.0 서버(/api/models가 답함)일 때만 「기본 공들이기」 줄(옛 서버면 저장해도 쓰이지 않음)
  const [tierOn, setTierOn] = useState(false)
  useEffect(() => { let stop = false; api.models(liveToken).then(() => { if (!stop) setTierOn(true) }, () => {}); return () => { stop = true } }, [liveToken])
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  // 목록에서 빼기: 같은 창이 확인 화면으로 바뀐다. 서버가 409로 준 번호는 목록의 세션과 합친다(목록에서 끝나면 저절로 풀림)
  const [ask, setAsk] = useState(false)
  const [server, setServer] = useState<string[]>([])
  const block = canRemove ? blockers(project.id, tickets, server) : []
  const askHead = useRef<HTMLHeadingElement>(null)
  const askCancel = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    if (!ask) return
    askHead.current?.focus()
    const h = window.setTimeout(() => askCancel.current?.focus(), 0) // 제목을 거쳐 [그만두기]로(aria-live로 제목을 읽는다)
    return () => window.clearTimeout(h)
  }, [ask])
  const remove = async () => {
    setBusy(true)
    setErr('')
    try {
      const r = await api.projectRemove(liveToken, project.id)
      setGoneProjects([{ ...project, deletedAt: r.deletedAt }])
      setProjects(await api.projects(liveToken))
      onRemoved?.(project)
    } catch (e) {
      const b = removeFail(e instanceof ApiError ? e.data : undefined)
      if (b) setServer(b.blocked)
      else setErr((e as Error).message)
    } finally { setBusy(false) }
  }
  const back = () => { setAsk(false); setErr('') }
  // 막힘으로 바뀌면 [빼기]가 꺼져 초점이 사라지므로 [그만두기]로. Esc는 창 어디서든(확인 화면이면 글자·색 화면으로)
  useEffect(() => { if (ask && block.length) askCancel.current?.focus() }, [ask, block.length])
  const escRef = useRef(() => {})
  escRef.current = () => { if (ask) back(); else onClose() }
  useEffect(() => {
    const k = (e: KeyboardEvent) => { if (e.key === 'Escape') { e.preventDefault(); escRef.current() } }
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }, [])
  const save = async () => {
    setBusy(true)
    setErr('')
    try {
      await api.projectEdit(liveToken, project.id, { letter: letter.trim(), color })
      if (boundary !== !!project.boundary) await api.boundary(liveToken, project.id, boundary)
      if (tint !== tintWas) await api.projectTint(liveToken, project.id, tint)
      if (tierOn && tier !== was) await api.setProjectTier(liveToken, project.id, tier)
      // 휴대폰 입력 확인은 맨 끝: 끄기는 바로 꺼지지 않고 신청(202)이 되어 창에 남는다
      const pg = phoneGate !== pgWas || (pgSet !== null && project.phoneGate === undefined) ? await api.phoneGate(liveToken, project.id, phoneGate) : null
      setProjects(await api.projects(liveToken))
      if (pg?.state === 'pending') { setPgReq(pg); setPgSet(null); return } // 스위치는 켜진 채 「끄기 대기」
      onClose()
    } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
  }
  return (
    <div className="scrim" onMouseDown={(e) => { if (e.target === e.currentTarget) onClose() }}>
      {ask ? (
        <div className="pstyle" role="dialog" aria-modal="true" aria-labelledby="prm-title">
          <h2 className="prm__title" id="prm-title" ref={askHead} tabIndex={-1} aria-live="polite">{t('projectRemove.title', { name: project.name })}</h2>
          {block.length > 0 ? (
            <div className="prm__block">
              <p>{t('projectRemove.blocked')}</p>
              <p className="prm__ids">
                {(() => { const l = shortList(block); return <>{l.shown.map((id, i) => (
                  <span key={id}>{i > 0 && ' · '}<button type="button" className="prm__id mono" aria-label={t('projectRemove.goAria', { id })} onClick={() => { onClose(); onGoSession?.(id) }}>{id}</button></span>
                ))}{l.more > 0 && <span> · {t('projectRemove.more', { n: l.more })}</span>}</> })()}
              </p>
            </div>
          ) : (
            <div className="prm__body">
              <p>{t('projectRemove.body1')}</p>
              <p>{t('projectRemove.body2')}</p>
            </div>
          )}
          {err && <p className="life__err" role="alert">{err}</p>}
          <div className="life__go">
            <button type="button" ref={askCancel} className="btn btn--ghost btn--sm" onClick={back}>{t('projectRemove.cancel')}</button>
            <button type="button" className="btn btn--danger btn--sm" disabled={busy || block.length > 0} onClick={() => void remove()}>{t('projectRemove.remove')}</button>
          </div>
        </div>
      ) : (
      <form className="pstyle" role="dialog" aria-modal="true" aria-label={t('projectStyle.icon', { name: project.name })} onSubmit={(e) => { e.preventDefault(); void save() }}>
        <div className="pstyle__head">
          <span className="line pstyle__preview" style={{ '--line': color } as React.CSSProperties} aria-hidden>{letter.trim().toUpperCase() || '?'}</span>
          <div>
            <h2 className="pstyle__title">{t('projectStyle.icon', { name: project.name })}</h2>
            <p className="pstyle__hint">{t('projectStyle.n12CharactersCant')}</p>
          </div>
        </div>
        <label className="pstyle__row">
          <span>{t('projectStyle.letters')}</span>
          <input className="pstyle__letter" value={letter} maxLength={2} autoFocus onChange={(e) => setLetter(e.target.value)} aria-label={t('projectStyle.iconLetters')} />
        </label>
        <div className="pstyle__row" role="radiogroup" aria-label={t('projectStyle.color')}>
          <span>{t('projectStyle.color')}</span>
          <div className="pstyle__swatches">
            {PROJECT_COLORS.map((c) => (
              <button key={c} type="button" role="radio" aria-checked={color.toLowerCase() === c} className={`pstyle__sw${color.toLowerCase() === c ? ' pstyle__sw--on' : ''}`} style={{ background: c }} aria-label={c} onClick={() => setColor(c)} />
            ))}
            <label className="pstyle__custom" title={t('projectStyle.pickYourOwn')}>
              <input type="color" value={color} onChange={(e) => setColor(e.target.value)} aria-label={t('projectStyle.pickACustomColor')} />
              {t('projectStyle.custom')}
            </label>
          </div>
        </div>
        <div className="pstyle__row" role="radiogroup" aria-label={t('marks.tintRow')}>
          <span>{t('marks.tintRow')}</span>
          <div className="pstyle__swatches pstyle__tints">
            {['', ...TINTS].map((k) => {
              const name = k ? t(`marks.tint_${k as (typeof TINTS)[number]}`) : t('marks.none')
              return (
                <button key={k || 'none'} type="button" role="radio" aria-checked={tint === k} className={`pstyle__tint${k ? '' : ' pstyle__tint--none'}${tint === k ? ' pstyle__tint--on' : ''}`}
                  style={k ? { background: `var(--tint-${k})` } : undefined} onClick={() => setTint(k)}
                  title={t('marks.tintAria', { name })} aria-label={t('marks.tintAria', { name })} />
              )
            })}
          </div>
        </div>
        {tierOn && <div className="pstyle__row" role="radiogroup" aria-label={t('tier.projectDefault')}>
          <span>{t('tier.projectDefault')}</span>
          <div className="seg">
            {TIER_PICKS.map((k) => (
              <button key={k} type="button" role="radio" aria-checked={tier === k} title={tierTip(k)}
                className={`seg__opt${tier === k ? ' seg__opt--on' : ''}`} onClick={() => setTier(k)}>{k === 'auto' ? t('tier.auto') : tierName(k)}</button>
            ))}
          </div>
        </div>}
        <div className="pstyle__row pstyle__row--top">
          <span>{t('projectStyle.boundary')}</span>
          <div className="pstyle__switch">
            <label className="switch">
              <input type="checkbox" checked={boundary} onChange={(e) => { setBoundary(e.target.checked); if (e.target.checked && pgSet === null && !pgWas) setPgWith(true) }} aria-label={t('projectStyle.boundary')} />
              <span />
            </label>
            <p className="pstyle__hint">{t('projectStyle.boundaryHint')}</p>
          </div>
        </div>
        <div className="pstyle__row pstyle__row--top">
          <span>{t('gate.phoneGate')}</span>
          <div className="pstyle__switch">
            <label className="switch">
              <input type="checkbox" checked={pgReq ? true : phoneGate} disabled={pgLocked || !!pgReq} onChange={(e) => setPgSet(e.target.checked)} aria-label={t('gate.phoneGate')} />
              <span />
            </label>
            <p className="pstyle__hint">{pgLocked ? t('gate.phoneGateMacOnly') : t('gate.phoneGateHint')}</p>
            {pgWith && <p className="pstyle__hint" role="status">{t('gate.phoneGateWithBoundary')}</p>}
            {pgReq && (() => {
              // ⑦ 202: phone=휴대폰 본인 확인 있음, macKey=메뉴바 Touch ID 키 있음. 둘 다 없으면 until(10분)까지 기다려 꺼진다.
              // 목록에서 되살린 대기(phone·macKey 없음)는 until이 있으면 기다림, 없으면 둘 다 문구
              const ph = pgReq.phone ?? (pgMin === 0), mk = pgReq.macKey ?? (pgMin === 0)
              const line = pgMin > 0 && !ph && !mk ? t('gate.pgOffWait', { n: pgMin }) : t('gate.pgOffBoth') // DESIGN: 확인하면 꺼짐 / N분 뒤 꺼짐 두 가지
              return (
                <p className="pstyle__hint pstyle__pgReq" role="status" aria-live="polite">
                  {t('gate.pgOffPending')} · {line} · <button type="button" className="shelp__link" disabled={busy} onClick={() => void cancelReq()}>{t('gate.pgOffCancel')}</button>
                </p>
              )
            })()}
          </div>
        </div>
        {/* 허용한 폴더(③): 「휴대폰 입력 본인 확인」 바로 아래. 저장 단추와 상관없이 [지우기]가 바로 서버에 간다 */}
        <ProjectDirs projectId={project.id} liveToken={liveToken} home={getMe()?.home} onNotice={onNotice} boxRef={dirsRef} />
        {err && <p className="life__err" role="alert">{err}</p>}
        <div className="life__go">
          {canRemove && !project.default && <button type="button" className="btn btn--sm prm__open" onClick={() => { setErr(''); setAsk(true) }}>{t('projectRemove.open')}</button>}
          <button type="button" className="btn btn--ghost btn--sm" onClick={onClose}>{t('projectStyle.cancel')}</button>
          <button className="btn btn--primary btn--sm" disabled={busy || !letter.trim()}>{busy ? t('projectStyle.saving') : t('projectStyle.save')}</button>
        </div>
      </form>
      )}
    </div>
  )
}
