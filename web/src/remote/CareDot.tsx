// 사이드바·휴대폰 거르기 시트·요청 창 「원격지」 탭 줄의 6px 점(DESIGN 「원격지 상태 점」): 할 일은 채운 stamp, 마지막 접속 실패는 빈 고리
import { remoteCare, type RemoteLike } from './rules'
import { careText } from './text'

export function CareDot({ r }: { r: RemoteLike }) {
  const c = remoteCare(r)
  if (!c) return null
  const text = careText(r, c)
  return <span className={`rcare${c === 'fail' ? ' rcare--fail' : ''}`} title={text} role="img" aria-label={text} />
}
