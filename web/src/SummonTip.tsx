import { useEffect, useState } from 'react'
import { X } from 'lucide-react'
import { t as tr } from './i18n/core'
import { hotkeySpoken } from './summonTipRules'

/** ⌥Space 처음 안내 카드(DESIGN ui34): 업데이트 카드(.upd) 꼴, 초점을 가져가지 않고 Esc로 닫지 않는다.
 *  leaving이면 120ms 페이드로 사라진다(부르기 창이 열려 끝났을 때, 줄인 움직임이면 CSS가 바로) */
export function SummonTip({ hotkey, leaving, onClose }: { hotkey: string; leaving?: boolean; onClose: () => void }) {
  const title = tr('summonTip.title')
  const [say, setSay] = useState('')
  // 뜰 때 화면 읽기에 한 번(polite): 제목과 키 이름
  useEffect(() => { const id = window.setTimeout(() => setSay(`${title} · ${hotkeySpoken(hotkey)}`), 400); return () => clearTimeout(id) }, [title, hotkey])
  return (
    <section className={`upd stip${leaving ? ' stip--out' : ''}`} role="region" aria-label={title}>
      <span className="sr" aria-live="polite">{say}</span>
      <div className="upd__head">
        <h2>{title}</h2>
        <button type="button" className="btn btn--ghost btn--icon btn--sm stip__x" onClick={onClose} aria-label={tr('summonTip.close')} title={tr('summonTip.close')}><X size={14} aria-hidden /></button>
      </div>
      <p className="stip__keyrow"><kbd className="stip__key" aria-label={hotkeySpoken(hotkey)}>{hotkey}</kbd></p>
      <p className="stip__say">{tr('summonTip.body')}</p>
      <div className="stip__foot">
        <span className="stip__where">{tr('summonTip.where')}</span>
        <button type="button" className="btn btn--primary btn--sm" onClick={onClose}>{tr('summonTip.ok')}</button>
      </div>
    </section>
  )
}
