import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { sharePct, shortTokens, weekLine } from '../src/usageWeek.ts'

test('이번 주 토큰: 짧은 수', () => {
  assert.deepEqual([0, 999, 1_000, 1_234, 9_999, 12_345, 999_999, 1_234_567, 10_000_000, 2_500_000_000].map(shortTokens),
    ['0', '999', '1K', '1.2K', '9.9K', '12K', '999K', '1.2M', '10M', '2.5B'])
})

test('이번 주 토큰: 뒤 작업 몫', () => {
  assert.equal(sharePct(0, 100), '0%')
  assert.equal(sharePct(3, 100), '3%')
  assert.equal(sharePct(145, 1000), '15%') // 실수 연산이면 14.499…로 14%
  assert.equal(sharePct(144, 1000), '14%')
  assert.equal(sharePct(10, 1000), '1%')
  assert.equal(sharePct(1, 1000), '<1%')
  assert.equal(sharePct(995, 1000), '>99%')
  assert.equal(sharePct(100, 100), '100%')
  assert.equal(sharePct(5, 0), '0%')
})

test('이번 주 토큰: 한 줄 재료, 값이 없으면 숨김, partial이면 약', () => {
  assert.deepEqual(weekLine({ since: '2026-12-11', sessions: 1_164_000, background: 36_000 }),
    { tokens: '1.2M', share: '3%', total: 1_200_000, approx: false })
  assert.equal(weekLine({ sessions: 10, background: 0, partial: true })?.approx, true)
  assert.equal(weekLine({ sessions: 10, partial: 'yes' as unknown as boolean })?.approx, false)
  assert.equal(weekLine(null), null)
  assert.equal(weekLine(undefined), null)
  assert.equal(weekLine({}), null)
  assert.equal(weekLine({ sessions: 0, background: 0, partial: true }), null)
  assert.equal(weekLine({ sessions: -5, background: Number.NaN }), null)
  assert.equal(weekLine({ background: 50 })?.share, '100%')
  const big = weekLine({ sessions: 2 ** 60, background: 2 ** 60 })! // 상한으로 잘라 비율이 깨지지 않음
  assert.equal(big.total, 2 ** 41)
  assert.equal(big.share, '50%')
})

test('이번 주 토큰: 화면 연결과 모든 언어 문구', () => {
  const src = readFileSync(new URL('../src/Usage.tsx', import.meta.url), 'utf8')
  assert.match(src, /api\.weekUsage/)
  assert.match(src, /weekLine\(/)
  for (const lang of ['ko', 'en', 'ja', 'zh-Hans', 'zh-Hant', 'es', 'fr']) {
    const u = JSON.parse(readFileSync(new URL(`../src/i18n/${lang}.json`, import.meta.url), 'utf8')).usage
    for (const k of ['week', 'weekApprox', 'weekTip']) assert.ok(typeof u[k] === 'string' && u[k], `${lang} usage.${k}`)
    assert.match(u.week, /\{tokens\}/)
    assert.match(u.week, /\{pct\}/)
    assert.match(u.weekApprox, /\{tokens\}/)
    assert.match(u.weekApprox, /\{pct\}/)
    assert.equal(u.weekFrom, undefined)
  }
})
