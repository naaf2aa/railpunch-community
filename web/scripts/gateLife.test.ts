// node --test scripts/gateLife.test.ts : 본인 확인 생명주기(감사 ④-1·④-2). 실제 src/gate/gate.ts를 변환해 가짜 링크·문서로 돌린다
import fs from 'node:fs'
import vm from 'node:vm'
import { stripTypeScriptTypes } from 'node:module'
import { test } from 'node:test'
import assert from 'node:assert/strict'

// node의 타입 지우기로 읽고(typescript 패키지에 기대지 않는다), import·export만 vm에서 돌 모양으로 바꾼다
const src = stripTypeScriptTypes(fs.readFileSync(new URL('../src/gate/gate.ts', import.meta.url), 'utf8'))
const names: string[] = []
const js = src
  .replace(/^import \{([^}]*)\} from '([^']+)'/gm, (_m, n: string, from: string) => `const {${n}} = require('${from}')`)
  .replace(/^export \{[^}]*\}\s*$/gm, '')
  .replace(/^export (async function|function|const|let|class) (\w+)/gm, (_m, k: string, n: string) => { names.push(n); return `${k} ${n}` })
  + `\n${names.map((n) => `exports.${n} = ${n}`).join('\n')}\n`

function fixture() {
  let recv: (m: Record<string, unknown>) => void = () => {}
  const sent: Record<string, unknown>[] = []
  const events: Record<string, () => void> = {}
  const doc = { visibilityState: 'visible', addEventListener: (n: string, cb: () => void) => { events[n] = cb } }
  const window = { setTimeout, addEventListener: (n: string, cb: () => void) => { events[n] = cb } }
  const link = { onGate: (cb: typeof recv) => { recv = cb }, sendGate: (m: Record<string, unknown>) => { sent.push(m); return true } }
  const exports: Record<string, (...a: unknown[]) => unknown> = {}
  vm.runInNewContext(js, { exports, require: (n: string) => (n === '../rtcLink' ? { link } : { b64uDec: (x: unknown) => x, b64uEnc: (x: unknown) => x }), document: doc, window, clearTimeout, Date, Map, Set })
  return { api: exports, sent, reply: (m: Record<string, unknown>) => recv(m), hide: () => { doc.visibilityState = 'hidden'; events.visibilitychange() } }
}

test('id가 있는 성공 답도 15분 유지에 반영되고, 숨기면 lock과 함께 풀린다', async () => {
  const f = fixture()
  const p = f.api.gateAsk({ op: 'answer', cid: 'c' }) as Promise<{ op: string }>
  f.reply({ id: f.sent[0].id, op: 'ok', kind: 'ssh-open', until: Date.now() + 900_000 })
  assert.equal((await p).op, 'ok')
  assert.ok((f.api.heldSshUntil() as number) > Date.now())
  f.hide()
  assert.ok(f.sent.some((m) => m.op === 'lock'))
  assert.equal(f.api.heldSshUntil(), 0)
})

test('답을 기다리는 중 숨기면 lock을 보내고, 기다리던 답은 gate-hidden으로 끝나 늦은 ok가 이어지지 않는다', async () => {
  const f = fixture()
  const p = f.api.gateAsk({ op: 'answer', cid: 'c' }) as Promise<{ op: string; code?: string }>
  const id = f.sent[0].id
  f.hide()
  assert.ok(f.sent.some((m) => m.op === 'lock'))
  const r = await p
  assert.equal(r.code, 'gate-hidden')
  f.reply({ id, op: 'ok', kind: 'ssh-open', until: Date.now() + 900_000 }) // 늦게 온 ok
  assert.equal(f.api.heldSshUntil(), 0)
})

test('늦게 온, 이미 끝난 id의 ok는 유지 표시를 켜지 않는다(a5-4)', async () => {
  const f = fixture()
  f.reply({ id: 'g999', op: 'ok', kind: 'ssh-open', until: Date.now() + 900_000 })
  f.reply({ op: 'ok', until: Date.now() + 900_000 })
  assert.equal(f.api.heldSshUntil(), 0)
})

test('숨겨진 동안 새 확인은 보내지 않고 gate-hidden으로 끝난다(r3 숨김 경계)', async () => {
  const f = fixture()
  f.api.onEnroll(() => {}) // 링크·숨김 듣기를 건다
  f.hide()
  const n = f.sent.length
  const r = (await f.api.gateAsk({ op: 'begin', kind: 'ssh-open', ref: 'x' })) as { code?: string }
  assert.equal(r.code, 'gate-hidden')
  assert.equal(f.sent.length, n)
})
