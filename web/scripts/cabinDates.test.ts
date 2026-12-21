import { test } from 'node:test'
import assert from 'node:assert/strict'
import { cabinRows, moveDay, weekDays } from '../src/cabinDates.ts'

const day = new Date(2026, 11, 31, 12)
const tomorrow = moveDay(day, 1)
const card = { ticket: 'R-1', project: 'Gallery', title: 'Poster', agent: 'claude', state: 'done', summary: '가'.repeat(6000),
  createdAt: day.toISOString(), doneAt: tomorrow.toISOString(), shelved: true }
const output = { kind: 'done', title: 'old', chat: 'past', ticket: 'R-1', at: tomorrow.toISOString() }

test('일요일부터 토요일까지 연도 경계와 지난주·다음주 이동', () => {
  assert.deepEqual(weekDays(day).map(d => d.getDate()), [27, 28, 29, 30, 31, 1, 2])
  assert.equal(weekDays(day)[0].getDay(), 0)
  assert.equal(moveDay(day, 7).getFullYear(), 2027)
  assert.deepEqual(moveDay(moveDay(day, 7), -7), day)
})

test('요청일·완료일 분리, 프로젝트와 제목 검색, 보관 카드 우선, 긴 요약 유지', () => {
  assert.equal(cabinRows('results', day, '', [card], []).length, 0)
  assert.equal(cabinRows('tasks', day, ' gallERY ', [card], [output])[0].card, card)
  assert.equal(cabinRows('tasks', tomorrow, '', [card], [output]).length, 0)
  const rows = cabinRows('results', tomorrow, 'post', [card], [output])
  assert.equal(rows.length, 1)
  assert.equal(rows[0].card.summary?.length, 6000)
  assert.equal(rows[0].card.shelved, true)
  assert.equal(cabinRows('results', tomorrow, 'unknown', [card], []).length, 0)
})

test('이전 결과 중복 제거와 미완료 제외, 예정 자료가 없는 날은 빈 목록', () => {
  assert.equal(cabinRows('results', tomorrow, '', [], [output, output]).length, 1)
  const working = { ...card, state: 'working', doneAt: undefined }
  assert.equal(cabinRows('results', day, '', [working], []).length, 0)
  assert.equal(cabinRows('tasks', day, '', [working], []).length, 1)
  assert.equal(cabinRows('tasks', tomorrow, '', [working], []).length, 0)
})

test('전체 기간은 완료일이 다른 결과를 최신 순으로 찾고 진행 중인 일은 제외한다', () => {
  const older = { ...card, ticket: 'R-2', doneAt: day.toISOString() }
  const working = { ...card, ticket: 'R-3', state: 'working' }
  assert.deepEqual(cabinRows('results', null, 'gallery', [older, working, card], []).map(r => r.card.ticket), ['R-1', 'R-2'])
})
