// 세션 터미널에 파일을 붙이거나 끌어다 놓기(W41 ③ → W42 「파일을 끌어왔을 때 경로로 첨부」).
// 터미널에서 Ctrl+V를 누르면 Claude Code가 Mac 클립보드를 직접 읽는데, Finder에서 복사한 파일은 그림이 파일 아이콘이다.
// 웹이 받을 수 있는 ⌘V(붙여넣기 사건)와 끌어 놓기에서는 진짜 파일(files)을 /api/uploads(서버 S31)로 올리고,
// 돌아온 Mac 경로를 작은따옴표로 감싸 공백으로 이어 입력 줄에 넣는다(Enter는 치지 않는다).
// - 여러 파일을 한꺼번에: 경로를 공백으로 이은 한 줄. 종류 제한 없음(한 파일 15MB, 한 묶음 200개·100MB)
// - 폴더를 놓으면: 안의 파일을 끌어 놓을 때마다 새로 만든 묶음(group) 하나에 rel=「폴더이름/…」로 올리고,
//   입력 줄에는 놓은 폴더마다 「groupPath/폴더이름」 하나만 넣는다. 같이 놓은 낱개 파일은 묶음 없이 각자 경로
// - files를 먼저 확인하고, 파일이 없을 때만 클립보드의 이미지 항목을 확인한다
// - 클립보드 스크린샷(⌘⇧⌃4)은 브라우저가 이름 없는 image.png로 준다. 단독 이미지이면 첨부한다.

export interface FileLike { name: string; type: string; size?: number }

/** 서버 S31 묶음 한도(server/uploads.go와 같은 값) */
export const GROUP_MAX_FILES = 200
export const GROUP_MAX_BYTES = 100 << 20

/** 클립보드 스크린샷처럼 이름이 없는 그림(브라우저가 붙이는 이름) */
const clipName = (n: string) => n === '' || n === 'image.png' || n === 'image.tiff'

/** 이름 있는 파일과 함께 온 아이콘은 무시하고, 스크린샷 단독 붙여넣기는 한 번만 받는다. */
export function pickFiles<T extends FileLike>(files: T[], kind: 'paste' | 'drop'): T[] {
  if (kind === 'drop') return files
  const named = files.filter(f => !clipName(f.name))
  if (named.length) return named
  const shot = files.find(f => f.type === 'image/png') ?? files.find(f => f.type.startsWith('image/'))
  return shot ? [shot] : []
}

/** 묶음 한도를 넘나(올리기 전에 멈춘다) */
export const overGroupLimit = (sizes: number[]) => sizes.length > GROUP_MAX_FILES || sizes.reduce((a, b) => a + b, 0) > GROUP_MAX_BYTES

/** 끌어 놓을 때마다 새 묶음 id(서버 규칙 ^[A-Za-z0-9-]{1,40}$). 다시 쓰면 같은 달 폴더에 옛 파일과 섞인다 */
export function newGroup(): string {
  const id = typeof crypto !== 'undefined' && 'randomUUID' in crypto ? crypto.randomUUID() : `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`
  return id.replace(/[^A-Za-z0-9-]/g, '').slice(0, 40)
}

/** 셸에 그대로 넣을 수 있게 작은따옴표로 감싼다(안의 '는 '\''). ~/는 따옴표 밖에 둬야 셸이 집 폴더로 푼다 */
export function quotePath(p: string): string {
  const q = (s: string) => `'${s.replace(/'/g, `'\\''`)}'`
  if (p === '~') return '~'
  if (p.startsWith('~/')) return '~/' + q(p.slice(2))
  return q(p)
}

/** 여러 경로를 공백으로 이은 한 줄. 이어서 칠 수 있게 끝에 공백 하나 */
export const pathLine = (paths: string[]) => paths.filter(Boolean).map(quotePath).join(' ') + (paths.some(Boolean) ? ' ' : '')

/** 놓은 폴더 하나가 묶음 안에서 놓인 자리: groupPath/폴더이름 */
export const folderPath = (groupPath: string, top: string) => `${groupPath.replace(/\/+$/, '')}/${top}`

// ── 브라우저에서 놓은 것 모으기 ──

export interface Dropped { loose: File[]; folders: { name: string; files: { file: File; rel: string }[] }[] }

/** 끌어 놓은 것을 낱개 파일과 폴더(안의 파일 전부, rel 붙임)로 나눈다. entry는 사건이 끝나기 전에 꺼내야 해서 먼저 모은다 */
export async function collectDrop(dt: DataTransfer): Promise<Dropped> {
  const items = Array.from(dt.items ?? []).filter((i) => i.kind === 'file')
  const entries = items.map((i) => (typeof i.webkitGetAsEntry === 'function' ? i.webkitGetAsEntry() : null))
  if (!entries.some((e) => e?.isDirectory)) return { loose: Array.from(dt.files), folders: [] }
  const files = Array.from(dt.files)
  const out: Dropped = { loose: [], folders: [] }
  for (let i = 0; i < entries.length; i++) {
    const e = entries[i]
    if (e?.isDirectory) out.folders.push({ name: e.name, files: await walk(e as FileSystemDirectoryEntry, e.name) })
    else {
      const f = files[i] ?? (e?.isFile ? await fileOf(e as FileSystemFileEntry) : undefined)
      if (f) out.loose.push(f)
    }
  }
  return out
}

const fileOf = (e: FileSystemFileEntry) => new Promise<File>((ok, no) => e.file(ok, no))

async function walk(dir: FileSystemDirectoryEntry, base: string): Promise<{ file: File; rel: string }[]> {
  const reader = dir.createReader()
  const all: FileSystemEntry[] = []
  // readEntries는 한 번에 일부(크롬 100개)만 준다. 빈 배열이 올 때까지
  for (;;) {
    const batch = await new Promise<FileSystemEntry[]>((ok, no) => reader.readEntries(ok, no))
    if (batch.length === 0) break
    all.push(...batch)
    if (all.length > GROUP_MAX_FILES * 2) break // 한도를 한참 넘으면 더 읽지 않는다(어차피 멈춘다)
  }
  const out: { file: File; rel: string }[] = []
  for (const e of all) {
    if (e.name.startsWith('.')) continue // .git·.DS_Store 같은 숨은 것은 빼고(서버도 .으로 시작하는 조각을 받지 않는다)
    const rel = `${base}/${e.name}`
    if (e.isDirectory) out.push(...await walk(e as FileSystemDirectoryEntry, rel))
    else if (e.isFile) out.push({ file: await fileOf(e as FileSystemFileEntry), rel })
  }
  return out
}

/** n개씩 동시에 돌린다(파일 200개를 한꺼번에 올리지 않게) */
export async function pool<T, R>(xs: T[], n: number, fn: (x: T) => Promise<R>): Promise<R[]> {
  const out: R[] = new Array(xs.length)
  let next = 0
  await Promise.all(Array.from({ length: Math.min(n, xs.length) }, async () => {
    while (next < xs.length) { const i = next++; out[i] = await fn(xs[i]) }
  }))
  return out
}
