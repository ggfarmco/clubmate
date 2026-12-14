import { spawnSync } from 'node:child_process';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { join, dirname } from 'node:path';

import { fitter, frame, zooms } from './frame.mjs';

const [boardsDir, assetsDir, configPath, outPath] = process.argv.slice(2);
const here = dirname(new URL(import.meta.url).pathname);
const work = join(process.env.TMPDIR || '/tmp', 'boards-page');
mkdirSync(work, { recursive: true });
const config = JSON.parse(readFileSync(configPath, 'utf8'));
const chrome = '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';
const shim = readFileSync(join(here, 'shim.js'), 'utf8');
const voidEnds = /<\/(?:area|base|br|col|embed|hr|img|input|link|meta|source|track|wbr)>/gi;

const rendered = config.boards.map((b) => {
  const src = readFileSync(join(boardsDir, b.file), 'utf8');
  const page = `<!doctype html><html><head><meta charset="utf-8"><style id="styles"></style></head><body><div id="board"></div><script>window.BOARD_SRC=${JSON.stringify(src).replace(/</g, "\\u003c")};</script><script>${shim}</script></body></html>`;
  const pagePath = join(work, b.file.replace('.dc.html', '.page.html'));
  writeFileSync(pagePath, page);
  const run = spawnSync(chrome, ['--headless=new', '--disable-gpu', '--user-data-dir=' + join(work, 'chrome'), '--virtual-time-budget=2000', '--dump-dom', 'file://' + pagePath], { maxBuffer: 64 << 20 });
  const dom = run.stdout.toString();
  const board = /<div id="board">([\s\S]*?)<\/div><script>/.exec(dom)?.[1]?.replace(voidEnds, '');
  if (!board) throw new Error(`Chrome rendered no board for ${b.file} (exit ${run.status}):\n${run.stderr}`);
  const styles = /<style id="styles">([\s\S]*?)<\/style>/.exec(dom)[1];
  return { ...b, styles, board };
});

const font = (f) => readFileSync(join(assetsDir, f)).toString('base64');
const fonts = readFileSync(join(assetsDir, 'fonts.css'), 'utf8').replace(/url\('assets\/([^']+)'\)/g, (_, f) => `url(data:font/woff2;base64,${font(f)})`);
const css = [join(assetsDir, 'cm.css'), join(assetsDir, 'c.css'), ...(config.css || []).map((f) => join(boardsDir, f))].map((f) => readFileSync(f, 'utf8')).join('\n');
const esc = (s) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;');

const zoomed = [css, ...rendered.flatMap((b) => [b.styles, b.board])].flatMap(zooms);
if (zoomed.length) {
  console.error('CSS zoom renders text wrong in iOS and iPadOS WebKit; use transform: scale() inside a box of fixed size:\n' + zoomed.join('\n'));
  process.exit(1);
}

const cards = rendered.map((b) => `<section class="bp-card"><h2>${esc(b.title)}</h2><p class="cap">${esc(b.caption)}</p>${frame(b.board, b.w, config.fit)}</section>`).join('\n');

const html = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>${esc(config.title)}</title>
<style>${fonts}</style>
<style>${css}</style>
<style>${rendered.map((b) => b.styles).join('\n')}</style>
<style>
:root{--pg:#f4f4f2;--pgfg:#1b1d1c;--pgmut:#5d625f;--pgbd:#d9dbd8}
@media (prefers-color-scheme: dark){:root{--pg:#141515;--pgfg:#e7e9e6;--pgmut:#9aa09c;--pgbd:#2c2f2e}}
body.page{margin:0;background:var(--pg);color:var(--pgfg);font-family:'IBM Plex Sans',system-ui,sans-serif}
.page header.top{max-width:${config.fit + 48}px;margin:0 auto;padding:32px 24px 8px}
.page header.top h1{font-size:28px;margin:0 0 8px}
.page header.top p{color:var(--pgmut);margin:0 0 6px;line-height:1.5;max-width:900px}
.page .bp-card{max-width:${config.fit + 48}px;margin:24px auto;padding:0 24px}
.page .bp-card h2{font-size:18px;margin:0 0 4px}
.page .bp-card p.cap{color:var(--pgmut);margin:0 0 12px;font-size:14px}
.page .frame{overflow:hidden;border:1px solid var(--pgbd);border-radius:12px;max-width:100%}
</style></head>
<body class="page">
<header class="top"><h1>${esc(config.title)}</h1>${config.intro.map((p) => `<p>${esc(p)}</p>`).join('')}</header>
${cards}
${fitter}
</body></html>`;
writeFileSync(outPath, html);
console.log(outPath, html.length);
