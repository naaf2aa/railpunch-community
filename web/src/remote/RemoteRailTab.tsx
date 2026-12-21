// 사이드바 「원격지」 칸·휴대폰 거르기 시트 「원격지」 칸의 한 줄(DESIGN 「원격지 상태 점·…」):
// 원격지 동그라미 + 이름 + (할 일 있으면 6px stamp 점, 마지막 접속 실패면 6px 빈 고리) + 세션 수. 누르면 그 원격지만, 다시 누르면 풀기.
// 오른쪽 클릭·길게 누르기·메뉴 키로 원격지 메뉴(휴대폰은 「새로 접속」 하나, App의 remoteMenu가 가름)
import { useLongPress } from '../TagPicker'
import { Flap } from '../Flap'
import { Line } from '../Ticket'
import { isMenuKey } from './remoteMenu'
import { remoteCare, showBidi, type RemoteLike } from './rules'
import { careText } from './text'

export function RemoteRailTab({ r, n, on, onPick, onMenu }: {
  r: RemoteLike & { id: string; name: string }
  n: number
  on: boolean
  onPick: () => void
  onMenu: (x: number, y: number, right?: boolean) => void
}) {
  const press = useLongPress((x, y) => onMenu(x, y))
  const care = remoteCare(r)
  const text = careText(r, care)
  return (
    <button type="button" className={`tab${on ? ' tab--on' : ''}`} aria-pressed={on} {...press}
      aria-label={care ? `${showBidi(r.name)} · ${text}` : undefined}
      onKeyDown={(e) => { if (isMenuKey(e)) { e.preventDefault(); const b = e.currentTarget.getBoundingClientRect(); onMenu(b.right, b.bottom + 4, true) } }}
      onClick={onPick}>
      <Line projectId={null} remote={r.id} size="s" />
      <span className="tab__name">{showBidi(r.name)}</span>
      {care && <span className={`rcare${care === 'fail' ? ' rcare--fail' : ''}`} title={text} aria-hidden />}
      <Flap n={n} />
    </button>
  )
}
