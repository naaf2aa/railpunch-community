// 상태 아이콘(W70, 디자인 D16 B 「레일」, 사양 아티팩트 「상태 아이콘 W70 사양」, 사용자 결정 12/7).
// 일하는 중·나누는 중은 레일 위를 달리는 점(무한), 확인 필요는 신호 막대가 세 번 깜빡인 뒤 켜진 채 멈춤,
// 대기·쉬는 중은 정지, 끝남만 지금 펀치 구멍 모양. 모두 viewBox 20 격자, 기본 16px. 글자 없이 아이콘만 두는 곳은 label을 준다(W70b).
// 박자 맞추기: 붙는 순간 --rp-phase = -(performance.now() % 1330)ms → 목록의 아이콘이 모두 같은 순간 같은 자리.
// 확인 필요로 바뀔 때만 다시 깜빡이게, 쓰는 쪽에서 key={status}로 붙인다.
import { useState, type CSSProperties, type ReactElement } from 'react'
import { SquareTerminal, Server } from 'lucide-react'
import type { Status } from './model'
import { t as tr } from './i18n/core'

const BEAT = 1330
const RAIL = <path className="r" d="M3 10h14" />

const SHAPE: Record<Status, ReactElement> = {
  dispatching: (
    <>
      <path className="r" d="M3 10h5c2.5 0 3.5-4.5 7-4.5h2M8 10c2.5 0 3.5 4.5 7 4.5h2" />
      <circle className="up" cx="8" cy="10" r="2.8" fill="var(--green)" />
      <circle className="dn" cx="8" cy="10" r="2.8" fill="var(--green)" />
    </>
  ),
  needs: (
    <>
      {RAIL}
      <circle cx="7.5" cy="10" r="3.6" fill="var(--stamp)" />
      <rect className="sig" x="12.5" y="3" width="3" height="14" rx="1.5" fill="var(--stamp)" />
    </>
  ),
  queued: (
    <>
      <path className="r r--wait" d="M3 10h14" />
      <circle className="ring" cx="5.6" cy="10" r="3.4" fill="var(--wait)" stroke="var(--wait-line)" />
    </>
  ),
  running: (
    <>
      {RAIL}
      <circle className="run" cx="10" cy="10" r="3.6" fill="var(--green)" />
    </>
  ),
  idle: (
    <>
      {RAIL}
      <rect x="5" y="14" width="10" height="2.4" rx="1.2" fill="var(--rest-line)" />
      <circle className="ring" cx="10" cy="9.6" r="3.4" fill="var(--rest)" stroke="var(--rest-line)" />
    </>
  ),
  done: (
    <>
      <circle className="ring" cx="10" cy="10" r="5.8" fill="var(--paper)" stroke="var(--steel-3)" />
      <path className="arc" d="M5.7 8.6a4.7 4.7 0 0 1 8.6 0" fill="none" stroke="var(--ink-2)" strokeLinecap="round" opacity=".45" />
    </>
  ),
}

/**
 * label이 있으면 아이콘만 있는 자리(목록 줄 꼬리): role=img·aria-label·title.
 * 없으면 글자와 함께 놓는 자리(머리줄 알약·보드 머리): aria-hidden.
 */
/** still: 움직이지 않는 정지 그림(사이드바 상태 거르기 줄, 사용자 12/7) */
/** unknown: 상태를 알 수 없는 세션(훅 없는 셸, reuseTicket.stateUnknown) — 쉬는 중을 그리지 않고 SquareTerminal ink-2, 움직이지 않음 */
/** 서브에이전트만 일하는 중(1.2.0, DESIGN): 평행한 레일 둘, 위(본 세션)는 비고 아래에 green 점이 같은 박자로 탄다. 두 레일은 만나지 않는다 */
const SUB_ONLY = (
  <>
    <path className="r" d="M3 7h14M3 13h14" />
    <circle className="run" cx="10" cy="13" r="2.8" fill="var(--green)" />
  </>
)

/** 크기 단(12/12 UI 개편 ④, DESIGN 「큰 상태 아이콘」): 모양(20 격자)은 그대로 키우고, 레일·고리·끝남 호 굵기만 크기마다(.rpst--N, styles.css) */
export type IconSize = 14 | 16 | 18 | 20 | 24 | 28 | 32 | 48

/** sub: 서브에이전트만 일하는 중이면 도는 수(subOnlyN). running일 때만 「두 줄」 */
export function StatusIcon({ status, label, size = 16, className = '', still, unknown, sub = 0, remote }: { status: Status; label?: string; size?: IconSize; className?: string; still?: boolean; unknown?: boolean; sub?: number; /** 1.3.0 원격 세션: 알 수 없음 자리에 Server */ remote?: boolean }) {
  const [phase] = useState(() => -(performance.now() % BEAT))
  if (unknown && remote) {
    const name = tr('remote.unknownState')
    return (
      <Server size={size} strokeWidth={1.75} className={`rpst rpst--unk rpst--${size}${className ? ` ${className}` : ''}`}
        {...(label !== undefined ? { role: 'img', 'aria-label': name } : { 'aria-hidden': true })}>
        {label !== undefined && <title>{name}</title>}
      </Server>
    )
  }
  if (unknown) {
    const name = tr('ticket.shellUnknown')
    return (
      <SquareTerminal size={size} strokeWidth={1.75} className={`rpst rpst--unk rpst--${size}${className ? ` ${className}` : ''}`}
        {...(label !== undefined ? { role: 'img', 'aria-label': name } : { 'aria-hidden': true })}>
        {label !== undefined && <title>{name}</title>}
      </SquareTerminal>
    )
  }
  const style = { '--rp-phase': `${phase}ms` } as CSSProperties
  return (
    <svg className={`rpst rpst--${status}${status === 'running' && sub > 0 ? ' rpst--sub' : ''} rpst--${size}${still ? ' rpst--still' : ''}${className ? ` ${className}` : ''}`} viewBox="0 0 20 20" style={style}
      {...(label ? { role: 'img', 'aria-label': label } : { 'aria-hidden': true })}>
      {label && <title>{label}</title>}
      {status === 'running' && sub > 0 ? SUB_ONLY : SHAPE[status]}
    </svg>
  )
}
