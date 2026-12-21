// 설정 「기기」 탭 「본인 확인」 칸 판정(DESIGN ui22 「본인 확인은 설정 「기기」 탭에」). 순수 파일(node 시험).

export interface GateCred { id: string; rpId?: string; usable: boolean; cloned: boolean; created?: string; lastUsed?: string }

/** 기기 줄 셋째 줄의 정한 것: 쓸 수 있는 패스키 수(usable)와 PIN(noPin이면 PIN을 쓰지 않음) */
export function howParts(g: { creds: GateCred[]; pin: boolean; noPin: boolean }): { passkeys: number; pin: boolean } {
  return { passkeys: g.creds.filter((c) => c.usable).length, pin: g.pin && !g.noPin }
}

const validTime = (s?: string) => { const ms = s ? Date.parse(s) : NaN; return Number.isFinite(ms) && ms > 0 && !s!.startsWith('0001') ? ms : 0 }
const dayKey = (ms: number) => { const d = new Date(ms); return `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}` }

/** 패스키 줄 차례와 시각까지 쓸지: 만든 때 오래된 것부터. 같은 날(기기 시간) 만든 것이 둘 이상이면 그 줄들만 time true(중복을 가리려고) */
export function credRows<C extends GateCred>(creds: C[]): { c: C; created: number; lastUsed: number; time: boolean }[] {
  const rows = creds.map((c) => ({ c, created: validTime(c.created), lastUsed: validTime(c.lastUsed), time: false }))
  rows.sort((a, b) => a.created - b.created)
  const n = new Map<string, number>()
  for (const r of rows) if (r.created) n.set(dayKey(r.created), (n.get(dayKey(r.created)) ?? 0) + 1)
  for (const r of rows) r.time = !!r.created && (n.get(dayKey(r.created)) ?? 0) > 1
  return rows
}

/** 이 패스키를 지우면 그 기기에 남는 확인 방법이 없나: 다른 쓸 수 있는 패스키도, 쓰는 PIN도 없을 때 */
export function lastMethod(g: { creds: GateCred[]; pin: boolean; noPin: boolean }, credId: string): boolean {
  return !g.creds.some((c) => c.id !== credId && c.usable) && !(g.pin && !g.noPin)
}
