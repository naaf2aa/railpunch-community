// 처음 다섯 번은 상태 아이콘 옆에 이름을 붙인다(12/12 사용자 결정 ⑦, DESIGN 「처음 다섯 번은 이름을 붙인다」).
// 기기마다, 상태 모양마다(확인 필요·일하는 중·대기·쉬는 중·끝남, 나누는 중은 일하는 중에 셈), 화면은 묶어서 센다.
// 한 번 = 앱이 앞에 나온 한 번(처음 열기, visibilitychange → visible). 그 한 번 동안 이름이 어디서든 하나라도 보였으면 그 상태를 1 올린다.
// 다섯이 된 상태는 다음 번부터 붙이지 않는다. 같은 한 번 안에서는 셈이 다섯이 되어도 붙은 이름을 떼지 않는다(그 한 번의 시작 때 정한 값을 씀).
// 저장: localStorage rp.stateNameSeen({"needs":3,…}), rp.stateNames(first5 | always | never). 서버·다른 기기와 맞추지 않고, 로그아웃·짝 풀기에도 지우지 않는다.
import type { Status } from './model'

export type NameShape = 'needs' | 'running' | 'queued' | 'idle' | 'done'
export type NameMode = 'first5' | 'always' | 'never'
export const NAME_TIMES = 5
export const SEEN_KEY = 'rp.stateNameSeen'
export const MODE_KEY = 'rp.stateNames'
const SHAPES: readonly NameShape[] = ['needs', 'running', 'queued', 'idle', 'done']

export const shapeOf = (s: Status): NameShape => (s === 'dispatching' ? 'running' : s)

interface Store { getItem(k: string): string | null; setItem(k: string, v: string): void }

/** 셈 하나(기기 하나). 시험에서는 가짜 저장소를 넣는다 */
export function createStateNames(store: Store | null) {
  const read = <T,>(k: string, d: T): T => { try { const v = store?.getItem(k); return v == null ? d : (JSON.parse(v) as T) } catch { return d } }
  const write = (k: string, v: unknown) => { try { store?.setItem(k, JSON.stringify(v)) } catch { /* 저장이 막혀도 화면은 돈다 */ } }
  const readMode = (): NameMode => { try { const v = store?.getItem(MODE_KEY); return v === 'always' || v === 'never' ? v : 'first5' } catch { return 'first5' } }
  const readSeen = (): Partial<Record<NameShape, number>> => { const v = read<unknown>(SEEN_KEY, {}); return v && typeof v === 'object' ? (v as Partial<Record<NameShape, number>>) : {} }

  let mode = readMode()
  let open = new Set<NameShape>() // 이번 한 번에 이름을 붙이는 상태(시작 때 정함)
  let counted = new Set<NameShape>() // 이번 한 번에 이미 센 상태
  let version = 0
  const subs = new Set<() => void>()
  const bump = () => { version++; subs.forEach((f) => f()) }

  const startVisit = () => {
    const seen = readSeen()
    open = new Set(SHAPES.filter((s) => (seen[s] ?? 0) < NAME_TIMES))
    counted = new Set()
    bump()
  }
  startVisit()

  return {
    /** 앱이 앞에 나왔다(새 한 번) */
    startVisit,
    mode: () => mode,
    /** 설정 「상태 이름」: 「처음 다섯 번」을 다시 고르면 셈을 0으로 */
    setMode(m: NameMode) {
      mode = m
      try { store?.setItem(MODE_KEY, m) } catch { /* 무시 */ }
      if (m === 'first5') { write(SEEN_KEY, {}); startVisit() } else bump()
    },
    /** 이 상태 이름을 붙일지(그리기 전에 묻는다, 부작용 없음) */
    shows(s: Status): boolean {
      if (mode === 'never') return false
      if (mode === 'always') return true
      return open.has(shapeOf(s))
    },
    /** 이름을 실제로 그렸다: 이번 한 번에 처음이면 그 상태를 1 올린다(「처음 다섯 번」일 때만) */
    saw(s: Status) {
      if (mode !== 'first5') return
      const k = shapeOf(s)
      if (!open.has(k) || counted.has(k)) return
      counted.add(k)
      const seen = readSeen()
      write(SEEN_KEY, { ...seen, [k]: Math.min(NAME_TIMES, (seen[k] ?? 0) + 1) })
    },
    seen: readSeen,
    subscribe(f: () => void) { subs.add(f); return () => { subs.delete(f) } },
    version: () => version,
  }
}

export type StateNames = ReturnType<typeof createStateNames>
