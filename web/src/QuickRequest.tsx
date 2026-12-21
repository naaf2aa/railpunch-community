import { useEffect, useRef, useState, type ClipboardEvent, type DragEvent, type KeyboardEvent, type ReactNode } from 'react'
import { ChevronDown, GitCompareArrows, GitFork, Paperclip, Server, ShieldCheck, X } from 'lucide-react'
import { subOnlyN } from './subOnly.ts'
import { SessionLifetime } from './SessionLifetime'
import { PERMISSION_CHOICES } from './permission'
import { defaultShell, agentChoices as hostAgentChoices, AGENT_LABEL, TIER_PICKS, permissionLabel, agentPickLabel, effortsOf, isShell, shownModels, splitRemote, type Agent, type ModelsOut, type AgentPick, type MacInfo, type Permission, type Target, type Ticket, type TierPick } from './model'
import { tierName, tierTip } from './Ticket'
import { api, RTC } from './live'
import { chromeSwitch } from './chromeRules.ts'
import { useMe, useProjects } from './useProjects'
import { t as tr } from './i18n/core'
import { mtr } from './macName'
import { shellAgent } from './reuseTicket'
import { codexAutoHint } from './codexAutoHint.ts'
import { pickList, pickHint, pickable } from './pickRules.ts'
import { SessionPick } from './SessionPick'
import { isImeEnter } from './imeSafe'
import { useBackLayer } from './backStack'
import type { Remote, RemoteAgent, RemoteGroup } from './remote/api'
import { CareDot } from './remote/CareDot'
import { RemoteDot } from './remote/RemoteDot'
import { FIND_AT, byGroup, canSwitchAgent, effAgent, holdLeft, remoteMatch, remotePickable, showBidi } from './remote/rules'
import { openGroup, openRemote } from './remote/useRemoteOpen'
import { agentName } from './remote/text'
import { gateSeenOff, heldSshUntil, onHold, refreshGateStatus } from './gate/gate'
import { useLongPress } from './TagPicker'
import { ActionMenu } from './ActionMenu'
import { phoneOpenWhy, remoteMenu } from './remote/remoteMenu'

export interface RequestInput {
  text: string
  projectId: string | 'auto'
  agent: AgentPick
  /** 공들이기(M1). auto면 디스패처·프로젝트 기본값이 정한다 */
  tier?: TierPick
  /** 「내가 정하기」에서 고른 모델 id·추론 강도 */
  model?: string
  effort?: string
  cmd?: string
  target: Target
  compactLimit?: number
  permission: Permission
  attachments: string[]
  /** 실제 파일(보낼 때 Mac에 올리고 경로를 요청 글에 붙인다) */
  files?: File[]
  /** 다른 Mac(일꾼)에서 열기(여러 Mac). 없으면 이 Mac. 일꾼에서는 디스패처 없이 고른 프로젝트·새 세션으로 */
  mac?: string
  /** 「Chrome 켜기」(1.2.0): Mac 화면·Claude Code·고른 프로젝트일 때만(chromeRules.ts) */
  chrome?: boolean
}

// 새 요청 「Mac」·「원격지」 탭(DESIGN 「새 요청 Mac·원격지 탭」): 이 기기에서 마지막으로 보낸 탭으로 연다(처음은 Mac)
const TAB_KEY = 'rp.orderTab'
type OrderTab = 'mac' | 'remote'
const lastTab = (): OrderTab => { try { return localStorage.getItem(TAB_KEY) === 'remote' ? 'remote' : 'mac' } catch { return 'mac' } }
const keepTab = (t: OrderTab) => { try { localStorage.setItem(TAB_KEY, t) } catch { /* 사생활 모드 등: 기억 못 해도 보낸다 */ } }

type Choices = { projects: { id: string; name: string }[]; agents: { claude?: boolean; codex?: boolean; shell?: boolean } }

export function QuickRequest({ tickets, onClose, onSubmit, onPlan, focusProject, macs = [], liveToken, remotes = [], remoteGroups = [], pickRemote }: {
  tickets: Ticket[]
  onClose: () => void
  onSubmit: (r: RequestInput) => void
  /** Arena 2단계 계획 비교(프로젝트를 고른 일반 요청만) */
  onPlan?: (projectId: string, text: string) => Promise<void>
  /** 지금 보고 있는 프로젝트 탭(null = 전체). 셸을 '알아서'로 열면 여기로 */
  focusProject?: string | null
  /** 화면에 나오는 일꾼 Mac(없으면 「어느 Mac에서」 줄을 그리지 않는다 — 감춤 스위치·일꾼 0이면 빈 배열) */
  macs?: MacInfo[]
  liveToken?: string | null
  /** 1.3.0 원격지(SSH): 이 Mac 것만. 하나라도 있으면 「어느 Mac에서」가 「어디서」가 되고 원격지 묶음이 생긴다 */
  remotes?: Remote[]
  remoteGroups?: RemoteGroup[]
  /** 원격지 메뉴 「새 요청…」(③): 「원격지」 탭을 열고 이 원격지를 골라 둔다 */
  pickRemote?: string | null
}) {
  useBackLayer(true, onClose) // 휴대폰 시스템 뒤로 가기는 요청 창을 닫는다(⑤)
  const localProjects = useProjects()
  // 「어느 Mac에서」(DESIGN 「여러 Mac」): 기본은 늘 이 Mac. 바꾸면 프로젝트·에이전트 목록이 그 Mac 것(GET /api/macs/{id}/choices)
  const [mac, setMac] = useState<string>('here')
  const [choices, setChoices] = useState<Choices | null>(null)
  const [choiceErr, setChoiceErr] = useState('')
  const remote = mac !== 'here' ? macs.find((m) => m.id === mac) ?? null : null
  // 탭: 원격지가 하나라도 있을 때만. 고른 Mac(mac)과 원격지(sshId)는 탭마다 따로 기억하고, 보낼 때는 켜진 탭의 것만 쓴다
  const tabbed = remotes.length > 0
  const [tab, setTab] = useState<OrderTab>(() => (pickRemote && tabbed ? 'remote' : lastTab()))
  const onRemote = tabbed && tab === 'remote'
  // 원격지(SSH)를 골랐으면 그 id(「원격지」 탭에서만 쓴다)
  const [sshId, setSshId] = useState<string | null>(() => (pickRemote && remotes.some((r) => r.id === pickRemote) ? pickRemote : null))
  // 휴대폰: 원격지 줄 길게 누르기 = 「새로 접속」 하나만 있는 메뉴(③)
  const [rMenu, setRMenu] = useState<{ r: Remote; x: number; y: number; why?: string } | null>(null)
  const phone = liveToken === RTC
  const ssh = onRemote && sshId ? remotes.find((r) => r.id === sshId) ?? null : null
  const [find, setFind] = useState('')
  const askRef = useRef<HTMLDivElement>(null)
  // 열 때 에이전트 바꾸기(② C): 시작 명령(effective.cmd)이 비었을 때만. 기본값 = 원격지 값
  const [sshAgent, setSshAgent] = useState<RemoteAgent | null>(null)
  useEffect(() => { setSshAgent(null) }, [sshId])
  const [allAsk, setAllAsk] = useState<RemoteGroup | null>(null)
  // [모두 접속] 확인 창이 열릴 때 한 번만 그 창까지 스크롤(렌더마다 부르면 위로 올려도 되돌아간다, 감사 nit)
  useEffect(() => { if (allAsk) askRef.current?.scrollIntoView({ block: 'nearest' }) }, [allAsk])
  const [, tick] = useState(0)
  useEffect(() => { const off = onHold(() => tick((n) => n + 1)); const id = window.setInterval(() => tick((n) => n + 1), 30_000); return () => { off(); clearInterval(id) } }, [])
  const held = phone ? holdLeft(heldSshUntil(), Date.now()) : null
  // 휴대폰: 창을 열 때 본인 확인 상태(③ status)를 한 번 묻는다(꺼짐이면 원격지 줄 꺼짐, 유지 남은 시간)
  useEffect(() => { if (phone && remotes.length > 0) void refreshGateStatus().catch(() => {}) }, [phone, remotes.length > 0]) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    if (!remote || !liveToken) { setChoices(null); setChoiceErr(''); return }
    let stop = false
    setChoices(null); setChoiceErr('')
    api.macChoices(liveToken, remote.id).then((c) => { if (!stop) setChoices({ projects: c.projects ?? [], agents: c.agents ?? {} }) }, (e) => { if (!stop) setChoiceErr((e as Error).message) })
    return () => { stop = true }
  }, [remote?.id, liveToken]) // eslint-disable-line react-hooks/exhaustive-deps
  const projects = remote ? (choices?.projects ?? []).map((p) => ({ id: p.id, name: p.name, default: false as boolean | undefined })) : localProjects
  // 그 Mac에 없는 에이전트는 꺼짐(셸은 늘 있음)
  // 원격 컴퓨터는 실행하는 쪽에서 기본 셸을 고른다.
  useMe() // 호스트 OS(/api/me os, R35 B7)가 늦게 와도 선택지를 다시 정한다
  const shellChoice = remote ? 'shell' : defaultShell()
  const agentChoices: readonly Agent[] = remote ? ['claude', 'codex', 'shell'] : hostAgentChoices()
  const agentLabel = (a: Agent) => remote && a === 'shell' ? tr('model.terminal') : AGENT_LABEL[a]
  const has = (a: Agent) => !remote || isShell(a) || (a === 'claude' ? !!choices?.agents.claude : a === 'codex' ? !!choices?.agents.codex : true)
  const [text, setText] = useState('')
  const [projectId, setProjectId] = useState(() => localProjects.find((p) => p.id === focusProject)?.id ?? 'auto')
  const [agent, setAgent] = useState<AgentPick>('auto') // 기본은 「알아서」(W50, 사용자 결정 12/6)
  const [tier, setTier] = useState<TierPick>('auto')
  // 내가 정하기는 화면에서만 쓰고 서버에는 고른 모델과 강도만 보낸다.
  const [custom, setCustom] = useState(false)
  const [advModel, setAdvModel] = useState('')
  const [advEffort, setAdvEffort] = useState('')
  // Chrome 켜기(1.2.0): 요청 창을 열 때마다 꺼짐(기억하지 않음)
  const [chrome, setChrome] = useState(false)
  const [catalog, setCatalog] = useState<ModelsOut | null>(null)
  useEffect(() => {
    if (!liveToken) return
    let stop = false
    setCatalog(null)
    ;(remote ? api.macModels(liveToken, remote.id) : api.models(liveToken)).then((c) => { if (!stop) setCatalog(c) }, () => {}) // 옛 서버(목록 없음)면 공들이기를 숨긴다
    return () => { stop = true }
  }, [liveToken, remote?.id]) // eslint-disable-line react-hooks/exhaustive-deps
  // 보낼 곳(1.2.0 seg): 알아서 · 새 세션 · 있는 세션(pick). 있는 세션이면 고른 세션 번호가 pickId
  const [target, setTarget] = useState<'auto' | 'new' | 'pick'>('auto')
  const [pickId, setPickId] = useState<string | null>(null)
  const [pickOpen, setPickOpen] = useState(false)
  const [lifeVisible, setLifeVisible] = useState(false)
  const lifeSection = useRef<HTMLElement>(null)
  useEffect(() => {
    if (!lifeVisible) return
    const frame = requestAnimationFrame(() => {
      lifeSection.current?.scrollIntoView({
        block: 'nearest',
        behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth',
      })
    })
    return () => cancelAnimationFrame(frame)
  }, [lifeVisible])
  const [lifetime, setLifetime] = useState(0)
  const [permission, setPermission] = useState<Permission>('ask')
  const [planBusy, setPlanBusy] = useState(false)
  const [planErr, setPlanErr] = useState('')
  const [files, setFiles] = useState<File[]>([])
  const [over, setOver] = useState(false)
  const [dollar, setDollar] = useState(false) // 에이전트 요청인데 '$'로 시작: 셸 명령을 잘못 붙인 것 같아 한 번 묻는다
  const area = useRef<HTMLTextAreaElement>(null)

  // 처음 열 때만 글칸에 focus. App은 다시 그릴 때마다 onClose를 새로 만드니 deps에 두면 3초마다 focus를 빼앗아 열린 select가 닫힌다(검토 다른 Mac zsh)
  const closeRef = useRef(onClose)
  closeRef.current = onClose
  // 휴대폰에서 「원격지」 탭으로 열리면 자동 포커스하지 않는다(자판이 목록을 가린다)
  const focusFirst = useRef(!(phone && onRemote))
  useEffect(() => {
    if (focusFirst.current) area.current?.focus()
    const onKey = (e: globalThis.KeyboardEvent) => e.key === 'Escape' && closeRef.current()
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  useEffect(() => {
    const el = area.current
    if (!el) return
    el.style.height = 'auto'
    el.style.height = `${Math.min(el.scrollHeight, 220)}px`
  }, [text])

  // 「있는 세션」 목록(DESIGN 「있는 세션에 보내기」): 이 Mac 세션만, 사람이 고르니 셸도. 고른 세션이 그 사이 고를 수 없게 되면(확인 필요·끝남) 고른 것을 푼다
  // 「있는 세션」 목록은 「어느 Mac에서」로 고른 Mac의 세션만(⑧: 일꾼이면 그 Mac 세션에 보낸다)
  const pickMac = remote?.id ?? null
  const pickPool = pickList(tickets, pickMac)
  const picked = target === 'pick' && pickId ? pickPool.find((t) => t.id === pickId && pickable(t, pickMac)) : undefined
  useEffect(() => { if (target === 'pick' && pickId && !picked) { setPickId(null); setPickOpen(true) } }, [target, pickId, picked])
  const choosePick = () => { setTarget('pick'); setPickOpen(!pickId); if (pickId) area.current?.focus() }
  // Mac을 바꿨을 때: 고른 프로젝트가 그 Mac에 없으면 비우고(일꾼은 「알아서」 없음 → 첫 프로젝트), 없는 에이전트면 그 Mac에 있는 것으로
  useEffect(() => {
    if (isShell(agent) && !agentChoices.includes(agent as Agent)) setAgent(shellChoice)
    if (!remote) { if (!localProjects.some((p) => p.id === projectId)) setProjectId('auto'); return }
    // 다른 Mac에는 「알아서」가 없다(새 세션 또는 있는 세션 ⑧). 「있는 세션」을 고른 채면 그 Mac 세션 목록을 다시 연다
    if (target === 'auto') setTarget('new')
    if (!choices) return
    if (!choices.projects.some((p) => p.id === projectId)) setProjectId(choices.projects[0]?.id ?? '')
    if (agent === 'auto' || !has(agent as Agent)) setAgent(choices.agents.claude ? 'claude' : choices.agents.codex ? 'codex' : shellChoice)
  }, [remote?.id, choices, agentChoices.join()]) // eslint-disable-line react-hooks/exhaustive-deps
  // 있는 세션을 고르면 그 세션이 정한다(에이전트·프로젝트·권한·공들이기는 숨긴다)
  const pickMode = target === 'pick'
  const shell = picked ? shellAgent(picked.agent) : isShell(agent)
  const advAgent = agent === 'claude' || agent === 'codex' ? catalog?.[agent] : undefined
  const advModels = shownModels(advAgent)
  const advEfforts = effortsOf(advAgent, advModel || undefined)
  const advSet = custom && !!advAgent && !!(advModel || advEffort)
  const chromeOk = chromeSwitch({ phone: liveToken === RTC, agent, remote: !!remote, projectId })
  const chromeOn = !pickMode && chromeOk && chrome
  useEffect(() => { if (!chromeOk) setChrome(false) }, [chromeOk])
  // 에이전트를 바꾸면 목록이 달라지니 직접 고른 값을 비운다
  useEffect(() => { setCustom(false); setAdvModel(''); setAdvEffort('') }, [agent, remote?.id])
  const projectTier = !remote ? localProjects.find((p) => p.id === projectId)?.tier : undefined
  const shellHome = (projects.find((p) => p.id === focusProject) ?? projects.find((p) => p.default))?.name ?? ''
  // 기존 세션에 글만 보내면 시작할 때 정한 모델·추론 강도·Chrome 설정을 바꿀 수 없다.
  const compactLimit = !remote && !shell && !pickMode && liveToken ? lifetime : 0
  const needsNew = advSet || chromeOn || compactLimit > 0
  const online = mac === 'here' || remote?.state === 'online'
  const showExecution = !onRemote && !pickMode && !shell && !!text.trim() && online &&
    (!remote || !!choices?.projects.some(p => p.id === projectId))
  const ready = online && !planBusy && (pickMode
    ? !!picked && !pickOpen && !!text.trim()
    : (shell || !!text.trim()) && (!remote || !!choices?.projects.some((p) => p.id === projectId)))

  const looksCmd = !shell && /^\$\s?\S/.test(text.trim())
  const submit = (force = false) => {
    // 원격지: 글은 비워도 된다(빈 채로 보내기 = 접속만). 열기·본인 확인·서버 키 안내는 App의 useRemoteOpen이 맡는다
    if (onRemote) {
      if (!ssh) return
      const a = sshAgent && sshAgent !== effAgent(ssh) && canSwitchAgent(ssh) ? sshAgent : undefined
      keepTab('remote'); openRemote(ssh.id, text, { agent: a, files: files.length ? files : undefined }); onClose(); return
    }
    if (!ready) return
    if (looksCmd && !force) { setDollar(true); return }
    keepTab('mac')
    const t = shell ? text.trim().replace(/^\$\s?/, '') : text.trim() // 셸에 붙인 '$ '는 프롬프트 표시라 뺀다
    if (picked) {
      // 있는 세션: 그 세션의 에이전트·프로젝트·권한 그대로, 번호를 바꾸지 않고 새 세션도 만들지 않는다(useDispatcher picked)
      onSubmit({ text: shell ? `$ ${t}` : t, cmd: shell ? t : undefined, projectId: picked.projectId ?? 'auto', agent: picked.agent, target: { continueId: picked.id, picked: true }, permission: picked.permission, attachments: remote ? [] : files.map((f) => f.name), files: remote ? undefined : files, mac: remote?.id })
      return
    }
    const tgt: Target = target === 'new' || needsNew ? 'new' : 'auto'
    // 셸이면 쓴 글이 첫 명령이 된다. 비워 두면 셸만 연다.
    onSubmit({ text: shell ? (t ? `$ ${t}` : AGENT_LABEL[agent as Agent]) : t, cmd: shell ? t : undefined, projectId, agent, tier: shell || !catalog ? undefined : tier, ...(advSet ? { model: advModel || undefined, effort: advEffort || undefined } : {}), target: tgt, permission, compactLimit: compactLimit || undefined, attachments: remote ? [] : files.map((f) => f.name), files: remote ? undefined : files, mac: remote?.id, ...(chromeOn ? { chrome: true } : {}) })
  }

  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === 'Enter' && !e.shiftKey && !isImeEnter(e)) {
      e.preventDefault()
      submit()
    }
  }
  const addFiles = (list: FileList | null) => {
    if (!list || list.length === 0) return
    setFiles((f) => [...f, ...Array.from(list).map((x) => x.name ? x : new File([x], tr('quickRequest.pastedImagePng'), { type: x.type }))])
  }
  // 탭 줄: 좌우 화살표로 옮기고 초점도 따라간다(role=tablist)
  const onTabKey = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return
    e.preventDefault()
    const next: OrderTab = onRemote ? 'mac' : 'remote'
    switchTab(next)
    document.getElementById(`o-tab-${next}`)?.focus()
  }
  // 탭을 바꾸면 [모두 접속] 확인 창은 닫는다(Mac 탭에서 원격 그룹이 열리지 않게, 감사 nit)
  const switchTab = (t: OrderTab) => { setTab(t); setAllAsk(null) }
  const openAll = (g: RemoteGroup) => { keepTab('remote'); openGroup(g.id); setAllAsk(null); onClose() }
  // 고른 원격지는 찾기로 걸러도 늘 보인다([보내기]가 숨은 곳으로 가지 않게, 감사 nit)
  const shownGroups = byGroup(remotes.filter((r) => r.id === sshId || remoteMatch(r, remoteGroups, find)), remoteGroups).filter((x) => !find.trim() || x.items.length > 0)
  const onPaste = (e: ClipboardEvent) => addFiles(e.clipboardData.files)
  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    setOver(false)
    addFiles(e.dataTransfer.files)
  }

  // 첨부 목록: 두 탭이 함께 쓴다. 다른 Mac에는 첨부를 보내지 않으니 그때만 숨긴다(파일은 지우지 않는다)
  const fileList = files.length > 0 && (onRemote || !remote) && (
    <>
      <ul className="files">
        {files.map((f, i) => (
          <li key={i} className="file">
            <Paperclip size={13} aria-hidden /> {f.name}
            <button className="btn btn--ghost btn--icon" aria-label={tr('quickRequest.remove', { f: f.name })} onClick={() => setFiles((x) => x.filter((_, j) => j !== i))}>
              <X size={13} aria-hidden />
            </button>
          </li>
        ))}
      </ul>
      {/* 원격 첨부(DESIGN ⑥): SFTP로 원격 /tmp에 올리고 글에 원격 경로를 넣는다 */}
      {onRemote && <p className="order__hint">{tr('remote.attachHint')}</p>}
    </>
  )

  return (
    <div className="scrim order__scrim" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div
        className={`order${over ? ' order--over' : ''}`}
        role="dialog"
        aria-modal="true"
        aria-labelledby="order-title"
        onDragOver={(e) => { e.preventDefault(); setOver(true) }}
        onDragLeave={() => setOver(false)}
        onDrop={onDrop}
      >
        <div className="order__head">
          <h2 id="order-title">{tr('quickRequest.newRequest')}</h2>
          <button className="btn btn--ghost btn--icon" onClick={onClose} aria-label={tr('quickRequest.close')}>
            <X size={18} aria-hidden />
          </button>
        </div>

        {tabbed && (
          <div className="tabs order__tabs" role="tablist" aria-label={tr('quickRequest.newRequest')} onKeyDown={onTabKey}>
            <button type="button" role="tab" id="o-tab-mac" aria-selected={!onRemote} aria-controls="o-panel" tabIndex={onRemote ? -1 : 0}
              className={`tab${onRemote ? '' : ' tab--on'}`} onClick={() => switchTab('mac')}>{tr('quickRequest.tabMac')}</button>
            <button type="button" role="tab" id="o-tab-remote" aria-selected={onRemote} aria-controls="o-panel" tabIndex={onRemote ? 0 : -1}
              className={`tab${onRemote ? ' tab--on' : ''}`} onClick={() => switchTab('remote')}><Server size={14} aria-hidden /> {tr('remote.title')}</button>
          </div>
        )}

        {/* 탭 몸통: 글·첨부는 두 탭이 함께 쓴다. 아래 단추 줄은 탭이 있을 때 창 아래에 붙는다(sticky) */}
        <div className="order__panel" {...(tabbed ? { role: 'tabpanel', id: 'o-panel', 'aria-labelledby': onRemote ? 'o-tab-remote' : 'o-tab-mac' } : {})}>
        <section className={onRemote ? 'order__plain' : 'order__step'}>
          {!onRemote && <h3><b>1</b>{tr('quickRequest.composeStep')}</h3>}
        <label htmlFor="order-text" className="sr">{tr('quickRequest.request')}</label>
        <textarea
          id="order-text"
          ref={area}
          className={`order__text${shell && !onRemote ? ' order__text--cmd' : ''}`}
          rows={2}
          value={text}
          placeholder={onRemote ? tr('remote.textHint') : shell ? tr('quickRequest.commandToRunFirst') : tr('quickRequest.whatShouldItDo')}
          onChange={(e) => { setText(e.target.value); setDollar(false) }}
          onKeyDown={onKey}
          onPaste={onPaste}
        />

        {dollar && looksCmd && !onRemote && (
          <div className="order__warn" role="alert">
            <p>{tr('quickRequest.dollarWarn', { agent: agentPickLabel(agent) })}</p>
            <div className="order__warnBtns">
              <button className="btn btn--primary btn--sm" onClick={() => { setAgent(shellChoice); setTarget('new'); setText(text.trim().replace(/^\$\s?/, '')); setDollar(false); area.current?.focus() }}>
                {tr('quickRequest.dollarToShell')}
              </button>
              <button className="btn btn--ghost btn--sm" onClick={() => submit(true)}>{tr('quickRequest.dollarSendAnyway', { agent: agentPickLabel(agent) })}</button>
            </div>
          </div>
        )}

        {!onRemote && fileList}
        </section>
        <section className={onRemote ? 'order__plain' : 'order__step'}>
          {!onRemote && <h3><b>2</b>{tr('quickRequest.destinationStep')}</h3>}

        {/* 「Mac」 탭: 줄 이름은 늘 「어느 Mac에서」, 붙인 Mac이 없으면 이 줄이 없다 */}
        {!onRemote && macs.length > 0 && (
          <div className="order__where">
            <span className="order__whereLabel" id="o-mac">{tr('quickRequest.whichMac')}</span>
            <div className="seg" role="radiogroup" aria-labelledby="o-mac">
              <button type="button" role="radio" aria-checked={mac === 'here'} className={`seg__opt${mac === 'here' ? ' seg__opt--on' : ''}`} onClick={() => setMac('here')}>{tr('mac.here')}</button>
              {macs.filter((m) => m.state !== 'revoked').map((m) => {
                const off = m.state !== 'online'
                return (
                  <button key={m.id} type="button" role="radio" aria-checked={mac === m.id} disabled={off} title={off ? tr('mac.offShort') : undefined}
                    className={`seg__opt${mac === m.id ? ' seg__opt--on' : ''}`} onClick={() => setMac(m.id)}>
                    <span className="macchip__s mono" aria-hidden>{m.short || 'M2'}</span> {m.name}
                  </button>
                )
              })}
            </div>
            {choiceErr && <p className="life__err" role="alert">{choiceErr}</p>}
          </div>
        )}

        {/* 「원격지」 탭: 목록 → 에이전트 줄 → 「접속하면 실행」 → 첨부. 목록 안 스크롤은 두지 않고 창 몸통이 스크롤된다 */}
        {onRemote && (
          <div className="order__rlist">
            {/* 목록 위 한 줄: 찾기 칸(9개 이상) + 오른쪽 맞춤 「확인됨 · N분 남음」(휴대폰, 통과 뒤 15분). 목록 이름은 탭이 준다 */}
            {(remotes.length >= FIND_AT || held) && (
              <div className="order__findRow">
                {remotes.length >= FIND_AT && (
                  <input type="search" className="input order__find" value={find} onChange={(e) => setFind(e.target.value)}
                    placeholder={tr('remote.find')} aria-label={tr('remote.find')} enterKeyHint="search" />
                )}
                {held && <span className="order__held"><ShieldCheck size={12} aria-hidden /> {held === 'soon' ? tr('gate.heldSoon') : tr('gate.heldLeft', { n: held.min })}</span>}
              </div>
            )}
            {shownGroups.length === 0 && <p className="order__none">{tr('remote.findNone')}</p>}
            {shownGroups.map(({ g, items }) => {
              const all = g ? remotes.filter((r) => r.group === g.id).length : 0
              return (
                <div key={g?.id ?? '-'}>
                  {remoteGroups.length > 0 && (
                    <div className="order__ghead">
                      <span>{g ? showBidi(g.name) : tr('remote.groupNone')}</span>
                      {/* 그룹 머리 오른쪽 [모두 접속](DESIGN ⑧ 4): 둘 이상이면 확인 창 → (휴대폰 15분 밖이면) 본인 확인 → 다시.
                          찾기 글이 있는 동안은 숨긴다(걸러 보이는 수와 여는 수가 달라 놀라지 않게, R-58) */}
                      {g && all > 0 && !find.trim() && <button type="button" className="shelp__link" disabled={g.verified === false || (phone && gateSeenOff())} title={g.verified === false ? tr('remote.groupRecheck') : undefined}
                        onClick={() => (all > 1 ? setAllAsk(g) : openAll(g))}>{tr('remote.openAll')}</button>}
                    </div>
                  )}
                  <div className="order__remotes" role="radiogroup" aria-labelledby="o-tab-remote">
                    {items.map((r) => {
                      const p = remotePickable(r, phone, !gateSeenOff())
                      const why = phoneOpenWhy(r, phone, !gateSeenOff())
                      const need = !phone && (r.needsHostKey || !r.hostKeyFP) && r.verified !== false
                      return (
                        <RemotePickRow key={r.id} on={sshId === r.id} disabled={!p.ok} why={why} onPick={() => setSshId(r.id)} onMenu={phone ? (x, y) => setRMenu({ r, x, y, why: p.ok ? undefined : why }) : undefined}>
                          <RemoteDot color={r.color} size={16} /> {showBidi(r.name)}{need ? <span className="order__remoteNeed">{tr('remote.needShort')}</span> : <CareDot r={r} />}
                        </RemotePickRow>
                      )
                    })}
                  </div>
                </div>
              )
            })}
            {phone && gateSeenOff() && <p className="order__hint">{tr('gate.offHint')}</p>}
        {/* 에이전트 줄: 시작 명령이 있으면 숨기고 「접속하면 실행」만(DESIGN 안). 바꾼 값은 저장하지 않고 이번 열기에만 */}
        {ssh && canSwitchAgent(ssh) && (
          <div className="order__agentPick">
            <span id="o-ragent">{tr('quickRequest.agent')}</span>
            <div className="seg" role="radiogroup" aria-labelledby="o-ragent">
              {(['shell', 'claude', 'codex'] as RemoteAgent[]).map((a) => {
                const on = (sshAgent ?? effAgent(ssh)) === a
                return <button key={a} type="button" role="radio" aria-checked={on} className={`seg__opt${on ? ' seg__opt--on' : ''}`} onClick={() => setSshAgent(a)}>{agentName(a)}</button>
              })}
            </div>
          </div>
        )}
        {ssh && (
          (() => {
            // 아래 한 줄: 서버 runs 그대로. 에이전트를 바꿨으면 서버 규칙과 같은 명령(claude·codex, 셸이면 빈 값 = 로그인 셸)(감사 a5-5)
            const runs = ssh.effective?.runs ?? ssh.runs
            const a = sshAgent ?? effAgent(ssh)
            const shown = !canSwitchAgent(ssh) || a === effAgent(ssh) ? runs : a === 'shell' ? '' : a
            return <p className="order__runs">{shown ? <>{tr('remote.runs')} <code title={shown}>{shown}</code></> : tr('remote.runsShell')}</p>
          })()
        )}
          </div>
        )}
        {onRemote && fileList}
        {/* 보낼 곳(1.2.0, DESIGN 「있는 세션에 보내기」): 4열 선택칸의 select를 seg로 올림. 다른 Mac은 늘 새 세션(있는 세션 꺼짐) */}
        {!onRemote && <div className="order__where">
          <span className="order__whereLabel" id="o-target">{tr('quickRequest.sendTo')}</span>
          <div className="seg" role="radiogroup" aria-labelledby="o-target">
            <button type="button" role="radio" aria-checked={target === 'auto'} disabled={!!remote} title={remote ? mtr('quickRequest.macAlwaysNew', remote) : tr('quickRequest.toAutoTip')}
              className={`seg__opt${target === 'auto' ? ' seg__opt--on' : ''}`} onClick={() => { setTarget('auto'); setPickOpen(false) }}>{tr('quickRequest.toAuto')}</button>
            <button type="button" role="radio" aria-checked={target === 'new'} title={tr('quickRequest.toNewTip')}
              className={`seg__opt${target === 'new' ? ' seg__opt--on' : ''}`} onClick={() => { setTarget('new'); setPickOpen(false) }}>{tr('quickRequest.toNew')}</button>
            <button type="button" role="radio" aria-checked={pickMode} aria-expanded={pickMode && pickOpen} aria-controls="spick-list" title={tr('quickRequest.toPickTip')}
              className={`seg__opt${pickMode ? ' seg__opt--on' : ''}`} onClick={choosePick}>{tr('quickRequest.toPick')}</button>
          </div>
          {target === 'auto' && !remote && !shell && <p className="order__hint">{tr(needsNew ? 'quickRequest.toNewTip' : 'quickRequest.toAutoTip')}</p>}
          {pickMode && (
            <SessionPick list={pickPool} macId={pickMac} value={picked?.id ?? null} open={pickOpen || !picked} onReopen={() => setPickOpen(true)}
              onPick={(id) => { setPickId(id); setPickOpen(false); area.current?.focus() }} />
          )}
          {picked && !pickOpen && remote && <p className="order__hint">{tr('peerSend.hint', { mac: remote.short || 'M2', no: splitRemote(picked.id)?.id ?? picked.id })}</p>}
          {picked && !pickOpen && !remote && (() => { const h = pickHint(picked); return h && <p className="order__hint">{tr(h.key, { id: h.id })}</p> })()}
          {/* 서브에이전트만 일하는 세션을 골랐으면 보내기 전에도 같은 글(DESIGN 「서브에이전트만 일하는 중」) */}
          {picked && !pickOpen && subOnlyN(picked) > 0 && <p className="order__hint order__sub"><GitFork size={12} aria-hidden /> {tr('detail.subStill', { n: subOnlyN(picked) })}</p>}
        </div>}
        {!pickMode && !onRemote && <div className="order__opts">
          <label className="field" htmlFor="o-agent">
            <span>{tr('quickRequest.agent')}</span>
            <select id="o-agent" value={agent} onChange={(e) => setAgent(e.target.value as AgentPick)}>
              {!remote && <option value="auto">{agentPickLabel('auto')}</option>}
              {agentChoices.map((a) => <option key={a} value={a} disabled={!has(a)} title={has(a) ? undefined : tr('quickRequest.noAgentOnMac', { name: showBidi(remote?.name ?? ''), agent: agentLabel(a) })}>{agentLabel(a)}{has(a) ? '' : ` — ${tr('quickRequest.notOnMac')}`}</option>)}
            </select>
          </label>
          <label className="field" htmlFor="o-project">
            <span>{tr('quickRequest.project')}</span>
            <select id="o-project" value={projectId} onChange={(e) => setProjectId(e.target.value)}>
              {!remote && <option value="auto">{tr('quickRequest.autoDispatcher')}</option>}
              {remote && !choices && <option value={projectId}>{tr('quickRequest.loadingMac')}</option>}
              {projects.map((p) => <option key={p.id} value={p.id}>{p.default ? tr('quickRequest.noProject', { name: p.name }) : p.name}</option>)}
            </select>
          </label>
        </div>}
        {projectId === 'auto' && !pickMode && !onRemote && (
          <p className="order__hint">{shell ? tr('quickRequest.shellOpensIn', { name: shellHome }) : tr('quickRequest.ifYouDontPick')}</p>
        )}

        </section>
        {showExecution && <section className="order__step order__step--reveal">
          <h3><b>3</b>{tr('quickRequest.executionStep')}</h3>
          {catalog && (
            <div className="order__where order__tier">
              <span className="order__whereLabel" id="o-tier">{tr('tier.label')}</span>
              <div className="seg" role="radiogroup" aria-labelledby="o-tier">
                {TIER_PICKS.map((k) => (
                  <button key={k} type="button" role="radio" aria-checked={!custom && tier === k} title={tierTip(k)}
                    className={`seg__opt${!custom && tier === k ? ' seg__opt--on' : ''}`}
                    onClick={() => { setLifeVisible(true); setCustom(false); setTier(k); setAdvModel(''); setAdvEffort('') }}>
                    {k === 'auto' ? tr('tier.auto') : tierName(k)}
                  </button>
                ))}
                {advAgent && <button type="button" role="radio" aria-checked={custom}
                  className={`seg__opt${custom ? ' seg__opt--on' : ''}`}
                  onClick={() => { setLifeVisible(true); setTier('auto'); setCustom(true) }}>
                  {tr('tier.custom')}
                </button>}
              </div>
              {custom && advAgent && (
                <div className="order__advRow">
                  <label className="field">
                    <span>{tr('tier.advModel')}</span>
                    <select value={advModel} onChange={(e) => { const v = e.target.value; setAdvModel(v); if (advEffort && !effortsOf(advAgent, v || undefined).includes(advEffort)) setAdvEffort('') }}>
                      <option value="">{tr('tier.auto')}</option>
                      {advModels.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
                    </select>
                  </label>
                  <label className="field">
                    <span>{tr('tier.advEffort')}</span>
                    <select value={advEffort} onChange={(e) => setAdvEffort(e.target.value)}>
                      <option value="">{tr('tier.auto')}</option>
                      {advEfforts.map((x) => <option key={x} value={x}>{x}</option>)}
                    </select>
                  </label>
                </div>
              )}
              {!custom && tier === 'auto' && projectTier && <p className="order__hint">{tr('tier.projectHint', { tier: tierName(projectTier) })}</p>}
            </div>
          )}
          {agent === 'claude' && !remote && liveToken !== RTC && (
            <div className="order__chrome">
              <label className="order__chromeRow">
                <span className="order__chromeLabel">{tr('chrome.switch')}</span>
                <span className="switch switch--s"><input type="checkbox" disabled={!chromeOk} checked={chromeOn} onChange={(e) => { setChrome(e.target.checked); setLifeVisible(true) }} aria-describedby="o-chrome-hint" /><span /></span>
              </label>
              <p className="order__chromeHint" id="o-chrome-hint">{tr(chromeOk ? 'chrome.switchHint' : 'chrome.pickProject')}</p>
            </div>
          )}
          <label className="field" htmlFor="o-perm">
            <span>{tr('quickRequest.permissions')}</span>
            <select id="o-perm" value={permission} onChange={(e) => { setPermission(e.target.value as Permission); setLifeVisible(true) }}>
              {PERMISSION_CHOICES.map((p) => <option key={p} value={p}>{permissionLabel(p, agent)}</option>)}
            </select>
          </label>
          {codexAutoHint({ agent, permission, remote: !!remote, pickMode }) && <p className="order__codexAuto">{tr('quickRequest.codexAuto')}</p>}
          {!remote && liveToken && !lifeVisible &&
            <button className="order__more" type="button" aria-expanded={false} onClick={() => setLifeVisible(true)}>
              {tr('quickRequest.keepDefaults')} <ChevronDown size={15} aria-hidden />
            </button>}
        </section>}
        {showExecution && !remote && liveToken && lifeVisible &&
          <section ref={lifeSection} className="order__step order__step--reveal">
            <h3><b>4</b>{tr('usage.lifespan')}</h3>
            <div className="sessionLifeBox">
              <SessionLifetime value={lifetime} onChange={setLifetime} creating />
            </div>
          </section>}
        {planErr && <p className="life__err" role="alert">{planErr}</p>}
        {allAsk && (
          <div className="rask order__allAsk" role="alertdialog" aria-labelledby="o-allask" ref={askRef}>
            <p id="o-allask">{tr('remote.openAllAsk', { name: showBidi(allAsk.name), n: remotes.filter((r) => r.group === allAsk.id).length })}</p>
            <div className="rask__foot">
              <button type="button" className="btn btn--ghost btn--sm" autoFocus onClick={() => setAllAsk(null)}>{tr('remote.cancel')}</button>
              <button type="button" className="btn btn--primary btn--sm" onClick={() => openAll(allAsk)}>{tr('remote.openAll')}</button>
            </div>
          </div>
        )}
        <div className="order__foot">
          {(onRemote || !remote) && <label className="btn btn--ghost attach" htmlFor="o-file">
            <Paperclip size={16} aria-hidden /> {tr('quickRequest.attachments')}
            <input id="o-file" type="file" accept={onRemote ? undefined : 'image/*'} multiple className="sr" onChange={(e) => addFiles(e.target.files)} />
          </label>}
          <span className="order__keys">{tr(onRemote ? 'quickRequest.connectKeys' : 'quickRequest.sendKeys')}</span>{/* 원격지 탭은 주 단추 [접속]과 같은 낱말(R-25·R-58) */}
          {onPlan && !shell && !remote && !pickMode && !onRemote && (
            <button className="btn btn--ghost" disabled={!text.trim() || projectId === 'auto' || planBusy}
              title={projectId === 'auto' ? tr('plan.pickProjectFirst') : tr('plan.compareHint')}
              onClick={() => { setPlanBusy(true); setPlanErr(''); onPlan(projectId, text.trim()).catch((e) => setPlanErr((e as Error).message)).finally(() => setPlanBusy(false)) }}>
              <GitCompareArrows size={16} aria-hidden /> {tr('plan.compare')}
            </button>
          )}
          <button className="btn btn--primary" disabled={onRemote ? !ssh : !ready} onClick={() => submit()}>
            {/* 원격지 탭은 [접속](원격지 설정의 [접속]과 같은 낱말, R-58). 빈 글이면 접속만, 글이 있으면 접속 뒤 그 글을 보낸다 */}
            {tr(onRemote ? 'remote.connect' : 'quickRequest.send')}
          </button>
        </div>
        </div>
      </div>
      {rMenu && (
        <ActionMenu x={rMenu.x} y={rMenu.y} label={tr('remote.menu', { name: showBidi(rMenu.r.name) })} onClose={() => setRMenu(null)}
          groups={remoteMenu(rMenu.r, { connect: () => { const id = rMenu.r.id; onClose(); openRemote(id) }, connectWhy: rMenu.why })} />
      )}
    </div>
  )
}

/** 「원격지」 탭의 원격지 한 줄(라디오). 휴대폰은 길게 누르면 메뉴(onMenu), 컴퓨터는 메뉴 없음 */
function RemotePickRow({ on, disabled, why, onPick, onMenu, children }: { on: boolean; disabled: boolean; why?: string; onPick: () => void; onMenu?: (x: number, y: number) => void; children: ReactNode }) {
  const press = useLongPress((x, y) => onMenu?.(x, y))
  return (
    <button type="button" role="radio" aria-checked={on} disabled={disabled} title={why} className="order__remote" onClick={onPick} {...(onMenu ? press : {})}>
      {children}
    </button>
  )
}
