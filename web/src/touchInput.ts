import type { Terminal } from '@xterm/xterm'

// 휴대폰 글자 입력: xterm 대신 입력칸(textarea)의 내용 변화만 보고 셸에 보낸다.
//
// 아이폰 한글 자판은 조합 이벤트 없이 입력칸 글자를 고쳐 쓰는 식으로(ㅇ→아→안) 입력한다.
// xterm은 이를 따로따로 들어온 글자로 읽어 "안 녕"처럼 글자 사이가 벌어지거나 깨졌다(영어는 정상).
// 그래서 휴대폰에서는 입력칸 값을 보낸 것과 비교해 지울 만큼 지우고(DEL) 새 글자만 보낸다.
// Enter·지우기·Shift+Enter는 직접 처리하고, 화살표·Tab·Esc·Ctrl 조합은 그대로 xterm에 맡긴다.
export function touchInput(term: Terminal, host: HTMLElement, send: (d: string) => void): () => void {
  const ta = term.textarea
  if (!ta || !(navigator.maxTouchPoints > 0 && matchMedia('(pointer: coarse)').matches)) return () => {}
  ta.setAttribute('autocorrect', 'off')
  ta.setAttribute('autocapitalize', 'off')
  ta.setAttribute('spellcheck', 'false')
  let sent = '' // 입력칸에 있고 이미 셸에 보낸 글자
  const chars = (s: string) => Array.from(s)

  const sync = () => {
    const now = ta.value
    if (now === sent) return
    const a = chars(sent), b = chars(now)
    let i = 0
    while (i < a.length && i < b.length && a[i] === b[i]) i++
    const out = '\x7f'.repeat(a.length - i) + b.slice(i).join('')
    sent = now
    if (out) send(out.replace(/\n/g, '\r'))
    // 입력칸이 너무 길어지면 비운다(단어가 끝난 뒤에만: 조합 중에 비우면 자판이 헷갈린다)
    if (/\n$/.test(now) || (b.length > 40 && /\s$/.test(now))) clear()
  }
  const clear = () => { ta.value = ''; sent = '' }

  const stop = (e: Event) => { if (e.target === ta) e.stopImmediatePropagation() }
  const onComp = (e: Event) => { if (e.target !== ta) return; e.stopImmediatePropagation(); if (e.type === 'compositionend') sync() }
  const onInput = (e: Event) => { if (e.target !== ta) return; e.stopImmediatePropagation(); sync() }
  const onKey = (e: KeyboardEvent) => {
    if (e.target !== ta || e.ctrlKey || e.metaKey || e.altKey) return
    if (e.key === 'Enter') {
      e.stopImmediatePropagation(); e.preventDefault()
      sync()
      send(e.shiftKey ? '\x1b\r' : '\r')
      clear()
    } else if (e.key === 'Backspace') {
      e.stopImmediatePropagation()
      if (ta.value === '') { e.preventDefault(); sent = ''; send('\x7f') } // 비어 있으면 셸의 글자를 지운다
      // 아니면 입력칸이 지우고 input에서 DEL을 보낸다
    } else if (e.key.length === 1 || e.key === 'Process' || e.key === 'Unidentified' || e.isComposing) {
      e.stopImmediatePropagation() // 글자는 input에서
    }
    // 그 밖(화살표·Tab·Esc)은 xterm이 처리한다
  }
  const onBlur = () => { sync(); clear() }
  // 위쪽 요소(host)에서 먼저 받아 xterm의 입력칸 처리까지 가지 않게 막는다
  const opts = { capture: true }
  host.addEventListener('keydown', onKey, opts)
  host.addEventListener('keypress', stop, opts)
  host.addEventListener('input', onInput, opts)
  for (const t of ['compositionstart', 'compositionupdate', 'compositionend'] as const) host.addEventListener(t, onComp, opts)
  ta.addEventListener('blur', onBlur)
  return () => {
    host.removeEventListener('keydown', onKey, opts)
    host.removeEventListener('keypress', stop, opts)
    host.removeEventListener('input', onInput, opts)
    for (const t of ['compositionstart', 'compositionupdate', 'compositionend'] as const) host.removeEventListener(t, onComp, opts)
    ta.removeEventListener('blur', onBlur)
  }
}
