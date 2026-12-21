import { useEffect, useState } from 'react'

/** 창 폭이 min 이상인가(바뀌면 다시 그린다) */
export function useMinWidth(min: number) {
  const q = `(min-width: ${min}px)`
  const [on, setOn] = useState(() => matchMedia(q).matches)
  useEffect(() => {
    const m = matchMedia(q)
    const f = () => setOn(m.matches)
    m.addEventListener('change', f)
    return () => m.removeEventListener('change', f)
  }, [q])
  return on
}
