// 짝 맺기 본문 "client"(1.3.0, 검토 서버 필드): 짝 기기 줄 자동 설명용으로 OS·브라우저 이름만 보낸다.
// 판 번호·모델은 넣지 않는다. 서버가 받는 이름 밖이면 그 칸을 빼고, 둘 다 없으면 client 자체를 뺀다.
// 안내 서버(Workers)는 본문만 Mac에 넘겨 UA가 없으므로 웹이 꼭 보낸다.

export type ClientOS = 'iOS' | 'iPadOS' | 'Android' | 'macOS' | 'Windows' | 'Linux' | 'ChromeOS'
export type ClientBrowser = 'Safari' | 'Chrome' | 'Firefox' | 'Edge' | 'Samsung Internet' | 'Opera' | 'Whale'

/** touchPoints: navigator.maxTouchPoints. iPadOS Safari는 데스크톱(Macintosh) UA라 터치 수로 가른다 */
export function clientOS(ua: string, touchPoints = 0): ClientOS | undefined {
  if (/iPad/.test(ua) || (/Macintosh/.test(ua) && touchPoints > 1)) return 'iPadOS'
  if (/iPhone|iPod/.test(ua)) return 'iOS'
  if (/Android/.test(ua)) return 'Android'
  if (/CrOS/.test(ua)) return 'ChromeOS'
  if (/Windows/.test(ua)) return 'Windows'
  if (/Macintosh|Mac OS X/.test(ua)) return 'macOS'
  if (/Linux/.test(ua)) return 'Linux'
  return undefined
}

/** 차례가 중요하다: 여러 브라우저가 UA에 Chrome·Safari를 함께 적는다 */
export function clientBrowser(ua: string): ClientBrowser | undefined {
  if (/SamsungBrowser\//.test(ua)) return 'Samsung Internet'
  if (/Whale\//.test(ua)) return 'Whale'
  if (/Edg(e|A|iOS)?\//.test(ua)) return 'Edge'
  if (/OPR\/|OPiOS\/|Opera/.test(ua)) return 'Opera'
  if (/Firefox\/|FxiOS\//.test(ua)) return 'Firefox'
  if (/Chrome\/|CriOS\//.test(ua)) return 'Chrome'
  if (/Safari\//.test(ua) && /Version\//.test(ua)) return 'Safari'
  return undefined
}

/** 짝 맺기 본문에 펼쳐 넣는다: { ...clientField(ua, tp, isStandalone()) }. home: 홈 화면 앱(standalone)일 때만 true를 싣는다(자동 설명 「Safari 홈 화면 앱」) */
export function clientField(ua: string, touchPoints = 0, home = false): { client?: { os?: ClientOS; browser?: ClientBrowser; home?: true } } {
  const os = clientOS(ua, touchPoints)
  const browser = clientBrowser(ua)
  if (!os && !browser) return {}
  return { client: { ...(os ? { os } : {}), ...(browser ? { browser } : {}), ...(home ? { home: true as const } : {}) } }
}
