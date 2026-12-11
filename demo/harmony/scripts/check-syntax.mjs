// ArkTS 源码语法冒烟检查：
// 1. 非组件文件（SDK / IMStore / EntryAbility）：用 TypeScript 解析器做完整语法解析；
// 2. 组件文件（含 struct 的页面）：ArkUI「组件(){ 内容 }.链式修饰()」语法非标准 TS，
//    退化为词法级括号/引号配对检查。
// 用法：node scripts/check-syntax.mjs（typescript 依赖复用 sdks/ts-core/node_modules）
import { createRequire } from 'node:module';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(fileURLToPath(import.meta.url), '..', '..', '..', '..');
const require = createRequire(join(root, 'sdks', 'ts-core', 'package.json'));
const ts = require('typescript');

const targets = [
  join(root, 'sdks', 'harmony'),
  join(root, 'demo', 'harmony'),
];

function collect(dir, out = []) {
  for (const name of readdirSync(dir)) {
    if (name === 'node_modules' || name === 'oh_modules' || name === 'build' || name === '.hvigor') continue;
    const p = join(dir, name);
    if (statSync(p).isDirectory()) collect(p, out);
    else if (name.endsWith('.ets') || name.endsWith('.ts')) out.push(p);
  }
  return out;
}

// 词法级配对检查：忽略行注释/块注释/字符串/模板字符串后校验 () {} [] 配对。
function checkBalance(file, code) {
  const stack = [];
  const pairs = { ')': '(', ']': '[', '}': '{' };
  let i = 0;
  let line = 1;
  while (i < code.length) {
    const ch = code[i];
    if (ch === '\n') { line++; i++; continue; }
    if (ch === '/' && code[i + 1] === '/') {
      while (i < code.length && code[i] !== '\n') i++;
      continue;
    }
    if (ch === '/' && code[i + 1] === '*') {
      i += 2;
      while (i < code.length && !(code[i] === '*' && code[i + 1] === '/')) {
        if (code[i] === '\n') line++;
        i++;
      }
      i += 2;
      continue;
    }
    if (ch === "'" || ch === '"' || ch === '`') {
      const quote = ch;
      i++;
      while (i < code.length && code[i] !== quote) {
        if (code[i] === '\\') i++;
        else if (code[i] === '\n') line++;
        i++;
      }
      i++;
      continue;
    }
    if (ch === '(' || ch === '[' || ch === '{') {
      stack.push({ ch, line });
    } else if (ch === ')' || ch === ']' || ch === '}') {
      const top = stack.pop();
      if (!top || top.ch !== pairs[ch]) {
        return `${file}:${line} 括号不配对：遇到 '${ch}'`;
      }
    }
    i++;
  }
  if (stack.length > 0) {
    const top = stack[stack.length - 1];
    return `${file}:${top.line} 括号未闭合：'${top.ch}'`;
  }
  return null;
}

let files = 0;
let errors = 0;
for (const dir of targets) {
  for (const file of collect(dir)) {
    files++;
    const raw = readFileSync(file, 'utf8');
    const rel = relative(root, file);
    if (/\bstruct\s+/.test(raw)) {
      const err = checkBalance(rel, raw);
      if (err) {
        errors++;
        console.error(`✗ ${err}`);
      }
      continue;
    }
    const sf = ts.createSourceFile(file, raw, ts.ScriptTarget.ES2022, true, ts.ScriptKind.TS);
    for (const d of sf.parseDiagnostics ?? []) {
      errors++;
      const pos = sf.getLineAndCharacterOfPosition(d.start);
      console.error(`✗ ${rel}:${pos.line + 1}:${pos.character + 1} ${ts.flattenDiagnosticMessageText(d.messageText, ' ')}`);
    }
  }
}
console.log(`parsed ${files} files, syntax errors: ${errors}`);
process.exit(errors > 0 ? 1 : 0);
