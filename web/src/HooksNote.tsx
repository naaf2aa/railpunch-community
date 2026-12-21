import { ShieldQuestion } from 'lucide-react'
import { t as tr } from './i18n/core'
import { isMono, splitBound } from './hooksTrust.ts'

/** Codex 화면 글은 줄바꿈 없이, HATCH_HOOK은 Geist Mono로(DESIGN 「Codex 훅 다시 믿기 필요」) */
function bound(text: string) {
  return splitBound(text).map((p, i) => (i % 2 ? <span key={i} className={isMono(p) ? 'hooks__bind hooks__cmd' : 'hooks__bind'}>{p}</span> : p))
}
/** 툴팁·화면 읽기 이름: 띠의 넷을 한 문단으로 */
const tip = () => [tr('hooks.head'), `1 ${tr('hooks.step1')}`, `2 ${tr('hooks.step2')}`, tr('hooks.foot'), tr('gate.gateDeadCodex')].join(' ')

/** 목록 셋째 줄·대시보드 칸 둘째 줄: ShieldQuestion 12 + 12px ink-2 한 줄 */
export function HooksLine({ className }: { className: string }) {
  return (
    <span className={`hooks ${className}`} title={tip()} aria-label={tip()}>
      <ShieldQuestion size={12} aria-hidden className="hooks__icon" /><span className="hooks__text">{bound(tr('hooks.line'))}</span>
    </span>
  )
}

/** 세션 화면 터미널 위 띠: paper-2·steel-2, 머리·번호 둘·끝 줄. 단추·닫기 없음, 서버가 풀면 사라진다 */
export function HooksBand() {
  return (
    <div className="hooksband" role="note" aria-label={tip()}>
      <ShieldQuestion size={13} aria-hidden className="hooks__icon" />
      <div className="hooksband__body" aria-hidden>
        <p className="hooksband__head">{tr('hooks.head')}</p>
        <ol className="hooksband__steps">
          <li><span className="hooksband__no">1</span><span>{bound(tr('hooks.step1'))}</span></li>
          <li><span className="hooksband__no">2</span><span>{bound(tr('hooks.step2'))}</span></li>
        </ol>
        {/* 1.3.0: 믿기 전에는 중대 결정 관문(PreToolUse 훅)도 서지 않는다(DESIGN 「결정 관문 꺼짐」 끝 문장). 끝 줄 뒤에 이어 쓴다 */}
        <p className="hooksband__foot">{tr('hooks.foot')} {tr('gate.gateDeadCodex')}</p>
      </div>
    </div>
  )
}
