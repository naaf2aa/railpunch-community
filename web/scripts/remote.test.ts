// node --test scripts/remote.test.ts : 1.3.0 원격지(SSH)·본인 확인 화면 규칙(DESIGN 「원격 세션(SSH)」)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { addrText, addrChanged, draftError, fieldOfCode, holdLeft, isRemoteSession, pendingFor, remoteHex, remotePickable, remoteStatus, showLeft, REMOTE_COLORS, jumpChoices, jumpUsers, jumpPath, effAgent, canSwitchAgent, gateRef, byGroup, jumpAckKeys, SE_END, endShowsReconnect, hkKey, hkToShow, hkPrune, seOldLine, openBody, remoteDotKind, remoteCare } from '../src/remote/rules.ts'
import { b64uDec, b64uEnc } from '../src/gate/b64u.ts'

test('주소 표기: 22는 포트를 빼고, IPv6는 대괄호', () => {
  assert.equal(addrText({ user: 'qa', host: 'air.local', port: 22 }), 'qa@air.local')
  assert.equal(addrText({ user: 'qa', host: 'air.local', port: 2222 }), 'qa@air.local:2222')
  assert.equal(addrText({ user: 'qa', host: '::1', port: 2222 }), 'qa@[::1]:2222')
  assert.equal(addrText({ user: 'qa', host: '[::1]', port: 22 }), 'qa@[::1]')
  assert.equal(addrText({ host: 'h', port: 22 }), 'h')
})

test('색: 노선 6색 열쇠(②와 같은 순서), 빈 값·모르는 값은 첫 색', () => {
  assert.deepEqual([...REMOTE_COLORS], ['blue', 'orange', 'teal', 'brown', 'olive', 'purple'])
  assert.equal(remoteHex('teal'), '#0f7480')
  assert.equal(remoteHex(''), '#2c5d9e')
  assert.equal(remoteHex('nope'), '#2c5d9e')
})

test('목록 상태 글: 바뀐 원격지 → 서버 키 확인 → 마지막 접속 / 접속한 적 없음', () => {
  assert.equal(remoteStatus({ verified: false, hostKeyFP: 'SHA256:x', lastUsed: 't' }), 'recheck')
  assert.equal(remoteStatus({ verified: true, needsHostKey: true, hostKeyFP: 'SHA256:x' }), 'hostkey')
  assert.equal(remoteStatus({ verified: true }), 'hostkey')
  assert.equal(remoteStatus({ verified: true, hostKeyFP: 'SHA256:x', lastUsed: '2026-12-10T00:00:00Z' }), 'used')
  assert.equal(remoteStatus({ verified: true, hostKeyFP: 'SHA256:x' }), 'never')
})

test('「어디서」 고르기: Mac은 바뀐 원격지만 꺼짐, 휴대폰은 본인 확인 꺼짐·서버 키 전도 꺼짐', () => {
  const ok = { verified: true, hostKeyFP: 'SHA256:x' }
  assert.deepEqual(remotePickable({ ...ok, verified: false }, false, true), { ok: false, why: 'recheck' })
  assert.deepEqual(remotePickable({ verified: true }, false, false), { ok: true }) // Mac: 서버 키 전이라도 접속하면 확인 창
  assert.deepEqual(remotePickable(ok, true, false), { ok: false, why: 'gateOff' })
  assert.deepEqual(remotePickable({ verified: true }, true, true), { ok: false, why: 'hostkey' })
  assert.deepEqual(remotePickable(ok, true, true), { ok: true })
})

test('본인 확인 유지 남은 시간: 분 올림, 1분 아래 soon, 끝나면 null', () => {
  const now = 1_000_000
  assert.equal(holdLeft(undefined, now), null)
  assert.equal(holdLeft(now - 1, now), null)
  assert.equal(holdLeft(now + 30_000, now), 'soon')
  assert.deepEqual(holdLeft(now + 60_000, now), { min: 1 })
  assert.deepEqual(holdLeft(now + 14 * 60_000 + 1, now), { min: 15 })
})

test('PIN 남은 횟수는 3 이하일 때부터', () => {
  assert.equal(showLeft(4), false)
  assert.equal(showLeft(3), true)
  assert.equal(showLeft(1), true)
  assert.equal(showLeft(undefined), false)
})

test('저장 전 검사: 이름 40자·명령 1KB·제어 문자·양방향 제어 문자·- 로 시작하는 주소', () => {
  const d = { name: 'Air', host: 'air.local', port: '22', user: 'qa', dir: '', cmd: '', tags: [] as string[] }
  assert.equal(draftError(d), null)
  assert.equal(draftError({ ...d, name: 'x'.repeat(41) }), 'name')
  assert.equal(draftError({ ...d, name: '가'.repeat(40) }), null)
  assert.equal(draftError({ ...d, host: '-oProxyCommand=x' }), 'host')
  assert.equal(draftError({ ...d, host: 'a b' }), 'host')
  assert.equal(draftError({ ...d, host: '::1' }), null)
  assert.equal(draftError({ ...d, port: '70000' }), 'port')
  assert.equal(draftError({ ...d, port: '' }), null)
  assert.equal(draftError({ ...d, user: '-x' }), 'user')
  assert.equal(draftError({ ...d, cmd: 'ls\nrm' }), 'cmd')
  assert.equal(draftError({ ...d, cmd: 'echo ‮gnp.exe' }), 'cmd')
  assert.equal(draftError({ ...d, cmd: 'a'.repeat(1025) }), 'cmd')
  assert.equal(draftError({ ...d, cmd: '가'.repeat(342) }), 'cmd') // 3바이트 × 342 = 1026B
  assert.equal(draftError({ ...d, dir: '~/a\tb' }), 'dir')
  assert.equal(draftError({ ...d, tags: Array.from({ length: 9 }, (_, i) => `t${i}`) }), 'tags')
})

test('주소·포트 바뀜과 서버 오류 칸', () => {
  assert.equal(addrChanged({ host: 'a', port: 22 }, 'a', ''), false)
  assert.equal(addrChanged({ host: 'a', port: 22 }, 'a', '2222'), true)
  assert.equal(addrChanged({ host: 'a', port: 22 }, ' b ', '22'), true)
  assert.equal(fieldOfCode('remote-cmd'), 'cmd')
  assert.equal(fieldOfCode('remote-color'), null)
})

test('원격 세션·서버 키 대기 찾기', () => {
  assert.equal(isRemoteSession({ agent: 'ssh' }), true)
  assert.equal(isRemoteSession({ agent: 'shell', remote: 'r1' }), true)
  assert.equal(isRemoteSession({ agent: 'zsh' }), false)
  const p = [{ remotes: ['a'] }, { remotes: ['b', 'c'] }]
  assert.equal(pendingFor(p, 'c'), p[1])
  assert.equal(pendingFor(p, 'z'), undefined)
})

test('b64url 왕복(패딩 없음, - _)', () => {
  const bytes = new Uint8Array([0, 251, 255, 62, 63, 1, 2])
  const s = b64uEnc(bytes)
  assert.equal(/[+/=]/.test(s), false)
  assert.deepEqual([...b64uDec(s)], [...bytes])
  for (let n = 0; n < 6; n++) { const u = new Uint8Array(n).map((_, i) => i * 37); assert.deepEqual([...b64uDec(b64uEnc(u))], [...u]) }
})

test('점프·그룹 규칙', () => {
  const all = [{ id: 'a', name: 'A', verified: true }, { id: 'b', name: 'B', verified: true, jump: 'a' }, { id: 'c', name: 'C', verified: false }]
  assert.deepEqual(jumpChoices(all, 'b').map((r) => r.id), ['a'])
  assert.deepEqual(jumpChoices(all, 'a').map((r) => r.id), [])
  assert.deepEqual(jumpUsers(all, 'a').map((r) => r.id), ['b'])
  assert.deepEqual(jumpPath(all, all[1]), ['A', 'B'])
  assert.equal(effAgent({ agent: '', effective: { agent: 'codex', cmd: '' } }), 'codex')
  assert.equal(canSwitchAgent({ cmd: '', effective: { cmd: 'tmux' } }), false)
  assert.equal(canSwitchAgent({ cmd: '' }), true)
  assert.equal(gateRef('x', 'codex'), 'x/agent=codex')
  assert.equal(gateRef('x'), 'x')
  const g = byGroup([{ id: '1', group: 'g' }, { id: '2' }, { id: '3', group: 'gone' }], [{ id: 'g' }])
  assert.deepEqual(g.map((x) => [x.g?.id ?? null, x.items.map((i) => i.id)]), [['g', ['1']], [null, ['2', '3']]])
})

test('더는 점프가 아님: ssh-agent 키만 [지웠습니다]·「지웠다고 표시했습니다」, 그 밖은 [넣었습니다] 그대로', () => {
  assert.deepEqual(jumpAckKeys('agent', true), { btn: 'remote.jumpAckRemoved', done: 'remote.jumpAckedRemoved' })
  for (const a of ['railpunch', 'both', 'se', undefined]) assert.deepEqual(jumpAckKeys(a, true), { btn: 'remote.jumpAck', done: 'remote.jumpAcked' })
  // 점프용 옵션을 넣는 때(gone 아님)는 ssh-agent 키여도 [넣었습니다]
  assert.deepEqual(jumpAckKeys('agent', false), { btn: 'remote.jumpAck', done: 'remote.jumpAcked' })
})

test('끝 이유 se-interrupted: 자기 글 키가 있고, SE 끝 이유 가운데 se-denied·se-interrupted만 [다시 접속]을 보인다(나머지 넷은 숨김)', () => {
  assert.equal(SE_END['se-interrupted'], 'remote.endSeInterrupted')
  assert.equal(SE_END['se-denied'], 'remote.endSeDenied') // 사용자가 닫음·시간 지남은 다른 칸
  assert.deepEqual(Object.keys(SE_END).filter(endShowsReconnect).sort(), ['se-denied', 'se-interrupted'])
  for (const r of ['se-key-none', 'se-key-invalid', 'se-unavailable', 'se-helper-missing', 'hostkey-changed', 'hostkey-revoked']) assert.equal(endShowsReconnect(r), false, r)
  for (const r of ['connect-failed', 'hostkey-wait', 'jump-forward-denied', undefined, null]) assert.equal(endShowsReconnect(r), true, String(r))
})

test('③ 서버 키 창: 닫은 대기는 같은 at면 다시 안 띄우고, 같은 지문으로 다시 접속해 at가 바뀌면 다시 띄운다', () => {
  const w = (at: string, fp = 'SHA256:a') => ({ host: 'h', port: 22, fp, kind: 'new', at })
  const first = w('2026-12-10T05:00:00Z')
  assert.equal(hkToShow([first], new Map()), first)
  const closed = new Map([[hkKey(first), first.at]])
  assert.equal(hkToShow([first], closed), undefined) // 닫은 그 대기
  const again = w('2026-12-10T05:03:00Z') // 같은 지문, 새 접속(서버 note가 At를 지금으로)
  assert.equal(hkKey(again), hkKey(first))
  assert.equal(hkToShow([again], closed), again)
  const other = w('2026-12-10T05:00:00Z', 'SHA256:b') // 다른 지문은 처음부터 보임
  assert.equal(hkToShow([first, other], closed), other)
  // 서버 목록에서 사라진 대기는 기억에서 빠진다
  assert.equal(hkPrune(closed, []).size, 0)
  assert.equal(hkPrune(closed, [again]).size, 1)
})

test('SE 다시 만들기: 옛 키는 객체로 오고 줄만 꺼낸다(화면이 하얘지지 않게)', () => {
  const old = { available: true, line: 'no-agent-forwarding ecdsa-sha2-nistp256 AAAAOLD railpunch-se@Mac-20261210', public: 'ecdsa-sha2-nistp256 AAAAOLD', fp: 'SHA256:old', created: '', mac: 'Mac', presence: false, remove: '…' }
  assert.equal(seOldLine(old), old.line)
  assert.equal(typeof seOldLine(old), 'string')
  // 옛 키가 없거나(공개키가 같음) 모양이 틀리면 빈 값: 옛 줄 안내를 띄우지 않는다
  assert.equal(seOldLine(undefined), '')
  assert.equal(seOldLine(null), '')
  assert.equal(seOldLine({ available: true }), '')
  assert.equal(seOldLine({ line: 3 }), '')
  // 예전 꼴(문자열)도 그대로
  assert.equal(seOldLine('ecdsa-sha2-nistp256 AAAA x'), 'ecdsa-sha2-nistp256 AAAA x')
})

test('열기 요청 본문: lang은 늘 화면 언어 그대로, project·agent는 있을 때만', () => {
  assert.deepEqual(openBody('fr'), { lang: 'fr' })
  assert.deepEqual(openBody('zh-Hant', { project: 'p1', agent: 'claude' }), { project: 'p1', agent: 'claude', lang: 'zh-Hant' })
  assert.deepEqual(openBody('ko', { project: '', agent: undefined }), { lang: 'ko' })
  // 서버가 글자까지 같게 받는 7개 값
  for (const l of ['ko', 'en', 'ja', 'zh-Hans', 'zh-Hant', 'es', 'fr']) assert.equal(openBody(l).lang, l)
})

test('원격지 상태 점(1.3.0 다음 판): 할 일·접속함·접속 안 함 셋, 사이드바 점은 바뀐 원격지·서버 키만', () => {
  assert.equal(remoteDotKind('recheck', null), 'todo')
  assert.equal(remoteDotKind('hostkey', null), 'todo')
  for (const jl of ['gone', 'changed', 'pending'] as const) assert.equal(remoteDotKind('used', jl), 'todo', jl)
  assert.equal(remoteDotKind('used', null), 'used')
  assert.equal(remoteDotKind('never', null), 'never')
  assert.equal(remoteCare({ verified: false, hostKeyFP: 'x' }), 'recheck')
  assert.equal(remoteCare({ needsHostKey: true, hostKeyFP: 'x' }), 'hostkey')
  assert.equal(remoteCare({}), 'hostkey') // 서버 키를 받은 적 없음 = 원격지 화면 「서버 키 확인 필요」와 같음
  assert.equal(remoteCare({ hostKeyFP: 'x', lastUsed: '2026-12-10T00:00:00Z' }), null)
  assert.equal(remoteCare({ hostKeyFP: 'x' }), null)
})

test('「원격지」 탭 점: 원격지 화면 줄의 stamp와 같다(점프용 줄만 있어도 점, 사이드바 remoteCare는 아님)', async () => {
  const { remotesTodo } = await import('../src/remote/rules.ts')
  const ok = { id: 'a', verified: true, hostKeyFP: 'SHA256:x', lastUsed: '2026-12-01T00:00:00Z' }
  assert.equal(remotesTodo([ok], []), false)
  assert.equal(remotesTodo([ok], [{ id: 'a', changed: true, sum: 's' }]), true) // 점프용 줄 바뀜
  assert.equal(remoteCare(ok), null) // 사이드바 점은 점프용 줄을 보지 않는다
  assert.equal(remotesTodo([ok], [{ id: 'a', pending: true, permit: ['p'] }]), true)
  assert.equal(remotesTodo([ok], [{ id: 'b', changed: true, sum: 's' }]), false) // 다른 원격지의 줄
  assert.equal(remotesTodo([{ ...ok, hostKeyFP: '' }], []), true) // 서버 키 확인 필요
  assert.equal(remotesTodo([ok], [{ id: 'a', verified: false, changed: true }]), false) // 서명 깨진 점프는 「바뀐 원격지」가 맡는다
})

test('마지막 접속 결과(DESIGN 「원격지 상태 점」 다섯): 차례·lastOK와 lastFail 비교·옛 기록·목록 밖 갈래', async () => {
  const { failedLast, failKind, foldCare, lastOkAt } = await import('../src/remote/rules.ts')
  const base = { verified: true, hostKeyFP: 'SHA256:x' }
  const T1 = '2026-12-10T01:00:00Z', T2 = '2026-12-10T02:00:00Z'
  // 실패가 성공보다 늦으면 실패, 다시 성공하면 저절로 사라진다
  assert.equal(remoteStatus({ ...base, lastOK: T1, lastFail: T2, lastFailKind: 'auth' }), 'fail')
  assert.equal(remoteStatus({ ...base, lastOK: T2, lastFail: T1, lastFailKind: 'auth' }), 'used')
  assert.equal(remoteStatus({ ...base, lastFail: T1 }), 'fail') // 성공한 적 없음
  assert.equal(failedLast({ lastFail: 'bad' }), false)
  // 차례: 바뀐 원격지 > 서버 키 > 실패
  assert.equal(remoteStatus({ ...base, verified: false, lastFail: T2 }), 'recheck')
  assert.equal(remoteStatus({ ...base, hostKeyFP: '', lastFail: T2 }), 'hostkey')
  // 접속한 적 있음의 시각: lastOK, 없는 옛 기록은 lastUsed
  assert.equal(lastOkAt({ lastOK: T2, lastUsed: T1 }), T2)
  assert.equal(lastOkAt({ lastUsed: T1 }), T1)
  assert.equal(remoteStatus({ ...base, lastUsed: T1 }), 'used')
  // 목록 밖 갈래는 other
  assert.equal(failKind('jump-denied'), 'jump-denied')
  assert.equal(failKind('weird'), 'other')
  assert.equal(failKind(undefined), 'other')
  // 점: 점프용 줄 일은 실패보다 앞(할 일), 실패는 빈 고리
  assert.equal(remoteDotKind('fail', null), 'fail')
  assert.equal(remoteDotKind('fail', 'changed'), 'todo')
  // 사이드바 점: 바뀐 원격지·서버 키·Mac 목록의 jl은 채운 점, 실패는 고리
  assert.equal(remoteCare({ ...base, lastFail: T2 }), 'fail')
  assert.equal(remoteCare({ ...base, lastFail: T2, jl: { changed: true } }), 'jl-changed')
  assert.equal(remoteCare({ ...base, jl: { gone: true, pending: true } }), 'jl-gone')
  assert.equal(remoteCare({ ...base, jl: { pending: false, changed: false, gone: false } }), null)
  assert.equal(remoteCare({ ...base, lastOK: T2 }), null)
  // 접힘 합계: 할 일이 있으면 채운 점, 실패만 있으면 고리
  assert.equal(foldCare([{ ...base, lastFail: T2 }, { ...base, verified: false }]), 'todo')
  assert.equal(foldCare([{ ...base, lastFail: T2 }, { ...base, lastOK: T1 }]), 'fail')
  assert.equal(foldCare([{ ...base, lastOK: T1 }]), null)
})

// ---- ui22 본인 확인을 설정 「기기」 탭으로(12/13) ----
import { credRows, howParts, lastMethod } from '../src/gate/gateRules.ts'
import { readFileSync as readUi22 } from 'node:fs'

test('ui22 셋째 줄: 쓸 수 있는 패스키 수만 세고, noPin이면 PIN 없음', () => {
  const c = (id: string, usable = true) => ({ id, usable, cloned: false })
  assert.deepEqual(howParts({ creds: [c('a'), c('b', false)], pin: true, noPin: false }), { passkeys: 1, pin: true })
  assert.deepEqual(howParts({ creds: [], pin: true, noPin: true }), { passkeys: 0, pin: false })
})

test('ui22 패스키 줄: 오래된 것부터, 같은 날 둘 이상만 시각까지', () => {
  const at = (y: number, m: number, d: number, h: number) => new Date(y, m, d, h).toISOString()
  const rows = credRows([
    { id: 'c', usable: true, cloned: false, created: at(2026, 11, 12, 15) },
    { id: 'a', usable: true, cloned: false, created: at(2026, 11, 1, 9) },
    { id: 'b', usable: true, cloned: false, created: at(2026, 11, 12, 9), lastUsed: at(2026, 11, 12, 10) },
    { id: 'z', usable: true, cloned: false, created: '0001-01-01T00:00:00Z' },
  ])
  assert.deepEqual(rows.map((r) => r.c.id), ['z', 'a', 'b', 'c'])
  assert.deepEqual(rows.map((r) => r.time), [false, false, true, true])
  assert.equal(rows[0].created, 0)
  assert.equal(rows[1].lastUsed, 0)
  assert.ok(rows[2].lastUsed > 0)
})

test('ui22 마지막 확인 방법: 다른 쓸 수 있는 패스키·쓰는 PIN이 없을 때만', () => {
  const c = (id: string, usable = true) => ({ id, usable, cloned: false })
  assert.equal(lastMethod({ creds: [c('a')], pin: false, noPin: false }, 'a'), true)
  assert.equal(lastMethod({ creds: [c('a'), c('b')], pin: false, noPin: false }, 'a'), false)
  assert.equal(lastMethod({ creds: [c('a'), c('b', false)], pin: false, noPin: false }, 'a'), true) // 못 쓰는 패스키는 셈하지 않음
  assert.equal(lastMethod({ creds: [c('a')], pin: true, noPin: false }, 'a'), false)
  assert.equal(lastMethod({ creds: [c('a')], pin: true, noPin: true }, 'a'), true)
})

test('ui22 경로 낱말: 7개 언어 모두 「설정 → 기기 → 본인 확인」 꼴, 옛 원격지 경로 없음, 새 키 있음', () => {
  const NEW = ['devHead', 'devIntro', 'passkeyN', 'passkeyOne', 'createdOn', 'lastUsed', 'neverUsed', 'notHere', 'delPasskeyAsk', 'delPasskeyLast', 'passkeyRemoved', 'remotesNote', 'openSettings', 'phoneHead', 'phoneNote']
  const PATH: Record<string, string> = { ko: 'Mac 설정 → 기기 → 본인 확인', en: 'Settings → Devices → Verification on the Mac', ja: 'Macの設定 → デバイス → 本人確認', 'zh-Hans': 'Mac 的 设置 → 设备 → 身份验证', 'zh-Hant': 'Mac 的 設定 → 裝置 → 身分驗證', es: 'Ajustes → Dispositivos → Verificación en el Mac', fr: 'Réglages → Appareils → Vérification sur le Mac' }
  for (const [l, path] of Object.entries(PATH)) {
    const g = JSON.parse(readUi22(new URL(`../src/i18n/${l}.json`, import.meta.url), 'utf8')).gate
    for (const k of ['locked', 'errLocked', 'offHint', 'errOff', 'errNoMethod', 'inputNone', 'passkeyDup']) assert.ok(g[k].includes(path), `${l} ${k}`)
    for (const k of NEW) assert.ok(typeof g[k] === 'string' && g[k], `${l} ${k}`)
    assert.ok(!/Remotes →|Remotos →|Distants →|リモート →|远程主机 →|遠端主機 →|원격지 →/.test(JSON.stringify(g)), l)
  }
})

test('ui22 화면: 원격지 화면은 탭 둘·안내 줄, 설정 「기기」 탭에 본인 확인 칸, 등록 단추는 ⋯ 밖', () => {
  const src = (p: string) => readUi22(new URL(`../src/${p}`, import.meta.url), 'utf8')
  const rv = src('remote/RemotesView.tsx')
  assert.ok(!rv.includes('GateSettings') && !rv.includes("key: 'gate'"))
  assert.match(rv, /tr\('gate\.remotesNote'\)/)
  const st = src('Settings.tsx')
  assert.match(st, /<GateSettings liveToken=\{liveToken\} toast=\{toast\} \/>/)
  assert.match(st, /liveToken === RTC && <SelfGate \/>/)
  const gs = src('gate/GateSettings.tsx')
  assert.match(gs, /className="gset__btns">\s*<button[^>]*onClick=\{\(\) => enroll\(g, 'passkey'\)\}/)
  assert.ok(!/key: 'pk'|key: 'pin'/.test(gs)) // ⋯ 메뉴에는 지우기… 하나
  assert.match(gs, /gset__menu--none/) // ⋯가 없는 줄도 자리를 비워 단추를 세로로 맞춤
  assert.match(src('gate/gate.css'), /\.gset__menu--none \{ visibility: hidden; \}/)
  assert.match(gs, /\/passkeys\/\$\{encodeURIComponent\(c\.id\)\}`, \{ method: 'DELETE' \}/)
})
