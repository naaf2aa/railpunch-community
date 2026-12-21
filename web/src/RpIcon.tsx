// Railpunch 제품 아이콘(티켓·디스패처·노선 등 Railpunch만의 개념). 일반 동작(복사·닫기 등)은 Lucide를 그대로 쓴다.
// Lucide와 같은 24 격자·선 2·둥근 끝이라 나란히 둬도 어울린다. 원본은 brand/src/icons.mjs.
import { RP_ICONS, type RpIconName } from './rpIcons'

export function RpIcon({ name, size = 18, strokeWidth = 2, className, ...rest }: { name: RpIconName; size?: number; strokeWidth?: number; className?: string } & React.SVGProps<SVGSVGElement>) {
  const icon = RP_ICONS[name]
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg" width={size} height={size} viewBox="0 0 24 24"
      fill="none" stroke="currentColor" strokeWidth={strokeWidth} strokeLinecap="round" strokeLinejoin="round"
      className={className ? `rpicon ${className}` : 'rpicon'} {...rest}
    >
      {icon.d.map((d, i) => <path key={i} d={d} />)}
      {icon.c.map(([cx, cy, r, f], i) => (
        <circle key={`c${i}`} cx={cx} cy={cy} r={r} {...(f ? { fill: 'currentColor', stroke: 'none' } : {})} />
      ))}
    </svg>
  )
}
