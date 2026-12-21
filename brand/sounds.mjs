// Railpunch 효과음 파일 뽑기: cd brand && node sounds.mjs
// 원본은 src/sounds.mjs 하나. 뽑힌 WAV를 손으로 고치지 않는다.
//  - brand/sounds/punch-<종류>.wav: 메뉴바 앱 알림 소리 등이 쓰는 원본 파일
//  - web/public/sounds/punch-<종류>.wav: 웹 설정의 효과음(같은 파일)
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { KINDS, RATE, render, wav } from './src/sounds.mjs'

const here = path.dirname(fileURLToPath(import.meta.url))
const root = path.resolve(here, '..')
for (const dir of ['brand/sounds', 'web/public/sounds']) fs.mkdirSync(path.join(root, dir), { recursive: true })
KINDS.forEach((k, i) => {
  const s = render(k, 1 + i)
  const data = wav(s)
  for (const dir of ['brand/sounds', 'web/public/sounds']) fs.writeFileSync(path.join(root, dir, `punch-${k}.wav`), data)
  const peak = s.reduce((m, v) => Math.max(m, Math.abs(v)), 0)
  console.log(`punch-${k}.wav  ${(s.length / RATE * 1000).toFixed(0)}ms  peak ${peak.toFixed(2)}  ${(data.length / 1024).toFixed(1)}KB`)
})
