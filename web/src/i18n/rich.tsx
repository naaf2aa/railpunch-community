import { Fragment, type ReactNode } from 'react'

/** 번역 문구의 {이름} 자리에 요소를 끼운다: rich(t('a.b'), { b: <b>{name}</b> }) */
export function rich(text: string, nodes: Record<string, ReactNode>): ReactNode {
  const parts = text.split(/\{(\w+)\}/g)
  return parts.map((p, i) => (i % 2 ? <Fragment key={i}>{p in nodes ? nodes[p] : `{${p}}`}</Fragment> : p))
}
