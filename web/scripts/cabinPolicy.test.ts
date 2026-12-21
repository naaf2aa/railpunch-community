import test from 'node:test'
import assert from 'node:assert/strict'
import { approvalText, saveAskEdits } from '../src/cabinPolicy.ts'

test('기본 설정은 요청을 바꾸지 않으며, 추가 확인 문구는 선택할 때만 붙인다', () => {
  let stored = ''
  const before = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  try {
    Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: {
      getItem: () => stored,
      setItem: (_: string, value: string) => { stored = value },
    } })
    assert.equal(approvalText('본문', '먼저 확인'), '본문')
    assert.equal(saveAskEdits(true), true)
    assert.equal(approvalText('본문', '먼저 확인'), '본문\n\n먼저 확인')
    saveAskEdits(false)
    assert.equal(approvalText('본문', '먼저 확인'), '본문')
    Object.defineProperty(globalThis, 'localStorage', { configurable: true, get() { throw Error() } })
    assert.equal(saveAskEdits(true), false)
  } finally {
    if (before) Object.defineProperty(globalThis, 'localStorage', before)
    else Reflect.deleteProperty(globalThis, 'localStorage')
  }
})
