// Railpunch 서비스 워커: 웹 푸시를 받아 알림을 띄우고, 누르면 그 티켓을 연다.
//
// 4.7 ② 알림 내용 감싸기:
//   푸시 본문 = {title, body(일반 문구), tag, ticket, kind, v:1, kid, n, e}
//   e = AES-256-GCM({title, body, ticket, kind, ans}), nonce n(12B), AAD "railpunch-push1\n<kid>\n<tag>"
//   열쇠는 v1 채널로 받은 기기 푸시 열쇠(src/rtcLink.ts savePushKey, IndexedDB 'railpunch-rtc' kv 'pushkey:<kid>').
//   풀리면 안의 값으로 알림을 띄우고, 누를 때도 안의 ticket을 쓴다(바깥 평문 값은 인증되지 않음).
//   열쇠가 없거나 풀리지 않으면 바깥 일반 문구 그대로 띄운다.
self.addEventListener('install', () => self.skipWaiting())
self.addEventListener('activate', (e) => e.waitUntil(self.clients.claim()))

function pushKey(kid) {
  return new Promise((ok) => {
    const open = indexedDB.open('railpunch-rtc', 1)
    open.onupgradeneeded = () => open.result.createObjectStore('kv')
    open.onerror = () => ok(null)
    open.onsuccess = () => {
      try {
        const req = open.result.transaction('kv', 'readonly').objectStore('kv').get(`pushkey:${kid}`)
        req.onsuccess = () => ok(req.result && req.result.key ? req.result.key : null)
        req.onerror = () => ok(null)
      } catch { ok(null) }
    }
  })
}

const unb64 = (s) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0))

/** 감싼 알림 내용을 푼다. 실패하면 null(일반 문구로). 시험(scripts/sw.test.ts)도 이 함수를 부른다. */
async function openPush(m, getKey = pushKey) {
  if (!m || m.v !== 1 || typeof m.e !== 'string' || typeof m.n !== 'string' || !Number.isSafeInteger(m.kid)) return null
  try {
    const key = await getKey(m.kid)
    if (!key) return null
    const aad = new TextEncoder().encode(`railpunch-push1\n${m.kid}\n${m.tag || ''}`)
    const pt = await crypto.subtle.decrypt({ name: 'AES-GCM', iv: unb64(m.n), additionalData: aad }, key, unb64(m.e))
    const inner = JSON.parse(new TextDecoder().decode(pt))
    return inner && typeof inner === 'object' && typeof inner.title === 'string' ? inner : null
  } catch {
    return null
  }
}

/** 띄울 알림. 풀렸으면 안의 값, 아니면 바깥 일반 문구 */
async function notificationFor(m, getKey) {
  const inner = await openPush(m, getKey)
  const src = inner || m
  return {
    title: src.title || 'Railpunch',
    body: src.body || '',
    tag: m.tag || undefined, // 같은 세션 알림은 하나로 덮어쓴다
    data: { ticket: src.ticket || null, kind: src.kind || null, sealed: !!inner },
  }
}

/** Railpunch 창이 앞에 보이면(보이는 중이고 초점) 쉬는 중(done) 알림은 배너로 남기지 않는다. 확인 필요 등은 늘 띄운다(DESIGN.md D8 「앞에 있을 때 배너 없음」) */
async function quietInFront(kind) {
  if (kind !== 'done') return false
  const wins = await self.clients.matchAll({ type: 'window', includeUncontrolled: true })
  return wins.some((w) => w.visibilityState === 'visible' && w.focused)
}

self.addEventListener('push', (e) => {
  let m = { title: 'Railpunch', body: '' }
  try { m = e.data.json() } catch { if (e.data) m.body = e.data.text() }
  e.waitUntil(notificationFor(m).then(async (n) => {
    // 감싼 알림이면 푼 안쪽 kind로 가린다(바깥 값은 인증되지 않음)
    // 웹 푸시는 받을 때마다 알림을 보여야 한다(userVisibleOnly). 안 띄우면 Chrome은 기본 알림을 대신 띄우고
    // iOS Safari는 구독을 끊을 수 있다. 그래서 앞에 있을 때는 띄운 뒤 바로 닫는다.
    const quiet = await quietInFront(n.data.kind)
    await showNote(n)
    if (quiet) for (const x of await self.registration.getNotifications({ tag: n.tag })) x.close()
  }))
})

function showNote(n) {
  return self.registration.showNotification(n.title, {
    body: n.body,
    tag: n.tag,
    renotify: true,
    icon: '/icon-192.png',
    badge: '/badge-96.png', // Android 상태 막대용 투명 바탕 흰 그림(brand/build.mjs, ⑤)
    data: n.data,
  })
}

self.addEventListener('notificationclick', (e) => {
  e.notification.close()
  const ticket = e.notification.data && e.notification.data.ticket
  const url = ticket ? `/?ticket=${encodeURIComponent(ticket)}` : '/'
  e.waitUntil((async () => {
    const wins = await self.clients.matchAll({ type: 'window', includeUncontrolled: true })
    for (const w of wins) {
      if ('focus' in w) {
        w.postMessage({ type: 'open-ticket', ticket })
        return w.focus()
      }
    }
    return self.clients.openWindow(url)
  })())
})
