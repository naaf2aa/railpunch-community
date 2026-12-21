// 연결 경로 판정(1.2.0): 휴대폰 머리줄·rtc 시험 화면이 같은 함수를 쓴다.
// 양쪽 후보가 모두 확인된 host/srflx/prflx일 때만 「직접」, 한쪽이라도 relay면 「중계」, 그 밖(빈 값·모르는 값·재기 전)은 모름 → 「연결됨」.
// 「같은 네트워크」(lan)는 host/host이면서 주소로도 같은 망일 때만(12/10, iOS 검토 a0b7e0fd와 같은 규칙):
//   두 주소가 모두 사설·링크 로컬(IPv4 10/8·172.16/12·192.168/16·169.254/16, IPv6 fc00::/7·fe80::/10)이거나 같은 IPv6 /64.
//   브라우저는 자기 host 주소를 mDNS(…local)로 감추므로, 로컬이 .local이면 원격(Mac) 주소가 사설·링크 로컬일 때만 lan.
//   그 밖의 host/host(공인 IPv6끼리 등)는 direct(인터넷). 주소는 판정에만 쓰고 로그·화면에 내지 않는다.
export type Path = 'lan' | 'direct' | 'relay'

const DIRECT = new Set(['host', 'srflx', 'prflx'])

/** IPv4 점 네 칸이면 바이트 4개, 아니면 null */
function v4(a: string): number[] | null {
  const m = a.match(/^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/)
  if (!m) return null
  const b = m.slice(1).map(Number)
  return b.every((x) => x <= 255) ? b : null
}
/** IPv6를 16비트 8칸으로(:: 줄임·%zone·끝의 IPv4 꼴 처리). IPv6가 아니면 null */
function v6(a: string): number[] | null {
  let s = a.replace(/^\[|\]$/g, '').replace(/%.*$/, '').toLowerCase()
  if (!s.includes(':')) return null
  const tail = s.match(/:(\d{1,3}(?:\.\d{1,3}){3})$/)
  if (tail) { const b = v4(tail[1]); if (!b) return null; s = s.slice(0, -tail[1].length) + ((b[0] << 8) | b[1]).toString(16) + ':' + ((b[2] << 8) | b[3]).toString(16) }
  const halves = s.split('::')
  if (halves.length > 2) return null
  const part = (h: string) => (h ? h.split(':') : [])
  const head = part(halves[0]), rest = halves.length === 2 ? part(halves[1]) : []
  const fill = halves.length === 2 ? 8 - head.length - rest.length : 0
  if (fill < 0 || (halves.length === 1 && head.length !== 8)) return null
  const words = [...head, ...Array(fill).fill('0'), ...rest]
  if (words.length !== 8 || !words.every((w) => /^[0-9a-f]{1,4}$/.test(w))) return null
  return words.map((w) => parseInt(w, 16))
}
/** IPv4가 IPv6 꼴(::ffff:a.b.c.d)로 온 것은 IPv4로 본다 */
function addr(a?: string): { v4?: number[]; v6?: number[]; mdns?: boolean } {
  if (!a) return {}
  if (/\.local\.?$/i.test(a)) return { mdns: true }
  const four = v4(a)
  if (four) return { v4: four }
  const six = v6(a)
  if (!six) return {}
  if (six.slice(0, 5).every((w) => w === 0) && six[5] === 0xffff) return { v4: [six[6] >> 8, six[6] & 255, six[7] >> 8, six[7] & 255] }
  return { v6: six }
}
const localish = (x: ReturnType<typeof addr>) =>
  x.v4 ? x.v4[0] === 10 || (x.v4[0] === 172 && x.v4[1] >= 16 && x.v4[1] <= 31) || (x.v4[0] === 192 && x.v4[1] === 168) || (x.v4[0] === 169 && x.v4[1] === 254)
    : x.v6 ? (x.v6[0] & 0xfe00) === 0xfc00 || (x.v6[0] & 0xffc0) === 0xfe80 : false

/** host/host 두 주소(로컬, 원격)가 같은 네트워크인지 */
export function sameNetwork(local?: string, remote?: string): boolean {
  const l = addr(local), r = addr(remote)
  if (l.mdns) return localish(r)
  if (localish(l) && localish(r)) return true
  return !!(l.v6 && r.v6 && l.v6.slice(0, 4).every((w, i) => w === r.v6![i]))
}

/** kinds: [로컬, 원격] candidateType. addrs: [로컬, 원격] 주소(없으면 host/host라도 lan으로 보지 않는다) */
export function judgePath(kinds: readonly (string | undefined)[], addrs: readonly (string | undefined)[] = []): Path | undefined {
  if (kinds.includes('relay')) return 'relay'
  if (kinds.length !== 2 || !kinds.every((k) => !!k && DIRECT.has(k))) return undefined
  return kinds.every((k) => k === 'host') && sameNetwork(addrs[0], addrs[1]) ? 'lan' : 'direct'
}

/** 「직접 · …」 둘에만 설명 한 줄을 붙인다(DESIGN 「연결 표시 낱말」) */
export const isDirect = (p?: Path) => p === 'lan' || p === 'direct'
