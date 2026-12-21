// 한글 조합 중 단추 누르기(Q4, 1.1.1): 마지막 음절이 확정되지 않은 채 보내기를 누르면 먹지 않거나,
// 확정 전 값으로 보낸 뒤 칸을 비우면 IME가 마지막 음절을 빈 칸에 다시 넣는 문제를 문서 전체에서 한 번에 막는다.
//  ① 조합 중인 입력칸 밖을 누르면(mousedown) 그 자리에서 조합을 확정한다(blur→focus: WebKit·Chrome 모두 compositionend·input이 바로 온다).
//     그래서 단추의 click은 확정된 값(React state)을 본다. 포커스는 입력칸에 그대로 둔다.
//  ② Safari는 조합 중 첫 클릭을 IME가 먹어 mousedown·click이 오지 않을 때가 있다. 키 없이 조합이 끝났고 마우스가 단추 위에 있으면
//     React가 다시 그린 뒤(2프레임) 그 단추를 대신 누른다. 그 사이 진짜 mousedown이 오면 대신 누르지 않는다(두 번 보내기 방지).
//  - 마우스(pointer: fine)에서만. 휴대폰 자판은 조합 이벤트 방식이 달라(touchInput.ts) 손대지 않는다.
//  - 터미널 입력칸(xterm)은 빼낸다: blur하면 xterm이 칸을 비워 확정 글자를 잃는다.
type Field = HTMLInputElement | HTMLTextAreaElement
const isField = (n: EventTarget | null): n is Field =>
  (n instanceof HTMLTextAreaElement || n instanceof HTMLInputElement) && !n.classList.contains('xterm-helper-textarea')

/** Enter가 IME 확정용인지(조합 중이거나, Safari가 확정 직후 보내는 keyCode 229). 이때는 보내지 않고 확정만 */
export const isImeEnter = (e: { isComposing?: boolean; keyCode?: number; nativeEvent?: { isComposing?: boolean; keyCode?: number } }) =>
  !!(e.isComposing || e.nativeEvent?.isComposing || e.keyCode === 229 || e.nativeEvent?.keyCode === 229)

let installed = false
export function installImeSafe(doc: Document = document): () => void {
  if (installed || typeof window === 'undefined' || !window.matchMedia?.('(pointer: fine)').matches) return () => {}
  installed = true
  let composing: Field | null = null
  let lastKey = 0, lastDown = 0, selfCommit = false
  const now = () => performance.now()
  const onStart = (e: Event) => { if (isField(e.target)) composing = e.target }
  const onEnd = (e: Event) => {
    if (!isField(e.target)) return
    const el = e.target
    if (composing === el) composing = null
    if (selfCommit) return // ①에서 우리가 확정한 것
    const t = now()
    if (t - lastKey < 150 || t - lastDown < 150 || !doc.hasFocus()) return // 키로 끝났거나 이미 mousedown이 온 것
    const hovered = [...doc.querySelectorAll<HTMLButtonElement>('button:hover')].pop()
    if (!hovered || hovered.disabled || el.contains(hovered)) return
    requestAnimationFrame(() => requestAnimationFrame(() => {
      if (lastDown > t || hovered.disabled || !hovered.isConnected) return // 진짜 누름이 왔거나 아직 못 누름
      hovered.click()
    }))
  }
  const onKey = () => { lastKey = now() }
  const onDown = (e: Event) => {
    lastDown = now()
    const el = composing
    if (!el || (e.target instanceof Node && el.contains(e.target))) return
    selfCommit = true
    try { el.blur(); el.focus({ preventScroll: true }) } finally { selfCommit = false }
    composing = null
  }
  const opt = { capture: true }
  doc.addEventListener('compositionstart', onStart, opt)
  doc.addEventListener('compositionend', onEnd, opt)
  doc.addEventListener('keydown', onKey, opt)
  doc.addEventListener('mousedown', onDown, opt)
  return () => {
    installed = false
    doc.removeEventListener('compositionstart', onStart, opt)
    doc.removeEventListener('compositionend', onEnd, opt)
    doc.removeEventListener('keydown', onKey, opt)
    doc.removeEventListener('mousedown', onDown, opt)
  }
}
