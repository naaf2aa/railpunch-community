// node --test scripts/wikiBody.test.ts : 위키 노트 읽기 다듬기(W18)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { noWrapColumn, snippetParts, splitNote } from '../src/wikiBody.ts'

const NOTE = `---
title: 기획/Task 보드
---

# Task 보드

## 2026-12-05 09:10 · R-09-R25 세션

# Task 보드

첫 갱신

## 2026-12-05 15:04 · R-09-R25 세션

# Task 보드

W13 통과

\`\`\`
## 2026-01-01 코드 안 머리는 칸이 아니다
\`\`\`

## 2026-12-05 12:00 · R-09 세션

가운데 갱신`

test('날짜 칸을 최신 먼저로, 노트 제목과 같은 # 머리는 뺀다', () => {
  const p = splitNote(NOTE, '기획/Task 보드')
  assert.equal(p.intro, '')
  assert.deepEqual(p.sections.map((s) => s.head), ['2026-12-05 15:04 · R-09-R25 세션', '2026-12-05 12:00 · R-09 세션', '2026-12-05 09:10 · R-09-R25 세션'])
  assert.ok(p.sections[0].body.startsWith('W13 통과'))
  assert.ok(p.sections[0].body.includes('## 2026-01-01 코드 안 머리는 칸이 아니다')) // 코드 블록 안은 그대로
  assert.equal(p.sections[2].body, '첫 갱신')
})

test('날짜 칸이 없으면 앞부분만, 다른 제목은 남긴다', () => {
  const p = splitNote('# 다른 제목\n\n본문', '결정/무엇')
  assert.equal(p.sections.length, 0)
  assert.equal(p.intro, '# 다른 제목\n\n본문')
  assert.equal(splitNote('# 무엇\n본문', '결정/무엇').intro, '본문')
})

test('줄바꿈 금지 칸', () => {
  for (const h of ['#', '상태', '날짜', 'Status', '**#**', 'ID']) assert.ok(noWrapColumn(h), h)
  for (const h of ['할 일', '메모', 'Task']) assert.ok(!noWrapColumn(h), h)
})

test('찾기 조각: 코드 포인트 단위로 자르고 잘못된 범위는 건너뛴다', () => {
  // 😀는 UTF-16 두 칸이지만 코드 포인트 하나다
  assert.deepEqual(snippetParts('😀 조작권 버그', [[2, 5]]), [{ text: '😀 ', hit: false }, { text: '조작권', hit: true }, { text: ' 버그', hit: false }])
  assert.deepEqual(snippetParts('첫 두 줄', undefined), [{ text: '첫 두 줄', hit: false }])
  assert.deepEqual(snippetParts('abc', [[1, 2], [1, 3], [2, 9]]), [{ text: 'a', hit: false }, { text: 'b', hit: true }, { text: 'c', hit: false }])
})

test('찾기 조각 줄: 글머리를 떼고 줄마다 나눈다', async () => {
  const { snippetLines } = await import('../src/wikiBody.ts')
  const s = '- W13 감사 통과\n- 진행: 서버 S15(조작권)'
  const at = Array.from(s).join('').indexOf('조작권') // 한글만이라 UTF-16 자리 = 코드 포인트 자리
  const lines = snippetLines(s, [[at, at + 3]])
  assert.deepEqual(lines, [[{ text: 'W13 감사 통과', hit: false }], [{ text: '진행: 서버 S15(', hit: false }, { text: '조작권', hit: true }, { text: ')', hit: false }]])
  assert.deepEqual(snippetLines('| W5 | 막힘 |', undefined), [[{ text: 'W5 | 막힘', hit: false }]])
})
