// 오픈소스 고지 web/public/licenses.html을 만든다(W87). 뽑힌 파일은 손으로 고치지 않는다: 이 스크립트를 다시 돌린다.
//   cd web && node scripts/licenses.mjs
// 담는 것
//   - 웹 빌드에 실제로 들어간 npm 패키지: vite 빌드를 한 번 돌려 모듈 그래프에 들어간 node_modules 패키지만(개발 도구·타입은 빠짐).
//     글꼴 CSS를 들인 글꼴 패키지도 여기서 잡힌다. 원문은 패키지의 LICENSE 파일, 없으면 licenses/extra.json의 npmTexts.
//   - Go 서버 바이너리: Go 표준 라이브러리(GOROOT/LICENSE)와 server/licenses.json(서버 검토이 만드는 목록, 있으면).
//   - Mac 앱: mac/Package.swift의 .package(url:) + mac/Package.resolved.
//     Swift 원문은 licenses/texts/<이름>-<판>.txt에 두고 커밋한다. 없으면 받아 둔 checkout(mac/.build)에서 복사해 만든다.
//   - Go 모듈 판이 server/go.mod와 다르면 멈춘다(scripts/server-licenses.sh를 다시 돌릴 때).
//   - 그 밖: licenses/extra.json의 groups.
// railpun.ch/licenses/는 site/build.mjs가 이 파일의 <main>을 사이트 틀로 다시 싼다.
// 사이트(railpun.ch)는 site/build.mjs가 이 파일을 그대로 복사한다. 인라인 <style> 하나만 두고 스크립트는 두지 않는다(사이트 CSP).
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { execFileSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'
import { build } from 'vite'

const WEB = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const ROOT = path.resolve(WEB, '..')
const LIC = path.join(WEB, 'licenses')
const extra = JSON.parse(fs.readFileSync(path.join(LIC, 'extra.json'), 'utf8'))
const rd = (p) => fs.readFileSync(p, 'utf8').replace(/\r\n/g, '\n').trimEnd()

// SIL OFL 1.1 본문: 글꼴 패키지 LICENSE의 「-----」 줄부터
const OFL = (() => {
  const t = rd(path.join(WEB, 'node_modules/@fontsource-variable/geist/LICENSE'))
  const i = t.indexOf('-----------------------------------------------------------')
  if (i < 0) throw new Error('OFL 본문을 찾지 못함')
  return t.slice(i)
})()
const fill = (t) => t.replace('{{OFL}}', OFL)

// 1) 웹 빌드의 모듈 그래프에서 패키지 모으기
const pkgDirs = new Set()
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'rp-lic-'))
await build({
  root: WEB, configFile: path.join(WEB, 'vite.config.ts'), logLevel: 'warn',
  build: { outDir: tmp, emptyOutDir: true },
  plugins: [{
    name: 'rp-licenses',
    buildEnd() {
      for (const id of this.getModuleIds()) {
        const p = id.replace(/\?.*$/, '').replace(/^\0/, '')
        const k = p.lastIndexOf('/node_modules/')
        if (k < 0) continue
        const rest = p.slice(k + '/node_modules/'.length).split('/')
        const name = rest[0].startsWith('@') ? rest.slice(0, 2).join('/') : rest[0]
        pkgDirs.add(p.slice(0, k + '/node_modules/'.length) + name)
      }
    },
  }],
})
fs.rmSync(tmp, { recursive: true, force: true })

const licenseFile = (dir) => fs.readdirSync(dir).find((f) => /^(licen[cs]e|copying|ofl)(\.(md|txt))?$/i.test(f))
// 중첩 설치된 동일 패키지는 고지 내용 전체가 같을 때만 한 번 싣는다.
const npm = [...pkgDirs].map((dir) => {
  const pj = JSON.parse(fs.readFileSync(path.join(dir, 'package.json'), 'utf8'))
  const f = licenseFile(dir)
  const alt = extra.npmTexts?.[pj.name]
  const text = f ? rd(path.join(dir, f)) : alt ? fill(rd(path.join(alt.startsWith('node_modules/') ? WEB : LIC, alt))) : null
  if (!text) throw new Error(`${pj.name}: LICENSE 파일이 없음. licenses/extra.json npmTexts에 원문을 더하세요`)
  const repo = typeof pj.repository === 'string' ? pj.repository : pj.repository?.url
  const url = pj.homepage || (repo ? repo.replace(/^git\+/, '').replace(/^git:\/\//, 'https://').replace(/\.git$/, '') : `https://www.npmjs.com/package/${pj.name}`)
  return { name: pj.name, version: pj.version, license: typeof pj.license === 'string' ? pj.license : pj.license?.type ?? '', url, text }
}).filter((item, i, items) => items.findIndex(other =>
  other.name === item.name && other.version === item.version &&
  other.license === item.license && other.url === item.url && other.text === item.text
) === i).sort((a, b) => a.name.localeCompare(b.name))

// 2) Go 서버
const go = []
try {
  const goroot = execFileSync('go', ['env', 'GOROOT'], { encoding: 'utf8' }).trim()
  const ver = execFileSync('go', ['env', 'GOVERSION'], { encoding: 'utf8' }).trim().replace(/^go/, '')
  go.push({ name: 'Go standard library', version: ver, license: 'BSD-3-Clause', url: 'https://go.dev/', text: rd([path.join(goroot, 'LICENSE'), path.join(goroot, '..', 'LICENSE')].find((f) => fs.existsSync(f)) ?? path.join(goroot, 'LICENSE')) }) // Homebrew는 LICENSE를 libexec 한 칸 위에 둔다
} catch (e) { throw new Error('Go 표준 라이브러리 LICENSE를 읽지 못함(go가 PATH에 있어야 함): ' + e.message) }
const serverList = path.join(ROOT, 'server/licenses.json')
if (fs.existsSync(serverList)) {
  // 모양(서버 검토, scripts/server-licenses.sh): {note, modules:[{path, version, spdx, licenseFile}]}, licenseFile은 GOMODCACHE 기준
  const cache = execFileSync('go', ['env', 'GOMODCACHE'], { encoding: 'utf8' }).trim()
  for (const m of JSON.parse(fs.readFileSync(serverList, 'utf8')).modules ?? []) {
    const tp = path.join(cache, m.licenseFile)
    if (!fs.existsSync(tp)) throw new Error(`${m.path}: ${tp} 없음. scripts/server-licenses.sh를 먼저 돌리세요(go mod download)`)
    go.push({ name: m.path, version: m.version, license: m.spdx, url: `https://pkg.go.dev/${m.path}`, text: rd(tp) })
  }
  // go.mod와 판이 다르면(의존성을 올리고 목록을 다시 안 뽑았으면) 멈춘다. 직접 require가 목록에 없어도 멈춘다
  const gomod = fs.readFileSync(path.join(ROOT, 'server/go.mod'), 'utf8')
  const req = new Map([...gomod.matchAll(/^\s*(?:require\s+)?([\w.\-]+\.[\w.\-/]+)\s+(v[^\s]+)(\s*\/\/ indirect)?\s*$/gm)].map((m) => [m[1], { v: m[2], direct: !m[3] }]))
  const listed = new Map(go.slice(1).map((m) => [m.name, m.version]))
  const bad = [...listed].filter(([p, v]) => req.has(p) && req.get(p).v !== v).map(([p, v]) => `${p} 목록 ${v} ≠ go.mod ${req.get(p).v}`)
    .concat([...req].filter(([p, r]) => r.direct && !listed.has(p)).map(([p]) => `${p} 목록에 없음`))
  if (bad.length) throw new Error('server/licenses.json이 go.mod와 다름. scripts/server-licenses.sh를 다시 돌리세요:\n  ' + bad.join('\n  '))
} else console.warn('server/licenses.json 없음: Go 모듈은 표준 라이브러리만 담았습니다')

// Mac Swift packages
const pins = (file) => {
  if (!fs.existsSync(file)) return new Map()
  return new Map((JSON.parse(fs.readFileSync(file, 'utf8')).pins ?? []).map((p) => [p.location.replace(/\.git$/, '').toLowerCase(), p.state.version]))
}
const swiftText = (name, version, checkouts) => {
  const rel = `texts/${name.toLowerCase()}-${version}.txt`, out = path.join(LIC, rel)
  if (!fs.existsSync(out)) {
    const dir = checkouts.map((c) => path.join(ROOT, c, name)).find((d) => fs.existsSync(d))
    const f = dir && licenseFile(dir)
    if (!f) throw new Error(`${name} ${version}: ${rel}이 없고 checkout도 없음. Xcode·swift build로 패키지를 받은 뒤 다시 돌리세요`)
    fs.writeFileSync(out, rd(path.join(dir, f)) + '\n')
    console.log(`원문 새로 만듦: licenses/${rel}`)
  }
  return rd(out)
}
const SPDX = { 'sparkle': 'MIT (includes BSD-2-Clause, Zlib components)' }
const swiftItem = (name, url, version, checkouts) => {
  const license = SPDX[name.toLowerCase()]
  if (!license) throw new Error(`${name}: 라이선스 이름을 모름. scripts/licenses.mjs SPDX에 더하세요(원문을 읽고)`)
  return { name, version, license, url: url.replace(/\.git$/, ''), text: swiftText(name, version, checkouts) }
}
const macApp = []
{
  const resolved = pins(path.join(ROOT, 'mac/Package.resolved'))
  for (const m of fs.readFileSync(path.join(ROOT, 'mac/Package.swift'), 'utf8').matchAll(/\.package\(url:\s*"([^"]+)"/g)) {
    const url = m[1], version = resolved.get(url.replace(/\.git$/, '').toLowerCase())
    if (!version) throw new Error(`Mac 앱 ${url}: mac/Package.resolved에 판이 없음`)
    macApp.push(swiftItem(url.split('/').pop().replace(/\.git$/, ''), url, version, ['mac/.build/checkouts']))
  }
}

// 3) 그 밖
const groups = [
  { title: 'Web app', items: npm },
  { title: 'Desktop host', items: go },
  { title: 'Mac app', items: macApp },
  ...(extra.groups ?? []).map((g) => ({ title: g.title, items: g.items.map((it) => ({ ...it, text: fill(rd(path.join(LIC, it.text))) })) })),
]

// 4) HTML
const esc = (s) => String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')
const slug = (s) => s.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '')
const all = groups.flatMap((g) => g.items)
const html = `<!doctype html>
<!-- scripts/licenses.mjs가 만든 파일입니다. 손으로 고치지 말고 스크립트를 다시 돌리세요. -->
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Railpunch open source licenses</title>
<style>
  :root { --bg:#fafafa; --ink:#000; --ink2:#666; --line:#eaeaea; --code:#f2f2f2; --accent:#0068d6; }
  @media (prefers-color-scheme: dark) { :root { --bg:#0a0a0a; --ink:#ededed; --ink2:#a1a1a1; --line:#2a2a2a; --code:#161616; --accent:#52a8ff; } }
  * { box-sizing: border-box; }
  body { margin:0; background:var(--bg); color:var(--ink); font:15px/1.7 -apple-system, 'Apple SD Gothic Neo', 'Pretendard', sans-serif; }
  main { max-width:760px; margin:0 auto; padding:40px 16px 80px; }
  h1 { font-size:26px; margin:0 0 4px; } h2 { font-size:19px; margin:40px 0 8px; } h3 { font-size:15px; margin:28px 0 4px; }
  .meta { color:var(--ink2); font-size:13px; margin:0; } a { color:var(--accent); }
  ul.toc { padding-left:18px; font-size:14px; }
  pre { white-space:pre-wrap; word-break:break-word; background:var(--code); border:1px solid var(--line); border-radius:6px; padding:12px; font:12px/1.55 ui-monospace, Menlo, monospace; margin:8px 0 0; }
</style>
</head>
<body>
<main>
<h1>Open source licenses</h1>
<p class="meta">Railpunch includes the open source software listed below. Each is used under its license, reproduced in full.</p>
<p class="meta">Railpunch에는 아래 오픈소스 소프트웨어가 들어 있습니다. 각 라이선스 원문을 그대로 싣습니다.</p>
${groups.filter((g) => g.items.length).map((g) => `
<h2 id="${slug(g.title)}">${esc(g.title)}</h2>
<ul class="toc">
${g.items.map((it) => `<li><a href="#${slug(g.title + '-' + it.name)}">${esc(it.name)}</a> ${esc(it.version)} · ${esc(it.license)}</li>`).join('\n')}
</ul>
${g.items.map((it) => `<h3 id="${slug(g.title + '-' + it.name)}">${esc(it.name)} ${esc(it.version)}</h3>
<p class="meta">${esc(it.license)} · ${/^https?:\/\//i.test(it.url) ? `<a href="${esc(it.url)}">${esc(it.url)}</a>` : esc(it.url) /* http·https만 링크(패키지 homepage·repo 주소, 검토 nit ④) */}</p>
<pre>${esc(it.text)}</pre>`).join('\n')}`).join('\n')}
</main>
</body>
</html>
`
fs.writeFileSync(path.join(WEB, 'public/licenses.html'), html)
console.log(`licenses.html: ${all.length}개(${groups.map((g) => `${g.title} ${g.items.length}`).join(', ')})`)
