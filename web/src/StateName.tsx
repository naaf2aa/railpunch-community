// 처음 다섯 번 상태 이름(⑦): 세션 목록 줄·대시보드 칸 줄은 메타 줄 맨 앞에 이름 12px 600 ink + 「 · 」, 세션 머리줄은 아이콘 오른쪽 13px ink-2.
// 12px 이하 아이콘 자리·띠 건·나무 칸·거르기·위젯 등에는 쓰지 않는다(쓰는 쪽에서 고름)
import { useStateName } from './useStateName'
import type { Status } from './model'

export function MetaStateName({ status, on = true, group }: { status: Status; on?: boolean; /** 주면 이름과 「·」를 이 class의 span 한 마디로 묶는다(꺾여도 「·」가 줄 머리로 가지 않게) */ group?: string }) {
  const n = useStateName(status, on)
  if (!n) return null
  const inner = <><span className="stname">{n}</span><span className="tk__dot" aria-hidden>·</span></>
  return group ? <span className={group}>{inner}</span> : inner
}

export function HeadStateName({ status, on = true }: { status: Status; on?: boolean }) {
  const n = useStateName(status, on)
  return n ? <span className="stname stname--head">{n}</span> : null
}
