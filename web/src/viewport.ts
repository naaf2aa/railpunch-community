// 휴대폰 자판과 보이는 영역(W38, 사용자 확인 「홈 화면 웹 앱 자판 아직 안 고쳐진 듯」).
// iOS 홈 화면 앱은 자판이 떠도 innerHeight·100dvh가 줄지 않아 화면 틀이 그대로 남고 터미널이 자판 뒤로 이어진다.
// 그래서 보이는 높이(visualViewport.height, 자판·입력 보조 막대가 이미 빠진 값)를 --vvh로 앱 높이에 직접 넣고,
// iOS가 밀어 올린 문서 스크롤은 0으로 되돌린다. 자판 열림 판단도 여기 하나로 모은다(머리 숨김 W31 ③, 터미널 맨 아래 W36).
// - 자판 열림 = 손가락 화면 + 편집 칸 초점(xterm 숨은 textarea 포함) + 보이는 높이가 이 방향 최대 높이보다 150px 이상 작음
// - vv resize가 standalone에서 늦거나 안 오는 경우가 있어 focusin·focusout 뒤 몇 번(0·100·300·600ms) 다시 잰다
// - 열림·닫힘이 바뀔 때와 편집 칸에 초점이 간 뒤 한 번, 연결 기록에 잰 값을 남긴다(실기기 원인 확인용)
import { useEffect, useState } from 'react'
import { link } from './rtcLink'
import { t as tr } from './i18n/core'

const coarse = () => matchMedia('(pointer: coarse)').matches
const editing = () => {
  const el = document.activeElement as HTMLElement | null
  return !!el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.isContentEditable)
}
const focusName = () => {
  const el = document.activeElement as HTMLElement | null
  if (!el || el === document.body) return '-'
  return el.classList.contains('xterm-helper-textarea') ? 'xterm' : el.tagName.toLowerCase()
}

let open = false
const fns = new Set<(open: boolean) => void>()
const base = { portrait: 0, landscape: 0 }

function measure(why: string, logIt = false) {
  const vv = window.visualViewport
  // 두 손가락으로 확대하면 vv.height가 1/scale로 준다. 그 값을 앱 높이·자판 판단에 쓰면 틀이 무너지니
  // 확대 중에는 마지막 값을 그대로 둔다(확대 막기는 접근성 때문에 쓰지 않는다, 기획 감사 W38)
  if (vv && vv.scale > 1.01) return
  const h = vv?.height ?? window.innerHeight
  const root = document.documentElement
  if (coarse()) {
    root.style.setProperty('--vvh', `${Math.round(h)}px`)
  }
  const dir = window.innerWidth > window.innerHeight ? 'landscape' : 'portrait'
  base[dir] = Math.max(base[dir], h, window.innerHeight)
  const now = coarse() && editing() && base[dir] - h >= 150
  // 자판이 뜨며 iOS가 문서를 위로 밀어 올렸으면 되돌린다(앱 높이를 보이는 높이에 맞췄으니 문서는 스크롤할 것이 없다)
  if (now && (window.scrollY !== 0 || (vv?.offsetTop ?? 0) > 0)) window.scrollTo(0, 0)
  if (now !== open || logIt) {
    link.log(tr('app.kbLog', {
      state: now ? tr('app.kbOpen') : tr('app.kbClosed'), why,
      vv: Math.round(h), inner: window.innerHeight, top: Math.round(vv?.offsetTop ?? 0), base: Math.round(base[dir]), focus: focusName(),
    }))
  }
  if (now !== open) {
    open = now
    root.classList.toggle('kb-open', now)
    for (const f of fns) f(now)
  }
}

if (typeof window !== 'undefined') {
  const vv = window.visualViewport
  vv?.addEventListener('resize', () => measure('vv-resize'))
  vv?.addEventListener('scroll', () => measure('vv-scroll'))
  window.addEventListener('resize', () => measure('resize'))
  const burst = (why: string) => {
    if (!coarse()) return
    for (const ms of [0, 100, 300]) window.setTimeout(() => measure(why), ms)
    window.setTimeout(() => measure(why, why === 'focusin' && editing()), 600) // 초점이 간 뒤 한 번은 기록
  }
  document.addEventListener('focusin', () => burst('focusin'))
  document.addEventListener('focusout', () => burst('focusout'))
  measure('start')
  // W45: 앱 화면에서 문서가 밀리면(scrollIntoView, 칸 끝 이어 스크롤) 바로 제자리로. overflow hidden만으로는
  // 프로그램 스크롤까지 막지 못한다. 짝 맺기 화면(.app 없음)은 문서 스크롤을 그대로 쓴다
  // 처음 한 번은 무엇이 창 밖으로 문서를 늘렸는지 연결 기록에 남긴다(실제 자료에서만 나서 원인 확인용)
  let told = false
  window.addEventListener('scroll', () => {
    if (window.visualViewport && window.visualViewport.scale > 1.01) return // 두 손가락 확대 중에는 문서가 움직이는 게 정상(W38과 같은 가드)
    if (!(window.scrollY || window.scrollX) || !document.querySelector('.app')) return
    if (!told) {
      told = true
      const H = window.innerHeight
      const over = [...document.querySelectorAll<HTMLElement>('body *')].filter((e) => e.getBoundingClientRect().bottom + window.scrollY > H + 1)
      const outer = over.filter((e) => !over.some((p) => p !== e && p.contains(e))).slice(0, 3)
        .map((e) => `${e.tagName.toLowerCase()}.${String(e.className).split(' ')[0]}`).join(', ')
      link.log(tr('app.docScrollLog', { y: Math.round(window.scrollY), doc: document.documentElement.scrollHeight, win: H, el: outer || '-' }))
    }
    window.scrollTo(0, 0)
  }, { passive: true })
}

export const keyboardOpen = () => open
export function onKeyboard(fn: (open: boolean) => void) { fns.add(fn); return () => { fns.delete(fn) } }

/** 자판이 열렸나(React). 판단은 위 measure 하나 */
export function useKeyboardOpen() {
  const [on, setOn] = useState(open)
  useEffect(() => { setOn(open); return onKeyboard(setOn) }, [])
  return on
}
