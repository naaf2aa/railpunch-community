// node --test scripts/decideTouch.test.ts : Mac 화면 [Touch ID로 허용] 단추 상태·결정 카드 갱신 비교(12/11)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { decideSame, touchView } from '../src/gate/decideText.ts'

const ok = { phone: false, mac: 'ok' }

test('휴대폰·너무 긴 명령·옛 서버(paths 없음)는 단추를 숨긴다', () => {
  assert.deepEqual(touchView({ paths: ok }, true, null), { s: 'hide' })
  assert.deepEqual(touchView({ paths: ok, tooLong: true }, false, null), { s: 'hide' })
  assert.deepEqual(touchView({}, false, null), { s: 'hide' })
})

test('허용 길이 ok가 아니면 꺼짐(까닭은 paths.mac)', () => {
  for (const mac of ['nobar', 'pending', 'none']) assert.deepEqual(touchView({ paths: { phone: true, mac } }, false, null), { s: 'off', why: mac })
  assert.deepEqual(touchView({ paths: ok }, false, null), { s: 'ready' })
})

test('누른 뒤에는 서버 요청이 보일 때까지, 그리고 요청이 열려 있는 동안 기다림', () => {
  assert.deepEqual(touchView({ paths: ok }, false, 0), { s: 'wait' })
  assert.deepEqual(touchView({ paths: ok, touch: { seq: 1 } }, false, 0), { s: 'wait' })
  assert.deepEqual(touchView({ paths: ok, touch: { seq: 1 } }, false, null), { s: 'wait' })
})

test('취소·실패·시간 초과면 다시 누를 수 있고 까닭을 보인다', () => {
  for (const why of ['cancel', 'fail', 'timeout'] as const) assert.deepEqual(touchView({ paths: ok, touch: { seq: 2, why } }, false, null), { s: 'ready', again: why })
  // 다시 눌렀는데(sent=2) 서버가 아직 새 요청(3)을 안 보임: 기다림, 새 요청이 끝나면 다시 ready
  assert.deepEqual(touchView({ paths: ok, touch: { seq: 2, why: 'cancel' } }, false, 2), { s: 'wait' })
  assert.deepEqual(touchView({ paths: ok, touch: { seq: 3, why: 'fail' } }, false, 2), { s: 'ready', again: 'fail' })
})

test('같은 결정이라도 허용 길·안내·Touch ID 요청이 바뀌면 카드를 새로 그린다', () => {
  const a = { note: '', paths: { phone: false, mac: 'nobar' } }
  assert.equal(decideSame(a, { ...a }), true)
  assert.equal(decideSame(a, { ...a, paths: ok }), false)
  assert.equal(decideSame(a, { ...a, note: 'x' }), false)
  assert.equal(decideSame({ paths: ok }, { paths: ok, touch: { seq: 1 } }), false)
  assert.equal(decideSame({ paths: ok, touch: { seq: 1 } }, { paths: ok, touch: { seq: 1, why: 'cancel' } }), false)
  assert.equal(decideSame({}, {}), true)
})
