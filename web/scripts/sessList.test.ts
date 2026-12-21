// 이 Mac 세션 목록 받기(1.2.1 ②): 줄인 목록·예전 서버 세 모양, same이면 지난 목록
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { nextV, readList } from '../src/sessList.ts'
import type { LiveSession } from '../src/live.ts'

const s1 = { id: 'a', project: 'p', agent: 'claude', createdAt: '2026-12-11T00:00:00Z', exited: false, exitCode: 0, meta: { text: '할 일' } } as LiveSession

test('세 모양: 배열(예전 서버, v 없음)·{v,sessions}·{same,v}', () => {
  assert.deepEqual(readList([s1], null), { v: '', sessions: [s1] })
  const got = readList({ v: 'abc', sessions: [s1] }, null)
  assert.deepEqual(got, { v: 'abc', sessions: [s1] })
  // same: 지난 목록 그대로(같은 객체)
  assert.equal(readList({ same: true, v: 'abc' }, got), got)
})

test('same인데 지난 목록이 없거나 v가 다르면 null(빈 v로 다시 받음)', () => {
  assert.equal(readList({ same: true, v: 'abc' }, null), null)
  assert.equal(readList({ same: true, v: 'abc' }, { v: 'zzz', sessions: [] }), null)
  assert.equal(readList({ same: true, v: '' }, { v: '', sessions: [] }), null)
  assert.equal(readList({ v: 'x' }, null), null)
  assert.equal(readList(null, null), null)
  assert.equal(readList('oops', null), null)
})

test('다음에 보낼 v: 처음·배열 뒤에는 빈 v', () => {
  assert.equal(nextV(null), '')
  assert.equal(nextV({ v: '', sessions: [] }), '')
  assert.equal(nextV({ v: 'abc', sessions: [] }), 'abc')
})

// 서버 공용 표본(서버 커밋 뒤 main testdata/에 생김). 없으면 건너뜀
const sample = new URL('../../testdata/sessions-lite-sample.json', import.meta.url)
test('서버 표본(sessions-lite-sample.json): 읽을 수 있고, 빠진 칸이 웹이 쓰지 않는 칸뿐이다', { skip: !existsSync(sample) && '표본 없음(서버 lite 커밋 전)' }, () => {
  const body = JSON.parse(readFileSync(sample, 'utf8'))
  const got = readList(body, null)
  assert.ok(got && got.v !== '' && got.sessions.length > 0)
  // 웹 toTicket(live.ts)·handoffShown이 meta에서 읽는 키. 서버 liteMetaKeys(19키 + rtc 고르기 화면 id)와 같아야 한다
  const webKeys = new Set(['projectId', 'text', 'request', 'createdAt', 'agent', 'permission', 'attachments', 'route', 'dispatched', 'dispatch', 'tierMark', 'handoffFrom', 'handoffReq', 'why', 'parentId', 'reopenOf', 'group', 'planId', 'planSide', 'id'])
  for (const s of got.sessions) {
    for (const k of Object.keys(s.meta ?? {})) assert.ok(webKeys.has(k), `meta.${k}`)
    // meta.text가 문자열이면 prompt가 빠져도 toTicket은 meta.text를 먼저 본다
    if (typeof s.meta?.text === 'string') assert.equal(s.prompt, undefined)
    // 끝난 세션(exited·ended)만 lastOutput이 있다(doneAt에 씀: toTicket·폴링은 exited, stateToPatch는 exited||ended)
    if (s.exited || s.ended) assert.ok(s.lastOutput && !Number.isNaN(Date.parse(s.lastOutput)))
    else assert.equal(s.lastOutput, undefined)
  }
  assert.equal(readList({ same: true, v: got.v }, got), got)
})
