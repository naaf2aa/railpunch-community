// 빈 화면(세션이 하나도 없는 대시보드·목록, 12/12 UI 개편 ④): 일하는 중 정지 그림 48 + 범례 한 줄 + 지금 빈 화면 글.
// 세션이 없는 화면이라 움직이지 않는다(움직이는 아이콘은 지금 이 세션의 상태에만). 아이콘은 aria-hidden, 뜻은 글이 맡는다
import type { ReactNode } from 'react'
import { StatusIcon } from './StatusIcon'
import { t as tr } from './i18n/core'

export function EmptyRail({ children }: { children?: ReactNode }) {
  return (
    <div className="erail">
      <StatusIcon status="running" size={48} still />
      <p className="erail__legend">{tr('dashboard.emptyLegend')}</p>
      {children}
    </div>
  )
}
