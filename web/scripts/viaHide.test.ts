// node --test scripts/viaHide.test.ts : 휴대폰 + 다른 Mac 세션에서 숨긴 단추 = 서버 허용 목록 밖(개발총괄 12/9)
// ALLOW는 서버 via_allow(검토, 12/9 deliver·models 더한 판)를 옮긴 것. 서버 목록이 바뀌면 여기도 같이 고친다.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { VIA_HIDDEN, VIA_KEPT, viaHidden } from '../src/viaHide.ts'

const ALLOW: [string, RegExp][] = [
  ['GET', /^\/api\/sessions$/], ['GET', /^\/api\/shelf$/], ['GET', /^\/api\/plans\/[^/]+$/], ['GET', /^\/api\/projects$/], ['GET', /^\/api\/setup$/], ['GET', /^\/api\/models$/],
  ['POST', /^\/api\/sessions\/[^/]+\/(answer|input|end|deliver|title)$/], ['POST', /^\/api\/sessions\/[^/]+\/ask\/answer$/],
  ['POST', /^\/api\/plans\/[^/]+\/pick$/], ['POST', /^\/api\/sessions$/],
  ['DELETE', /^\/api\/sessions\/[^/]+$/], ['PUT', /^\/api\/sessions\/[^/]+\/tags$/], ['PATCH', /^\/api\/sessions\/[^/]+\/mark$/],
]
const allowed = (method: string, path: string) => ALLOW.some(([m, re]) => m === method && re.test(path.replace('{id}', 'abc')))

test('숨긴 단추가 부르는 경로는 모두 허용 목록 밖', () => {
  for (const h of VIA_HIDDEN) assert.equal(allowed(h.method, h.path), false, `${h.where} ${h.method} ${h.path}`)
})

test('남긴 단추가 부르는 경로는 모두 허용 목록 안(보이는데 403인 곳이 없게)', () => {
  for (const k of VIA_KEPT) assert.equal(allowed(k.method, k.path), true, `${k.where} ${k.method} ${k.path}`)
})

test('경로 목록이 api(live.ts)가 실제로 부르는 경로와 같다', () => {
  const src = readFileSync(new URL('../src/live.ts', import.meta.url), 'utf8')
  for (const tail of ['/archive`', '/trash`', '/stopped/${action}`', '/recover`', '/end`', '/input`', '/answer`']) assert.ok(src.includes(tail), tail)
  for (const a of ['resume', 'handoff', 'revert']) assert.ok(VIA_HIDDEN.some((h) => h.path.endsWith(`/stopped/${a}`)), a)
})

test('휴대폰이고 다른 Mac 세션일 때만 숨긴다', () => {
  assert.equal(viaHidden(true, { id: 'm2' }), true)
  assert.equal(viaHidden(true, undefined), false)
  assert.equal(viaHidden(false, { id: 'm2' }), false)
})
