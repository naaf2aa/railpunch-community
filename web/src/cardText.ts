// 카드 글자(순수 함수, 12/12 정리 E): 상태 이름·에이전트 이름·상태 시간·카드 읽기 이름·답 단추 여부.
// Ticket.tsx(컴포넌트만 내보냄)·대시보드·세션 고르기가 같이 쓴다. 컴포넌트 파일에 두면 개발 중 HMR 경고(only-export-components)가 난다
import { AGENT_LABEL, elapsed, lineOf, shortId, type Ticket } from './model'
import { t as tr } from './i18n/core'
import { stateUnknown } from './reuseTicket'
import { subOnlyN } from './subOnly.ts'
import { remoteInfo } from './remote/registry'
import { taskName } from './agentBadge'
import { isMark } from './marks'
import { quickAsk } from './askRules'

export const STATUS_LABEL: Record<Ticket['status'], string> = {
  dispatching: tr('ticket.dispatching'),
  needs: tr('ticket.needsYou'),
  queued: tr('ticket.queued'),
  running: tr('ticket.working'),
  idle: tr('ticket.idle'),
  done: tr('ticket.done'),
}

/** 상태 이름. 상태를 모르는 셸 세션은 '셸'. */
export const statusLabel = (t: Ticket) => (stateUnknown(t) ? tr('ticket.shellUnknown') : subOnlyN(t) ? tr('ticket.subOnly', { n: subOnlyN(t) }) : STATUS_LABEL[t.status])

/** 에이전트 이름(배지 title·화면 읽기): Claude Code, Codex, 「zsh 셸」 */
export function agentName(agent: Ticket['agent']): string {
  if (agent === 'zsh' || agent === 'bash') return tr('ticket.shellNamed', { name: agent })
  return AGENT_LABEL[agent]
}

/** 상태 시간 글자(12/5 규칙): 지금 상태가 된 뒤 지난 시간. 끝남은 「58분 전」, 대기·나누는 중은 상태 이름 */
export function cardTime(t: Ticket): string {
  if (t.status === 'done' && t.doneAt) return elapsed(t.doneAt) === elapsed(Date.now()) ? tr('ticket.justFinished') : tr('ticket.ago', { elapsed: elapsed(t.doneAt) })
  if (t.status === 'queued') return tr('ticket.queued')
  if (t.status === 'dispatching') return tr('ticket.issuing')
  // 시간은 상태 시간(DESIGN.md): 지금 상태가 된 뒤 지난 시간. 서버가 stateAt을 모르면 만든 시각(W21c)
  const since = t.stateAt ?? t.createdAt
  return elapsed(since) === elapsed(Date.now()) ? tr('ticket.justNow') : elapsed(since)
}

/** 카드 메타 줄의 프로젝트 자리: 원격 세션은 원격지 이름, 프로젝트가 없으면 「목적지 고르는 중」 */
export function cardWhere(t: Ticket): string {
  return t.remote ? (remoteInfo(t.remote)?.name ?? tr('remote.title')) : t.projectId ? lineOf(t.projectId).name : tr('ticket.choosingDestination')
}

/** 카드·대시보드 칸의 화면 읽기 이름·툴팁(12/12): 카드에서 뺀 번호·기기·서버를 여기에 남긴다(「R-03 · M2 · 사진 압축 스크립트 · 일하는 중 4분」) */
export function cardLabel(t: Ticket): string {
  const no = shortId(t.taskLife?.ticket ?? t.id)
  return [t.mac ? tr('mac.sessionAria', { name: t.mac.name, no }) : no, t.remote ? cardWhere(t) : '', taskName(t), `${agentName(t.agent)} · ${statusLabel(t)} ${cardTime(t)}`].filter(Boolean).join(' · ')
    + (t.mac?.off ? ` · ${tr('mac.offShort')}` : '') + (isMark(t.mark) ? tr('marks.ariaMark', { name: tr(`marks.mark_${t.mark}`) }) : '')
}

/** 이 세션에 바로 누를 답 단추가 있나: 권한 요청 고르기·질문 묶음, 또는 세션 질문(railpunch_ask) 빠른 답 */
export function hasAnswer(t: Ticket): boolean {
  if (t.need) return t.need.options.length > 0 || !!t.need.questions
  return !!t.ask && !!quickAsk(t.ask)
}
