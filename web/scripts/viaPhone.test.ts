// node --test scripts/viaPhone.test.ts : 휴대폰 두 Mac 한 목록(⑦ 1.2.0)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { macsOn, noteTicket, phoneOff, phoneSubKey } from '../src/viaPhone.ts'

test('입구: Mac 화면은 감춤 스위치만, 휴대폰은 viaMacs까지', () => {
  assert.equal(macsOn({ features: { multiMac: true } }, false), true)
  assert.equal(macsOn({ features: { multiMac: false } }, false), false)
  assert.equal(macsOn({ features: { multiMac: true } }, true), false)
  assert.equal(macsOn({ features: { multiMac: true }, viaMacs: false }, true), false)
  assert.equal(macsOn({ features: { multiMac: true }, viaMacs: true }, true), true)
  assert.equal(macsOn({ viaMacs: true }, true), false)
  assert.equal(macsOn(null, true), false)
})

test('구독 키: 다른 Mac 세션은 「<mac>/<id>」, 이 Mac 세션은 그대로', () => {
  assert.equal(phoneSubKey('@dc6cabcdefghijklmnopqrstu:s1'), 'dc6cabcdefghijklmnopqrstu/s1')
  assert.equal(phoneSubKey('s1'), 's1')
  assert.equal(phoneSubKey('R-03'), 'R-03')
})

test('휴대폰 단추 꺼짐 거절만 골라냄', () => {
  assert.equal(phoneOff({ code: 'phone-macs-off' }), true)
  assert.equal(phoneOff({ code: 'not-allowed' }), false)
  assert.equal(phoneOff(undefined), false)
})

test('⑦ 일꾼 세션 알림: 「<mac>/<sid>」는 입구가 켜졌으면 @mac:sid, 꺼졌으면 목록만(null), 이 Mac 세션은 그대로', () => {
  assert.deepEqual(noteTicket('abcdefghijklmnopqrstuvwxyz/R-03', true), { id: '@abcdefghijklmnopqrstuvwxyz:R-03', remote: true })
  assert.equal(noteTicket('abcdefghijklmnopqrstuvwxyz/R-03', false), null)
  assert.deepEqual(noteTicket('R-03', false), { id: 'R-03', remote: false })
  assert.deepEqual(noteTicket('R-03', true), { id: 'R-03', remote: false })
  // 구독 키와 서로 반대 방향
  assert.equal(phoneSubKey(noteTicket('m2/R-03', true)!.id), 'm2/R-03')
})
