// 설정 탭 여섯·원격지 화면 탭 셋(DESIGN 「설정 탭과 원격지 화면 탭」, 1.3.0 다음 판). 판정만 모은 순수 파일(node 시험).

export const SET_TABS = ['general', 'notify', 'devices', 'agents', 'privacy', 'about'] as const
export type SetTab = (typeof SET_TABS)[number]

/** 설정 칸(id set-<칸>)이 어느 탭에 있나. ?settings=<칸>·업데이트 카드 [전체 보기](notes)가 그 탭을 연다 */
export const SECTION_TAB: Record<string, SetTab> = {
  screen: 'general', lang: 'general', sound: 'general',
  notify: 'notify',
  phone: 'devices', gate: 'devices', macs: 'devices', // gate: 본인 확인(ui22, 12/13 원격지 화면에서 옮김). 휴대폰은 「이 기기의 본인 확인」
  tier: 'agents', decide: 'agents', // decide: 중대 결정 확인(Mac 스위치). 휴대폰은 「에이전트」 탭이 없어 일반(첫 쪽 띠)
  pii: 'privacy',
  mac: 'about', license: 'about', notes: 'about',
}

/** 칸이 하나도 없는 탭은 숨긴다: 휴대폰 웹은 「에이전트」(공들이기, Mac 화면만)가 없다. 「기기」는 휴대폰에서도 「이 기기 지문」 한 칸으로 둔다 */
export const tabsFor = (phone: boolean): SetTab[] => SET_TABS.filter((t) => !(phone && t === 'agents'))

/** 넓은 폭: Mac 화면이고 창 폭 760px 이상. 그 밖(좁은 Mac 창·휴대폰 웹)은 첫 쪽 + 들어가는 줄 */
export const WIDE_MIN = 760
export const isWide = (width: number, phone: boolean) => !phone && width >= WIDE_MIN

/** 넓은 폭에서 열 탭: 바로 갈 칸이 든 탭 → 기억한 탭(rp.setTab) → 일반. 그 화면에 없는 탭이면 일반 */
export function wideTab(o: { focus?: string | null; saved?: string | null; phone: boolean }): SetTab {
  const list = tabsFor(o.phone)
  const f = o.focus ? SECTION_TAB[o.focus] : undefined
  if (f) return list.includes(f) ? f : 'general'
  if (o.saved && (list as string[]).includes(o.saved)) return o.saved as SetTab
  return 'general'
}
/** 좁은 폭에서 들어가 있을 쪽: 늘 첫 쪽(null)에서 연다(기억하지 않음). 바로 갈 칸이 있으면 그 탭 쪽(첫 쪽 = 일반 칸이면 첫 쪽) */
export function narrowPage(o: { focus?: string | null; phone: boolean }): SetTab | null {
  const f = o.focus ? SECTION_TAB[o.focus] : undefined
  return f && f !== 'general' && tabsFor(o.phone).includes(f) ? f : null
}

const KEY = 'rp.setTab'
export const savedTab = (s: Pick<Storage, 'getItem'> = localStorage) => { try { return s.getItem(KEY) } catch { return null } }
export const saveTab = (t: string, s: Pick<Storage, 'setItem'> = localStorage) => { try { s.setItem(KEY, t) } catch { /* 저장 못 해도 탭은 바뀐다 */ } }

/** 세로 탭 목록 키: ↑↓는 옆 탭(끝에서 돌기), Home·End는 처음·끝. 다른 키는 null */
export function tabKey<T>(list: readonly T[], cur: T, key: string): T | null {
  const i = list.indexOf(cur)
  if (key === 'ArrowDown') return list[(i + 1) % list.length]
  if (key === 'ArrowUp') return list[(i - 1 + list.length) % list.length]
  if (key === 'Home') return list[0]
  if (key === 'End') return list[list.length - 1]
  return null
}

// ---- 원격지 화면 탭 둘: 원격지(그룹 머리 포함) · 키. 늘 「원격지」로 연다(기억하지 않음). 본인 확인은 설정 「기기」 탭(ui22) ----
export const REMOTE_TABS = ['remotes', 'keys'] as const
export type RemoteTab = (typeof REMOTE_TABS)[number]
export const remoteTab = (focus?: string | null): RemoteTab => ((REMOTE_TABS as readonly string[]).includes(focus ?? '') ? (focus as RemoteTab) : 'remotes')
