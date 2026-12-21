// node --test scripts/termSize.test.ts : 손가락 화면 터미널 크기 보내기 판정(12/12 안드로이드 「자꾸 밑으로 스크롤됨」)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { sizeAct } from '../src/termSize.ts'

const b = { coarse: true, cols: 48, rows: 29, sentCols: 48, sentRows: 29, atBottom: true }

test('Mac 화면(손가락 화면 아님)은 늘 바로 보낸다', () => {
  assert.equal(sizeAct({ ...b, coarse: false, rows: 26, atBottom: false }), 'now')
  assert.equal(sizeAct({ ...b, coarse: false }), 'now')
})

test('처음이거나 칸 수가 바뀌면(회전·글꼴) 바로 보낸다', () => {
  assert.equal(sizeAct({ ...b, sentCols: 0, sentRows: 0 }), 'now')
  assert.equal(sizeAct({ ...b, cols: 90, rows: 20, atBottom: false }), 'now')
})

test('크기가 그대로면 보내지 않는다', () => {
  assert.equal(sizeAct(b), 'skip')
  assert.equal(sizeAct({ ...b, atBottom: false }), 'skip')
})

test('줄 수만 바뀜: 위로 올려 읽는 중이면 미루고, 맨 아래면 묶어 한 번', () => {
  assert.equal(sizeAct({ ...b, rows: 26, atBottom: false }), 'hold')
  assert.equal(sizeAct({ ...b, rows: 26, atBottom: true }), 'soon')
  assert.equal(sizeAct({ ...b, rows: 23, atBottom: true }), 'soon') // 자판이 열려 줄어듦(맨 아래에서 치는 중)
})
