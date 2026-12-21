// 설정·원격지 화면의 탭 틀(DESIGN 「설정 탭과 원격지 화면 탭」).
// 넓은 폭: 왼쪽 세로 탭 목록 200px(sticky) + 오른쪽 본문. 좁은 폭: 첫 쪽(첫 탭 내용 + 나머지 탭 들어가는 줄) → 탭 쪽([‹ 설정] 뒤로).
import { useEffect, useRef, type ReactNode } from 'react'
import { ArrowLeft, ChevronLeft, ChevronRight, type LucideIcon } from 'lucide-react'
import { t as tr } from './i18n/core'
import { tabKey } from './settingsTabs'
import { useBackLayer } from './backStack'

/** dot: 할 일 점(6px stamp)의 읽기 이름. 있으면 이름 뒤에 점 */
export interface TabDef<K extends string> { key: K; label: string; icon: LucideIcon; dot?: string }

export function SetTabs<K extends string>({ title, idp, tabs, wide, tab, onTab, page, onPage, onClose, render }: {
  title: string
  /** id 앞붙이(settab·remtab) */
  idp: string
  tabs: TabDef<K>[]
  wide: boolean
  /** 넓은 폭에서 고른 탭 */
  tab: K
  onTab: (k: K) => void
  /** 좁은 폭에서 들어가 있는 탭 쪽(null = 첫 쪽) */
  page: K | null
  onPage: (k: K | null) => void
  onClose: () => void
  render: (k: K) => ReactNode
}) {
  const listRef = useRef<HTMLDivElement>(null)
  const boxRef = useRef<HTMLElement>(null)
  useEffect(() => { boxRef.current?.scrollTo?.({ top: 0 }) }, [page, wide]) // 탭 쪽에 들어가고 나올 때 맨 위에서
  useBackLayer(!wide && page !== null, () => onPage(null)) // 휴대폰 뒤로 가기: 탭 쪽 → 첫 쪽
  const keys = tabs.map((x) => x.key)
  const first = tabs[0]
  const sub = !wide && page !== null ? tabs.find((x) => x.key === page) : undefined
  const head = sub ? (
    <div className="dash__bar">
      <button className="btn btn--ghost btn--sm" onClick={() => onPage(null)}><ChevronLeft size={16} aria-hidden /> {title}</button>
      <h1 className="dash__title">{sub.label}</h1>
    </div>
  ) : (
    <div className="dash__bar">
      <button className="btn btn--ghost btn--sm" onClick={onClose}><ArrowLeft size={16} aria-hidden /> {tr('settings.workspace')}</button>
      <h1 className="dash__title">{title}</h1>
    </div>
  )
  if (wide) {
    const move = (e: React.KeyboardEvent) => {
      const k = tabKey(keys, tab, e.key)
      if (!k) return
      e.preventDefault()
      onTab(k)
      listRef.current?.querySelector<HTMLElement>(`#${idp}-${k}`)?.focus()
    }
    return (
      <section className="settings" aria-label={title} ref={boxRef}>
        {head}
        <div className="settabs">
          <div className="settabs__list" role="tablist" aria-orientation="vertical" aria-label={title} ref={listRef} onKeyDown={move}>
            {tabs.map(({ key, label, icon: Icon, dot }) => (
              <button key={key} type="button" role="tab" id={`${idp}-${key}`} aria-selected={key === tab} aria-controls={`${idp}-panel`} tabIndex={key === tab ? 0 : -1}
                className={`settabs__tab${key === tab ? ' settabs__tab--on' : ''}`} onClick={() => onTab(key)}>
                <Icon size={16} aria-hidden /><span>{label}</span>{dot && <span className="settabs__dot" role="img" aria-label={dot} title={dot} />}
              </button>
            ))}
          </div>
          <div className="settings__body settabs__panel" role="tabpanel" id={`${idp}-panel`} aria-labelledby={`${idp}-${tab}`} key={tab}>{render(tab)}</div>
        </div>
      </section>
    )
  }
  return (
    <section className="settings" aria-label={sub ? `${title} · ${sub.label}` : title} ref={boxRef}>
      {head}
      <div className="settings__body" key={sub?.key ?? ''}>
        {sub ? render(sub.key) : (
          <>
            {render(first.key)}
            {tabs.length > 1 && (
              <nav className="set settabs__rows" aria-label={title}>
                {tabs.slice(1).map(({ key, label, icon: Icon, dot }) => (
                  <button key={key} type="button" className="settabs__row" onClick={() => onPage(key)}>
                    <Icon size={16} aria-hidden /><span>{label}</span>{dot && <span className="settabs__dot" role="img" aria-label={dot} title={dot} />}<ChevronRight size={16} className="settabs__chev" aria-hidden />
                  </button>
                ))}
              </nav>
            )}
          </>
        )}
      </div>
    </section>
  )
}
