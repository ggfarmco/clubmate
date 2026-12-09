import { spawnSync } from 'node:child_process';
import { existsSync, readdirSync, readFileSync, writeFileSync, mkdirSync, mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { basename, dirname, join, relative, resolve } from 'node:path';

const [folderArg, outArg] = process.argv.slice(2);
if (!folderArg) {
  console.error('usage: node scripts/design/boards-page/render.mjs <folder with .dc.html boards> [out.html]');
  process.exit(2);
}
const here = dirname(new URL(import.meta.url).pathname);
const tree = resolve(here, '../../..');
const folder = resolve(folderArg);
const assets = join(tree, 'design/system/assets');
const out = resolve(outArg || join(tree, 'build/design', relative(join(tree, 'design'), folder).replaceAll('/', '-') + '.html'));

let scratch;
const configFor = () => {
  for (const name of ['index.json', 'boards.json']) {
    if (existsSync(join(folder, name))) return join(folder, name);
  }
  const canvas = existsSync(join(folder, 'canvas.json')) ? JSON.parse(readFileSync(join(folder, 'canvas.json'), 'utf8')).boards || {} : {};
  const width = (src) => {
    const root = /<[a-z][\w-]*\b[^>]*>/i.exec(src.slice(src.indexOf('</helmet>') + 1))?.[0] || '';
    return +(/style="(?:[^"]*;)?\s*width:\s*(\d+)px/.exec(root)?.[1] || 1280);
  };
  const boards = readdirSync(folder).filter((f) => f.endsWith('.dc.html')).sort().map((file) => ({
    file,
    w: canvas[file]?.w || width(readFileSync(join(folder, file), 'utf8')),
    title: canvas[file]?.title || basename(file, '.dc.html'),
    caption: '',
  }));
  if (!boards.length) {
    console.error(`no .dc.html boards in ${folder}`);
    process.exit(1);
  }
  const config = { title: relative(tree, folder), fit: 1400, intro: [], boards };
  scratch = mkdtempSync(join(tmpdir(), 'boards-page-'));
  const path = join(scratch, 'config.json');
  writeFileSync(path, JSON.stringify(config));
  return path;
};

mkdirSync(dirname(out), { recursive: true });
const run = spawnSync('node', [join(here, 'build.mjs'), folder, assets, configFor(), out], { stdio: 'inherit' });
if (scratch) rmSync(scratch, { recursive: true, force: true });
process.exit(run.status ?? 1);
