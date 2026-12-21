// node --test scripts/addHome.test.ts : 휴대폰 「홈 화면에 추가」 안내(1.2.1) — 누구에게·언제
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { addHomeKind, androidMenu, shouldOffer } from '../src/addHome.ts'

const SAFARI = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1'
const CRIOS = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/131.0 Mobile/15E148 Safari/604.1'
const ANDROID = 'Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Mobile Safari/537.36'
const IPAD_DESKTOP = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15'

test('기기별 네 갈래, Mac·iPad 데스크톱 꼴은 띄우지 않음', () => {
  assert.equal(addHomeKind(SAFARI, false), 'ios-safari')
  assert.equal(addHomeKind(CRIOS, false), 'ios-other')
  assert.equal(addHomeKind(ANDROID, true), 'android-install')
  assert.equal(addHomeKind(ANDROID, false), 'android-other')
  assert.equal(addHomeKind(IPAD_DESKTOP, false), null)
})

test('휴대폰 웹·홈 화면 앱 아님·기록 없음·업데이트 카드 없음일 때만', () => {
  const base = { phoneWeb: true, kind: 'ios-safari' as const, standalone: false, off: false, updFirst: false }
  assert.equal(shouldOffer(base), true)
  assert.equal(shouldOffer({ ...base, phoneWeb: false }), false)
  assert.equal(shouldOffer({ ...base, standalone: true }), false)
  assert.equal(shouldOffer({ ...base, off: true }), false)
  assert.equal(shouldOffer({ ...base, updFirst: true }), false)
  assert.equal(shouldOffer({ ...base, kind: null }), false)
})

test('삼성 인터넷은 Chrome 식별자가 함께 있어도 삼성 메뉴를 쓴다', () => {
  assert.equal(androidMenu(ANDROID.replace('Chrome/', 'SamsungBrowser/28.0 Chrome/')), 'samsung')
  assert.equal(androidMenu(ANDROID), 'chrome')
})

test('앱 내 웹뷰, 다른 브라우저와 iOS에는 Chrome 전용 바로가기 안내를 쓰지 않는다', () => {
  for (const ua of [SAFARI, CRIOS, ANDROID.replace('Pixel 9)', 'Pixel 9; wv)'), ANDROID + ' EdgA/130', ANDROID + ' OPR/100', ANDROID + ' Whale/3', ANDROID.replace('Chrome/', 'Firefox/')]) {
    assert.equal(androidMenu(ua), null)
  }
})
