import { useEffect, useId, useRef, useState } from 'react'
import { t as tr } from './i18n/core'
import CabinIdle from './CabinIdle'

/** 입력칸 밖의 차장. 스크롤, 탭, 새 메시지에 따라 실제로 보이는 본문 차장만 센다. */
export function CabinCompanion({ paused }: { paused: boolean }) {
  const slot = useRef<HTMLSpanElement>(null)
  const [show, setShow] = useState(false)
  useEffect(() => {
    const root = slot.current?.closest('.easy')
    if (!root) return
    const visible = new Set<Element>()
    const seen = new Set<Element>()
    const io = new IntersectionObserver(entries => {
      for (const row of entries) {
        if (seen.has(row.target) && row.isIntersecting && row.intersectionRatio > 0) visible.add(row.target)
        else visible.delete(row.target)
      }
      setShow(!visible.size)
    }, { threshold: [0, 0.001] })
    const sync = () => {
      for (const el of seen) if (!root.contains(el)) {
        io.unobserve(el)
        seen.delete(el)
        visible.delete(el)
      }
      root.querySelectorAll('.chajang').forEach(el => {
        if (!seen.has(el)) { seen.add(el); io.observe(el) }
      })
      setShow(!visible.size)
    }
    const changes = new MutationObserver(records => {
      if (records.some(r => !slot.current?.contains(r.target))) sync()
    })
    sync()
    changes.observe(root, { childList: true, subtree: true })
    return () => { changes.disconnect(); io.disconnect() }
  }, [])
  return <span ref={slot} className="cabinCompanion" aria-hidden hidden={!show}>{show && <CabinIdle paused={paused} />}</span>
}

/** 질문만 접는다. 승인과 권한 요청의 대상·본문은 줄이지 않는다. */
export function CabinQuestion({ text }: { text: string }) {
  const ref = useRef<HTMLParagraphElement>(null)
  const id = useId()
  const [open, expand] = useState(false)
  const [long, more] = useState(false)
  useEffect(() => {
    const el = ref.current
    if (!el || open) return
    const ro = new ResizeObserver(() => more(el.scrollHeight > el.clientHeight + 1))
    ro.observe(el)
    return () => ro.disconnect()
  }, [text, open])
  return <>
    <p ref={ref} id={id} className={open ? 'easy__q' : 'easy__q cabinClamp'}>{text}</p>
    {(open || long) && <button type="button" className="easy__more" aria-expanded={open} aria-controls={id} onClick={() => expand(!open)}>{tr(open ? 'cabin.less' : 'cabin.more')}</button>}
  </>
}
