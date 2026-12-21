#!/usr/bin/env node
/* 박힌 한국어 찾기(npm run i18n:check).
   화면 코드(src 아래 .ts·.tsx)의 문자열·템플릿 문자열·JSX 글자에 한글이 있으면 센다. 주석은 보지 않는다.
   - scripts/i18n-strict.txt에 적힌 파일·폴더는 한글이 하나라도 있으면 실패(옮기기를 마친 곳)
   - 나머지는 파일별 개수만 알려 준다(아직 옮기는 중)
   - 사전(src/i18n/), 바뀐 내용(src/changelog.ts)은 보지 않는다
   - 화면 문구가 아닌 한글(예약어 목록 등)은 그 줄 끝에 // i18n-ok, AI 프롬프트처럼 여러 줄이면 // i18n-ok-begin … // i18n-ok-end 로 감싼다
   옵션: --list 아직 남은 파일 목록, --file <경로> 그 파일에서 찾은 줄 */
import { readFileSync, readdirSync, statSync, existsSync } from "node:fs";
import { join, relative } from "node:path";
import ts from "./ts-api.mjs";

const ROOT = new URL("..", import.meta.url).pathname;
const SRC = join(ROOT, "src");
const SKIP = [/^src\/i18n\//];
const HANGUL = /[ㄱ-ㆎ가-힣]/;

const strictFile = join(ROOT, "scripts/i18n-strict.txt");
const strict = existsSync(strictFile) ? readFileSync(strictFile, "utf8").split("\n").map((l) => l.replace(/#.*/, "").trim()).filter(Boolean) : [];
const isStrict = (rel) => strict.some((s) => rel === s || rel.startsWith(s.endsWith("/") ? s : `${s}/`));

function walk(dir, out = []) {
  for (const n of readdirSync(dir)) {
    const p = join(dir, n);
    if (statSync(p).isDirectory()) walk(p, out);
    else if (/\.(ts|tsx)$/.test(n) && !n.endsWith(".d.ts")) out.push(p);
  }
  return out;
}

function scan(file) {
  const text = readFileSync(file, "utf8");
  const sf = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true, file.endsWith(".tsx") ? ts.ScriptKind.TSX : ts.ScriptKind.TS);
  const hits = [];
  // 줄 끝 // i18n-ok, 또는 // i18n-ok-begin … // i18n-ok-end 구간(AI 프롬프트처럼 모델에게만 보내는 글)
  const okLines = new Set();
  let inBlock = false;
  text.split("\n").forEach((l, i) => {
    if (l.includes("i18n-ok-begin")) inBlock = true;
    if (inBlock || l.includes("i18n-ok")) okLines.add(i + 1);
    if (l.includes("i18n-ok-end")) inBlock = false;
  });
  const visit = (node) => {
    let s = null;
    if (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) s = node.text;
    else if (ts.isTemplateHead(node) || ts.isTemplateMiddle(node) || ts.isTemplateTail(node)) s = node.text;
    else if (ts.isJsxText(node)) s = node.text;
    // import 경로, "use client" 같은 지시문은 한글이 없으니 따로 거르지 않는다
    const line = s ? sf.getLineAndCharacterOfPosition(node.getStart()).line + 1 : 0;
    if (s && HANGUL.test(s) && !okLines.has(line)) hits.push({ line, s: s.trim().slice(0, 60) });
    ts.forEachChild(node, visit);
  };
  visit(sf);
  return hits;
}

const args = process.argv.slice(2);
if (args[0] === "--file") {
  for (const h of scan(join(ROOT, args[1]))) console.log(`${h.line}: ${h.s}`);
  process.exit(0);
}

const files = walk(SRC).map((f) => [relative(ROOT, f), f]).filter(([rel]) => !SKIP.some((r) => r.test(rel)));
let fail = 0, left = 0, total = 0;
const rows = [];
for (const [rel, f] of files) {
  const hits = scan(f);
  if (!hits.length) continue;
  if (isStrict(rel)) {
    fail++;
    console.error(`✗ ${rel}: 옮기기를 마친 곳인데 한국어 문구가 있어요. t()로 바꿔 주세요.`);
    for (const h of hits.slice(0, 5)) console.error(`    ${h.line}: ${h.s}`);
  } else { left++; total += hits.length; rows.push([hits.length, rel]); }
}
if (args.includes("--list")) for (const [n, rel] of rows.sort((a, b) => b[0] - a[0])) console.log(`${String(n).padStart(4)}  ${rel}`);
console.log(`아직 옮길 곳: 파일 ${left}개, 문구 ${total}개${fail ? ` · 실패 ${fail}개` : ""}`);

/* 사전 짝 맞추기: ko에 있는 키가 다른 언어에 없으면 그 자리가 한국어로 나온다 */
const langs = readdirSync(join(SRC, "i18n")).filter((f) => f.endsWith(".json") && f !== "ko.json").map((f) => f.replace(".json", ""));
const leaves = (o, pre = "", out = new Map()) => { for (const [k, v] of Object.entries(o)) { if (typeof v === "string" || (v && typeof v === "object" && "other" in v)) out.set(pre + k, v); else if (v && typeof v === "object") leaves(v, `${pre}${k}.`, out); } return out; };
const vars = (v) => [...new Set(JSON.stringify(v).match(/\{\w+\}/g) ?? [])].sort().join(",");
const ko = leaves(JSON.parse(readFileSync(join(SRC, "i18n/ko.json"), "utf8")));
for (const l of langs) {
  const other = leaves(JSON.parse(readFileSync(join(SRC, "i18n", `${l}.json`), "utf8")));
  const missing = [...ko.keys()].filter((k) => !other.has(k));
  const badVars = [...ko.keys()].filter((k) => other.has(k) && vars(ko.get(k)) !== vars(other.get(k)));
  if (missing.length) { fail++; console.error(`✗ ${l}.json에 없는 키 ${missing.length}개: ${missing.slice(0, 8).join(", ")}${missing.length > 8 ? " …" : ""}`); }
  if (badVars.length) { fail++; console.error(`✗ ${l}.json 끼우는 자리가 ko와 다릅니다: ${badVars.slice(0, 8).join(", ")}`); }
}
/* 영어 따옴표(1.4.1): en 값에는 둥근 따옴표만(Don’t의 ’, 인용 “ ”). 곧은 ' "는 `코드`·이름="값"·URL·아래 예외 안에서만 */
const QUOTE_OK = ["'$'"]; // 명령 예시 글자(quickRequest.dollarWarn)
const quoteFree = (s) => QUOTE_OK.reduce((a, k) => a.split(k).join(""), s.replace(/`[^`]*`|[A-Za-z_][\w-]*="[^"]*"|https?:\/\/\S+/g, ""));
const enStr = (v) => (typeof v === "string" ? [v] : Object.values(v).filter((x) => typeof x === "string"));
const straight = [...leaves(JSON.parse(readFileSync(join(SRC, "i18n/en.json"), "utf8")))].filter(([, v]) => enStr(v).some((s) => /['"]/.test(quoteFree(s)))).map(([k]) => k);
if (straight.length) { fail++; console.error(`✗ en.json에 곧은 따옴표 ${straight.length}곳(’ “ ”로): ${straight.slice(0, 8).join(", ")}${straight.length > 8 ? " …" : ""}`); }
process.exit(fail ? 1 : 0);
