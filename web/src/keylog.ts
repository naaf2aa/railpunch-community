import type { Terminal } from '@xterm/xterm'
import { t } from './i18n/core'

// 키 기록 시험(Q2 1.1.1 뒤 조사): 주소에 ?keylog=1을 붙였을 때만 셸 터미널 입력칸의 키·조합·입력 이벤트와
// 우리 처리기 결과, xterm이 막았는지(defaultPrevented), onData로 나간 바이트를 ms 시각과 함께 화면 칸에 모은다.
// 기록은 이 화면 안에만 있다(서버로 보내지 않음). 사용자가 [Copy]로 복사해 보낸다. 배포판에서도 주소 스위치로만 켜진다.
// 켜지면 주소에서 keylog를 바로 지운다(1.1.4): 앱 창이 마지막 주소를 기억해 다시 열어도 칸이 남던 것. 이번 화면에서만 켜지고 새로 고침하면 꺼진다.
let armed: boolean | null = null
const active = new Set<() => void>()
export const keylogOn = (): boolean => {
  if (armed === null) {
    armed = false
    if (typeof location === 'undefined') return false
    const q = new URLSearchParams(location.search)
    if (q.has('keylog')) {
      armed = true
      q.delete('keylog')
      const s = q.toString()
      history.replaceState(history.state, '', `${location.pathname}${s ? `?${s}` : ''}${location.hash}`)
    }
  }
  return armed
}
/** [끄기]: 이 화면의 모든 기록 칸을 닫고 듣던 이벤트를 떼고 기록을 비운다. 다시 켜려면 주소에 ?keylog=1 */
export const keylogOff = () => { armed = false; for (const d of [...active]) d() }

export interface Keylog { handler: (e: KeyboardEvent, r: boolean) => boolean; data: (d: string) => void; dispose: () => void }

export function startKeylog(term: Terminal): Keylog | null {
  const ta = term.textarea
  if (!keylogOn() || !ta) return null
  const t0 = performance.now()
  const lines: string[] = [`keylog ${navigator.userAgent}`]
  const box = document.createElement('div')
  box.setAttribute('style', 'position:fixed;right:12px;bottom:12px;z-index:9999;width:min(560px,90vw);background:#111;color:#eee;border-radius:8px;padding:8px;font:11px/1.4 ui-monospace,monospace;box-shadow:0 4px 16px rgba(0,0,0,.4)')
  const head = document.createElement('div')
  head.setAttribute('style', 'display:flex;gap:8px;align-items:center;margin-bottom:6px')
  const title = document.createElement('strong'); title.textContent = t('keylog.title')
  const warn = document.createElement('span'); warn.setAttribute('style', 'flex:1;color:#f99'); warn.textContent = t('keylog.warn')
  head.append(title, warn)
  const mk = (label: string, fn: () => void) => { const b = document.createElement('button'); b.type = 'button'; b.textContent = label; b.onmousedown = (e) => e.preventDefault(); b.onclick = fn; b.setAttribute('style', 'font:inherit;padding:2px 8px'); head.append(b); return b }
  const out = document.createElement('pre')
  out.setAttribute('style', 'margin:0;max-height:40vh;overflow:auto;white-space:pre-wrap;word-break:break-all')
  const render = () => { out.textContent = lines.join('\n'); out.scrollTop = out.scrollHeight }
  const copy = mk(t('keylog.copy'), () => {
    const text = lines.join('\n')
    void navigator.clipboard?.writeText(text).then(() => { copy.textContent = t('keylog.copied') }, () => {
      const r = document.createRange(); r.selectNodeContents(out); const s = getSelection(); s?.removeAllRanges(); s?.addRange(r); copy.textContent = t('keylog.selected')
    })
    setTimeout(() => { copy.textContent = t('keylog.copy') }, 1500)
  })
  mk(t('keylog.clear'), () => { lines.length = 1; render() })
  mk(t('keylog.off'), () => keylogOff())
  box.append(head, out)
  document.body.append(box)

  let raf = 0
  const log = (s: string) => {
    lines.push(`${(performance.now() - t0).toFixed(1).padStart(8)} ${s}`)
    if (!raf) raf = requestAnimationFrame(() => { raf = 0; render() })
  }
  const j = JSON.stringify
  const key = (e: KeyboardEvent) => `key=${j(e.key)} code=${e.code} keyCode=${e.keyCode} isComposing=${e.isComposing} repeat=${e.repeat}${e.shiftKey ? ' shift' : ''}${e.ctrlKey ? ' ctrl' : ''}${e.altKey ? ' alt' : ''}${e.metaKey ? ' meta' : ''}`
  // 입력칸 위 요소에서 capture로 받는다: xterm(입력칸에 붙음)보다 먼저, 브라우저가 준 그대로.
  // xterm이 막았는지는 이벤트가 다 돈 뒤(setTimeout 0) defaultPrevented로 읽는다(xterm이 전파를 멈춰도 읽힘)
  const host: HTMLElement = term.element ?? ta.parentElement ?? document.body
  const after = (e: Event) => setTimeout(() => log(`  after ${e.type} defaultPrevented=${e.defaultPrevented}`), 0)
  const onKey = (e: Event) => { if (e.target !== ta) return; const k = e as KeyboardEvent; log(`${k.type.padEnd(8)} ${key(k)}`); if (k.type !== 'keyup') after(k) }
  const onComp = (e: Event) => { if (e.target === ta) log(`${e.type} data=${j((e as CompositionEvent).data)} value=${j(ta.value)}`) }
  const onInput = (e: Event) => { if (e.target !== ta) return; const i = e as InputEvent; log(`${i.type.padEnd(11)} inputType=${i.inputType} data=${j(i.data)} isComposing=${i.isComposing} value=${j(ta.value)}`); if (i.type === 'beforeinput') after(i) }
  const cap = { capture: true }
  const kinds = ['keydown', 'keyup', 'keypress'] as const
  const comps = ['compositionstart', 'compositionupdate', 'compositionend'] as const
  const ins = ['beforeinput', 'input'] as const
  for (const k of kinds) host.addEventListener(k, onKey, cap)
  for (const k of comps) host.addEventListener(k, onComp, cap)
  for (const k of ins) host.addEventListener(k, onInput, cap)
  const onBlur = () => log('blur'), onFocus = () => log('focus')
  ta.addEventListener('blur', onBlur); ta.addEventListener('focus', onFocus)
  log(`start focused=${document.activeElement === ta}`)
  let off = false
  const dispose = () => {
    if (off) return
    off = true
    active.delete(dispose)
    for (const k of kinds) host.removeEventListener(k, onKey, cap)
    for (const k of comps) host.removeEventListener(k, onComp, cap)
    for (const k of ins) host.removeEventListener(k, onInput, cap)
    ta.removeEventListener('blur', onBlur); ta.removeEventListener('focus', onFocus)
    cancelAnimationFrame(raf)
    lines.length = 0
    box.remove()
  }
  active.add(dispose)
  return {
    // 끈 뒤에도 터미널이 붙잡은 처리기는 남으니, 기록하지 않고 결과만 넘긴다
    handler: (e, r) => { if (!off) log(`  handler ${e.type} → ${r}`); return r },
    data: (d) => { if (!off) log(`  onData ${j(d)}`) },
    dispose,
  }
}
