// Where a passage is in the text on the screen. The core keeps the place as the person saw it, and only this file says where it is now.
// A block is a child of the document: a paragraph, a whole list, a table, a code block or a figure.
(() => {
  const C = window.clubmate;
  const around = 64;
  const maxQuote = 16000;

  // All blocks as one text in which each run of white space is one space. `at` leads from a character back to the text of its block.
  const join = (texts) => {
    let words = '';
    const at = [];
    texts.forEach((text, block) => {
      for (let i = 0; i < text.length; i++) {
        const space = /\s/.test(text[i]);
        if (space && (words === '' || words.endsWith(' '))) continue;
        words += space ? ' ' : text[i];
        at.push([block, i]);
      }
      if (words !== '' && !words.endsWith(' ')) {
        words += ' ';
        at.push([block, text.length]);
      }
    });
    return { texts, words, at };
  };
  const plain = (text) => (text ?? '').replace(/\s+/g, ' ').trim();

  let joined = null;
  const joinedOf = (texts) => (joined?.texts === texts ? joined : (joined = join(texts)));

  const slice = (texts, first, start, last, end) => (first === last
    ? texts[first].slice(start, end)
    : [texts[first].slice(start), ...texts.slice(first + 1, last), texts[last].slice(0, end)].join('\n'));

  // The place of the passage in `texts`, or null when nobody can tell. `same` says that this is the text that the person saw.
  const find = (place, texts, same) => {
    const quote = plain(place.quote);
    if (!quote) return null;
    const { first, last, start, end } = place;
    if (same && texts[first] != null && texts[last] != null) {
      const words = plain(slice(texts, first, start, last, end));
      if (place.cut ? words.startsWith(quote) : words === quote) return { first, last, start, end };
    }
    const all = joinedOf(texts);
    const found = [];
    for (let i = all.words.indexOf(quote); i !== -1; i = all.words.indexOf(quote, i + 1)) found.push(i);
    const before = plain(place.before);
    const after = plain(place.after);
    const near = found.length < 2 ? found : found.filter((i) => (
      all.words.slice(0, i).trimEnd().endsWith(before) && all.words.slice(i + quote.length).trimStart().startsWith(after)
    ));
    if (near.length !== 1) return null;
    const from = all.at[near[0]];
    const to = all.at[near[0] + quote.length - 1];
    return { first: from[0], last: to[0], start: from[1], end: to[1] + 1 };
  };

  const blocks = () => [...C.doc.children].filter((el) => !el.classList.contains('review'));
  const diagramOf = (el) => (el.matches('.mermaid-diagram') ? el : el.querySelector(':scope > .mermaid-diagram'));
  const kindOf = (el) => {
    if (diagramOf(el)) return 'diagram';
    if (el.matches('table') || el.querySelector(':scope > table')) return 'table';
    return el.matches('pre') ? 'code' : 'text';
  };
  const blockOf = (node) => {
    if ((node.nodeType === Node.ELEMENT_NODE ? node : node.parentElement)?.closest('.review')) return null;
    let el = node;
    while (el && el.parentNode !== C.doc) el = el.parentNode;
    return el;
  };

  // A card stands between the items of a list, and its words are not the words of the document.
  const nodesOf = (el) => {
    const walker = document.createTreeWalker(el, NodeFilter.SHOW_TEXT | NodeFilter.SHOW_ELEMENT, (node) => {
      if (node.nodeType === Node.TEXT_NODE) return NodeFilter.FILTER_ACCEPT;
      return node.classList.contains('review') ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_SKIP;
    });
    const nodes = [];
    while (walker.nextNode()) nodes.push(walker.currentNode);
    return nodes;
  };
  // A diagram is its source: the drawing has no order of words.
  const textOf = (el) => diagramOf(el)?.dataset.source ?? nodesOf(el).map((node) => node.data).join('');
  const offsetOf = (el, node, offset) => {
    const point = document.createRange();
    point.setStart(node, offset);
    let length = 0;
    for (const text of nodesOf(el)) {
      if (text === node) return length + offset;
      if (point.comparePoint(text, 0) > 0) break;
      length += text.data.length;
    }
    return length;
  };
  const pointOf = (el, offset) => {
    let node = null;
    for (node of nodesOf(el)) {
      if (offset <= node.data.length) return [node, offset];
      offset -= node.data.length;
    }
    return node ? [node, node.data.length] : [el, 0];
  };

  let read = null;
  const page = () => (read ??= (() => {
    const all = blocks();
    return { all, texts: all.map(textOf) };
  })());

  // The passage that is selected now. null: nothing is, or it is not in the document.
  const describe = (selection) => {
    if (!selection?.rangeCount || selection.isCollapsed) return null;
    const range = selection.getRangeAt(0);
    const { all, texts } = page();
    // A selection of the whole last paragraph ends after the document, in the marks.
    const whole = document.createRange();
    whole.selectNodeContents(C.doc);
    const isPast = range.compareBoundaryPoints(Range.END_TO_END, whole) > 0;
    const from = blockOf(range.startContainer);
    const to = isPast ? all.at(-1) : blockOf(range.endContainer) ?? (range.endContainer === C.doc ? C.doc.children[range.endOffset - 1] : null);
    let first = all.indexOf(from);
    let last = all.indexOf(to);
    if (first < 0 || last < first) return null;
    let start = diagramOf(from) ? 0 : offsetOf(from, range.startContainer, range.startOffset);
    let end = isPast || diagramOf(to) ? texts[last].length : offsetOf(to, range.endContainer, range.endOffset);
    // A selection of a whole paragraph ends at the start of the next one.
    while (last > first && texts[last].slice(0, end).trim() === '') end = texts[--last].length;
    while (first < last && texts[first].slice(start).trim() === '') [first, start] = [first + 1, 0];
    const quote = slice(texts, first, start, last, end);
    if (!quote.trim()) return null;
    const place = {
      kind: kindOf(all[last]), first, last, start, end, quote: quote.slice(0, maxQuote),
      before: texts[first].slice(Math.max(0, start - around), start), after: texts[last].slice(end, end + around),
    };
    return quote.length > maxQuote ? { ...place, cut: true } : place;
  };

  // Where a card stands: after the last item of a list that the passage has, else after its last block. Without a range the passage is lost,
  // and the card keeps to the block that has its old number.
  const locate = (place, sum) => {
    const { all, texts } = page();
    const found = find(place, texts, sum === C.doc.dataset.sum);
    if (!found) return { after: all[Math.min(place.last, all.length - 1)] ?? null, range: null, figure: null };
    const block = all[found.last];
    const figure = diagramOf(block);
    const end = figure ? null : pointOf(block, found.end);
    // A triple click on an item ends before the words of the next one, so the last word says which item it is.
    const word = end && block.matches('ul, ol') ? pointOf(block, texts[found.last].slice(0, found.end).trimEnd().length)[0] : null;
    const item = word?.parentElement.closest('li');
    const range = document.createRange();
    if (diagramOf(all[found.first])) range.setStartBefore(all[found.first]);
    else range.setStart(...pointOf(all[found.first], found.start));
    if (figure) range.setEndAfter(block);
    else range.setEnd(...end);
    return { after: item ?? block, range, figure, top: found.first, start: found.start, last: found.last, end: found.end };
  };

  C.reviewParts = { find, describe, locate, blocks, nodesOf, textOf, changed: () => { read = null; } };
})();
