// node --test scripts/decideAuto.test.ts : Mac 화면 Touch ID 창 저절로 띄우기 조건·「한 번만」(12/11), 큰 카드 요약·허용 길
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { autoTouch, cmdSummary, focusPlace, pathKeys, type AutoTouchIn } from '../src/gate/decideText.ts'

const ok = { phone: false, mac: 'ok' as const }
const base: AutoTouchIn = { phone: false, need: { paths: ok }, visible: true, focused: true, place: 'here', fired: false, baseSeq: 0 }
const at = (o: Partial<AutoTouchIn>, need?: AutoTouchIn['need']) => autoTouch({ ...base, ...o, need: need ?? base.need })

test('조건이 다 맞으면 띄운다(보고 있는 중 결정이 걸림, 「확인 필요」로 들어감 모두 같은 규칙)', () => {
  assert.equal(at({}), true)
})

test('휴대폰·너무 긴 명령·옛 서버·허용 길이 ok 아님이면 띄우지 않는다', () => {
  assert.equal(at({ phone: true }), false)
  assert.equal(at({}, { paths: ok, tooLong: true }), false)
  assert.equal(at({}, {}), false)
  for (const mac of ['nobar', 'pending', 'none'] as const) assert.equal(at({}, { paths: { phone: true, mac } }), false)
})

test('창이 안 보이거나 초점이 없으면 띄우지 않는다(보이고 초점이 오면 그때 띄움)', () => {
  assert.equal(at({ visible: false }), false)
  assert.equal(at({ focused: false }), false)
  assert.equal(at({ visible: true, focused: true }), true)
})

test('초점 자리: 이 세션 작업 칸·글을 치지 않는 곳(「확인 필요」 목록 단추)이면 띄우고, 다른 입력칸·다른 세션 칸이면 안 띄운다', () => {
  assert.equal(at({ place: 'here' }), true)
  assert.equal(at({ place: 'none' }), true)
  assert.equal(at({ place: 'edit' }), false)
  assert.equal(at({ place: 'other' }), false)
  assert.equal(focusPlace(true, false, true), 'here') // 터미널(xterm textarea)도 이 세션 칸 안이면 here
  assert.equal(focusPlace(false, true, true), 'other')
  assert.equal(focusPlace(false, false, true), 'edit')
  assert.equal(focusPlace(false, false, false), 'none')
})

test('한 번만: 이번에 띄웠으면(단추 포함) 다시 띄우지 않는다', () => {
  assert.equal(at({ fired: true }), false)
  // 띄운 뒤 취소·실패·시간 초과로 끝나도 같은 마운트에서는 다시 안 띄움
  for (const why of ['cancel', 'fail', 'timeout']) assert.equal(at({ fired: true }, { paths: ok, touch: { seq: 5, why } }), false)
})

test('열린 요청이 있으면 띄우지 않는다(다른 탭이 이미 띄움)', () => {
  assert.equal(at({}, { paths: ok, touch: { seq: 5 } }), false)
  assert.equal(at({ baseSeq: 5 }, { paths: ok, touch: { seq: 5 } }), false)
})

test('이번에 연 뒤 다른 탭이 띄웠다가 취소됐으면 이 탭도 다시 띄우지 않는다', () => {
  // 연 순간 요청 없음(baseSeq 0) → 다른 탭 요청 7 → 취소
  assert.equal(at({ baseSeq: 0 }, { paths: ok, touch: { seq: 7, why: 'cancel' } }), false)
})

test('나갔다 다시 들어오면(새 마운트, baseSeq = 지금 번호) 앞 요청이 끝났으면 한 번 더 띄운다', () => {
  for (const why of ['cancel', 'fail', 'timeout']) assert.equal(at({ baseSeq: 7 }, { paths: ok, touch: { seq: 7, why } }), true)
})

test('한 줄 요약', () => {
  assert.equal(cmdSummary('\n  rm -rf build  \n'), 'rm -rf build')
  assert.equal(cmdSummary('git push origin main\necho done'), 'git push origin main …')
  assert.equal(cmdSummary(''), '')
  const long = cmdSummary('x'.repeat(300))
  assert.equal([...long].length, 120)
  assert.ok(long.endsWith('…'))
})

test('허용 길 줄', () => {
  assert.deepEqual(pathKeys(undefined), [])
  assert.deepEqual(pathKeys(ok), ['gate.decidePathMacOk', 'gate.decidePathPhoneOff'])
  assert.deepEqual(pathKeys({ phone: true, mac: 'nobar' }), ['gate.decideMacNoBar', 'gate.decidePathPhoneOn'])
  assert.deepEqual(pathKeys({ phone: false, mac: 'pending' }), ['gate.decideMacPending', 'gate.decidePathPhoneOff'])
  assert.deepEqual(pathKeys({ phone: false, mac: 'none' }), ['gate.decideMacNone', 'gate.decidePathPhoneOff'])
})
