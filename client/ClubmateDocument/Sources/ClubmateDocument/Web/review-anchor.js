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

  const seek = (all, quote) => {
    const found = [];
    for (let i = all.words.indexOf(quote); i !== -1; i = all.words.indexOf(quote, i + 1)) found.push(i);
    return found;
  };
  // When the quote stands more than once, or did so in its own version, the words beside it tell which one it is.
  const beside = (all, found, place) => {
    if (found.length < 2 && !place.many) return found;
    const [before, after] = [plain(place.before), plain(place.after)];
    const { length } = plain(place.quote);
    return found.filter((i) => all.words.slice(0, i).trimEnd().endsWith(before) && all.words.slice(i + length).trimStart().startsWith(after));
  };
  const spanOf = (all, at, length) => {
    const [from, to] = [all.at[at], all.at[at + length - 1]];
    return { first: from[0], last: to[0], start: from[1], end: to[1] + 1 };
  };

  // The place of the passage in `texts`, or null when nobody can tell. `same` says that `place` is about this text. With `times` it is a place
  // that the core led into this text: the blocks, and which of the equal passages in them it is. Such a place has no offsets.
  const find = (place, texts, same) => {
    const quote = plain(place.quote);
    if (!quote) return null;
    const { first, last, start, end } = place;
    if (same && texts[first] != null && texts[last] != null) {
      const words = plain(slice(texts, first, start, last, end));
      if (!place.times && (place.cut ? words.startsWith(quote) : words === quote)) return { first, last, start, end };
      // After a change the core knows the blocks and not the offsets in them.
      const inside = join(texts.slice(first, last + 1));
      const all = seek(inside, quote);
      const hits = all.length === place.times && place.nth >= 0 ? [all[place.nth]] : beside(inside, all, place);
      if (hits.length === 1 && (!place.cut || place.times)) {
        const span = spanOf(inside, hits[0], quote.length);
        const found = { ...span, first: span.first + first, last: span.last + first };
        // Of a long passage only the beginning is known.
        return place.cut ? { ...found, last, end: texts[last].length } : found;
      }
      if (!end && !place.times) return { first, last, start: 0, end: texts[last].length };
    }
    // The words beside it were those of another passage too, so they prove nothing in a later version.
    if (place.twin) return null;
    const all = joinedOf(texts);
    const near = beside(all, seek(all, quote), place);
    if (near.length !== 1) return null;
    return spanOf(all, near[0], quote.length);
  };

  // A passage has a place in each version that the core knows, the newest last. The one of this version is right. Without it the newest place
  // whose words stand in the text wins. `isGone`: a change took the passage out of this version.
  const findAny = (places, texts, sum) => {
    const exact = places.findLast((p) => p.sum === sum);
    if (exact && !plain(exact.place.quote) && !exact.place.figure) return { isGone: true, ...exact.place };
    const found = exact && find(exact.place, texts, true);
    if (found) return found;
    for (const p of places.toReversed()) {
      const here = find(p.place, texts, false);
      if (here) return here;
    }
    return null;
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

  // A range can begin or end between two blocks: the one around a diagram always does.
  const blockAt = (offset, next) => {
    let node = C.doc.childNodes[offset];
    while (node && (node.nodeType !== Node.ELEMENT_NODE || node.classList.contains('review'))) node = node[next];
    return node ?? null;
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
    return describeRange(selection.getRangeAt(0));
  };
  const describeRange = (range) => {
    const { all, texts } = page();
    // A selection of the whole last paragraph ends after the document, in the marks.
    const whole = document.createRange();
    whole.selectNodeContents(C.doc);
    const isPast = range.compareBoundaryPoints(Range.END_TO_END, whole) > 0;
    const from = range.startContainer === C.doc ? blockAt(range.startOffset, 'nextSibling') : blockOf(range.startContainer);
    const to = isPast ? all.at(-1) : range.endContainer === C.doc ? blockAt(range.endOffset - 1, 'previousSibling') : blockOf(range.endContainer);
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
    // Without this version the core can look for the words in a later one only when no other passage has them.
    const found = seek(joinedOf(texts), plain(quote));
    if (found.length === 1) place.once = true;
    else if (found.length > 1) {
      place.many = true;
      if (beside(joinedOf(texts), found, place).length > 1) place.twin = true;
    }
    return quote.length > maxQuote ? { ...place, cut: true } : place;
  };

  // Where a card stands: after the last item of a list that the passage has, else after its last block. Without a range the passage is lost,
  // and the card keeps to the block that has its old number.
  const locateAny = (places) => {
    const { all, texts } = page();
    const sum = C.doc.dataset.sum;
    const found = findAny(places, texts, sum);
    if (found && !found.isGone) return spotOf(all, texts, found);
    const last = Math.min((places.findLast((p) => p.sum === sum) ?? places.at(-1)).place.last, all.length - 1);
    const spot = { after: all[last] ?? null, range: null, figure: null };
    return found ? { ...spot, isGone: true, top: last, start: Infinity, last, end: Infinity } : spot;
  };
  const locate = (place, sum) => locateAny([{ place, sum }]);
  // Where the core found each thread, by version: the file can go on while the page still shows an older text.
  const learned = new Map();
  const learn = (threads) => {
    for (const { id, now } of threads) if (now) learned.set(id, (learned.get(id) ?? new Map()).set(now.sum, now));
  };
  const ledTo = (t, sum) => learned.get(t.id)?.get(sum);
  // A place that the thread itself has for this version comes later in the list, so it wins.
  const placesOf = (t, sum = C.doc.dataset.sum) => [ledTo(t, sum), { place: t.place, sum: t.sum }, ...(t.places ?? [])].filter(Boolean);
  // The text on the screen has the passage as the last change of this thread left it. A page that opened on an older version has no word of
  // the core for it, so there the words of Before and After tell.
  const onNewest = (t) => {
    const { sum } = C.doc.dataset;
    const known = [t, ...(t.places ?? [])].map((p) => p.sum);
    const of = known.includes(sum) ? sum : ledTo(t, sum)?.of;
    if (of) return of === known.at(-1);
    const bare = (text) => (text ?? '').replace(/\s+/g, '');
    const wordsOf = (side) => bare(side?.html ? new DOMParser().parseFromString(side.html, 'text/html').body.textContent : side?.text);
    const [before, after, page] = [wordsOf(t.edit?.before), wordsOf(t.edit?.after), bare(blocks().map(textOf).join(''))];
    return page.includes(after) && !(before.includes(after) && page.includes(before));
  };
  const locateThread = (t) => locateAny(placesOf(t));

  const spotOf = (all, texts, found) => {
    const block = all[found.last];
    const figure = diagramOf(block);
    // A triple click on an item ends before the words of the next one, behind the card that stands between them. So the last word ends the
    // passage and says which item it is.
    const end = figure ? null : pointOf(block, texts[found.last].slice(0, found.end).trimEnd().length);
    const item = end && block.matches('ul, ol') ? end[0].parentElement.closest('li') : null;
    const range = document.createRange();
    if (diagramOf(all[found.first])) range.setStartBefore(all[found.first]);
    else range.setStart(...pointOf(all[found.first], found.start));
    if (figure) range.setEndAfter(block);
    else range.setEnd(...end);
    return { after: item ?? block, range, figure, top: found.first, start: found.start, last: found.last, end: found.end };
  };

  // The passage of a thread in a version that is not on the screen, with a block on each side. The elements leave `root`.
  const passageIn = (root, t, sum) => {
    const all = [...root.children];
    const texts = all.map(textOf);
    const found = findAny(placesOf(t, sum), texts, sum);
    if (!found || found.isGone) return null;
    return { blocks: all.slice(Math.max(0, found.first - 1), found.last + 2), range: () => spotOf(all, texts, found).range };
  };

  C.reviewParts = { find, findAny, describe, describeRange, locate, locateThread, learn, onNewest, forget: () => learned.clear(), passageIn, blocks, nodesOf, textOf, changed: () => { read = null; } };
})();
