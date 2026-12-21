// node scripts/host-release/languages.test.mjs
import { strict as assert } from 'node:assert'
import { execFileSync, spawnSync } from 'node:child_process'
import { createHash, webcrypto } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import { fileURLToPath } from 'node:url'

const host = fileURLToPath(new URL('../host-preview/', import.meta.url))
const transform = fileURLToPath(new URL('transform.pl', import.meta.url))
const targets = [
  ['en', 'en-US', 'Unknown option', 'Connect'],
  ['ko', 'ko-KR', '알 수 없는 옵션', '연결'],
  ['ja', 'ja-JP', '不明なオプション', '接続'],
  ['es', 'es-419', 'Opción desconocida', 'Conectar'],
  ['fr', 'fr-CA', 'Option inconnue', 'Se connecter'],
  ['zh-Hans', 'zh-CN', '未知选项', '连接'],
  ['zh-Hant', 'zh-TW', '未知選項', '連線'],
]
function release(file) {
  return execFileSync('perl', [transform, file], { input: readFileSync(host + file), encoding: 'utf8' })
}

// cmd는 정적 검사만 한다. 괄호 블록에서 echo를 깨뜨리는 문자가 있는지도 확인한다.
for (const file of ['install.cmd', 'approve.cmd', 'start-host.cmd', 'autostart.cmd', 'rollback.cmd']) {
  const text = release(file)
  const keys = [...text.matchAll(/%RP_([a-z]+)%/g)].map(m => m[1])
  assert.ok(keys.length, file)
  const blocks = text.split(/^if "%RP_LANG%"=="[^"]+" \(\n/m)
  assert.equal(blocks.length, targets.length)
  for (const [i, block] of blocks.entries()) {
    const lang = targets[i][0]
    if (i) assert.ok(text.includes('if "%RP_LANG%"=="' + lang + '" ('))
    const entries = [...block.matchAll(/^ *set "RP_([a-z]+)=(.+)"$/gm)]
    assert.deepEqual(new Set(entries.map(m => m[1])), new Set(keys), file + ' ' + lang)
    for (const m of entries) assert.doesNotMatch(m[2], /[%!^"&<>()|]/)
  }
  console.log(file, '7 dictionaries OK')
}

const js = release('connect.js')
for (const [lang, tag, option, label] of [...targets, ['en', 'de-DE', 'Unknown option', 'Connect'], ['zh-Hant', 'zh-HK', '未知選項', '連線']]) {
  const result = spawnSync('sh', [host + 'install.sh', '--invalid'], {
    encoding: 'utf8', env: { PATH: process.env.PATH, LANG: tag.replace('-', '_') + '.UTF-8' },
  })
  assert.equal(result.status, 2)
  assert.equal(result.stderr.trim(), option + ': --invalid')

  const elements = { h1: {}, '#steps': {}, '#warning': {}, '#hash': {}, button: { disabled: true }, '[role=status]': {} }
  const document = { documentElement: {}, querySelector: key => elements[key] }
  let sent
  runInNewContext(js, {
    document, navigator: { languages: [tag] }, crypto: webcrypto, TextEncoder,
    fetch: async (url, opts) => { sent = { url, ...opts }; return { ok: false } },
  })
  assert.equal(document.documentElement.lang, lang)
  assert.equal(elements.button.textContent, label)
  assert.ok(elements['#steps'].textContent && elements['#warning'].textContent)
  for (let i = 0; i < 100 && elements.button.disabled; i++) await new Promise(resolve => setTimeout(resolve, 5))
  assert.equal(elements.button.disabled, false)
  await elements.button.onclick()
  assert.equal(sent.url, '/api/host-login')
  assert.equal(sent.method, 'POST')
  assert.match(sent.body, /^[a-f0-9]{48}$/)
  assert.equal(elements['#hash'].textContent, createHash('sha256').update(sent.body).digest('hex'))
  assert.ok(elements['[role=status]'].textContent)
  assert.equal(elements.button.disabled, false)
  console.log(tag, 'Linux and browser OK')
}
