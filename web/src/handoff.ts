// 넘겨받은 세션 이름(W86, 서버 S52). 서버는 meta.text에 「넘겨받음: 요청」(한국어 원래 글자)과 handoffFrom·handoffReq를 둔다.
// 사람이 이름을 바꾸지 않았으면(원래 글자 그대로) 화면 언어로 그리고, 서버로 돌려보낼 때는 원래 글자로 되돌린다.
export const HANDOFF_RAW = '넘겨받음: ' // i18n-ok 서버가 meta.text에 쓰는 원래 글자(비교용, 화면에 직접 내지 않음)

type H = { text?: string; handoffFrom?: string; handoffReq?: string }

/** 화면에 그릴 이름. 원래 글자 그대로가 아니면(이름 바꿈·옛 세션) undefined */
export const handoffShown = (m: H, name: (req: string) => string) =>
  m.handoffFrom && m.handoffReq && m.text === HANDOFF_RAW + m.handoffReq ? name(m.handoffReq) : undefined

/** 서버로 돌려보낼 meta.text. 화면 언어로 그린 이름이면 원래 글자로 */
export const handoffRawText = (t: H, name: (req: string) => string) =>
  t.handoffFrom && t.handoffReq && t.text === name(t.handoffReq) ? HANDOFF_RAW + t.handoffReq : t.text
