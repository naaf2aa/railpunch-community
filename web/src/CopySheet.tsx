import { useEffect, useRef, useState } from 'react'
import { Check, Copy, X } from 'lucide-react'
import { t } from './i18n/core'

/**
 * 셸 글 복사 창. 휴대폰에서는 xterm 화면을 손가락으로 고를 수 없어서,
 * 화면 글을 일반 글자로 띄워 휴대폰 기본 선택(길게 눌러 고르기)으로 복사하게 한다.
 */
export function CopySheet({ text, onClose }: { text: string; onClose: () => void }) {
  const pre = useRef<HTMLPreElement>(null)
  const [done, setDone] = useState(false)
  // 가장 최근 출력이 보이게 맨 아래에서 연다.
  useEffect(() => { if (pre.current) pre.current.scrollTop = pre.current.scrollHeight }, [])
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') onClose() }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])
  const copyAll = async () => {
    try {
      await navigator.clipboard.writeText(text)
    } catch {
      // 클립보드 권한이 없으면 전부 골라 둔다(사용자가 '복사'를 누르면 된다).
      const r = document.createRange()
      if (pre.current) { r.selectNodeContents(pre.current); const sel = getSelection(); sel?.removeAllRanges(); sel?.addRange(r) }
      return
    }
    setDone(true)
    window.setTimeout(() => setDone(false), 1600)
  }
  return (
    <div className="scrim copysheet" role="dialog" aria-modal="true" aria-label={t('copySheet.copyShellText')} onClick={(e) => { if (e.target === e.currentTarget) onClose() }}>
      <div className="copysheet__box">
        <div className="copysheet__head">
          <strong>{t('copySheet.copyShellText')}</strong>
          <span className="copysheet__hint">{t('copySheet.longPressToSelect')}</span>
          <button className="btn btn--ghost btn--icon" onClick={onClose} aria-label={t('copySheet.close')}><X size={18} aria-hidden /></button>
        </div>
        <pre className="copysheet__text" ref={pre} tabIndex={0}>{text || t('copySheet.noOutputYet')}</pre>
        <div className="copysheet__foot">
          <button className="btn btn--primary" onClick={() => void copyAll()} disabled={!text}>
            {done ? <Check size={16} aria-hidden /> : <Copy size={16} aria-hidden />}
            {done ? t('copySheet.copied') : t('copySheet.copyAll')}
          </button>
        </div>
      </div>
    </div>
  )
}
