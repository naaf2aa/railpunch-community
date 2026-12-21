// 권한 요청 카드(12/12 UI 개편 ③, DESIGN 「질문·권한 카드와 폴더 권한 기억」): 늘 보이는 단추는 [허용] [거절](+ 폴더 카드면
// 「이 프로젝트에서 계속 허용」), Claude 제안들과 「이유 적고 거절」은 「더 보기」 안. 순수 함수만 둔다(시험 scripts/ui34.test.ts).
import type { PermOpt } from './choices'
import type { Need } from './model'

type Opt = Need['options'][number]

/** 「이 프로젝트에서 계속 허용」(폴더 권한 기억, 서버 검토 P2): 답은 POST /api/sessions/{id}/answer {choice:"remember-dir", index, reqId}.
 *  서버가 제안에 rememberable:true를 실을 때만 단추가 생긴다(옛 서버·기억할 수 없는 폴더는 없음 = 숨김). 끄려면 false */
export const REMEMBER_DIR_API = true

/** 폴더 기억이 거절됐을 때 토스트 키(서버 400 코드). 문구가 있는 것은 셋뿐이고, 나머지는 서버가 단추를 숨기는 경우라 서버 글을 그대로 */
export function rememberFailKey(reason?: string): 'perm.dirTooBroad' | 'perm.dirSecret' | 'perm.dirSystem' | null {
  // 서버는 code 「dir-too-broad」와 reason 「too-broad」를 함께 보내고, 웹 ApiError.reason에는 reason이 먼저 담긴다. 둘 다 받는다
  const r = (reason ?? '').replace(/^dir-/, '')
  return r === 'too-broad' ? 'perm.dirTooBroad' : r === 'secret' ? 'perm.dirSecret' : r === 'system' ? 'perm.dirSystem' : null
}

/** 범위가 이 세션(요청) 동안인 규칙·폴더 제안: 「이번 요청 동안 계속 허용」 + 아래 줄에 무엇을. 모드 제안·넓은 범위는 suggestLabel 그대로 */
export const sessionScoped = (o: PermOpt) => o.scope === 'session' && (o.kind === 'rules' || o.kind === 'dirs')

/** 폴더 기억 단추를 둘지: 기능이 켜졌고, 폴더 제안이고, 서버가 기억해도 된다고 할 때만 */
export const canRemember = (o: PermOpt, api = REMEMBER_DIR_API) => api && o.kind === 'dirs' && o.rememberable === true

/** 띠에 늘 보이는 단추(허용·폴더 기억·거절, 이 차례)와 「더 보기」 안(제안들 서버 차례 → 이유 적고 거절) */
export function splitPerm(opts: Opt[]): { main: Opt[]; more: Opt[] } {
  const allow = opts.filter((o) => o.id === 'allow')
  const remember = opts.filter((o) => o.remember)
  const deny = opts.filter((o) => o.id === 'deny')
  const rest = opts.filter((o) => o.id !== 'allow' && o.id !== 'deny' && !o.remember)
  return { main: [...allow, ...remember, ...deny], more: [...rest.filter((o) => o.id !== 'deny-why'), ...rest.filter((o) => o.id === 'deny-why')] }
}

/** 목록 줄·대시보드 띠의 빠른 답: 「더 보기」 글자 단추를 둘지(Claude 제안이 하나라도 있을 때) */
export const hasSuggest = (opts: Opt[]) => splitPerm(opts).more.some((o) => o.id !== 'deny-why') || opts.some((o) => o.remember)

/** 목록 「더 보기」가 넘기는 id: 세션 화면을 열고 띠의 더 보기를 펼친다 */
export const PERM_MORE = 'perm:more'

/** 권한 선택지(live.ts permissionOptions): 허용, 폴더 기억(서버가 허락한 폴더 제안마다, 늘 보이는 자리), 제안마다 하나, 거절, 이유 적고 거절.
 *  이 세션(요청) 동안 범위의 규칙·폴더는 「이번 요청 동안 계속 허용」 + 아래 줄에 무엇을. 그 밖은 suggestLabel 문구(넓은 범위는 어디에 쓰이는지 글로).
 *  글은 밖에서 받는다(시험에서 사전 없이 돌게) */
export function permOptionsOf(suggest: PermOpt[], L: { allow: string; deny: string; denyWhy: string; allowSession: string; rememberDir: string; label: (o: PermOpt) => string }, api = REMEMBER_DIR_API): Opt[] {
  const what = (o: PermOpt) => (o.items ?? []).join(', ')
  return [
    { id: 'allow', label: L.allow, primary: true },
    ...suggest.flatMap((o, i) => (canRemember(o, api) ? [{ id: `remember:${i}`, label: L.rememberDir, sub: what(o), remember: true }] : [])),
    ...suggest.map((o, i) => (sessionScoped(o) ? { id: `always:${i}`, label: L.allowSession, sub: what(o) || o.text } : { id: `always:${i}`, label: L.label(o) })),
    { id: 'deny', label: L.deny },
    { id: 'deny-why', label: L.denyWhy },
  ]
}

/** 서버가 권한 요청에 싣는 도구 종류·대상(검토 P2, wait.tool·target·targets·mcpServer·outside·dirs). 옛 서버는 없음 */
export interface PermInfo {
  tool?: 'edit' | 'write' | 'bash' | 'read' | 'web' | 'mcp' | 'other' | string
  target?: string
  /** 파일이 여럿이면 개수(서버 hooks.go Targets int). target은 첫 파일 */
  targets?: number
  mcpServer?: string
  outside?: boolean
  /** 폴더 추가 제안(kind dirs)의 첫 폴더: 있으면 요약은 늘 폴더 문장(DESIGN 표 「폴더 추가 제안이 실림」, iOS와 같음) */
  dir?: string
  /** 폴더별 기억 가능 여부와 까닭(too-broad·secret·system이면 숨긴 단추 자리에 한 줄) */
  dirs?: { path: string; rememberable?: boolean; reason?: string }[]
}

/** 요약 문장 키와 값. 정해진 문장이 없으면 null(서버 text 그대로, 대상 줄 없음) */
export type PermSum = { key: 'edit1' | 'editN' | 'write' | 'bash' | 'read' | 'web' | 'mcp' | 'dir'; vars: Record<string, string | number>; target?: string; plus?: number; folder?: boolean }

const base = (p: string) => p.replace(/\/+$/, '').split('/').pop() || p
const host = (u: string) => { try { return new URL(u).hostname || u } catch { return u } }

/** 한 줄 요약(모델을 쓰지 않고 서버가 준 종류·대상으로 고름). 폴더 추가 제안이 실렸으면(info.dir) 기억할 수 있든 없든 폴더 문장(폴더 카드) */
export function permSummary(info: PermInfo | undefined): PermSum | null {
  if (info?.dir) return { key: 'dir', vars: { folder: base(info.dir) }, target: info.dir, folder: true }
  if (!info?.tool) return null
  const first = info.target
  const n = info.targets ?? 0
  switch (info.tool) {
    case 'edit': return n > 1 ? { key: 'editN', vars: { n }, target: first, plus: n - 1 } : { key: 'edit1', vars: {}, target: first }
    case 'write': return { key: 'write', vars: {}, target: first }
    case 'bash': return { key: 'bash', vars: {}, target: first?.split('\n')[0] }
    case 'read': return info.outside === false ? null : { key: 'read', vars: {}, target: first }
    case 'web': return { key: 'web', vars: {}, target: first && host(first) }
    case 'mcp': return info.mcpServer ? { key: 'mcp', vars: { server: info.mcpServer }, target: first } : null
    default: return null
  }
}

/** 기억할 수 없는 폴더의 까닭 키(문구가 있는 셋만). 단추를 숨긴 자리에 한 줄 */
export function dirBlockKey(info: PermInfo | undefined): ReturnType<typeof rememberFailKey> {
  for (const d of info?.dirs ?? []) {
    if (d.rememberable) continue
    const k = rememberFailKey(d.reason)
    if (k) return k
  }
  return null
}
