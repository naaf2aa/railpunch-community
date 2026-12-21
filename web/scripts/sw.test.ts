// node --test scripts/sw.test.ts : 서비스 워커(public/sw.js)가 감싼 알림을 푸는지(4.7 ② B-1)
// 감싸기는 server/pushseal.go sealPush와 같은 방식(AES-256-GCM, nonce 12B, AAD "railpunch-push1\n<kid>\n<tag>")으로 만든다.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import vm from 'node:vm'

type Inner = { title: string; body: string; ticket?: string; kind?: string; ans?: string }
type Note = { title: string; body: string; tag?: string; data: { ticket: string | null; kind: string | null; sealed: boolean } }

// sw.js를 서비스 워커 대신 vm에서 싣고 notificationFor를 꺼낸다
const ctx = vm.createContext({ self: { addEventListener() {} }, crypto, TextEncoder, TextDecoder, atob, indexedDB: undefined, console })
vm.runInContext(readFileSync(new URL('../public/sw.js', import.meta.url), 'utf8') + '\nthis.notificationFor = notificationFor', ctx)
const notificationFor = ctx.notificationFor as (m: unknown, getKey: (kid: number) => Promise<CryptoKey | null>) => Promise<Note>

const b64 = (u: Uint8Array) => Buffer.from(u).toString('base64')
const raw = new Uint8Array(32).map((_, i) => i + 1)
const enc = new TextEncoder()

async function seal(kid: number, tag: string, inner: Inner) {
  const key = await crypto.subtle.importKey('raw', raw, 'AES-GCM', false, ['encrypt'])
  const n = crypto.getRandomValues(new Uint8Array(12))
  const e = new Uint8Array(await crypto.subtle.encrypt({ name: 'AES-GCM', iv: n, additionalData: enc.encode(`railpunch-push1\n${kid}\n${tag}`) }, key, enc.encode(JSON.stringify(inner))))
  return { title: 'Railpunch', body: '확인할 일이 있습니다', tag, ticket: 'R-01', kind: 'ask', v: 1, kid, n: b64(n), e: b64(e) }
}
const keyOf = (kid: number) => async (k: number) => (k === kid ? crypto.subtle.importKey('raw', raw, 'AES-GCM', false, ['decrypt']) : null)

test('풀리면 안의 제목·본문·티켓을 쓴다', async () => {
  const m = await seal(7, 'ask:R-02', { title: 'R-02 확인 필요', body: '이 파일을 지울까요?', ticket: 'R-02', kind: 'ask', ans: 'perm' })
  const n = await notificationFor(m, keyOf(7))
  assert.equal(n.title, 'R-02 확인 필요')
  assert.equal(n.body, '이 파일을 지울까요?')
  assert.equal(n.tag, 'ask:R-02')
  assert.deepEqual({ ...n.data }, { ticket: 'R-02', kind: 'ask', sealed: true }) // 바깥 ticket(R-01)이 아니라 안의 값
})

test('열쇠 없음·다른 tag·변조·옛 형식이면 바깥 일반 문구', async () => {
  const m = await seal(7, 'ask:R-02', { title: '비밀 제목', body: '비밀 본문', ticket: 'R-02' })
  const plain = (n: Note) => { assert.equal(n.title, 'Railpunch'); assert.equal(n.body, '확인할 일이 있습니다'); assert.equal(n.data.ticket, 'R-01'); assert.equal(n.data.sealed, false) }
  plain(await notificationFor(m, keyOf(8))) // 열쇠 없음(다른 kid)
  plain(await notificationFor({ ...m, tag: 'ask:R-03' }, keyOf(7))) // 다른 알림의 tag로 바꿔 끼움 → AAD 불일치
  const e = Buffer.from(m.e, 'base64'); e[0] ^= 1
  plain(await notificationFor({ ...m, e: e.toString('base64') }, keyOf(7))) // 변조
  plain(await notificationFor({ ...m, v: undefined, e: undefined }, keyOf(7))) // 감싸지 않은 일반 푸시
  const old = await notificationFor({ title: 'R-01', body: '예전 서버 본문', ticket: 'R-01' }, keyOf(7)) // 예전 서버
  assert.equal(old.body, '예전 서버 본문')
})

test('⑦ 일꾼 세션 알림: 안쪽 ticket 「<mac>/<sid>」를 그대로 data.ticket으로, 바깥 평문 ticket은 쓰지 않는다', async () => {
  const m = await seal(7, 'ask:m2/R-03', { title: 'M2·R-03 · 확인 필요', body: '질문', ticket: 'abcdefghijklmnopqrstuvwxyz/R-03', kind: 'ask' })
  const outer = { ...m, ticket: '' }
  const n = await notificationFor(outer, keyOf(7))
  assert.equal(n.data.ticket, 'abcdefghijklmnopqrstuvwxyz/R-03')
  assert.equal(n.data.sealed, true)
  // 열쇠가 없으면 바깥(빈 ticket) → 목록만
  const n2 = await notificationFor(outer, async () => null)
  assert.equal(n2.data.ticket, null)
})
