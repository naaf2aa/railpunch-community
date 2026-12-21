import { t } from './i18n/core'
/**
 * 탭 옆 개수. 예전 플랩식 안내판 대신 고정폭 숫자 하나(12/4 개편, unslop vercel-monochrome).
 * alert는 내 답을 기다리는 수(빨강), 0은 흐리게.
 */
export function Flap({ n, alert = false }: { n: number; alert?: boolean }) {
  const tone = n === 0 ? ' cnt--zero' : alert ? ' cnt--alert' : ''
  return (
    <span className={`cnt num${tone}`} aria-label={t('flap.item', { n })}>
      {n}
    </span>
  )
}
