// 세션 가리키기(1.4.1, DESIGN 「### 세션 가리키기」): 터미널 글 속 세션 번호(「검토 세션에서 이어가세요」, 「[검토 → 메시지]」)를 찾는다.
//  - 이 Mac의 번호 꼴: 머리글자(글자 1~3자 또는 숫자 한 자)-번호와 대문자·숫자 네 자리 코드 또는 기존 두 자리 번호와 「-글자+숫자」 반복(검토, 검토, D-02-r610, 기-18)
//  - 앞뒤는 영문·숫자·「-」만 막는다: 한글·가나·한자는 바로 붙어도 잡는다(「D-01에게」「D-01에서」「セッションD-01に」「会话D-01」, 개발총괄 12/13)
//  - 가장 긴 꼴을 잡는다(검토을 검토으로 끊지 않음)
//  - 앞에 「·」가 붙은 꼴(M2·S-17, 다른 Mac 세션)은 1차에 잡지 않는다
//  - 실제 있는 번호인지·자기 번호인지는 부르는 쪽이 거른다
// 이 파일은 node 시험이 바로 읽는다(확장자 없는 import를 두지 않는다)

export interface SessionRef { id: string; start: number; end: number }

const RE = /(?<![A-Za-z\p{N}\-·])(?:(?:\p{L}{1,3}|\p{N})-\d+-[A-Z0-9]{4}|\p{L}{1,3}-\d{2}(?:-\p{L}+\d+)*)(?![A-Za-z\p{N}-])/gu
const BLOCK = /[A-Za-z\p{N}\-·]/u

/** 꼴에 맞는 자리(머리글자는 가장 길게). 한글·가나·한자가 앞에 붙으면 머리글자에 섞여 들어올 수 있다(「会话검토」 → 「会话검토」) */
export function findSessionRefs(text: string): SessionRef[] {
  const out: SessionRef[] = []
  for (const m of text.matchAll(RE)) out.push({ id: m[0], start: m.index, end: m.index + m[0].length })
  return out
}

/** 링크로 만들 번호: 자리마다 머리글자를 앞에서 한 글자씩 줄여 가며(줄인 앞 글자가 영문·숫자·「-」·「·」가 아닐 때만) 목록에 있는 첫 번호.
 *  has는 「목록(보관 포함)에 있고 자기 번호가 아님」 */
export function linkableRefs(text: string, has: (id: string) => boolean): SessionRef[] {
  const out: SessionRef[] = []
  for (const r of findSessionRefs(text)) {
    const head = r.id.indexOf('-')
    for (let cut = 0; cut < head; cut++) {
      if (cut > 0 && BLOCK.test(r.id[cut - 1])) break
      const id = r.id.slice(cut)
      if (has(id)) { out.push({ id, start: r.start + cut, end: r.end }); break }
    }
  }
  return out
}
