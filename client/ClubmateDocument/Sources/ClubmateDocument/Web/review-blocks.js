// The one order of the blocks of a document, and what changed between two versions of it. The comparison on the page and "read" both use it.
(() => {
  const C = window.clubmate;
  const steps = 2000;

  // The address of a file of this computer, seen from the folder of the document: a landing moves the document and its neighbours together.
  const addressOf = (address, dir) => {
    const local = /^(clubmate-doc:|clubmate-file:)(\/(?!card\/)[^#]*)(.*)$/s.exec(address);
    if (!local || !dir) return address;
    let path = local[2];
    try {
      path = decodeURI(path);
    } catch {}
    const to = path.split('/').filter(Boolean);
    const from = dir.split('/').filter(Boolean);
    let same = 0;
    while (same < from.length && same < to.length && from[same] === to[same]) same++;
    return local[1] + [...from.slice(same).map(() => '..'), ...to.slice(same)].join('/') + local[3];
  };

  // What a person reads in a block, also when it is in no word: a checkbox, an address, a picture. A diagram is its source, drawn or not.
  const contentOf = (node, dir) => {
    if (node.nodeType === Node.TEXT_NODE) return node.data;
    if (node.nodeType !== Node.ELEMENT_NODE || node.matches('.review, .mermaid-error')) return '';
    if (node.matches('.mermaid-diagram')) return `\u0001diagram ${node.dataset.source}\u0001`;
    if (node.matches('pre.mermaid')) return `\u0001diagram ${node.textContent}\u0001`;
    if (node.matches('input')) return `\u0001${node.hasAttribute('checked') ? 'checked' : 'open'}\u0001`;
    if (node.matches('img')) return `\u0001picture ${node.getAttribute('src')}\u0001`;
    const inside = [...node.childNodes].map((child) => contentOf(child, dir)).join('');
    // The link of a card is a span in the source of the page, and the page makes a link of it.
    const address = node.dataset.card != null ? `clubmate-doc:/card/${encodeURIComponent(node.dataset.card)}` : node.matches('a') ? node.getAttribute('href') : null;
    return address == null ? inside : `\u0001link ${addressOf(address, dir)}\u0001${inside}\u0001`;
  };

  // cyrb53: 53 bits are enough to tell the blocks of one document apart.
  const hash = (text) => {
    let a = 0xdeadbeef;
    let b = 0x41c6ce57;
    for (let i = 0; i < text.length; i++) {
      const code = text.charCodeAt(i);
      a = Math.imul(a ^ code, 2654435761);
      b = Math.imul(b ^ code, 1597334677);
    }
    a = Math.imul(a ^ (a >>> 16), 2246822507) ^ Math.imul(b ^ (b >>> 13), 3266489909);
    b = Math.imul(b ^ (b >>> 16), 2246822507) ^ Math.imul(a ^ (a >>> 13), 3266489909);
    return (4294967296 * (2097151 & b) + (a >>> 0)).toString(36);
  };

  const kindOf = (el) => (el.matches('.mermaid-diagram, pre.mermaid') ? 'diagram' : el.localName);
  // `root` is the document on the screen or a version that nobody drew. `dir` is the folder of that version.
  const blocksOf = (root, dir) => [...root.children].filter((el) => !el.matches('.review, .mermaid-error'))
    .map((el) => ({ el, sign: hash(`${kindOf(el)} ${contentOf(el, dir).replace(/\s+/g, ' ').trim()}`) }));

  // The longest row of blocks that both versions have, in order (Myers). Two versions with more than `steps` changes have only their
  // common start and end.
  const walk = (x, y) => {
    const trace = [];
    for (let d = 0; d <= Math.min(x.length + y.length, steps); d++) {
      const last = trace[d - 1];
      const row = new Map();
      trace.push(row);
      for (let k = -d; k <= d; k += 2) {
        let i = 0;
        if (d > 0) i = k === -d || (k !== d && last.get(k - 1) < last.get(k + 1)) ? last.get(k + 1) : last.get(k - 1) + 1;
        while (i < x.length && i - k < y.length && x[i] === y[i - k]) i++;
        row.set(k, i);
        if (i >= x.length && i - k >= y.length) return trace;
      }
    }
    return null;
  };
  const same = (x, y) => {
    const trace = walk(x, y);
    const out = [];
    let i = x.length;
    let j = y.length;
    for (let d = (trace?.length ?? 0) - 1; d >= 0; d--) {
      const k = i - j;
      const last = trace[d - 1];
      const down = d > 0 && (k === -d || (k !== d && last.get(k - 1) < last.get(k + 1)));
      const from = d === 0 ? 0 : down ? last.get(k + 1) : last.get(k - 1);
      const until = d === 0 || down ? from : from + 1;
      while (i > until) out.push([--i, --j]);
      i = from;
      j = d === 0 ? 0 : from - (down ? k + 1 : k - 1);
    }
    return out.reverse();
  };

  // Both are lists of `{ sign }`. The answer has the numbers of the blocks: pairs of equal ones, and those that only one version has.
  const compare = (old, now) => {
    const x = old.map((block) => block.sign);
    const y = now.map((block) => block.sign);
    let start = 0;
    while (start < x.length && start < y.length && x[start] === y[start]) start++;
    let end = 0;
    while (end < x.length - start && end < y.length - start && x.at(-1 - end) === y.at(-1 - end)) end++;
    const middle = same(x.slice(start, x.length - end), y.slice(start, y.length - end));
    const pairs = [
      ...x.slice(0, start).map((_, i) => [i, i]),
      ...middle.map(([i, j]) => [i + start, j + start]),
      ...Array.from({ length: end }, (_, i) => [x.length - end + i, y.length - end + i]),
    ];
    const kept = [new Set(pairs.map(([i]) => i)), new Set(pairs.map(([, j]) => j))];
    return { pairs, removed: [...x.keys()].filter((i) => !kept[0].has(i)), added: [...y.keys()].filter((j) => !kept[1].has(j)) };
  };

  C.reviewBlocks = { blocksOf, compare };
})();
