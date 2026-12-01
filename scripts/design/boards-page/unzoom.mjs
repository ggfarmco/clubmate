import { readFileSync, writeFileSync } from 'node:fs';

import { fitter, frame, zooms } from './frame.mjs';

const wrapper = /<div class="frame" style="width:(\d+)px"><div style="zoom:([0-9.]+);width:(\d+)px">/g;
let left = 0;

for (const path of process.argv.slice(2)) {
  const old = readFileSync(path, 'utf8');
  let html = old.replace(wrapper, (m, fw, z, w, at, all) => {
    const board = all.slice(at + m.length, at + m.length + 4096);
    return frame(board, +w, Math.min(+w, +fw)).slice(0, -(board.length + '</div></div>'.length));
  });
  if (html !== old && !html.includes('id="bp-fit"')) html = html.replace(/<\/body>/, `${fitter}\n</body>`);
  if (html !== old) writeFileSync(path, html);
  const rest = zooms(html);
  if (rest.length) {
    left++;
    console.error(`${path}: CSS zoom left in the boards, rewrite it by hand:\n  ${rest.join('\n  ')}`);
  }
}
process.exit(left ? 1 : 0);
