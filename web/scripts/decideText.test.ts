// node --test scripts/decideText.test.ts : 결정 글 풀기(DESIGN 「중대 결정 관문」)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { decideDisplay, decideParts, fp16 } from '../src/gate/decideText.ts'

test('서버 머리 「R-xx · 규칙 · 도구: 」를 떼어 도구와 명령으로', () => {
  assert.deepEqual(decideParts({ question: 'R-12 · 지우기 · Bash: rm -rf build\necho ok' }), { tool: 'Bash', cmd: 'rm -rf build\necho ok' })
  assert.deepEqual(decideParts({ question: 'R-12 · 지우기, 배포 · Bash: x', tool: 'Bash · deploy.sh' }), { tool: 'Bash · deploy.sh', cmd: 'x' })
})

test('머리가 없으면 글 그대로', () => {
  assert.deepEqual(decideParts({ question: 'git push --force' }), { tool: '', cmd: 'git push --force' })
})

test('지문 앞 16자리를 4자리씩', () => {
  assert.equal(fp16('mackey:ab12cd34ef567890ffff'), 'ab12 cd34 ef56 7890')
  assert.equal(fp16('mackey:SHA256:ab12cd34'), 'ab12 cd34')
})

test('cmd 칸이 있으면 text 머리 풀기 대신 그대로', () => {
  assert.deepEqual(decideParts({ question: 'R-1 · 지우기 · Bash: rm x', tool: 'Bash', cmd: 'rm x\nrm y' }), { tool: 'Bash', cmd: 'rm x\nrm y' })
})

test('결정 시트 display: 첫 조각의 규칙 id를 이름으로, 나머지는 명령 줄', () => {
  const name = (id: string) => ({ del: '지우기', force: '강제로 덮어쓰기' } as Record<string, string>)[id] ?? '중대 결정'
  assert.deepEqual(decideDisplay('중대 결정 · del,force ⏎ rm -rf a ⏎ git push -f ⏎ echo 3 (전체는 화면에서)', name),
    { head: '중대 결정 · 지우기, 강제로 덮어쓰기', lines: ['rm -rf a', 'git push -f', 'echo 3 (전체는 화면에서)'] })
  assert.deepEqual(decideDisplay('그냥 글', name), { head: '그냥 글', lines: [] })
})

test('원격지 이름: 양방향 문자만 ⟪U+XXXX⟫로, 원문 값은 그대로', async () => {
  const { showBidi } = await import('../src/remote/rules.ts')
  const raw = 'web‮gnp.exe'
  assert.equal(showBidi(raw), 'web⟪U+202E⟫gnp.exe')
  assert.ok(raw.includes('\u202E')) // 원문은 바뀌지 않는다
  assert.equal(showBidi('서울 서버'), '서울 서버')
})

test('점프용 줄 상태: changed가 pending보다 앞, 둘 다 없으면 null', async () => {
  const { jumpLineState } = await import('../src/remote/rules.ts')
  assert.equal(jumpLineState(undefined), null)
  assert.equal(jumpLineState({}), null)
  assert.equal(jumpLineState({ pending: true, changed: true, permit: [] }), 'gone')
  assert.equal(jumpLineState({ pending: true, verified: false }), null)
  assert.equal(jumpLineState({ permit: [], recheck: 2 }), 'allRecheck')
  assert.equal(jumpLineState({ permit: [], recheck: 1, pending: true }), 'allRecheck')
  assert.equal(jumpLineState({ pending: true, sum: 'a', permit: ['h:22'] }), 'pending')
  assert.equal(jumpLineState({ pending: true, changed: true, sum: 'a', permit: ['h:22'] }), 'changed')
})

test('authorized_keys 줄에서 주석만', async () => {
  const { keyComment } = await import('../src/remote/rules.ts')
  assert.equal(keyComment('no-agent-forwarding,no-X11-forwarding,permitopen="10.0.0.5:22",permitlisten="192.0.2.1:1" ssh-ed25519 AAAAC3Nz railpunch@mac-20261210'), 'railpunch@mac-20261210')
  assert.equal(keyComment('ecdsa-sha2-nistp256 AAAAE2 railpunch-se@mac-20261210'), 'railpunch-se@mac-20261210')
  assert.equal(keyComment(''), '')
})

test('ssh-agent 점프 옵션 복사 글은 끝에 빈칸 하나(키와 붙지 않게)', async () => {
  const { agentOptsCopy } = await import('../src/remote/rules.ts')
  const o = 'no-agent-forwarding,no-X11-forwarding,permitopen="10.0.0.9:22",permitlisten="192.0.2.1:1"'
  assert.equal(agentOptsCopy(o), o + ' ')
  assert.equal(agentOptsCopy(o + '  '), o + ' ')
  assert.equal(agentOptsCopy(o) + 'ssh-ed25519 AAAA me', o + ' ssh-ed25519 AAAA me')
})

test('패스키 실패: SecurityError 주소 안내, InvalidStateError 이미 있음, NotSupportedError 지원 안 함, 취소, 나머지는 다시 누르기', async () => {
  const { passkeyErrKind } = await import('../src/gate/passkeyErr.ts')
  assert.equal(passkeyErrKind({ name: 'SecurityError' }), 'origin')
  assert.equal(passkeyErrKind({ name: 'NotAllowedError' }), 'cancel')
  assert.equal(passkeyErrKind({ name: 'InvalidStateError' }), 'dup')
  assert.equal(passkeyErrKind({ name: 'NotSupportedError' }), 'unsupported')
  assert.equal(passkeyErrKind({ name: 'AbortError' }), 'cancel')
  assert.equal(passkeyErrKind(new Error('x')), 'retry')
  assert.equal(passkeyErrKind(null), 'retry')
})

test('remoteMatch: 이름·태그·그룹 이름, 대소문자 무시, 빈 글은 모두', async () => {
  const { remoteMatch } = await import('../src/remote/rules.ts')
  const gs = [{ id: 'g1', name: 'Lab Servers' }]
  const r = { name: 'Build-Box', tags: ['gpu'], group: 'g1' }
  assert.equal(remoteMatch(r, gs, ''), true)
  assert.equal(remoteMatch(r, gs, '  '), true)
  assert.equal(remoteMatch(r, gs, 'build'), true)
  assert.equal(remoteMatch(r, gs, 'GPU'), true)
  assert.equal(remoteMatch(r, gs, 'lab'), true)
  assert.equal(remoteMatch(r, gs, 'pi'), false)
  assert.equal(remoteMatch({ name: 'x', group: 'gone' }, gs, 'lab'), false)
})

test('원격지 복제 이름: 「<이름> 사본」, 40자를 넘으면 이름 쪽을 줄인다', async () => {
  const { copyName } = await import('../src/remote/rules.ts')
  const wrap = (n: string) => `${n} 사본`
  assert.equal(copyName('서울 서버', wrap), '서울 서버 사본')
  const long = '가'.repeat(40)
  const out = copyName(long, wrap)
  assert.equal([...out].length, 40)
  assert.ok(out.endsWith(' 사본'))
  assert.equal([...copyName('😀'.repeat(39), wrap)].length, 40) // 코드 포인트로 센다
  assert.equal(copyName('  a  ', wrap), 'a 사본')
})
