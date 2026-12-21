// 대시보드 집계 줄의 사용량(12/12 U3, DESIGN 「집계 줄 하나」 오른쪽 끝). 순수 함수만(scripts/usageLine.test.ts).
// 서버 GET /api/usage(server/usage.go)가 준 「쓴 %」를 그대로 쓴다(Claude /usage와 같은 쪽). 5시간 창을 숫자로 보이고,
// 7일 창·풀리는 시각·한도는 툴팁·읽기 이름에 둔다. 5시간 창이 없고 7일 창만 있는 에이전트(Claude Ultra 등, 12/13 Q14)는
// 7일 값을 「이번 주」 묶음에 숫자로 보인다. 둘 다 없는 에이전트는 빼고, 하나도 없으면 칸을 숨긴다(null).

export interface UsageWindow { kind: string; usedPct: number; resetsAt?: number }
export interface AgentUsage { agent: 'claude' | 'codex' | string; source?: string; at?: number; windows: UsageWindow[]; limitedUntil?: number }
export interface UsageOut { agents?: AgentUsage[] }

export interface UsageItem {
  agent: string
  /** 화면 이름(제품 이름이라 번역하지 않음) */
  name: string
  /** 숫자로 보이는 창: 5시간 창이 있으면 5h, 없고 7일 창만 있으면 7d */
  win: '5h' | '7d'
  /** win 창의 쓴 %(정수, 0~100) */
  pct: number
  /** 툴팁 줄 재료: 창마다(5h 먼저, 7d 다음) */
  windows: { kind: '5h' | '7d'; pct: number; resetsAt?: number }[]
  limitedUntil?: number
}

const NAME: Record<string, string> = { claude: 'Claude', codex: 'Codex' }
const ORDER = ['claude', 'codex']

export const roundPct = (p: number) => Math.max(0, Math.min(100, Math.round(Number.isFinite(p) ? p : 0)))

/** 서버 값 → 보일 항목. 지난 창은 서버가 빼지만 화면이 오래 열려 있을 수 있어 now로 한 번 더 거른다 */
export function usageItems(out: UsageOut | null | undefined, now: number): UsageItem[] | null {
  const items: UsageItem[] = []
  for (const ag of ORDER) {
    const a = out?.agents?.find((x) => x.agent === ag)
    if (!a) continue
    const live = (a.windows ?? []).filter((w) => !(w.resetsAt && w.resetsAt <= now) && Number.isFinite(w.usedPct))
    const w5 = live.find((w) => w.kind === '5h')
    const w7 = live.find((w) => w.kind === '7d')
    const windows: UsageItem['windows'] = []
    if (w5) windows.push({ kind: '5h', pct: roundPct(w5.usedPct), resetsAt: w5.resetsAt })
    if (w7) windows.push({ kind: '7d', pct: roundPct(w7.usedPct), resetsAt: w7.resetsAt })
    if (!windows.length) continue
    items.push({ agent: ag, name: NAME[ag], win: windows[0].kind, pct: windows[0].pct, windows, limitedUntil: a.limitedUntil && a.limitedUntil > now ? a.limitedUntil : undefined })
  }
  return items.length ? items : null
}

/** 화면 묶음: 「이번 5시간」(5h 항목) 다음 「이번 주」(7d 항목). 빈 묶음은 뺀다. 항목 순서(Claude 먼저)는 묶음 안에서 그대로 */
export function usageGroups(items: UsageItem[]): { win: '5h' | '7d'; items: UsageItem[] }[] {
  return (['5h', '7d'] as const).map((win) => ({ win, items: items.filter((x) => x.win === win) })).filter((g) => g.items.length > 0)
}

/** 받기 실패 때 칸을 숨길까: 옛 서버(경로 없음 404)와 토큰 무효(401)는 숨긴다. 그 밖(503 다시 잇는 중·네트워크 오류·잠깐의 5xx)은
 *  마지막으로 받은 값을 그대로 둔다(12/13 A4: 설정 → 대시보드로 돌아온 뒤 몇 분 칸이 사라짐). 지난 창은 usageItems가 now로 뺀다 */
export const usageFailHides = (status: number | undefined) => status === 404 || status === 401

/** 마지막으로 받은 지 이만큼 지난 값은 받기가 계속 실패해도 숨긴다(서버 usageStale과 같은 6시간) */
export const USAGE_KEEP_MS = 6 * 3600_000
export const usageTooOld = (okAt: number, now: number) => now - okAt > USAGE_KEEP_MS
