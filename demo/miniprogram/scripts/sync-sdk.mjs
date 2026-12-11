// 将 sdks/ts-core 与 sdks/miniprogram 适配器编译为小程序可用的 CommonJS vendor 目录。
// 小程序开发者工具的 TS 编译不覆盖工程目录外引用，因此跑通 Demo 前需先执行本脚本：
//   node scripts/sync-sdk.mjs   （或 pnpm sync:sdk）
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import ts from 'typescript';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const sdksDir = path.resolve(root, '../../sdks');
const outDir = path.join(root, 'vendor');

function collectTs(dir) {
  const out = [];
  for (const name of fs.readdirSync(dir)) {
    const p = path.join(dir, name);
    const stat = fs.statSync(p);
    if (stat.isDirectory()) out.push(...collectTs(p));
    else if (name.endsWith('.ts')) out.push(p);
  }
  return out;
}

const inputs = [
  ...collectTs(path.join(sdksDir, 'ts-core/src')),
  path.join(sdksDir, 'miniprogram/src/adapter.ts'),
];

fs.rmSync(outDir, { recursive: true, force: true });

for (const file of inputs) {
  // 保持相对 sdks/ 的目录结构，保证 adapter 中 ../../ts-core/src/index 相对引用仍然成立
  const rel = path.relative(sdksDir, file);
  const target = path.join(outDir, rel.replace(/\.ts$/, '.js'));
  const source = fs.readFileSync(file, 'utf8');
  const result = ts.transpileModule(source, {
    compilerOptions: {
      target: ts.ScriptTarget.ES2017,
      module: ts.ModuleKind.CommonJS,
      esModuleInterop: true,
    },
    fileName: file,
  });
  fs.mkdirSync(path.dirname(target), { recursive: true });
  fs.writeFileSync(target, result.outputText);
}

// 统一入口：聚合 ts-core 与小程序适配器导出，页面只需 require('vendor/im-sdk')
const entry = [
  '// 本文件由 scripts/sync-sdk.mjs 自动生成，请勿手改',
  "Object.assign(exports, require('./ts-core/src/index.js'));",
  "Object.assign(exports, require('./miniprogram/src/adapter.js'));",
  '',
].join('\n');
fs.writeFileSync(path.join(outDir, 'im-sdk.js'), entry);

console.log(`sync-sdk: compiled ${inputs.length} files -> vendor/`);
