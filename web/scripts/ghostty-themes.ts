// Ghostty 테마(iTerm2-Color-Schemes 저장소의 ghostty 폴더)를 JSON 하나로 묶는다.
//   git clone --depth 1 https://github.com/mbadolato/iTerm2-Color-Schemes.git /tmp/ics
//   node scripts/ghostty-themes.ts /tmp/ics
// 결과: web/src/terminal-themes.json(웹, 고를 때만 불러온다),
//       docs/third-party/iTerm2-Color-Schemes-LICENSE.txt(라이선스 원문).
import { readFileSync, readdirSync, writeFileSync, mkdirSync, copyFileSync } from 'node:fs'
import { execFileSync } from 'node:child_process'
import { join, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'
import { parseGhostty } from '../src/termThemes.ts'

const repo = process.argv[2]
if (!repo) {
  console.error('사용법: node scripts/ghostty-themes.ts <iTerm2-Color-Schemes 폴더>')
  process.exit(1)
}
const root = join(dirname(fileURLToPath(import.meta.url)), '..', '..')
const dir = join(repo, 'ghostty')
const themes: Record<string, string[]> = {}
const skipped: string[] = []
for (const name of readdirSync(dir).sort((a, b) => a.localeCompare(b))) {
  const p = parseGhostty(readFileSync(join(dir, name), 'utf8'))
  if (p) themes[name] = p
  else skipped.push(name)
}
let commit = ''
try { commit = execFileSync('git', ['-C', repo, 'log', '-1', '--format=%h %cs'], { encoding: 'utf8' }).trim() } catch { /* 폴더만 받은 경우 */ }
const out = JSON.stringify({
  source: 'https://github.com/mbadolato/iTerm2-Color-Schemes (ghostty/)',
  license: 'MIT, Copyright (c) 2011 to Present Mark Badolato. docs/third-party/iTerm2-Color-Schemes-LICENSE.txt',
  commit,
  themes,
})
writeFileSync(join(root, 'web/src/terminal-themes.json'), out + '\n')
mkdirSync(join(root, 'docs/third-party'), { recursive: true })
copyFileSync(join(repo, 'LICENSE'), join(root, 'docs/third-party/iTerm2-Color-Schemes-LICENSE.txt'))
console.log(`테마 ${Object.keys(themes).length}개 (빠짐 ${skipped.length}: ${skipped.join(', ')}) · ${commit} · ${Math.round(out.length / 1024)}KB`)
