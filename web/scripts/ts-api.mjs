/* 개발 도구(i18n-check·codemod)가 쓰는 TypeScript 5 JS API를 찾아 싣는다.
   web/의 typescript는 7(네이티브)이라 createSourceFile 같은 JS API가 없다. 그래서 도구용 5.x를 scripts/에 따로 둔다(scripts/package.json).
   찾는 순서:
   1) scripts/node_modules (보통의 작업 폴더)
   2) web/node_modules가 심볼릭 링크면 그 실제 위치 옆의 scripts/node_modules
      (커밋 상태만 꺼내고 node_modules를 링크로 붙인 폴더에서도 돌게)
   찾지 못하면 무엇을 깔아야 하는지 알려 주고 끝낸다. */
import { createRequire } from "node:module";
import { existsSync, realpathSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const HERE = dirname(fileURLToPath(import.meta.url));
const WEB = dirname(HERE);

function candidates() {
  const out = [join(HERE, "package.json")];
  const nm = join(WEB, "node_modules");
  if (existsSync(nm)) {
    const real = realpathSync(nm);
    if (real !== nm) out.push(join(dirname(real), "scripts", "package.json"));
  }
  return out;
}

function load() {
  for (const base of candidates()) {
    try {
      const ts = createRequire(base)("typescript");
      if (ts?.ScriptTarget && typeof ts.createSourceFile === "function") return ts;
    } catch { /* 다음 후보 */ }
  }
  console.error("TypeScript 5 JS API를 찾지 못했습니다. 먼저 `cd web/scripts && npm ci`를 실행하세요."); // i18n-ok
  process.exit(2);
}

const ts = load();
export default ts;
