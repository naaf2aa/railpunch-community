// node --test scripts/hooksTrust.test.ts : Codex 훅 다시 믿기 필요(1.2.0)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { isHooksWait, isMono, splitBound } from '../src/hooksTrust.ts'

test('waiting + wait.kind hooks만 훅 믿기 필요', () => {
  assert.equal(isHooksWait({ state: 'waiting', wait: { kind: 'hooks' } }), true)
  assert.equal(isHooksWait({ state: 'waiting', wait: { kind: 'permission' } }), false)
  assert.equal(isHooksWait({ state: 'waiting', wait: { kind: 'trust' } }), false)
  assert.equal(isHooksWait({ state: 'idle', wait: { kind: 'hooks' } }), false)
  assert.equal(isHooksWait({ state: 'working' }), false)
})

test('Codex 화면 글과 HATCH_HOOK을 떼어 묶는다', () => {
  assert.deepEqual(splitBound('터미널에서 1. Review hooks를 고릅니다.'), ['터미널에서 ', '1. Review hooks', '를 고릅니다.'])
  assert.deepEqual(splitBound('묻습니다 · 터미널에서 Review hooks'), ['묻습니다 · 터미널에서 ', 'Review hooks', ''])
  assert.deepEqual(splitBound('명령에 HATCH_HOOK가 들어간'), ['명령에 ', 'HATCH_HOOK', '가 들어간'])
  assert.equal(isMono('HATCH_HOOK'), true)
  assert.equal(isMono('Review hooks'), false)
  assert.deepEqual(splitBound('없음'), ['없음'])
})

test('훅 기다림 + 열린 질문은 확인 필요로 센다(서버 askSummary af93aa3·iOS와 같은 조건, R-959 nit 12/13)', () => {
  const live = readFileSync(new URL('../src/live.ts', import.meta.url), 'utf8')
  const both = live.indexOf("if (isHooksWait(s) && s.ask) return")
  const only = live.indexOf("if (isHooksWait(s)) return")
  assert.ok(both > 0 && both < only, '질문이 있는 경우를 먼저 본다')
  assert.match(live, /if \(isHooksWait\(s\) && s\.ask\) return t\.status === 'needs' && !t\.need && t\.hooksTrust \? null : \{ status: 'needs', need: undefined, hooksTrust: true, doneAt: undefined \}/)
})

test('Mac 메뉴바도 훅 믿기(kind hooks)로는 「확인 필요」 알림을 내지 않는다(서버 푸시·웹·iOS와 같음)', () => {
  const bar = readFileSync(new URL('../../mac/Sources/RailpunchBar/StatusBar.swift', import.meta.url), 'utf8')
  const apply = bar.slice(bar.indexOf('private func apply(_ list: [Session])'))
  const gate = apply.match(/if !firstPoll, knownWaits\[s\.id\] != key[^{]*\{/)
  assert.ok(gate, '확인 필요 알림 조건을 찾지 못함')
  assert.match(gate[0], /s\.wait\?\.kind != "hooks"/)
  assert.match(gate[0], /s\.wait\?\.kind != "decide"/)
  // 조건 바로 안이 알림을 내는 곳(이지·보통)이어야 한다
  const body = apply.slice(apply.indexOf(gate[0]) + gate[0].length, apply.indexOf(gate[0]) + gate[0].length + 200)
  assert.match(body, /notifier\.post\(s\)/)
})
