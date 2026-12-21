import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

// 저장소 흉내(node에는 localStorage·window가 없다)
const mem = new Map<string, string>()
;(globalThis as Record<string, unknown>).localStorage = { getItem: (k: string) => mem.get(k) ?? null, setItem: (k: string, v: string) => { mem.set(k, v) }, removeItem: (k: string) => { mem.delete(k) } }
;(globalThis as Record<string, unknown>).window ??= { addEventListener() {}, removeEventListener() {} }

const R = await import('../src/outboxRules.ts')
import type { RequestInput } from '../src/QuickRequest'

const base: RequestInput = { text: '가격표 다듬기', projectId: 'demo', agent: 'claude', target: 'auto', permission: 'ask', attachments: [] }

test('보관: 새 요청만 — 세션에 보내기·셸·첨부·파일·다른 Mac·빈 글은 보관하지 않는다', () => {
  assert.equal(R.storable(base), true)
  assert.equal(R.storable({ ...base, target: 'new' }), true)
  assert.equal(R.storable({ ...base, target: { continueId: 'D-01', picked: true } }), false)
  assert.equal(R.storable({ ...base, target: { continueId: 'D-01' } }), false)
  assert.equal(R.storable({ ...base, agent: 'zsh', cmd: 'ls' }), false)
  assert.equal(R.storable({ ...base, attachments: ['/tmp/a.png'] }), false)
  assert.equal(R.storable({ ...base, files: [{} as File] }), false)
  assert.equal(R.storable({ ...base, mac: 'm2' }), false)
  assert.equal(R.storable({ ...base, text: '   ' }), false)
})

test('보관: 저장하는 칸은 요청 글과 고른 칸뿐이고, 다시 보낼 때는 「알아서」 대상의 새 요청', () => {
  const s = R.toStored({ ...base, tier: 'deep', model: 'm', effort: 'high', chrome: true })
  assert.deepEqual(Object.keys(s).sort(), ['agent', 'chrome', 'effort', 'model', 'permission', 'projectId', 'text', 'tier'])
  const back = R.fromStored(s)
  assert.equal(back.target, 'auto')
  assert.equal(R.fromStored(R.toStored({ ...base, target: 'new' })).target, 'new')
  assert.deepEqual(back.attachments, [])
  assert.equal(back.text, base.text)
})

test('보관: 짝 Mac 키(비밀 아님)와 연결 판정', () => {
  assert.equal(R.macKeyOf({ macId: 'abc', macPub: 'PUB' }), 'id:abc')
  assert.equal(R.macKeyOf({ macPub: 'MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAE' }), 'pub:MFkwEwYHKoZIzj0C')
  assert.equal(R.macKeyOf(undefined), 'here')
  assert.equal(R.linked(true, 'rtc', true, true), true)
  assert.equal(R.linked(true, 'rtc', true, false), false) // 링크가 닫힘
  assert.equal(R.linked(false, 'rtc', true, true), false) // 브라우저 오프라인
  assert.equal(R.linked(false, 'cookie', false, false), true) // 이 Mac 화면은 로컬 서버
  assert.equal(R.linked(true, null, false, false), false)
})

test('보관: Mac마다 10개, 차면 넣지 않고(오래된 것을 버리지 않음), 하루가 지나면 지운다', () => {
  let list: ReturnType<typeof R.prune>['list'] = []
  for (let i = 0; i < R.OUTBOX_LIMIT; i++) { const r = R.addItem(list, { id: String(i), at: i, input: R.toStored(base) }); assert.equal(r.full, false); list = r.list }
  const r = R.addItem(list, { id: 'x', at: 99, input: R.toStored(base) })
  assert.equal(r.full, true)
  assert.equal(r.list.length, R.OUTBOX_LIMIT)
  assert.equal(r.list[0].id, '0')
  const now = 1_000_000_000
  const p = R.prune([{ id: 'old', at: now - R.OUTBOX_TTL, input: R.toStored(base) }, { id: 'new', at: now - 1000, input: R.toStored(base) }, { id: 'future', at: now + 3_600_000, input: R.toStored(base) }], now)
  assert.deepEqual(p.list.map((x) => x.id), ['new'])
  assert.equal(p.expired, 2)
})

test('보관 저장소: 짝 Mac마다 따로, 취소, 꺼내면 지움(두 번 보내지 않음), 비밀값 없음', async () => {
  mem.clear()
  const now = Date.now()
  assert.equal(R.saveOut('id:A', base, now), 'ok')
  assert.equal(R.saveOut('id:A', { ...base, text: '둘째' }, now + 1), 'ok')
  assert.equal(R.saveOut('id:B', { ...base, text: 'B Mac' }, now), 'ok')
  assert.equal(R.listOut('id:A', now).length, 2)
  assert.equal(R.listOut('id:B', now).length, 1)
  const raw = R.outboxRaw()
  assert.ok(!/token|keys|macPub|Bearer/i.test(raw))
  R.cancelOut('id:A', R.listOut('id:A', now)[0].id)
  assert.deepEqual(R.listOut('id:A', now).map((x) => x.input.text), ['둘째'])
  const got = await R.takeOut('id:A', now)
  assert.deepEqual(got.items.map((x) => x.input.text), ['둘째'])
  assert.equal(R.listOut('id:A', now).length, 0)
  assert.equal((await R.takeOut('id:A', now)).items.length, 0)
  assert.equal(R.listOut('id:B', now).length, 1) // 다른 Mac 것은 그대로
  for (let i = 0; i < 9; i++) R.saveOut('id:B', base, now)
  assert.equal(R.saveOut('id:B', base, now), 'full')
})

test('보관 화면 연결: 차면 요청 창을 닫지 않고, 보관은 연결 판정 뒤·창 닫기 앞, 오프라인 띠는 휴대폰만', () => {
  const app = readFileSync(new URL('../src/App.tsx', import.meta.url), 'utf8')
  const i = app.indexOf('const onSubmit = async (input: RequestInput) => {')
  const body = app.slice(i, i + 900)
  assert.ok(body.indexOf('storable(input)') < body.indexOf('setComposing(false)'))
  assert.match(body, /=== 'full'\) \{ void playSound\('err'\); setToast\(tr\('outbox\.full', \{ n: OUTBOX_LIMIT \}\)\); return \}/)
  assert.match(app, /\{!online && liveToken === RTC && \(/)
  assert.match(app, /window\.setTimeout\(ok, 600\)/)
})
