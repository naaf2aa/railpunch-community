// node --test scripts/notes.test.ts : 업데이트 노트 카드 판단(1.1.4). 기준 판은 웹 묶음 판(RAILPUNCH_VERSION, 없으면 가장 높은 노트 판)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { cardItems, cardPlan, currentVersion, type NoteSet } from '../src/notesPlan.ts'

const n = (added: number, fixed: number) => [added ? '## 새로\n' + Array.from({ length: added }, (_, i) => `- a${i}`).join('\n') : '', fixed ? '## 고침\n' + Array.from({ length: fixed }, (_, i) => `- f${i}`).join('\n') : ''].join('\n') // i18n-ok
const SET: NoteSet = { '1.0.5': { ko: n(1, 1) }, '1.1.0': { ko: n(1, 1) }, '1.1.1': { ko: n(0, 1) }, '1.1.3': { ko: n(0, 1) }, '1.1.4': { ko: n(1, 3) } }

test('지금 판: 빌드 값이 있으면 그것, 없으면 가장 높은 노트 판', () => {
  assert.equal(currentVersion('1.1.4', SET), '1.1.4')
  assert.equal(currentVersion('', SET), '1.1.4')
  assert.equal(currentVersion('dev', SET), '1.1.4')
  assert.equal(currentVersion('', {}), '')
})

test('처음 설치(본 판 없음)는 띄우지 않고 지금 판만 적는다', () => {
  assert.deepEqual(cardPlan(null, '1.1.4', SET), { show: false, skipped: 0, remember: '1.1.4' })
})

test('판이 올랐으면 한 번 띄우고, 건너뛴 판 수를 센다', () => {
  assert.deepEqual(cardPlan('1.1.3', '1.1.4', SET), { show: true, skipped: 0, remember: null })
  assert.deepEqual(cardPlan('1.1.0', '1.1.4', SET), { show: true, skipped: 2, remember: null }, '1.1.1·1.1.3 건너뜀')
  assert.deepEqual(cardPlan('1.0.9', '1.1.4', SET), { show: true, skipped: 3, remember: null }, '노트가 있는 판만 센다(1.1.0·1.1.1·1.1.3)')
})

test('같은 판·낮은 판(되돌림)·판 모름이면 띄우지 않는다', () => {
  assert.equal(cardPlan('1.1.4', '1.1.4', SET).show, false)
  assert.equal(cardPlan('1.2.0', '1.1.4', SET).show, false)
  assert.equal(cardPlan('1.1.3', '', SET).show, false)
  assert.deepEqual(cardPlan('1.1.3', '1.1.5', SET), { show: false, skipped: 0, remember: '1.1.5' }, '그 판 노트가 없으면 적기만')
})

test('카드 항목: 새로 먼저, 합쳐 max개, 나머지 수', () => {
  const note = { added: ['a'], fixed: ['f0', 'f1', 'f2', 'f3'] }
  assert.deepEqual(cardItems(note, 4), { added: ['a'], fixed: ['f0', 'f1', 'f2'], more: 1 })
  assert.deepEqual(cardItems(note, 3), { added: ['a'], fixed: ['f0', 'f1'], more: 2 }, '휴대폰')
  assert.deepEqual(cardItems({ added: [], fixed: ['f'] }, 4), { added: [], fixed: ['f'], more: 0 })
})

test('1.4.1 → 1.4.1.1 → 1.4.2 순서로 안내하고 되돌리면 숨긴다', () => {
  const set: NoteSet = { '1.4.1': { ko: n(1, 0) }, '1.4.1.1': { ko: n(0, 1) }, '1.4.2': { ko: n(1, 1) } }
  assert.equal(currentVersion('1.4.1.1', set), '1.4.1.1')
  assert.equal(currentVersion('', set), '1.4.2')
  for (const bad of ['1.4.1.0', '1.4.1.01', '01.4.1', '1.4.01']) {
    assert.equal(currentVersion(bad, set), '1.4.2')
    assert.equal(cardPlan('1.4.1', bad, set).show, false)
  }
  assert.deepEqual(cardPlan('1.4.1', '1.4.1.1', set), { show: true, skipped: 0, remember: null })
  assert.equal(cardPlan('1.4.1.1', '1.4.2', set).show, true)
  assert.equal(cardPlan('1.4.1', '1.4.2', set).skipped, 1)
  assert.equal(cardPlan('1.4.1.1', '1.4.1', set).show, false)
  assert.equal(cardPlan('1.4.1.1', '1.4.1.1', set).show, false)
})
