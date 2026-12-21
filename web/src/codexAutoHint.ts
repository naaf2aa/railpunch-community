// Codex 「파일 수정은 자동 허용」 안내(1.2.0, DESIGN 같은 이름 칸, 서버 --approve-for-me). 순수 판정(scripts/codexAutoHint.test.ts)
// 새 요청에서 에이전트 Codex + 권한 자동 허용일 때만. Claude·셸·「알아서」·원격지·있는 세션에 보내기에서는 없다. 휴대폰 웹도 같다
export const codexAutoHint = (o: { agent: string; permission: string; remote: boolean; pickMode: boolean }) =>
  o.agent === 'codex' && o.permission === 'auto-edit' && !o.remote && !o.pickMode
