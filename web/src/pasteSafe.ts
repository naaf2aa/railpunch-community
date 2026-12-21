// 붙여넣기 정리(1.2.0, 1.1.x로도 옮김): 터미널에 붙여넣는 글에서 제어 문자를 지운다.
// xterm의 term.paste는 줄바꿈만 \r로 바꾸고 `\x1b[200~…\x1b[201~`로 감싸기만 한다. 글 안에 `\x1b[201~`가 있으면
// 감싸기가 거기서 끝나고 뒤 글이 친 글처럼 들어가 Enter와 함께 명령으로 실행될 수 있다. 그래서 감싸기 전에 지운다.
// 지움: ESC(\x1b)·DEL(\x7f)·C1(\x80–\x9f)·C0 중 탭·줄바꿈(\t \n \r) 말고 모두. 브라우저 API를 쓰지 않아 node 시험이 그대로 읽는다.
// eslint-disable-next-line no-control-regex
const BAD = /[\x00-\x08\x0b\x0c\x0e-\x1f\x7f-\x9f]/g

export const sanitizePaste = (text: string): string => text.replace(BAD, '')
