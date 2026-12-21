// 휴대폰 입력 관문 유지(DESIGN 「휴대폰 입력 본인 확인」): 입력칸 위 ShieldCheck + 「확인됨 · N분 남음」. 글 넣기와 허용 답하기는 따로 센다.
// 값은 ③ status 프레임 hold {input, answer}(⑦). 처음·통과 뒤(GateAskHost가 다시 읽음)·1분마다 새로 그린다
import { useEffect, useState } from 'react'
import { ShieldCheck } from 'lucide-react'
import { t as tr } from '../i18n/core'
import { heldKindUntil, onHold, refreshGateStatus } from './gate'

export function InputHeld({ kind = 'input' }: { kind?: 'input' | 'answer' }) {
  const [, tick] = useState(0)
  useEffect(() => {
    void refreshGateStatus().catch(() => {})
    const off = onHold(() => tick((n) => n + 1))
    const h = window.setInterval(() => tick((n) => n + 1), 30_000)
    return () => { off(); window.clearInterval(h) }
  }, [])
  const u = heldKindUntil(kind)
  if (!u) return null
  const min = Math.ceil((u - Date.now()) / 60_000)
  return <p className="gate__held"><ShieldCheck size={12} aria-hidden /> {min <= 1 ? tr('gate.heldSoon') : tr('gate.heldLeft', { n: min })}</p>
}
