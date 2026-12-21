// 처음 다섯 번 상태 이름(⑦)의 화면 쪽: 기기 하나에 셈 하나(stateNames.ts), 앱이 앞에 나올 때마다 새 한 번.
import { useEffect, useSyncExternalStore } from 'react'
import { createStateNames, type NameMode } from './stateNames'
import { STATUS_LABEL } from './cardText'
import type { Status } from './model'

const store = (() => { try { return localStorage } catch { return null } })()
export const stateNames = createStateNames(store)
if (typeof document !== 'undefined') {
  document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'visible') stateNames.startVisit() })
}

/** 이 자리에 붙일 상태 이름(안 붙이면 null). on=false인 자리(셸·원격처럼 상태를 모름)는 늘 null. 그리면 그 상태를 센다 */
export function useStateName(status: Status, on = true): string | null {
  useSyncExternalStore(stateNames.subscribe, stateNames.version)
  const show = on && stateNames.shows(status)
  useEffect(() => { if (show) stateNames.saw(status) }, [show, status])
  return show ? STATUS_LABEL[status] : null
}

/** 설정 「상태 이름」 값 */
export function useNameMode(): [NameMode, (m: NameMode) => void] {
  useSyncExternalStore(stateNames.subscribe, stateNames.version)
  return [stateNames.mode(), stateNames.setMode]
}
