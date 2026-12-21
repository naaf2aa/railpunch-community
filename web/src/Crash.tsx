import { TriangleAlert } from 'lucide-react'
import { t as tr } from './i18n/core'

/** 뿌리 error boundary의 대체 화면(DESIGN 「화면 오류 대체 화면」, 검토): 짝 맺기와 같은 카드, 아이콘 ink-2·본문 13px, [다시 불러오기]에 처음부터 포커스(Return). 오류 내용은 보이지 않는다 */
export function Crash() {
  return (
    <main className="pair crash" role="alert">
      <div className="pair__card">
        <span className="pair__icon"><TriangleAlert size={22} aria-hidden /></span>
        <h1 className="pair__title">{tr('crash.title')}</h1>
        <p className="pair__text">{tr('crash.body')}</p>
        <button type="button" className="btn btn--primary" autoFocus onClick={() => location.reload()}>{tr('crash.reload')}</button>
      </div>
    </main>
  )
}
