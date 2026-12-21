// node --test scripts/pairFail.test.ts : 짝 맺기 실패 응답(1.2.0)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readPairFail } from '../src/pairFail.ts'

test('아는 code는 문구 키로', () => {
  assert.equal(readPairFail('{"code":"pair-not-found","error":"x"}').key, 'pair_notFound')
  assert.equal(readPairFail('{"code":"mac-offline","error":"x"}').key, 'pair_macOffline')
  assert.equal(readPairFail('{"code":"too-many","error":"x"}').key, 'pair_tooMany')
  assert.equal(readPairFail('{"code":"pair-limit","error":"x","limit":5,"count":5}').key, 'pair_limit') // 1.3.0
})

test('모르는 code는 error 글, 옛 edge 글은 그대로', () => {
  assert.deepEqual(readPairFail('{"code":"remote-off","error":"원격이 꺼져 있습니다"}'), { key: undefined, msg: '원격이 꺼져 있습니다' })
  assert.deepEqual(readPairFail(' Mac이 꺼져 있거나 잠들어 있습니다\n'), { msg: 'Mac이 꺼져 있거나 잠들어 있습니다' })
  assert.deepEqual(readPairFail(''), { msg: '' })
})

test('Object 속성 이름인 code는 모르는 code로', () => {
  assert.equal(readPairFail('{"code":"constructor","error":"x"}').key, undefined)
  assert.equal(readPairFail('{"code":"__proto__","error":"x"}').key, undefined)
})
