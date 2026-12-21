// 문구 속 Mac 이름의 순수 판정(macName.ts가 쓰고, scripts/macName.test.ts가 시험한다)
/** 그 Mac 이름(없으면 here), menu면 16자 넘을 때 15자 + 「…」 */
export const macLabel = (mac: { name: string } | null | undefined, here: string, menu = false) =>
  isHere(mac) ? here : menu && mac!.name.length > 16 ? `${mac!.name.slice(0, 15)}…` : mac!.name
/** 이 Mac(또는 이름이 빈 일꾼)이면 here 글을 쓴다 */
export const isHere = (mac: { name: string } | null | undefined) => !mac?.name
/** 'menu.needLive' → 'named.menu_needLive' */
export const namedKey = (key: string) => `named.${key.replace('.', '_')}`
/** here 글(「this Mac」)이 문장 첫머리일 때만 대문자로(사용자가 지은 이름에는 쓰지 않는다) */
export const upFirst = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)
