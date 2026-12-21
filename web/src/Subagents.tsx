// 서브에이전트 표시(W82, 서버 S51). 읽기 전용 목록((i) 패널에서 연다, 12/12부터 칸·목록 줄의 일하는 수 칩은 없음, 수는 aria·title에),
// 칸 오른쪽 짧은 실선 가지(일하는 것 최대 3개, 움직임 없음, D 판정: 점선은 메시지 선 무늬라 쓰지 않음)
import { ActionMenu } from './ActionMenu'
import { StatusIcon } from './StatusIcon'
import { elapsed, type Subagents } from './model'
import { t as tr } from './i18n/core'

export const subagentsLabel = (sa: Subagents) => tr('dashboard.subagentsRunning', { n: sa.running, total: sa.total })

/** 칸 오른쪽 가장자리 짧은 가지: 8px 실선 + 4px 점(일하는 중 green), 중심 간격 8px(점 사이 틈 4px), 가운데 비움, 최대 3개. 뜻은 숫자·툴팁이 말한다 */
// 칸 세로 가운데는 부모-자식 노선 선 자리라 비운다(D 판정). 1개 -8, 2개 -8·+8, 3개 -16·-8·+8. 자식 없는 칸도 같은 자리
const SLOTS = [[-8], [-8, 8], [-16, -8, 8]]
export function SubagentStubs({ sa }: { sa?: Subagents }) {
  const n = Math.min(3, sa?.running ?? 0)
  if (n <= 0) return null
  return (
    <span className="dsub" aria-hidden>
      {SLOTS[n - 1].map((y) => <span key={y} className="dsub__b" style={{ top: `calc(50% + ${y}px)` }} />)}
    </span>
  )
}

/** 읽기 전용 목록: 최근 20개, 일하는 중이 위. 줄마다 설명 · 종류 · 상태(레일 정지 그림 14px) · 걸린 시간 */
export function SubagentMenu({ sa, x, y, onClose, align = 'left' }: { sa: Subagents; x: number; y: number; onClose: () => void; align?: 'left' | 'right' }) {
  const rows = [...sa.items].reverse().sort((a, b) => Number(b.state === 'running') - Number(a.state === 'running'))
  return (
    <ActionMenu x={x} y={y} align={align} className="amenu--subs" label={tr('dashboard.subagents', { n: sa.total })} onClose={onClose}
      groups={[{ title: tr('dashboard.subagents', { n: sa.total }), items: rows.map((s) => {
        const from = Date.parse(s.startAt)
        const to = s.endAt ? Date.parse(s.endAt) : Date.now()
        return {
          key: s.id, label: s.desc?.trim() || tr('dashboard.subagentNoDesc'),
          // 상태는 아이콘이 말하고(D 판정), 글자는 종류 · 걸린 시간. 상태 이름은 툴팁·화면 읽기용
          sub: [s.type, elapsed(from, to)].filter(Boolean).join(' · '), tip: `${s.desc?.trim() || ''}\n${s.state === 'running' ? tr('dashboard.subagentWorking') : tr('dashboard.subagentDone')}`.trim(),
          icon: <StatusIcon status={s.state === 'running' ? 'running' : 'done'} still size={14} label={s.state === 'running' ? tr('dashboard.subagentWorking') : tr('dashboard.subagentDone')} />,
          keepOpen: true, onSelect: () => {},
        }
      }) }]} />
  )
}
