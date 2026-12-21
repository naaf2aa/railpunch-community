// 웹 오프라인 요청 보관·재전송(PRODUCT 27번, 12/12 검토). 판정과 저장만 모은 파일(node 시험 scripts/outboxRules.test.ts).
// - 보관: Mac에 연결되지 않은 때(브라우저 오프라인이거나 휴대폰 링크가 닫힘) 낸 「새 요청」만. 그때 낸 요청은 Mac에 닿지 않은 것이 확실해 나중에 보내도 두 번 가지 않는다.
// - 보관하지 않는 것: 세션에 보내기·답하기(시간이 지나면 뜻이 바뀜), 셸 명령(나중에 실행되면 위험), 첨부(파일은 저장하지 않음), 다른 Mac으로(일꾼 다리).
// - 짝 Mac마다 따로(키 = Mac id, 없으면 Mac 공개 열쇠 앞부분, 이 Mac 화면은 'here'). Mac마다 10개, 하루가 지나면 지운다.
// - 저장하는 것은 요청 글과 고른 칸(프로젝트·에이전트·공들이기·권한)뿐. 토큰·짝 열쇠 같은 비밀값은 넣지 않는다.
import type { AgentPick, Permission, TierPick } from './model'
import type { RequestInput } from './QuickRequest'

export const OUTBOX_KEY = 'rp.outbox.v1'
export const OUTBOX_LIMIT = 10
export const OUTBOX_TTL = 24 * 3600_000

/** 보관하는 요청: 새 요청에 필요한 칸만(첨부·파일·대상 세션·다른 Mac은 애초에 보관하지 않음) */
export interface StoredInput { target?: 'new'; text: string; projectId: string; agent: AgentPick; tier?: TierPick; model?: string; effort?: string; permission: Permission; chrome?: boolean }
export interface OutItem { id: string; at: number; input: StoredInput }
type Store = Record<string, OutItem[]>

/** 보관할 수 있는 요청인가 */
const isShell = (a: AgentPick) => a === 'zsh' || a === 'bash' || a === 'shell' // model.isShell과 같음(node 시험이 model을 부르지 않게)

export function storable(input: RequestInput): boolean {
  return typeof input.target !== 'object' && !input.mac && !isShell(input.agent) && !input.attachments?.length && !input.files?.length && !!input.text.trim()
}

export function toStored(input: RequestInput): StoredInput {
  const { text, projectId, agent, tier, model, effort, permission, chrome } = input
  return { text, projectId, agent, tier, model, effort, permission, chrome, ...(input.target === 'new' ? { target: 'new' as const } : {}) }
}

/** 다시 보낼 때의 입력: 「새 세션」을 명시한 경우만 새 세션으로 고정 */
export const fromStored = (s: StoredInput): RequestInput => ({ ...s, target: s.target === 'new' ? 'new' : 'auto', attachments: [] })

/** 짝 Mac 키: Mac id > Mac 공개 열쇠 앞 16자(공개 값) > 이 Mac 화면 */
export const macKeyOf = (p?: { macId?: string; macPub?: string } | null): string => p?.macId ? `id:${p.macId}` : p?.macPub ? `pub:${p.macPub.slice(0, 16)}` : 'here'

/** 지금 Mac에 연결돼 있나: 서버 토큰이 있고, 휴대폰(안내 서버·링크를 거침)이면 브라우저 온라인 + 링크 열림. 이 Mac 화면은 로컬 서버라 인터넷과 상관없다 */
export const linked = (online: boolean, liveToken: string | null, phone: boolean, rtcOpen: boolean) => !!liveToken && (!phone || (online && rtcOpen))

/** 하루 지난 것을 뺀다 */
export function prune(list: OutItem[], now: number): { list: OutItem[]; expired: number } {
  const keep = list.filter((x) => now - x.at < OUTBOX_TTL && x.at <= now + 60_000)
  return { list: keep, expired: list.length - keep.length }
}

/** 하나 더하기. 차면 넣지 않는다(오래된 것을 몰래 버리지 않음) */
export function addItem(list: OutItem[], item: OutItem): { list: OutItem[]; full: boolean } {
  if (list.length >= OUTBOX_LIMIT) return { list, full: true }
  return { list: [...list, item], full: false }
}

// ── 저장(localStorage). 사생활 모드 등으로 못 쓰면 빈 목록처럼 동작한다 ──
function readAll(): Store {
  try {
    const v = JSON.parse(localStorage.getItem(OUTBOX_KEY) ?? '{}') as unknown
    return v && typeof v === 'object' && !Array.isArray(v) ? (v as Store) : {}
  } catch { return {} }
}
function writeAll(s: Store) {
  try {
    for (const k of Object.keys(s)) if (!s[k]?.length) delete s[k]
    if (Object.keys(s).length) localStorage.setItem(OUTBOX_KEY, JSON.stringify(s))
    else localStorage.removeItem(OUTBOX_KEY)
  } catch { /* 못 쓰면 그대로 */ }
  for (const f of subs) f()
}
const subs = new Set<() => void>()
/** 바뀌면 알림(같은 탭은 writeAll, 다른 탭은 storage 이벤트) */
export function onOutbox(f: () => void) {
  subs.add(f)
  const st = (e: StorageEvent) => { if (e.key === OUTBOX_KEY) f() }
  window.addEventListener('storage', st)
  return () => { subs.delete(f); window.removeEventListener('storage', st) }
}

/** 저장소 원문(useSyncExternalStore의 스냅숏: 같은 글이면 같은 값) */
export const outboxRaw = (): string => { try { return localStorage.getItem(OUTBOX_KEY) ?? '' } catch { return '' } }

export const listOut = (mac: string, now = Date.now()): OutItem[] => prune(readAll()[mac] ?? [], now).list

export function saveOut(mac: string, input: RequestInput, now = Date.now()): 'ok' | 'full' {
  const all = readAll()
  const r = addItem(prune(all[mac] ?? [], now).list, { id: `${now.toString(36)}-${Math.random().toString(36).slice(2, 8)}`, at: now, input: toStored(input) })
  if (r.full) return 'full'
  all[mac] = r.list
  writeAll(all)
  return 'ok'
}

export function cancelOut(mac: string, id: string) {
  const all = readAll()
  all[mac] = (all[mac] ?? []).filter((x) => x.id !== id)
  writeAll(all)
}

/** 보낼 것을 꺼낸다(꺼낸 것은 지움 → 두 탭이 함께 보내지 않게, 가능하면 Web Locks 안에서). 하루 지난 수도 알려 준다 */
export async function takeOut(mac: string, now = Date.now()): Promise<{ items: OutItem[]; expired: number }> {
  const take = () => {
    const all = readAll()
    const r = prune(all[mac] ?? [], now)
    delete all[mac]
    writeAll(all)
    return { items: r.list, expired: r.expired }
  }
  const locks = (navigator as Navigator & { locks?: { request: <T>(name: string, fn: () => T | Promise<T>) => Promise<T> } }).locks
  return locks ? locks.request('rp-outbox', take) : take()
}
