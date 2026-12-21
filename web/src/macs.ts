// 여러 Mac(1.2.0, 설계 문서, server peers_mac.go): 주인 Mac 화면이 일꾼 Mac 세션을 함께 본다.
// 두 겹으로 숨긴다: ① GET /api/system features.multiMac이 true가 아니면(배포판 1.2.0 전, 옛 서버) /api/macs를 부르지 않는다
// ② 짝이 된 일꾼이 하나도 없으면 아무것도 돌려주지 않는다(화면은 지금과 똑같다).
// ③ 휴대폰(RTC, ⑦ 1.2.0): 주인을 거쳐 같은 경로를 부른다. /api/system viaMacs(이 휴대폰의 「다른 Mac 세션도 보기」)가 true일 때만.
//    꺼져 있으면 부르지 않는다(불러도 403 phone-macs-off). 켜고 끄기는 주인 Mac 화면이라 1분마다 다시 묻는다
// 목록 아끼기(설계 10절): 화면이 보일 때 3초, 안 보이면 30초. 판(v)이 같으면 서버가 {same}만 준다. Mac 목록은 10초(안 보이면 30초).
import { useEffect, useMemo, useRef, useState } from 'react'
import { api, ApiError, RTC, toTicket, type LiveSession } from './live'
import { macsOn, phoneOff } from './viaPhone.ts'
import { remoteId, setRemoteProjectName, type MacInfo, type MacTag, type Project, type Ticket } from './model'

/** 화면에 나오는 일꾼(짝 확인 전·승인 기다림은 Mac 추가 입구에서만 보인다) */
export const shownMac = (m: MacInfo) => m.state === 'online' || m.state === 'offline' || m.state === 'revoked' || m.state === 'license'
export const macTag = (m: MacInfo, stale?: boolean): MacTag => ({
  id: m.id, short: m.short || 'M2', name: m.name,
  off: m.state !== 'online' || !!stale ? true : undefined,
  revoked: m.state === 'revoked' ? true : undefined,
})

interface MacList { v?: string; stale?: boolean; sessions: LiveSession[] }

export interface Macs {
  /** 감춤 스위치가 켜졌는지(없으면 false). Mac 추가 입구는 이것만 본다 */
  enabled: boolean
  /** 화면에 나오는 일꾼(없으면 빈 배열 → Mac 칸·칩·요청 창 세그먼트 모두 숨김) */
  macs: MacInfo[]
  /** 짝 확인 전·승인 기다림까지 모두(Mac 추가 입구용) */
  all: MacInfo[]
  /** 일꾼 세션(id·liveId·projectId는 remoteId 꼴, mac 표시 붙음) */
  tickets: Ticket[]
  /** 일꾼 프로젝트(대시보드 묶음용, id는 remoteId 꼴) */
  projects: Project[]
  /** Mac 목록을 바로 다시 읽기(짝·빼기 뒤) */
  reload: () => void
}

const CHANGED = 'rp:macs'
export const macsChanged = () => { window.dispatchEvent(new Event(CHANGED)) }

const visibleNow = () => document.visibilityState === 'visible'

export function useMacs(tk: string | null): Macs {
  const [enabled, setEnabled] = useState(false)
  const [all, setAll] = useState<MacInfo[]>([])
  const [lists, setLists] = useState<Record<string, MacList>>({})
  const [projs, setProjs] = useState<Record<string, { id: string; name: string }[]>>({})
  const [tick, setTick] = useState(0)
  const listsRef = useRef(lists)
  listsRef.current = lists
  const projsRef = useRef(projs)
  projsRef.current = projs
  const on = !!tk
  const phone = tk === RTC

  // ① 감춤 스위치: Mac 화면은 한 번만 묻는다(판이 바뀌면 서버가 다시 켜지며 화면도 새로 고침). 휴대폰은 viaMacs까지, 1분마다
  useEffect(() => {
    if (!on) { setEnabled(false); return }
    let stop = false
    const ask = () => api.system(tk!).then((s) => { if (!stop) setEnabled(macsOn(s, phone)) }, () => { if (!stop && !phone) setEnabled(false) })
    void ask()
    const iv = phone ? window.setInterval(() => { if (visibleNow()) void ask() }, 60_000) : 0
    return () => { stop = true; window.clearInterval(iv) }
  }, [on, tk, phone])

  // 짝·빼기 뒤 다른 화면(끊김 띠 「이 일꾼 빼기」 등)이 macsChanged()로 알리면 바로 다시 읽는다
  useEffect(() => { const h = () => setTick((n) => n + 1); window.addEventListener(CHANGED, h); return () => window.removeEventListener(CHANGED, h) }, [])

  // Mac 목록
  useEffect(() => {
    if (!on || !enabled) { setAll([]); return }
    let stop = false
    let timer = 0
    const load = async () => {
      try { const ms = await api.macs(tk!); if (!stop) setAll(Array.isArray(ms) ? ms : []) } catch (e) {
        // 휴대폰: 그 사이 주인 Mac 화면에서 꺼졌으면 바로 숨긴다(다음 system 확인까지 기다리지 않음)
        if (!stop && phone && phoneOff(e instanceof ApiError ? e.data : undefined)) { setEnabled(false); return }
      }
      if (!stop) timer = window.setTimeout(load, visibleNow() ? 10_000 : 30_000)
    }
    void load()
    const vis = () => { if (visibleNow()) { window.clearTimeout(timer); void load() } }
    document.addEventListener('visibilitychange', vis)
    return () => { stop = true; window.clearTimeout(timer); document.removeEventListener('visibilitychange', vis) }
  }, [on, enabled, tk, tick])

  const macs = useMemo(() => all.filter(shownMac), [all])
  // 일꾼이 끊은(revoked) Mac도 마지막 목록은 서버가 stale로 준다 → 그 세션을 열면 띠의 「이 일꾼 빼기」가 보인다
  const ids = macs.map((m) => m.id).join(',')
  const onlineRef = useRef(new Set<string>())
  onlineRef.current = new Set(macs.filter((m) => m.state === 'online').map((m) => m.id))

  // 일꾼 세션 목록(판 v로 아낌)과 프로젝트 이름(한 번)
  useEffect(() => {
    if (!on || !ids) return
    let stop = false
    let timer = 0
    const load = async () => {
      for (const id of ids.split(',')) {
        const prev = listsRef.current[id]
        try {
          const r = await api.macSessions(tk!, id, prev?.v)
          if (stop) return
          if (r.same) { if (prev?.stale) setLists((x) => ({ ...x, [id]: { ...prev, stale: false } })) }
          else setLists((x) => ({ ...x, [id]: { v: r.v, stale: !!r.stale, sessions: Array.isArray(r.sessions) ? r.sessions : prev?.sessions ?? [] } }))
        } catch { /* 지난 값 그대로 */ }
        if (!projsRef.current[id] && onlineRef.current.has(id)) { // 프로젝트 이름은 붙어 있을 때 한 번만
          api.macChoices(tk!, id).then((c) => {
            if (stop) return
            for (const p of c.projects ?? []) setRemoteProjectName(remoteId(id, p.id), p.name)
            setProjs((x) => ({ ...x, [id]: c.projects ?? [] }))
          }, () => {})
        }
      }
      if (!stop) timer = window.setTimeout(load, visibleNow() ? 3_000 : 30_000)
    }
    void load()
    const vis = () => { if (visibleNow()) { window.clearTimeout(timer); void load() } }
    document.addEventListener('visibilitychange', vis)
    return () => { stop = true; window.clearTimeout(timer); document.removeEventListener('visibilitychange', vis) }
  }, [on, ids, tk, tick])

  const tickets = useMemo(() => {
    const out: Ticket[] = []
    for (const m of macs) {
      const l = lists[m.id]
      if (!l) continue
      const mac = macTag(m, l.stale)
      for (const s of l.sessions) {
        const t = toTicket(s)
        const rid = remoteId(m.id, s.id)
        // 끊긴 동안은 마지막 상태 그대로(여섯 번째 상태를 만들지 않음, DESIGN). 메시지 선은 Mac을 넘지 않는다
        out.push({ ...t, taskLife: t.taskLife && { ...t.taskLife, history: t.taskLife.history?.map(id => remoteId(m.id, id)) }, id: rid, liveId: rid, projectId: t.projectId ? remoteId(m.id, t.projectId) : null, mac, links: undefined, pending: undefined, parentId: t.parentId ? remoteId(m.id, t.parentId) : undefined, reopenOf: t.reopenOf ? remoteId(m.id, t.reopenOf) : undefined, reopenAncestors: t.reopenAncestors?.map((id) => remoteId(m.id, id)) })
      }
    }
    return out
  }, [macs, lists])

  const projects = useMemo(() => {
    const out: Project[] = []
    for (const m of macs) {
      const mac = macTag(m, lists[m.id]?.stale)
      const seen = new Set<string>()
      for (const p of projs[m.id] ?? []) { seen.add(p.id); out.push({ id: remoteId(m.id, p.id), letter: '', name: p.name, keywords: [], mac }) }
      // choices에 없는 프로젝트(지운 프로젝트의 옛 세션)도 묶음은 만든다
      for (const t of tickets) {
        if (t.mac?.id !== m.id || !t.projectId) continue
        const raw = t.projectId.slice(m.id.length + 2)
        if (!seen.has(raw)) { seen.add(raw); out.push({ id: t.projectId, letter: '', name: raw, keywords: [], mac }) }
      }
    }
    return out
  }, [macs, projs, lists, tickets])

  return { enabled, macs, all, tickets, projects, reload: () => setTick((n) => n + 1) }
}
