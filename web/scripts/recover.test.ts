// node --test scripts/recover.test.ts : 끊긴 세션 복구 안내 규칙(서버 recover_session.go 계약)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { recoverErrKey, recoverKey, recoverOf, recoverView, reviveBase } from '../src/recoverRules.ts'

const own = { via: false, done: true }
const R = (state: string, mode?: string, why?: string) => recoverOf({ recover: state, recoverMode: mode, recoverWhy: why })

test('서버 값 읽기: 모르는 상태는 없는 것으로', () => {
  assert.equal(recoverOf({}), undefined)
  assert.equal(recoverOf({ recover: 'weird' }), undefined)
  assert.deepEqual(recoverOf({ recover: 'gone', recoverMode: 'shell', recoverWhy: '' }), { state: 'gone', mode: 'shell', why: undefined })
  assert.equal(recoverOf({ recover: 'gone', recoverMode: 'x' })?.mode, undefined)
  assert.equal(recoverKey(R('gone', 'agent')), 'gone|agent|')
})

test('소유자(직접 연결)만 복구 단추: agent·shell', () => {
  assert.deepEqual(recoverView(R('gone', 'agent'), own), { kind: 'agent', can: true })
  assert.deepEqual(recoverView(R('gone', 'shell'), own), { kind: 'shell', can: true })
})

test('재접속 중·확인 못 함은 단추 없이 안내만', () => {
  assert.deepEqual(recoverView(R('reconnecting'), own), { kind: 'reconnecting' })
  assert.deepEqual(recoverView(R('unreachable'), own), { kind: 'unreachable' })
})

test('복구 불가: 원격 SSH·대화 번호 없음, mode가 비어도 단추 없음', () => {
  assert.deepEqual(recoverView(R('gone', 'none', 'remote'), own), { kind: 'none', why: 'remote' })
  assert.deepEqual(recoverView(R('gone', 'none', 'no-conversation'), own), { kind: 'none', why: 'no-conversation' })
  assert.deepEqual(recoverView(R('gone'), own), { kind: 'none', why: 'no-conversation' })
})

test('경유 연결은 상태만, 끝낸 세션·살아 있는 세션은 안 보임', () => {
  assert.deepEqual(recoverView(R('gone', 'agent'), { via: true, done: true }), { kind: 'via' })
  assert.deepEqual(recoverView(R('gone', 'agent'), { ...own, ended: true }), { kind: 'hidden' })
  assert.deepEqual(recoverView(R('gone', 'agent'), { via: false, done: false }), { kind: 'hidden' })
  assert.deepEqual(recoverView(undefined, own), { kind: 'hidden' })
})

test('서버 오류 코드마다 사전 키가 있다(7개 언어)', () => {
  const codes = ['not-found', 'not-recoverable', 'busy', 'holder-unreachable', 'no-conversation', 'remote', 'no-dir', 'project-deleted', 'start-failed']
  for (const lang of ['ko', 'en', 'ja', 'zh-Hans', 'zh-Hant', 'es', 'fr']) {
    const d = JSON.parse(readFileSync(new URL(`../src/i18n/${lang}.json`, import.meta.url), 'utf8')).recover
    for (const c of codes) { assert.equal(recoverErrKey(c), `recover.err.${c}`); assert.ok(d.err[c], `${lang} ${c}`) }
    for (const k of ['label', 'title', 'via', 'reconnecting', 'unreachable', 'agent', 'shell', 'remote', 'noConversation', 'openAgent', 'openShell', 'working', 'noRerun']) assert.ok(d[k], `${lang} ${k}`)
  }
  assert.equal(recoverErrKey('zzz'), null)
})

test('화면은 명령·입력을 다시 실행하지 않는다는 문구를 단추와 함께 그린다', () => {
  const src = readFileSync(new URL('../src/Recover.tsx', import.meta.url), 'utf8')
  assert.ok(src.includes("recover.noRerun") && src.includes('api.recover'))
})

test('복구 성공: 같은 id가 살아 돌아오면 done에서 벗어난 바탕을 준다', () => {
  const done = { id: 'a', status: 'done', agent: 'claude', doneAt: 5, recover: R('gone', 'agent') } as never
  const s = { exited: false, state: '' }
  const b = reviveBase(s, done, false)!
  assert.equal(b.status, 'running'); assert.equal(b.doneAt, undefined)
  const sh = reviveBase(s, done, true)!
  assert.equal(sh.status, 'idle'); assert.equal(sh.shellUnknown, true)
})

test('복구 안내가 없던 done이나 명시 종료(ended)·아직 죽은 세션은 되살리지 않는다', () => {
  const rec = R('gone', 'agent')
  assert.equal(reviveBase({ state: '' }, { id: 'a', status: 'done' } as never, false), null)
  assert.equal(reviveBase({ ended: true }, { id: 'a', status: 'done', recover: rec } as never, false), null)
  assert.equal(reviveBase({ exited: true }, { id: 'a', status: 'done', recover: rec } as never, false), null)
  assert.equal(reviveBase({ state: '' }, { id: 'a', status: 'running', recover: rec } as never, false), null)
  assert.deepEqual(recoverView(rec, { ...own, ended: true }), { kind: 'hidden' })
})

test('연결: live.ts가 되살림·ended를 티켓에 반영하고, 화면은 세션마다 새로 그리며 터미널을 다시 잇는다', () => {
  const l = readFileSync(new URL('../src/live.ts', import.meta.url), 'utf8')
  assert.ok(l.includes('reviveBase(s, t, isShell(t.agent))') && l.includes('ended: s.ended || undefined') && l.includes('{ ended: true }'))
  const d = readFileSync(new URL('../src/Detail.tsx', import.meta.url), 'utf8')
  assert.ok(d.includes('<RecoverBar key={t.liveId ?? t.id}') && d.includes('${t.liveId}:${termGen}'))
  assert.ok(readFileSync(new URL('../src/Recover.tsx', import.meta.url), 'utf8').includes('ended: !!t.ended'))
})
