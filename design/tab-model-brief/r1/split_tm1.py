import re
import sys
from pathlib import Path

src_path, out_dir = Path(sys.argv[1]), Path(sys.argv[2])
s = src_path.read_text()

VOID = {'br', 'img', 'input', 'meta', 'link', 'hr', 'path', 'rect', 'circle', 'line', 'polyline', 'polygon', 'ellipse', 'use'}


def children(s, start, end):
    out, depth, cur = [], 0, None
    for m in re.finditer(r'<(/?)([a-zA-Z0-9-]+)([^>]*?)(/?)>', s[start:end]):
        close, tag, _, selfc = m.groups()
        pos = start + m.start()
        if tag.lower() in VOID or selfc:
            if depth == 0 and not close:
                out.append((pos, start + m.end()))
            continue
        if close:
            depth -= 1
            if depth == 0:
                out.append((cur, start + m.end()))
        else:
            if depth == 0:
                cur = pos
            depth += 1
    return out


root = re.search(r'<div class="doc" style="[^"]*">', s)
root_close = s.rindex('</div>', 0, s.index('</x-dc>'))
top = children(s, root.end(), root_close)
header, row, table_row, window_row = top
cols = children(s, s.index('>', row[0]) + 1, s.rindex('</div>', row[0], row[1]))

for i, name in enumerate('ABC'):
    col = s[cols[i][0]:cols[i][1]]
    parts = [s[header[0]:header[1]], f'<div style="display: flex; gap: 40px; align-items: flex-start">{col}</div>']
    width = 1100
    if name == 'B':
        win = s[window_row[0]:window_row[1]].replace('display: flex; gap: 40px', 'display: flex; flex-direction: column; gap: 40px', 1)
        parts.append(win)
        width = 1416
    tag = re.sub(r'width: \d+px; height: \d+px;', f'width: {width}px;', root.group(0), count=1)
    body = s[:root.start()] + tag + '\n'.join(parts) + s[root_close:]
    body = re.sub(r'"\$preview":\{"width":\d+,"height":\d+\}', f'"$preview":{{"width":{width},"height":2000}}', body)
    (out_dir / f'TM1-1{name}-Tab-Chip-Pad.dc.html').write_text(body)
    print(name, len(body))
