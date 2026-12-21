import { StatusIcon } from './StatusIcon'
import { RemoteDot } from './remote/RemoteDot'
import { DecideLine } from './gate/DecideCard'
import { remoteInfo } from './remote/registry'
import { subOnlyN } from './subOnly.ts'
import { agentText, badgeText, badgeTone, taskName } from './agentBadge'
import { useState, type CSSProperties } from 'react'
import { Check, Mail, PauseCircle, MessageCircleQuestion, ShieldOff, WifiOff } from 'lucide-react'
import { HooksLine } from './HooksNote'
import { narrow, openInbox } from './inboxRoute'
import { AGENT_LABEL, lineOf, project, shortId, type DispatchMark, type Ticket, type Tier, type TierPick } from './model'
import { askOptionId, quickAsk } from './askRules'
import { locale, t as tr } from './i18n/core'
import { checkLine } from './model'
import { useLongPress } from './TagPicker'
import { tourSaw } from './tourBus'
import { stateUnknown } from './reuseTicket'
import { paint } from './marks'
import { MetaStateName } from './StateName'
import { hasSuggest, PERM_MORE, splitPerm } from './permCard'
import { agentName, cardLabel, cardTime, cardWhere, hasAnswer, statusLabel } from './cardText'


/** 디스패처가 에이전트를 골랐으면 「디스패처: Codex에게 맡김 · 이유」(W50) */
export function dispatchLine(t: Ticket): string | null {
  const d = t.dispatch
  if (!d || d.by !== 'auto' || !(d.agent in AGENT_LABEL)) return null
  const why = reasonText(d)
  return tr('ticket.dispatchLine', { agent: AGENT_LABEL[d.agent] }) + (why ? ` · ${why}` : '')
}

/** 공들이기 이름·툴팁(M1, DESIGN 「공들이기」). 화면에 모델 이름은 쓰지 않는다 */
export const tierName = (k: Tier): string => (k === 'fast' ? tr('tier.fast') : k === 'thorough' ? tr('tier.thorough') : tr('tier.normal'))
export const tierTip = (k: TierPick): string => (k === 'fast' ? tr('tier.tipFast') : k === 'thorough' ? tr('tier.tipThorough') : tr('tier.tipAuto'))

/** 공들이기 배지: 서버가 실제로 쓴 값(model)만 본다(옛 서버는 tier를 무시하므로 meta만으로는 그리지 않음).
 *  보통은 없음. 기본 모델로 돌아갔으면 그 배지가 자리를 대신한다(같은 ink-2 .tk__tag) */
export function TierTag({ t }: { t: Pick<Ticket, 'model'> }) {
  const fb = t.model?.fellBack
  if (fb) return <span className="tk__tag" title={fellTip(fb.code)}>{fb.code.startsWith('effort-') ? tr('tier.fellEffort') : tr('tier.fellBack')}</span>
  // 고급(1.1.0): 서버 짧은 이름(없으면 이름·id)과 강도. 14자를 넘으면 모델 쪽을 줄인다
  if (t.model?.by === 'user') {
    const a = advBadge(t.model)
    if (a) return <span className="tk__tag tk__tag--adv mono" title={a.tip}>{a.text}</span>
  }
  const k = t.model?.tier
  if (k !== 'fast' && k !== 'thorough') return null
  return <span className="tk__tag" title={tierTip(k)}>{tierName(k)}</span>
}

const fellTip = (code: string) => code === 'remembered' ? tr('tier.fellRemembered') : code === 'effort-rejected' ? tr('tier.fellEffortRejected') : code === 'effort-remembered' ? tr('tier.fellEffortRemembered') : tr('tier.fellRejected')
const BADGE_MAX = 14
/** 고급 배지 글자·툴팁. 값은 서버가 준 그대로(모르는 값도 그대로 보인다) */
export function advBadge(m: NonNullable<Ticket['model']>): { text: string; tip: string } | null {
  let model = m.short || m.name || m.model || ''
  const eff = m.effort || ''
  if (!model && !eff) return null
  const room = BADGE_MAX - (eff ? eff.length + 1 : 0)
  if (model && model.length > room) model = `${model.slice(0, Math.max(1, room - 1))}…`
  const tip = [m.name || m.model ? tr('tier.infoModel', { v: m.name || m.model || '' }) : '', eff ? tr('tier.infoEffort', { v: eff }) : ''].filter(Boolean).join(' · ')
  return { text: [model, eff].filter(Boolean).join('·'), tip }
}

/** (i) 공들이기 줄: 「꼼꼼하게 · 알아서 고름: <이유>」 / 「· 프로젝트 기본값」 / 「· 직접 고름」. 이유는 디스패처 말(code model)일 때만 */
export function tierLine(t: Pick<Ticket, 'model' | 'tierMark'>): string | null {
  const fbAny = t.model?.fellBack ? fellTip(t.model.fellBack.code) : ''
  // 고급: 「직접 고름 · 모델 <이름> · 추론 강도 <값>」(서버 값 그대로)
  const adv = t.model?.by === 'user' || !!(t.tierMark?.model || t.tierMark?.effort)
  if (adv) {
    const name = t.model?.name || t.model?.short || t.model?.model || t.tierMark?.model
    const eff = t.model?.effort || t.tierMark?.effort
    return [tr('tier.byUser'), name ? tr('tier.infoModel', { v: name }) : '', eff ? tr('tier.infoEffort', { v: eff }) : '', fbAny].filter(Boolean).join(' · ')
  }
  const k = t.model?.tier ?? t.tierMark?.tier
  if (!k) return null
  const by = t.model?.tierBy || t.tierMark?.by
  const why = t.tierMark?.code === 'model' ? t.tierMark.why : undefined
  const how = by === 'user' ? tr('tier.byUser') : by === 'project' ? tr('tier.byProject') : by === 'auto' ? (why ? tr('tier.byAutoWhy', { why }) : tr('tier.byAuto')) : ''
  return [tierName(k), how, fbAny].filter(Boolean).join(' · ')
}

/** 에이전트를 고른 이유(W86, 서버 S52 agentReason): pref·limit은 화면 언어로, model이나 구조 칸 없음(옛 서버)은 서버 글자 그대로 */
export function reasonText(d: DispatchMark): string | undefined {
  const r = d.reason
  if (r?.code === 'pref') return tr('ticket.reasonPref')
  if (r?.code === 'limit' && r.agent && r.agent in AGENT_LABEL) {
    const at = r.until ? new Date(r.until) : null
    // ISO면 화면 언어 시각으로, 「15:04」 모양(서버 첫 안)이면 그대로
    const until = at && !isNaN(at.getTime()) ? at.toLocaleTimeString(locale(), { hour: 'numeric', minute: '2-digit' }) : /^\d{1,2}:\d{2}$/.test(r.until ?? '') ? r.until! : ''
    return until ? tr('ticket.reasonLimitUntil', { agent: AGENT_LABEL[r.agent], until }) : tr('ticket.reasonLimit', { agent: AGENT_LABEL[r.agent] })
  }
  return d.why
}

export function routeText(t: Ticket): string | null {
  if (!t.route) return null
  const where = t.route.reused ? tr('ticket.sentToIdle', { session: t.route.session }) : tr('ticket.startedInANew')
  const talk = t.route.reused ? ' · ' + (t.route.cleared ? tr('ticket.conversationCleared') : tr('ticket.conversationContinued')) : ''
  if (t.status === 'queued') return t.route.reused ? tr('ticket.goesToWhenIts', { session: t.route.session }) : tr('ticket.goesToANew')
  return `${where}${talk}`
}

/** 노선 동그라미: 프로젝트 글자 하나와 노선 색. */
export function Line({ projectId, size = 'm', remote }: { projectId: string | null; size?: 's' | 'm'; /** 1.3.0 원격 세션: 프로젝트 대신 원격지 동그라미 */ remote?: string }) {
  if (remote) return <RemoteDot color={remoteInfo(remote)?.color} size={size === 's' ? 16 : 20} />
  const l = lineOf(projectId)
  return (
    <span className={`line line--${size}${projectId ? '' : ' line--none'}`} style={{ '--line': l.color } as CSSProperties} aria-hidden>
      {l.letter}
    </span>
  )
}

/**
 * 펀치 구멍 = 상태. 화면에서 색이 있는 것은 이것뿐이다.
 * 빈 고리 대기, 초록 일하는 중, 빨강 답할 것, 뚫린 구멍 끝남.
 */
export function Hole({ status }: { status: Ticket['status'] | 'all' }) {
  return <span className={`hole hole--${status}`} aria-hidden />
}


/** 티켓 셋째 줄: 질문 > 나누는 중 안내 > 확인 멈춤. 없으면 셋째 줄 없음(두 줄 카드).
 *  경로 글자(보낸 곳·디스패처가 고름)와 에이전트 이름은 (i) 「보낸 곳」에서만(W71, 사용자 12/7) */
function subText(t: Ticket): string | null {
  if (t.need) return t.need.question
  if (t.ask) return t.ask.question // 세션 질문(railpunch_ask): 권한 요청과 같은 자리, 빨간 한 줄
  if (t.status === 'dispatching') return tr('ticket.dispatcherIsSplitting')
  return checkLine(t.check) ?? null
}


/** 카드·머리줄의 에이전트 글자(12/12 「색은 프로젝트와 상태에만」): 「Claude」·「Codex」, 셸은 실행 파일 이름 그대로 */
function agentShort(agent: Ticket['agent']): string {
  return agentText(agent) || AGENT_LABEL[agent]
}

/** 에이전트 글자(12px 400 ink-2, 색 배지·색 점 없음). 이름 전체는 툴팁 */
export function AgentText({ agent, className = '' }: { agent: Ticket['agent']; className?: string }) {
  return <span className={`agtext${className ? ` ${className}` : ''}`} title={agentName(agent)}>{agentShort(agent)}</span>
}

/** 에이전트 배지(W71, D17). 12/12부터 웹 카드·목록·대시보드·머리줄에서는 쓰지 않는다(AgentText). iOS가 옮길 때까지 남김 */
export function AgentBadge({ agent, size = 's' }: { agent: Ticket['agent']; size?: 's' | 'l' }) {
  const name = agentName(agent)
  return <span className={`ab ab--${badgeTone(agent)}${size === 'l' ? ' ab--l' : ''}`} role="img" aria-label={name} title={name}>{badgeText(agent)}</span>
}

/**
 * 요청 하나 = 티켓 한 장. 오른쪽 꼬리를 절취선과 반원 홈으로 떼어 두고, 꼬리에 펀치 구멍(상태)과 경과 시간.
 * 목록의 티켓(size l). 답을 기다리면 그 자리에서 답한다. 나무 작은 줄(s)은 쓰는 곳이 없어 12/12에 지웠다.
 */
export function TicketCard({ t, size, selected, onPick, onAnswer, onMenu, pick, viewing }: {
  t: Ticket
  size: 'l'
  selected: boolean
  /** 줄 단추 누름. 목록은 ⌘·⇧ 고르기를 위해 이벤트를 함께 받는다 */
  onPick: (id: string, e?: React.MouseEvent) => void
  /** 고르기 모드(세션 여러 개 고르기): 이 줄을 골랐나. 모드가 아니면 undefined */
  pick?: boolean
  /** 고르기 모드에서 지금 보고 있는 세션이라 고를 수 없는 줄(12/12): 체크 칸을 점선으로 비활성, 마우스·화면 읽기에 까닭을 알린다 */
  viewing?: boolean
  onAnswer?: (t: Ticket, optionId: string) => void
  /** 오른쪽 클릭·길게 누르기 → 「태그…」(W62) */
  onMenu?: (t: Ticket, x: number, y: number) => void
}) {
  const press = useLongPress((x, y) => onMenu?.(t, x, y))
  const menu = onMenu ? press : undefined
  const asks = t.pending?.filter((m) => !m.human && !m.auto).length ?? 0 // 보내기 전 확인을 기다리는 것만(12/12). 사람이 줄 세운 입력(human, 검토)·자동 전달 예정(auto)은 세지 않는다
  const l = lineOf(t.projectId)
  // 종이 색(프로젝트, 원격 세션은 원격지 tint — 1.3.0 ③)·강조(티켓), 1.2.0: 본문에만 칠하고 떼는 칸은 paper 그대로(styles.css .tk--tint·.tk--mark)
  const pt = paint(t.remote ? remoteInfo(t.remote)?.tint : project(t.projectId)?.tint, t.mark, t.status === 'done', 'tk')
  const picking = pick !== undefined
  const cls = `tk tk--${size} tk--${t.status}${selected ? ' tk--sel' : ''}${picking ? ' tk--picking' : ''}${pick ? ' tk--picked' : ''}${t.mac?.off ? ' tk--off' : ''}${pt.cls}`
  const style = { '--line': l.color, ...pt.vars } as CSSProperties
  const no = shortId(t.taskLife?.ticket ?? t.id)
  const name = taskName(t)
  const where = cardWhere(t)
  const label = cardLabel(t)
  // 다른 Mac 세션(여러 Mac): 목록 줄은 12/12부터 끊기면 번호 앞 WifiOff만(빨강은 아이콘), 상태 아이콘은 정지 그림(DESIGN 「여러 Mac」)
  // 메시지 수(12/12): 보내기 전 확인을 기다리는 메시지가 있을 때만 메타 줄 끝(번호 앞). 휴대폰에서 누르면 메시지함(W32)
  const msgTag = asks > 0 ? <span className="tk__msg num" title={tr('ticket.anotherSessionWantsTo')} onClick={(e) => { if (narrow()) { e.stopPropagation(); openInbox(t.id) } }} aria-label={tr('ticket.messages', { n: asks })}><Mail size={12} aria-hidden />{asks}</span> : null
  const stub = (
    <span className="tk__stub">
      {/* 상태 아이콘(W70 B 레일): 아이콘만 있는 자리라 role=img·라벨. key로 상태가 바뀔 때만 다시 붙인다(확인 필요 세 번 깜빡임) */}
      <StatusIcon key={t.status} status={t.status} size={20} className="rpst--tear" label={statusLabel(t)} still={t.mac?.off} unknown={stateUnknown(t)} sub={subOnlyN(t)} remote={!!t.remote} />
      {/* 원격 진행률(DESIGN ⑤): 시간 위 「42%」 mono 11 + 32×2 막대. 알 수 없으면 그리지 않는다 */}
      {t.remote && typeof t.progress === 'number' && t.status !== 'done' && (
        <span className="tk__prog" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={t.progress} aria-label={tr('remote.progress')}>
          <span className="tk__progNum mono">{t.progress}%</span>
          <span className="tk__progBar"><span style={{ width: `${Math.max(0, Math.min(100, t.progress))}%` }} /></span>
        </span>
      )}
      <span className="tk__time num">{cardTime(t)}</span>
    </span>
  )

  // 고르기 모드 동안 빠른 답 단추는 숨기고 질문 글만 둔다(허락·결정은 일괄로 하지 않는 선, 줄을 눌러도 답이 되지 않게)
  const answer = !picking && !!onAnswer && hasAnswer(t)
  return (
    <li className={cls} style={style} data-key={t.id} {...menu}>
      {/* 고르기 모드에서는 줄 단추 누름이 고르기·풀기라 aria-pressed가 고름을 말한다(listbox·aria-selected는 쓰지 않음, 줄 안에 다른 단추가 있어서) */}
      <button className="tk__hit" onClick={(e) => { if (!picking) tourSaw('open'); onPick(t.id, e) }} aria-pressed={picking ? pick : selected}
        aria-label={picking && viewing ? `${label} · ${tr('bulk.viewingBlocked')}` : label} title={picking && viewing ? tr('bulk.viewingBlocked') : label}>
        {picking && <span className={`tk__check${pick ? ' tk__check--on' : ''}${viewing && !pick ? ' tk__check--off' : ''}`} aria-hidden>{pick && <Check size={12} strokeWidth={3} />}</span>}
        <span className="tk__main">
          {/* 12/12 줄 차례: 작업명(두 줄까지) → 메타(프로젝트 · 에이전트 · [메시지 수] · 번호) → [셋째 줄]. 배지·Mac 칩·태그·공들이기·밖에서 연 세션·서브에이전트 수·첨부는 상세로 */}
          <span className="tk__text">{name}</span>
          <span className="tk__meta">
            <MetaStateName status={t.status} on={!stateUnknown(t)} />
            <Line projectId={t.projectId} size="s" remote={t.remote} />
            <span className="tk__proj">{where}</span>
            <span className="tk__dot" aria-hidden>·</span>
            <AgentText agent={t.agent} />
            {msgTag && <><span className="tk__dot" aria-hidden>·</span>{msgTag}</>}
            <span className="tk__dot" aria-hidden>·</span>
            {t.mac?.off && <WifiOff size={12} className="tk__off" aria-hidden />}
            <span className="tk__no mono">{no}</span>
          </span>
          {/* 셋째 줄 차례(개발총괄, 대시보드와 같음): 중대 결정 > 결정 관문 꺼짐 > Codex 훅 믿기 > 질문·나누는 중·확인 멈춤 > 「질문?」 짐작 */}
          {t.need?.kind === 'decide' ? <span className="tk__sub"><DecideLine need={t.need} /></span>
          : t.gateDead && t.status !== 'done' ? <span className="tk__sub tk__dead"><ShieldOff size={12} className="tk__subIcon" aria-hidden />{tr('gate.gateDead')}</span>
          : t.hooksTrust ? <HooksLine className="tk__sub tk__hooks" />
          : subText(t) ? <span className={`tk__sub${t.need || t.ask ? ' tk__sub--q' : ''}`}>{!t.need && t.status !== 'dispatching' && checkLine(t.check) && <PauseCircle size={13} className="tk__subIcon" aria-hidden />}<span className="tk__subText">{subText(t)}</span></span>
          : t.askGuess && <span className="tk__sub tk__guess" title={tr('ask.guessTip')}><MessageCircleQuestion size={12} className="tk__subIcon" aria-hidden />{tr('ask.guess')}</span>}
        </span>
        {stub}
      </button>
      {answer && (
        <div className="tk__answer" role="group" aria-label={tr('ticket.replyTo', { shortId: shortId(t.taskLife?.ticket ?? t.id) })}>
          <AnswerButtons t={t} onAnswer={onAnswer!} onOpen={(id) => onPick(id)} />
        </div>
      )}
    </li>
  )
}


/** 확인 필요 답 단추(목록 줄은 작게, 대시보드 확인 필요 띠는 보통 sm={false}). 권한은 허용·거절 + 더 보기(12/12 ③).
 *  질문 묶음은 「열어서 답하기」, 세션 질문은 짧은 고르기 2개까지 그 단추, 아니면 「답하기」 */
export function AnswerButtons({ t, onAnswer, onOpen, sm = true }: { t: Ticket; onAnswer: (t: Ticket, optionId: string) => void; onOpen: (id: string) => void; sm?: boolean }) {
  const s = sm ? ' btn--sm' : ''
  if (t.need) {
    if (t.need.questions) return <button className={`btn${s} btn--primary`} onClick={() => onOpen(t.id)}>{tr('choice.openToAnswer')}</button>
    // 권한 요청(③): [허용] [거절](작게)만, Claude 제안이 하나라도 있으면 글자 단추 「더 보기」 — 세션 화면을 열고 띠의 더 보기를 펼친다.
    // 폴더 기억 단추는 폴더 경로를 보고 누르게 세션 화면에만 둔다
    if (t.need.kind === 'permission' && t.need.options.length > 0) {
      const main = splitPerm(t.need.options).main.filter((o) => !o.remember)
      return <>{main.map((o) => <button key={o.id} className={`btn${s}${o.primary ? ' btn--primary' : ''}`} onClick={() => onAnswer(t, o.id)}>{o.label}</button>)}
        {hasSuggest(t.need.options) && <button type="button" className="linkbtn ansmore" onClick={() => onAnswer(t, PERM_MORE)}>{tr('perm.more')}</button>}</>
    }
    return <>{t.need.options.map((o) => <button key={o.id} className={`btn${s}${o.primary ? ' btn--primary' : ''}`} onClick={() => onAnswer(t, o.id)}>{o.label}</button>)}</>
  }
  const quick = t.ask ? quickAsk(t.ask) : null
  if (!quick) return null
  return quick.kind === 'buttons'
    ? <>{quick.options.map((o, i) => <button key={i} className={`btn${s}`} onClick={() => onAnswer(t, askOptionId(i))}>{o}</button>)}</>
    : <button className={`btn${s} btn--primary`} onClick={() => onAnswer(t, askOptionId('open'))}>{tr('ask.reply')}</button>
}

/** 티켓 번호 옆: Claude 세션 간 메시지 주소(다른 세션이 이 이름으로 보낸다)와, 다르면 /rename 이름.
 *  제목과 같은 것은 숨긴다(백그라운드 세션은 자동 제목이 주소라 겹친다). 목록에서는 길면 말줄임,
 *  상세 화면(full)에서는 전체를 보인다. */
export function SessionTags({ t, full }: { t: Pick<Ticket, 'peer' | 'sessionName' | 'text'>; full?: boolean }) {
  const same = (a?: string, b?: string) => !!a && !!b && a.trim().toLowerCase() === b.trim().toLowerCase()
  // @주소는 세션 머리줄(full, 눌러 복사)에서만. 목록 줄·대시보드·보드에서는 뺀다(W72, 사용자 12/7). (i)·메뉴 「주소 복사」는 그대로
  const peer = full && t.peer && !same(t.peer, t.text) ? t.peer : undefined
  const name = t.sessionName && !same(t.sessionName, peer) && !same(t.sessionName, t.text) ? t.sessionName : undefined
  const full_ = full ? ' tk__name--full' : ''
  return (
    <>
      {peer && <CopyPeer peer={peer} />}
      {name && <span className={`tk__sname${full_}`} title={tr('ticket.sessionNameTip', { name })}>{name}</span>}
    </>
  )
}

/** 상세 화면 @주소: 글자 자체를 누르면 복사(W67, 따로 있던 복사 단추를 없앰). 버튼이라 Enter·Space도 되고, 복사되면 1.5초 체크와 「복사됨」 */
function CopyPeer({ peer }: { peer: string }) {
  const [done, setDone] = useState<'' | 'ok' | 'fail'>('')
  const copy = async () => {
    // 클립보드 권한이 없거나 막히면 같은 자리에 「복사 못 함」(디자인 권고: 반응이 없으면 됐는지 알 수 없다)
    try { await navigator.clipboard.writeText(peer); setDone('ok') } catch { setDone('fail') }
    setTimeout(() => setDone(''), 1500)
  }
  return (
    <button type="button" className={`tk__name tk__peer tk__name--full tk__peerbtn mono${done === 'ok' ? ' tk__peerbtn--done' : ''}`} onClick={() => void copy()}
      aria-label={done === 'ok' ? tr('ticket.peerCopied') : done === 'fail' ? tr('ticket.copyFailed') : tr('ticket.copyPeer', { peer })} title={`${tr('ticket.peerTip', { peer })} · ${tr('ticket.clickToCopy')}`}>
      @{peer}
      {done === 'ok' && <><Check size={13} aria-hidden className="tk__peerok" /><span className="tk__peerdone" role="status">{tr('ticket.copiedShort')}</span></>}
      {done === 'fail' && <span className="tk__peerdone" role="status">{tr('ticket.copyFailed')}</span>}
    </button>
  )
}
