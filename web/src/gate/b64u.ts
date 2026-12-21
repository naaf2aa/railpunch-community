// b64url(패딩 없음) — WebAuthn 값과 관문 프레임(③ b64uEnc)이 쓰는 꼴. 순수 함수(node 시험 scripts/remote.test.ts)
export function b64uEnc(buf: ArrayBuffer | Uint8Array): string {
  const u = buf instanceof Uint8Array ? buf : new Uint8Array(buf)
  let s = ''
  for (let i = 0; i < u.length; i++) s += String.fromCharCode(u[i])
  return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}
export function b64uDec(s: string): Uint8Array<ArrayBuffer> {
  const b = atob(s.replace(/-/g, '+').replace(/_/g, '/') + '='.repeat((4 - (s.length % 4)) % 4))
  const u = new Uint8Array(new ArrayBuffer(b.length))
  for (let i = 0; i < b.length; i++) u[i] = b.charCodeAt(i)
  return u
}
