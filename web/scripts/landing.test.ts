// 첫 실행 랜딩 「어디로 가시나요?」(DESIGN-ld2, 12/13 밤)
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { LANDING_STEPS, landingFace, wantLanding } from '../src/landingRules.ts'

const read = (p: string) => readFileSync(new URL(`../src/${p}`, import.meta.url), 'utf8')
const L = (l: string) => JSON.parse(read(`i18n/${l}.json`))
const LANGS = ['ko', 'en', 'es', 'fr', 'ja', 'zh-Hans', 'zh-Hant']

test('차례·표정·띄울 곳(DESIGN-ld2 표)', () => {
  assert.deepEqual(LANDING_STEPS.map(([ms]) => ms), [60, 1200, 3800, 4500, 5300, 5800, 6700, 7400])
  assert.deepEqual(LANDING_STEPS.map(([, p]) => p), [0, 1, 2, 3, 4, 5, 6, 7])
  assert.deepEqual([5, 6, 7, 8, 9, 10].map(landingFace), ['base', 'ask', 'ask', 'ask', 'handoff', 'done'])
  // Mac 앱 창에서만, 처음 묻기 전, 이지가 켜진 판. 브라우저 웹·휴대폰은 ModeAsk 그대로
  assert.equal(wantLanding({ enabled: true, macApp: true, asked: false }), true)
  assert.equal(wantLanding({ enabled: true, macApp: false, asked: false }), false)
  assert.equal(wantLanding({ enabled: true, macApp: true, asked: true }), false)
  assert.equal(wantLanding({ enabled: false, macApp: true, asked: false }), false)
})

test('연결: ModeAsk 앞에서 가림, 고르면 모드·처음 묻기 적음(다시 보기는 모드만), 설정 맨 아래 다시 보기', () => {
  const app = read('App.tsx'), set = read('Settings.tsx')
  assert.match(app, /macApp: inAppWindow\(\) && !wantsSummon\(location\.hash\) && !wantsPair\(\) && !wantsSettingsWin\(\) && !soloSessionId\(\)/)
  assert.ok(app.indexOf('return <Landing') < app.indexOf('return <ModeAsk'))
  assert.match(app, /onPick=\{\(m\) => \{ if \(landing !== 'replay'\) \{ try \{ localStorage\.setItem\('rp\.modeAsked', '1'\) \}/)
  assert.match(app, /onLanding=\{inAppWindow\(\) \? \(\) => setLanding\('replay'\) : undefined\}/)
  assert.match(set, /\{EASY_ENABLED && onLanding && <p className="set__again"><button type="button" className="set__againBtn" onClick=\{onLanding\}>\{tr\('landing\.replay'\)\}<\/button><\/p>\}\n\s+<\/>\n\s+\)\n\s+case 'notify'/)
})

test('화면: 건너뛰기·Esc·동작 줄이기·초점·읽기 이름·그림 경로', () => {
  const s = read('Landing.tsx'), css = read('landing.css')
  assert.match(s, /if \(e\.key === 'Escape' && phase < 7\) \{ e\.preventDefault\(\); skip\(\) \}/)
  assert.match(s, /if \(reduceMotion\(\)\) \{ setFast\(true\); setPhase\(7\); return \}/)
  assert.match(s, /if \(fast\) \{ setPhase\(10\); goNext\(m\); return \}/)
  assert.match(s, /const goNext = \(m: SummonMode\) => later\(1000, \(\) => \{ setOut\(true\); later\(300, \(\) => onPick\(m\)\) \}\)/)
  assert.match(s, /later\(2300, \(\) => \{ setPhase\(10\); goNext\(m\) \}\)/)
  assert.match(s, /setOut\(true\); later\(300, \(\) => onPick\(m\)\)/)
  assert.match(s, /aria-label=\{`\$\{t\.name\}\$\{t\.id === 'easy' \? ' ' \+ tr\('easy\.beta'\) : ''\} — \$\{t\.lead\}`\}/)
  assert.match(s, /aria-live="polite"/)
  // 보완(12/13 밤 사용자 「A안 + B안 접근성·번역」): 화면 밖 h1·장면마다 낭독 한 줄, 장면은 aria-hidden, 숨은 티켓은 tabindex -1·aria-disabled
  assert.match(s, /role="dialog" aria-modal="true" aria-labelledby="ld-title">/)
  assert.match(s, /<h1 id="ld-title" className="ld__sr">\{tr\('landing\.page'\)\}<\/h1>\n\s+<div className="ld__sr" role="status" aria-live="polite" aria-atomic="true">\{say\}<\/div>/)
  assert.match(s, /const say = out \? tr\('landing\.final'\) : phase >= 10 \? start : phase >= 9 \? tr\('landing\.sayPunched', \{ punched: tr\('landing\.punched'\), board \}\) : phase >= 8 \? tr\('landing\.welcome'\) : phase >= 7 \? tr\('landing\.sayAsk', \{ ask1: tr\('landing\.ask1'\), ask2: tr\('landing\.ask2'\) \}\) : phase >= 0 \? tr\('landing\.intro'\) : ''/)
  // 이어 붙이는 꼴은 키로(ja·zh 전각 마침표·띄어쓰기 없음, 검토)
  for (const l of ['ja', 'zh-Hans', 'zh-Hant']) { const d = JSON.parse(readFileSync(new URL(`../src/i18n/${l}.json`, import.meta.url), 'utf8')).landing; assert.equal(d.sayPunched, '{punched}。{board}'); assert.equal(d.sayAsk, '{ask1}{ask2}') }
  assert.match(s, /<div aria-hidden style=\{\{ position: 'relative', flexShrink: '0'/)
  assert.equal(s.match(/aria-live=/g)?.length, 1) // 말풍선은 장면 안이라 낭독은 한 곳에서만
  assert.match(s, /tabIndex=\{phase === 7 \? 0 : -1\} aria-disabled=\{phase !== 7\}>/)
  assert.match(s, /<div key=\{t\.id\} style=\{t\.style\} aria-hidden=\{t\.hidden \|\| undefined\}>/)
  assert.match(s, /<div role="group" aria-label=\{tr\('landing\.group'\)\}/)
  // 초점: 단계 7에 「건너뛰기」에 있었을 때만 첫 티켓. 동작 줄이기는 설정이 바뀌면 따라감(골랐으면 10에서 넘어감)
  assert.match(s, /if \(skipHad\.current \|\| !a \|\| a === document\.body\) firstTk\.current\?\.focus/)
  assert.match(s, /onFocus=\{\(\) => \{ skipHad\.current = true \}\} onBlur=\{\(\) => \{ skipHad\.current = false \}\}/)
  assert.match(s, /if \(m\) \{ setPhase\(10\); goNext\(m\) \} else \{ skipHad\.current = true; setPhase\(7\) \}/)
  assert.match(s, /mq\.addEventListener\('change', f\)/)
  assert.match(s, /\{phase < 7 && <button ref=\{skipRef\}/)
  assert.match(s, /\{replay && phase === 7 && onClose && <button/)
  // 그림: 검토가 brand/에서 뽑는 자리(APNG 한 번 재생 · 동작 줄이기는 마지막 장), 숨쉬기 없음. 커서 핫스폿 4 8
  assert.match(s, /chSrc: `\/landing\/chajang-\$\{face\}-navy@2x\.\$\{reduced \? 'png' : 'apng'\}`/)
  assert.doesNotMatch(s, /breathe/)
  assert.match(css, /\.ld__tkbtn\[aria-disabled="false"\] \{ cursor: url\(\/cursor\/punch-open\.svg\) 4 8, pointer; \}/)
  assert.match(css, /\.ld__tkbtn\[aria-disabled="false"\]:active \{ cursor: url\(\/cursor\/punch-closed\.svg\) 4 8, pointer; \}/)
  assert.match(css, /\.ld__tkbtn\[aria-disabled="false"\]:hover \.ld__tk \{/)
  assert.match(css, /@media \(prefers-reduced-motion: reduce\) \{ \.ld \.shake, \.ld \.settle, \.ld \.puff, \.ld \.lines, \.ld \.sway \{ animation: none; \} \}/)
  // 어둡게 판 없음: 표 종이 색은 이 파일 :root --ld-* 에만
  assert.doesNotMatch(css, /data-theme/)
})

test('문구 landing.*: 7개 언어, 이름은 화면 이름 규칙(es·fr 넓은 꼴), 「○○ 모드」 없음', () => {
  const keys = Object.keys(L('ko').landing)
  for (const l of LANGS) assert.deepEqual(Object.keys(L(l).landing), keys, l)
  for (const l of LANGS) {
    const d = L(l)
    assert.equal(d.landing.cabin, d.easy.modeEasy, l)
    if (l === 'es') assert.equal(d.landing.engine, 'Sala de máquinas')
    else if (l === 'fr') assert.equal(d.landing.engine, 'Salle des machines')
    else assert.equal(d.landing.engine, d.easy.modeStandard, l)
    for (const v of Object.values(d.landing) as string[]) assert.doesNotMatch(v, /機関室|轮机舱|輪機艙|Cabina|Cabine\b/, l)
  }
  for (const v of Object.values(L('ko').landing) as string[]) assert.doesNotMatch(v, /모드/)
  assert.equal(L('ko').landing.engineDesc.split('\n')[1], '모든 세션을 한눈에 봅니다.')
  assert.equal(L('ko').landing.replay, '첫 화면 다시 보기')
})
