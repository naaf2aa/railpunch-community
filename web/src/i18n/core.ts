/* 다국어 핵심(WIPH 방식, 라이브러리 없음).
   - 사전: src/i18n/<언어>.json. ko가 원본이고 키 타입의 기준. 다른 언어에 없는 키는 ko로 보인다
   - 키는 화면별 이름(점으로 잇기): t('team.addMember')
   - 끼우기: '세션 {n}개' + { n: 3 }. 복수형: 값을 { one, other }로 두면 vars.n으로 Intl.PluralRules가 고른다
   - 앱을 그리기 전에 initLang()으로 사전을 싣는다(main.tsx). 그래서 모듈 상수에서도 t()를 쓸 수 있다.
     언어를 바꾸면 저장하고 페이지를 다시 연다 */
import ko from './ko.json'
import { LANG_KEY, langBus, latestOnly, resolveChoice, saveChoice } from './langSwap.ts'

export const LANGS = ['ko', 'en', 'ja', 'zh-Hans', 'zh-Hant', 'es', 'fr'] as const
export type Lang = (typeof LANGS)[number]
export const LANG_NAMES: Record<Lang, string> = { ko: '한국어', en: 'English', ja: '日本語', 'zh-Hans': '简体中文', 'zh-Hant': '繁體中文', es: 'Español', fr: 'Français' } // i18n-ok
export const LANG_TAG: Record<Lang, string> = { ko: 'ko-KR', en: 'en-US', ja: 'ja-JP', 'zh-Hans': 'zh-CN', 'zh-Hant': 'zh-TW', es: 'es-ES', fr: 'fr-FR' }
const isLang = (v: unknown): v is Lang => typeof v === 'string' && (LANGS as readonly string[]).includes(v)

type Plural = { other: string; zero?: string; one?: string; two?: string; few?: string; many?: string }
type Tree = { [k: string]: string | Plural | Tree }
type Leaves<T, P extends string = ''> = {
  [K in keyof T & string]: T[K] extends string ? `${P}${K}` : T[K] extends { other: string } ? `${P}${K}` : Leaves<T[K], `${P}${K}.`>
}[keyof T & string]
export type Key = Leaves<typeof ko>
export type Vars = Record<string, string | number | null | undefined>

const KEY = LANG_KEY
/** 기기 언어에서 고른다: zh-TW·zh-HK·zh-Hant → 번체, 다른 zh → 간체 */
export function deviceLang(list: readonly string[] = navigator.languages ?? [navigator.language]): Lang {
  for (const raw of list) {
    const l = raw.toLowerCase()
    if (l.startsWith('zh')) return /hant|tw|hk|mo/.test(l) ? 'zh-Hant' : 'zh-Hans'
    const base = l.split('-')[0]
    if (isLang(base)) return base
  }
  return 'en'
}

let lang: Lang = 'ko'
let dict: Tree = ko as Tree
export const getLang = () => lang
export const locale = () => LANG_TAG[lang]

const loaders = import.meta.glob<{ default: Tree }>(['./*.json', '!./ko.json'])

/** 사전을 싣고 그 언어로 둔다(문서 lang 속성 포함) */
async function applyLang(l: Lang) {
  const load = l === 'ko' ? undefined : loaders[`./${l}.json`]
  const next = load ? overlay(ko as Tree, (await load()).default) : (ko as Tree)
  lang = l
  dict = next
  document.documentElement.lang = LANG_TAG[lang]
  document.documentElement.dataset.lang = lang
}

export async function initLang() {
  const saved = localStorage.getItem(KEY)
  await applyLang(isLang(saved) ? saved : deviceLang())
}

/** 'auto'는 기기 언어를 따른다 */
export const savedLang = (): Lang | 'auto' => { const v = localStorage.getItem(KEY); return isLang(v) ? v : 'auto' }
export function setLang(l: Lang | 'auto') {
  saveChoice(localStorage, l)
  location.reload()
}

const bus = langBus()
const turn = latestOnly()
/** 언어가 그 자리에서 바뀌면 부른다(짝 화면 두 곳). 끊는 함수를 돌려준다 */
export const onLangChange = bus.on
/** 다시 불러오지 않는 바꾸기(DESIGN 「짝 맺기 전 언어 고르기」, 짝 화면 두 곳에서만): 저장값은 setLang과 같고,
    입력하던 번호·QR 정보는 메모리에 남는다. 모듈 상수로 미리 만든 글은 바뀌지 않으니 다른 화면에서는 setLang을 쓴다 */
export async function switchLang(l: Lang | 'auto') {
  saveChoice(localStorage, l)
  const id = turn.next()
  const want = resolveChoice<Lang>(l, deviceLang())
  const load = want === 'ko' ? undefined : loaders[`./${want}.json`]
  if (load) await load() // 미리 받아 둔다: 늦게 고른 쪽이 먼저 끝나도 뒤집히지 않게
  if (turn.stale(id)) return
  await applyLang(want)
  if (turn.stale(id)) return
  bus.emit()
}

function pick(d: Tree, key: string): string | Plural | undefined {
  let cur: unknown = d
  for (const part of key.split('.')) {
    if (!cur || typeof cur !== 'object') return undefined
    cur = (cur as Tree)[part]
  }
  return typeof cur === 'string' || (cur && typeof cur === 'object' && 'other' in cur) ? (cur as string | Plural) : undefined
}

const rulesCache = new Map<Lang, Intl.PluralRules>()
const rules = () => {
  let r = rulesCache.get(lang)
  if (!r) { r = new Intl.PluralRules(LANG_TAG[lang]); rulesCache.set(lang, r) }
  return r
}

/** 사전에서 문구를 찾아 끼운다. 없으면 키를 그대로(빠진 곳이 화면에서 보이게) */
export function t(key: Key, vars?: Vars): string {
  let v = pick(dict, key)
  if (v === undefined) return key
  if (typeof v !== 'string') {
    const n = Number(vars?.n)
    const cat = Number.isFinite(n) ? (n === 0 && v.zero !== undefined ? 'zero' : rules().select(n)) : 'other'
    v = (v as Plural)[cat as keyof Plural] ?? v.other
  }
  return vars ? v.replace(/\{(\w+)\}/g, (m, k: string) => (k in vars ? String(vars[k] ?? '') : m)) : v
}

function overlay(base: Tree, over: Tree | undefined): Tree {
  if (!over) return base
  const out: Tree = { ...base }
  for (const [k, v] of Object.entries(over)) {
    const b = base[k]
    out[k] = v && typeof v === 'object' && !('other' in v) && b && typeof b === 'object' && !('other' in b) ? overlay(b as Tree, v as Tree) : v
  }
  return out
}
