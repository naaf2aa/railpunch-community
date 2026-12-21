// 원격지 id → 이름·색(세션 줄·머리·대시보드가 프로젝트 자리에 쓴다). useRemotes가 채운다. 모르면 meta.text의 이름 없이 「원격지」
import { showBidi } from './rules'
type Info = { name: string; color?: string; /** 거쳐 가는 원격지 id(끝 이유 글에 이름을 쓴다) */ jump?: string; /** 티켓 종이 색(③, 프로젝트 tint와 같은 값) */ tint?: string }
const MAP = new Map<string, Info>()
const subs = new Set<() => void>()
export function setRemoteInfo(list: { id: string; name: string; color?: string; jump?: string; tint?: string }[]) {
  MAP.clear()
  for (const r of list) MAP.set(r.id, { name: showBidi(r.name), color: r.color, jump: r.jump || undefined, tint: r.tint || undefined }) // 그릴 이름(양방향 문자는 ⟪U+…⟫). 모델 값은 원문
  subs.forEach((f) => f())
}
export const remoteInfo = (id?: string | null): Info | undefined => (id ? MAP.get(id) : undefined)
export const onRemoteInfo = (f: () => void) => { subs.add(f); return () => { subs.delete(f) } }
