// 언어 사전과 앱 CSS를 기다리는 동안에도 저장된 밝기를 적용한다.
;(() => {
  let preference = 'system'
  try {
    const value = localStorage.getItem('rp.theme')
    if (value === 'dark' || value === 'light') preference = value
  } catch { /* 저장소를 쓸 수 없는 경우 시스템 밝기 */ }
  const dark = preference === 'dark' || (preference === 'system' && matchMedia('(prefers-color-scheme: dark)').matches)
  const theme = dark ? 'dark' : 'light'
  document.documentElement.dataset.theme = theme
  if (preference !== 'system') {
    for (const meta of document.querySelectorAll('meta[name="theme-color"]')) {
      meta.content = dark ? '#14130f' : '#efece3'
    }
  }
  if (window.railpunchApp) {
    window.webkit?.messageHandlers?.railpunch?.postMessage({ type: 'look', look: 'paper', theme, preference })
  }
})()
