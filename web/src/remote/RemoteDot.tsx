// 원격지 동그라미(DESIGN 「원격지는 프로젝트 자리에 선다」): 노선 6색 중 원격지 색 + 안쪽 Server 10px 흰색.
import { Server } from 'lucide-react'
import { remoteHex } from './rules'
import './remote.css'

export function RemoteDot({ color, size = 18, title }: { color?: string; size?: number; title?: string }) {
  return (
    <span className="rdot" style={{ background: remoteHex(color), width: size, height: size }} title={title} aria-hidden={title ? undefined : true}>
      <Server size={10} strokeWidth={2.2} aria-hidden />
    </span>
  )
}
