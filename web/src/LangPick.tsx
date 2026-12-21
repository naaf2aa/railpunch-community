import { useSyncExternalStore } from 'react'
import { ChevronDown, Languages } from 'lucide-react'
import { LANGS, LANG_NAMES, deviceLang, getLang, onLangChange, savedLang, switchLang, t, type Lang } from './i18n/core'

/** 짝 맺기 전 언어 고르기(DESIGN 「짝 맺기 전 언어 고르기」, 1.3.0 다음 판): 짝 카드 아래 가운데 한 줄.
    Languages 아이콘 + 지금 언어 이름(그 언어로) + ChevronDown, 위에 투명한 네이티브 select를 같은 크기로 겹친다.
    항목은 설정 「언어」와 같고(새 키 없음), 고르면 다시 불러오지 않고 그 자리에서 바꾼다(switchLang) */
export function LangPick() {
  const now = useSyncExternalStore(onLangChange, getLang)
  return (
    <label className="pair__lang">
      <Languages size={14} aria-hidden />
      <span lang={now}>{LANG_NAMES[now]}</span>
      <ChevronDown size={12} aria-hidden />
      <select className="pair__langSel" aria-label={t('settings.language')} value={savedLang()} onChange={(e) => void switchLang(e.target.value as Lang | 'auto')}>
        <option value="auto">{t('settings.languageAuto', { name: LANG_NAMES[deviceLang()] })}</option>
        {LANGS.map((l) => <option key={l} value={l} lang={l}>{LANG_NAMES[l]}</option>)}
      </select>
    </label>
  )
}
