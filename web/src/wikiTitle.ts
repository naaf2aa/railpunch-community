// 위키 제목 표시(W81): 서버가 만드는 「오브젝트/」 폴더는 이름이 한국어로 고정이라, 화면에 보일 때만 그 언어로 바꾼다.
// 저장 이름·서버 경로·비교에는 원래 이름(OBJ_DIR)을 그대로 쓴다.
import { t as tr } from './i18n/core'

export const OBJ_DIR = '오브젝트' // i18n-ok 서버(wiki_objects.go)가 만드는 폴더 이름

/** 폴더 한 칸 이름: 맨 위 「오브젝트」만 바꾼다 */
export const dirLabel = (path: string, name = path) => (path === OBJ_DIR ? tr('shelf.objectsFolder') : name)

/** 노트 제목 전체("오브젝트/Railpunch" → "Objects/Railpunch") */
export const titleLabel = (title: string) => (title.startsWith(OBJ_DIR + '/') ? tr('shelf.objectsFolder') + title.slice(OBJ_DIR.length) : title)
