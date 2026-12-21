// 세션 태그와 거르기 범위(W62, 설계 「설계/세션 태그와 프로젝트 여러 개 고르기」, 서버 S46 tags.go).
//  - 거르기 범위 {projects, tag, withShelf}는 이 기기에만(localStorage). 태그는 한 번에 하나, 고르면 프로젝트 고르기는 무시
//  - 이름 비교는 대소문자 무시, 앞의 #와 앞뒤 공백은 지운다(서버와 같은 규칙). 보이는 모양은 처음 쓴 그대로
import { useCallback, useEffect, useState } from 'react'
import { api } from './live'
import type { TagInfo } from './model'

export const TAG_MAX = 8
export const TAG_LEN = 20
export const cleanTag = (s: string) => s.trim().replace(/^#+/, '').trim().slice(0, TAG_LEN)
export const tagKey = (s: string) => cleanTag(s).toLowerCase()
export const sameTag = (a: string, b: string) => tagKey(a) === tagKey(b)
export const hasTag = (list: string[] | undefined, name: string) => !!list?.some((x) => sameTag(x, name))

export interface Scope { projects: string[]; tag: string | null; withShelf: boolean }
const KEY = 'rp.scope'
export const EMPTY_SCOPE: Scope = { projects: [], tag: null, withShelf: false }

export function loadScope(): Scope | null {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? 'null') as Partial<Scope> | null
    if (!v || typeof v !== 'object') return null
    return {
      projects: Array.isArray(v.projects) ? v.projects.filter((x): x is string => typeof x === 'string').slice(0, 50) : [],
      tag: typeof v.tag === 'string' && v.tag ? v.tag : null,
      withShelf: v.withShelf === true,
    }
  } catch { return null }
}
export function saveScope(s: Scope) {
  try { localStorage.setItem(KEY, JSON.stringify(s)) } catch { /* 무시 */ }
}

/** 태그 목록: 처음과 15초마다, 그리고 어디서든 태그를 바꾼 뒤(tagsChanged) 다시 받는다 */
const EVT = 'rp-tags'
export const tagsChanged = () => window.dispatchEvent(new Event(EVT))
export function useTags(liveToken: string | null) {
  const [tags, setTags] = useState<TagInfo[] | null>(null)
  const load = useCallback(() => {
    if (!liveToken) return
    api.tags(liveToken).then((r) => setTags([...(r ?? [])].sort((a, b) => a.order - b.order)), () => { /* 다음에 다시 */ })
  }, [liveToken])
  useEffect(() => {
    if (!liveToken) { setTags(null); return }
    load()
    const iv = window.setInterval(() => { if (document.visibilityState === 'visible') load() }, 15_000)
    window.addEventListener(EVT, load)
    return () => { clearInterval(iv); window.removeEventListener(EVT, load) }
  }, [liveToken, load])
  return { tags, setTags, reload: load }
}
