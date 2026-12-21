// 산출물(W69, 서버 S47 outputs.go, 설계 문서): 아티팩트·PR·배포 주소·결과 파일.
// 서버가 outputs를 주면 그것만 쓰고, 옛 서버(outputs 없음)면 artifacts를 아티팩트 산출물로 대신한다.
// 화면 글자: 아티팩트는 끝 8자, PR은 「저장소 #번호」, 배포는 호스트, 파일은 이름(+폴더 흐리게)

export type OutputKind = 'artifact' | 'pr' | 'deploy' | 'file'
export interface Output { kind: OutputKind; url?: string; path?: string; title?: string; at?: string }
export const KIND_ORDER: readonly OutputKind[] = ['artifact', 'pr', 'deploy', 'file']

const okURL = (u?: string) => { try { const p = new URL(u ?? ''); return p.protocol === 'https:' || p.protocol === 'http:' } catch { return false } }
// 파일은 세션 폴더 안 상대 경로만(서버도 폴더 안만 주지만 한 번 더): 앞 /, .., 빈 조각이 있으면 버린다
const okPath = (p?: string) => !!p && !p.startsWith('/') && !p.includes('\\') && p.split('/').every((x) => x !== '' && x !== '..' && x !== '.')

export function outputsOf(t: { outputs?: Output[]; artifacts?: string[] }): Output[] {
  const src: Output[] = t.outputs?.length ? t.outputs : (t.artifacts ?? []).map((url) => ({ kind: 'artifact' as const, url }))
  return src.filter((o) => KIND_ORDER.includes(o.kind) && (o.kind === 'file' ? okPath(o.path) : okURL(o.url)))
}

/** PR 주소 → 「저장소 #번호」(GitHub pull/N, GitLab -/merge_requests/N, Bitbucket pull-requests/N) */
export function prLabel(url: string): string | null {
  try {
    const parts = new URL(url).pathname.split('/').filter(Boolean)
    const at = parts.findIndex((x) => x === 'pull' || x === 'merge_requests' || x === 'pull-requests')
    if (at < 1) return null
    const n = parts[at + 1]
    if (!n || !/^\d+$/.test(n)) return null
    const repo = parts[at - 1] === '-' ? parts[at - 2] : parts[at - 1]
    return repo ? `${repo} #${n}` : null
  } catch { return null }
}

/** 화면 글자. title이 있으면 주 글자 = title, sub = 원래 글자(끝 8자·「저장소 #번호」·호스트·경로) — 12/7 사용자 요청 */
/** keyed: 제목이 있을 때 sub는 그 항목을 알아보는 열쇠라 먼저 줄어들지 않는다(D 판정). PR은 「#42」만(저장소는 툴팁) */
export function outputLabel(o: Output): { label: string; sub?: string; keyed?: boolean } {
  const base = baseLabel(o)
  const title = o.title?.trim()
  if (!title) return base
  const pr = o.kind === 'pr' ? base.label.match(/#\d+$/)?.[0] : undefined
  return { label: title, sub: o.kind === 'file' ? o.path : pr ?? base.label, keyed: true }
}

function baseLabel(o: Output): { label: string; sub?: string } {
  switch (o.kind) {
    case 'artifact': {
      const id = (o.url ?? '').split(/[/?#]/).filter(Boolean).pop() ?? ''
      return { label: id.slice(0, 8) }
    }
    case 'pr': return { label: prLabel(o.url ?? '') ?? hostOf(o.url) }
    case 'deploy': return { label: hostOf(o.url) }
    case 'file': {
      const segs = (o.path ?? '').split('/')
      const name = segs.pop() ?? ''
      return { label: name, sub: segs.length ? segs.join('/') : undefined }
    }
  }
}
const hostOf = (u?: string) => { try { return new URL(u ?? '').host } catch { return u ?? '' } }

/** 종류 순서(아티팩트·PR·배포·파일)로 묶고, 묶음 안은 최근 것부터(at가 없으면 받은 순서) */
export function groupOutputs(list: Output[]): { kind: OutputKind; items: Output[] }[] {
  return KIND_ORDER.map((kind) => ({
    kind,
    items: list.map((o, i) => ({ o, i })).filter((x) => x.o.kind === kind)
      .sort((a, b) => (Date.parse(b.o.at ?? '') || 0) - (Date.parse(a.o.at ?? '') || 0) || a.i - b.i).map((x) => x.o),
  })).filter((g) => g.items.length > 0)
}

// 파일 산출물 열기(W80, 사용자 12/7): 코드·텍스트면 「코드 보기 / 기본 앱(HTML이면 브라우저)으로 열기」,
// 그 밖(pdf·이미지·기타)이면 「파일 열기 / Finder에서 보기」를 묻는다
const CODE_EXT = new Set(['html', 'htm', 'js', 'mjs', 'cjs', 'ts', 'tsx', 'jsx', 'css', 'scss', 'md', 'mdx', 'json', 'txt', 'py', 'go', 'swift', 'sh', 'zsh', 'bash', 'rb', 'rs', 'java', 'kt', 'c', 'h', 'cpp', 'hpp', 'yml', 'yaml', 'toml', 'xml', 'svg', 'sql', 'csv', 'log', 'vue', 'svelte'])
export type FileKind = 'html' | 'code' | 'other'
export function fileKind(path: string): FileKind {
  const name = path.split('/').pop() ?? ''
  const ext = name.includes('.') ? name.split('.').pop()!.toLowerCase() : ''
  if (ext === 'html' || ext === 'htm') return 'html'
  return CODE_EXT.has(ext) ? 'code' : 'other'
}
