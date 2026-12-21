import { useEffect, useState } from 'react'
import { Share, SquarePlus } from 'lucide-react'
import { t as tr } from './i18n/core'
import { addHomeKind, androidMenu, canInstall, installApp, onAddHome } from './addHome'

/** 「홈 화면에 추가해 두세요」 카드. .promo 자리·모양(휴대폰은 FAB 위). 초점을 가져가지 않는다 */
export function AddHomeCard({ onClose }: { onClose: () => void }) {
  const [, bump] = useState(0)
  useEffect(() => onAddHome(() => bump((n) => n + 1)), [])
  const kind = addHomeKind(navigator.userAgent, canInstall())
  if (!kind) return null
  const menu = kind.startsWith('android') ? androidMenu(navigator.userAgent) : null
  const say = menu ? tr(`addHome.${menu}`) : tr(`addHome.say_${kind.replace('-', '_') as 'ios_safari' | 'ios_other' | 'android_install' | 'android_other'}`)
  // iPhone Safari 문구의 {share} 자리에 공유 아이콘 14px
  const parts = say.split('{share}')
  return (
    <aside className="promo addhome" role="region" aria-labelledby="addhome-title">
      <div className="promo__head">
        <SquarePlus size={16} className="addhome__icon" aria-hidden />
        <h2 id="addhome-title">{tr('addHome.title')}</h2>
      </div>
      <p className="promo__say">
        {parts.map((p, i) => (
          <span key={i}>{p}{i < parts.length - 1 && <Share size={14} className="addhome__share" role="img" aria-label={tr('addHome.shareButton')} />}</span>
        ))}
      </p>
      {menu && <p className="promo__say">{tr('addHome.appsOnly')}</p>}
      <div className="promo__foot">
        <button type="button" className="btn btn--ghost btn--sm" onClick={onClose}>{tr('addHome.close')}</button>
        {kind === 'android-install' && (
          <button type="button" className="btn btn--primary btn--sm" onClick={() => void installApp().then(onClose)}>{tr(menu ? 'addHome.installApp' : 'addHome.install')}</button>
        )}
      </div>
    </aside>
  )
}
