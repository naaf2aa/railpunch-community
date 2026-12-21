// 설정 → 토큰 사용량 맨 위 한 줄: 「이번 주 1.2M 토큰 · 앱 뒤 작업 3%」(1.4.1.1 ⑤, 사용자 12/14). 순수 함수만(scripts/usageWeek.test.ts).
// 서버 GET /api/usage/week(server/weekusage.go): sessions = 세션 원문에 적힌 사용량, background = 앱이 뒤에서 부른 호출(bgusage.go).
// 둘 다 오늘 포함 7일. partial이면 큰 원문의 끝만 읽은 값이라 「약」을 붙인다.

export interface WeekOut { since?: string; sessions?: number; background?: number; partial?: boolean }
export interface WeekLine { tokens: string; share: string; total: number; approx: boolean }

/** 서버 상한(server/weekusage.go weekMaxTokens)과 같게 잘라, 비율 정수 연산(b*200)이 안전한 정수 범위를 넘지 않게 한다 */
export const WEEK_MAX = 2 ** 40
const num = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) && v > 0 ? Math.min(Math.floor(v), WEEK_MAX) : 0)

/** 짧은 토큰 수: 999 → 999, 1_234 → 1.2K, 12_345 → 12K, 1_234_567 → 1.2M, 2.5e9 → 2.5B */
export function shortTokens(n: number): string {
  const units: [number, string][] = [[1e9, 'B'], [1e6, 'M'], [1e3, 'K']]
  for (const [size, unit] of units) {
    if (n >= size) {
      const v = n / size
      const s = v < 10 ? (Math.floor(v * 10) / 10).toFixed(1).replace(/\.0$/, '') : String(Math.floor(v))
      return s + unit
    }
  }
  return String(Math.round(n))
}

/** 뒤 작업 몫: 0이면 0%, 1% 안이면 <1%, 99% 넘지만 세션 몫이 있으면 >99%. 반올림은 정수 연산(0.5는 올림, iOS sharePct와 같음) */
export function sharePct(background: number, total: number): string {
  if (total <= 0 || background <= 0) return '0%'
  if (background * 100 < total) return '<1%'
  if (background * 100 > total * 99 && background < total) return '>99%'
  return `${Math.floor((background * 200 + total) / (total * 2))}%`
}

/** 서버 값 → 한 줄 재료. 값이 없거나 합이 0이면 null(줄을 숨긴다). partial이면 approx(「약」) */
export function weekLine(out: WeekOut | null | undefined): WeekLine | null {
  if (!out) return null
  const s = num(out.sessions)
  const b = num(out.background)
  const total = s + b
  if (!total) return null
  return { tokens: shortTokens(total), share: sharePct(b, total), total, approx: out.partial === true }
}
