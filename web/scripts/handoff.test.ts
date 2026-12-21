import { test } from 'node:test'
import assert from 'node:assert/strict'
import { handoffRawText, handoffShown } from '../src/handoff.ts'

const en = (req: string) => `Handed off: ${req}`
const meta = { text: '넘겨받음: 결제 고치기', handoffFrom: 'R-01', handoffReq: '결제 고치기' }

test('넘겨받음 이름: 원래 글자 그대로면 화면 언어로, 서버로는 원래 글자로', () => {
  const shown = handoffShown(meta, en)
  assert.equal(shown, 'Handed off: 결제 고치기')
  assert.equal(handoffRawText({ ...meta, text: shown }, en), '넘겨받음: 결제 고치기')
})
test('이름을 바꿨거나 옛 세션이면 글자 그대로', () => {
  assert.equal(handoffShown({ ...meta, text: '새 이름' }, en), undefined)
  assert.equal(handoffRawText({ ...meta, text: '새 이름' }, en), '새 이름')
  assert.equal(handoffShown({ text: '넘겨받음: 옛 요청' }, en), undefined)
  assert.equal(handoffRawText({ text: '넘겨받음: 옛 요청' }, en), '넘겨받음: 옛 요청')
})
