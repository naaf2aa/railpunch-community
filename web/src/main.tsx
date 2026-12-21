import { initLang } from './i18n/core'
import { installImeSafe } from './imeSafe'

// 한글 조합 중 단추 누르기를 문서 전체에서 안전하게(Q4, imeSafe.ts)
installImeSafe()

// 사전을 먼저 싣고 앱을 연다(모듈 상수의 t()도 고른 언어로 나오게)
void initLang().then(() => import('./boot'))
