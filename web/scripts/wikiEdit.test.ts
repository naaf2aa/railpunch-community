// node --test scripts/wikiEdit.test.ts : 웹 노트 본문 고치기(1.2.0 ①)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { editFail, stripFront, whoChanged } from '../src/wikiEdit.ts'

test('머리말을 떼고 본문만, 머리말이 없거나 닫히지 않았으면 그대로', () => {
  assert.equal(stripFront('---\ntitle: a\n---\n# a\n\n본문\n'), '# a\n\n본문\n')
  assert.equal(stripFront('# a\n본문'), '# a\n본문')
  assert.equal(stripFront('---\ntitle: a\n본문'), '---\ntitle: a\n본문')
  assert.equal(stripFront('---\r\nt: 1\r\n---\r\nx'), 'x')
})

test('저장 실패 가르기: 409 충돌은 rev·by·body, no-key·offline·too-big, 그 밖은 글 그대로', () => {
  assert.deepEqual(editFail({ status: 409, data: { code: 'conflict', rev: 'abc', by: 'R-03', body: 'b' } }), { kind: 'conflict', rev: 'abc', by: 'R-03', body: 'b' })
  assert.deepEqual(editFail({ status: 403, data: { code: 'no-key', reason: 'missing' } }), { kind: 'noKey' })
  assert.deepEqual(editFail({ status: 503, data: {} }), { kind: 'offline' })
  assert.deepEqual(editFail({ status: 413, data: { code: 'too-big' } }), { kind: 'tooBig' })
  assert.deepEqual(editFail({ status: 400, message: 'front-matter' }), { kind: 'other', msg: 'front-matter' })
})

test('충돌 띠의 누가: 세션 번호·사람 이름·나 자신이면 다른 창', () => {
  assert.deepEqual(whoChanged('R-03', 'qa'), { kind: 'session', name: 'R-03' })
  assert.deepEqual(whoChanged('R-09-R36', 'qa'), { kind: 'session', name: 'R-09-R36' })
  assert.deepEqual(whoChanged('R-09-R36 세션', 'qa'), { kind: 'session', name: 'R-09-R36' })
  assert.deepEqual(whoChanged('지민', 'qa'), { kind: 'person', name: '지민' })
  assert.deepEqual(whoChanged('qa', 'qa'), { kind: 'window', name: '' })
  assert.deepEqual(whoChanged('', 'qa'), { kind: 'window', name: '' })
})

import { editBlock, loadDraft, saveDraft } from '../src/wikiEdit.ts'
test('rev가 없으면 「고치기」를 끈다(옛 서버는 PUT을 덧붙이기로 받는다), 열쇠 없는 등급 노트도', () => {
  assert.equal(editBlock({ body: 'x' }), 'noServer')
  assert.equal(editBlock({ body: 'x', rev: '' }), 'noServer')
  assert.equal(editBlock({ body: 'x', rev: 'abc' }), '')
  assert.equal(editBlock({ pii: 'pii', rev: 'abc' }), 'noKey')
})

test('고치던 글은 노트별로 남고, null이면 지운다', () => {
  const m = new Map<string, string>()
  const s = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), removeItem: (k: string) => void m.delete(k) }
  saveDraft(s, 'default', '결정/a', { text: 't', base: 'r1' })
  assert.deepEqual(loadDraft(s, 'default', '결정/a'), { text: 't', base: 'r1' })
  assert.equal(loadDraft(s, 'default', '결정/b'), null)
  saveDraft(s, 'default', '결정/a', null)
  assert.equal(loadDraft(s, 'default', '결정/a'), null)
  m.set('rp.wedit:default\u0000x', '{bad')
  assert.equal(loadDraft(s, 'default', 'x'), null)
})

test('등급 노트의 고치던 글은 저장하지 않는다(있던 것도 지운다)', () => {
  const m = new Map<string, string>()
  const s = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), removeItem: (k: string) => void m.delete(k) }
  saveDraft(s, 'default', '사람/a', { text: '비밀', base: 'r1' }, true)
  assert.equal(m.size, 0)
  saveDraft(s, 'default', '사람/a', { text: 't', base: 'r1' })
  saveDraft(s, 'default', '사람/a', { text: '비밀', base: 'r1' }, true)
  assert.equal(loadDraft(s, 'default', '사람/a'), null)
})

import { draftAt, draftStale } from '../src/wikiEdit.ts'
test('되살리기 시각은 「월/일 시:분」, 그사이 바뀜은 base≠rev일 때만', () => {
  const iso = new Date(2026, 11, 8, 23, 51).toISOString()
  assert.equal(draftAt(iso), '12/8 23:51')
  assert.equal(draftAt(undefined), '')
  assert.equal(draftAt('bad'), '')
  assert.equal(draftStale({ text: 't', base: 'r1' }, 'r2'), true)
  assert.equal(draftStale({ text: 't', base: 'r1' }, 'r1'), false)
  assert.equal(draftStale({ text: 't', base: 'r1' }, undefined), false)
})
