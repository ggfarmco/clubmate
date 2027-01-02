// The version on the screen and the newer one in the file. While a person works on a document the app keeps its text and gives the newer one to
// this part. It says how many passages changed, and shows the newer text with Before and After when the person asks for it.
(() => {
  const C = window.clubmate;
  const P = C.reviewParts;

  // The version that waits: its sum, its blocks, and how many places differ from the text on the screen.
  let latest = null;
  // What the person asked for when the next version comes: if its changes show, and what to do then.
  let wanted = null;
  // The press on Undo change: its edit, the newest version at that moment, and whether the screen had the text that goes away. After the answer
  // `isDone` says that the page waits for the version with the old text.
  let undo = null;
  // The blocks that the last comparison began with. `isShown` is false after the person closed it.
  let base = null;
  let isShown = false;
  // The changes on the page: the element and the numbers of its blocks.
  let changes = [];
  // The request that gets a new place, and the passage that is selected for it.
  let choice = null;
  let picked = null;

  const rootOf = (html) => {
    // A template loads no picture of a version that is not on the screen.
    const el = document.createElement('template');
    el.innerHTML = html;
    return el.content;
  };
  const blocksNow = () => C.reviewBlocks.blocksOf(C.doc, P.folder());

  // The places that differ: the old blocks [a0, a1) became the new blocks [b0, b1).
  const placesOf = (old, now) => {
    const out = [];
    let [a, b] = [0, 0];
    for (const [i, j] of [...C.reviewBlocks.compare(old, now).pairs, [old.length, now.length]]) {
      if (i > a || j > b) out.push({ a0: a, a1: i, b0: b, b1: j });
      [a, b] = [i + 1, j + 1];
    }
    return out;
  };
  const measure = () => { if (latest) latest.count = placesOf(blocksNow(), latest.blocks).length; };

  // What the person looks at keeps its place on the screen while lines come and go over it. At the top of the document the title stays in
  // view under the line instead.
  const still = (change) => {
    const hand = P.inHand();
    if (!hand && window.scrollY === 0) return change();
    const el = hand ?? P.blocks().find((block) => block.getBoundingClientRect().bottom > height());
    const top = el?.getBoundingClientRect().top;
    change();
    if (el?.isConnected) window.scrollBy({ top: Math.round(el.getBoundingClientRect().top - top), behavior: 'instant' });
  };

  // ---- The line over the text

  const row = P.make('div', 'review review-version');
  // A block under the line is not in view.
  const height = () => (row.isConnected ? row.offsetHeight : 0);
  const cross = (title, press) => {
    const el = P.button('', press, { icon: 'cross', className: 'btn quiet' });
    el.title = title;
    el.setAttribute('aria-label', title);
    return el;
  };
  const partsOf = () => {
    if (choice) {
      const use = P.button('Use selection', choose, { className: 'btn primary' });
      use.disabled = !picked;
      return ['Select the new passage in the text', use, cross('Cancel', stopChoice)];
    }
    const count = latest?.count || (isShown ? changes.length : 0);
    if (!count) return null;
    return [`Updated · ${count} passage${count === 1 ? '' : 's'}`, ...(latest?.count ? [P.button('Compare', () => take({ isCompared: true }))] : []), ...(isShown ? [cross('Close comparison', close)] : [])];
  };
  const fill = () => {
    const parts = partsOf();
    const isKept = row.contains(document.activeElement);
    if (!parts) row.remove();
    else {
      const [words, ...buttons] = parts;
      const label = P.make('span', 'review-label', words);
      label.setAttribute('role', 'status');
      label.insertAdjacentHTML('afterbegin', P.icon('edit'));
      row.replaceChildren(label, P.make('span', 'review-space'), ...buttons);
      if (C.doc.firstChild !== row) C.doc.prepend(row);
      if (isKept) (buttons.find((el) => !el.disabled) ?? buttons.at(-1)).focus({ preventScroll: true });
    }
    document.documentElement.style.scrollPaddingTop = parts ? `${row.offsetHeight + 8}px` : '';
  };
  const drawRow = () => {
    if (P.steady(drawRow)) return;
    const was = height();
    still(fill);
    // The marks stand beside the text, which the line moves.
    if (height() !== was) P.draw();
  };

  // ---- The changes under their passages

  const copyOf = ({ el }) => {
    const copy = el.cloneNode(true);
    for (const card of copy.querySelectorAll('.review')) card.remove();
    // The rules in a drawing go by its ids.
    for (const part of [copy, ...copy.querySelectorAll('[id]')]) if (!part.closest('svg')) part.removeAttribute('id');
    return copy;
  };
  const drawChanges = (now) => {
    for (const { el } of changes) el.remove();
    changes = !isShown ? [] : placesOf(base, now).map(({ a0, a1, b0, b1 }) => {
      const sides = [
        P.edit.side(`compare-${b0}`, 'Before', { nodes: base.slice(a0, a1).map(copyOf), none: 'Nothing stood here' }, 'before', P.draw),
        P.edit.side(`compare-${b0}`, 'After', { nodes: now.slice(b0, b1).map(copyOf) }, 'after', P.draw),
      ];
      const el = P.make('div', 'review review-change review-sides', ...sides.map((side) => side.el));
      if (b1 > 0) now[b1 - 1].el.after(el);
      else C.doc.prepend(el);
      return { el, sides, from: b0, to: b1 };
    });
    fold();
  };
  const fold = () => { for (const { sides } of changes) for (const side of sides) side.fold(); };

  const close = () => {
    if (!isShown) return false;
    isShown = false;
    still(() => {
      drawChanges([]);
      fill();
    });
    P.draw();
    return true;
  };
  const reopen = () => {
    isShown = true;
    still(() => {
      drawChanges(blocksNow());
      fill();
    });
    P.draw();
  };

  // ---- The next version

  // The app has the versions, so it puts the newer one on the page. `next` runs when it is there.
  const take = ({ isCompared = false, next } = {}) => {
    if (latest?.count) {
      wanted = { isCompared, next };
      return P.tell('version', { sum: latest.sum });
    }
    if (isCompared && base && !isShown) reopen();
    next?.();
  };

  const undoes = (t) => {
    undo = { edit: t.edit.id, before: latest?.sum ?? C.doc.dataset.sum, isNew: !latest || P.onNewest(t), isDone: false };
  };
  // The computer answered an undo, perhaps one of another window. `sum` is the file with the old text, or nothing when it did not change.
  const undone = (edit, sum) => {
    if (undo?.edit !== edit) return;
    if (!sum || !undo.isNew || sum === C.doc.dataset.sum) undo = null;
    else undo.isDone = true;
    takeUndone();
  };
  // The version can come before the answer and after it. Another change that came with it shows too.
  const takeUndone = () => {
    if (!undo?.isDone || !latest || latest.sum === undo.before) return;
    undo = null;
    take();
  };

  const newer = (version) => {
    latest = version && version.sum !== C.doc.dataset.sum ? { sum: version.sum, blocks: C.reviewBlocks.blocksOf(rootOf(version.html), P.folder()) } : null;
    measure();
    drawRow();
    takeUndone();
  };

  // Called before a new body. The result, called after it, puts back what stands here, and gives the first block in view that the new text
  // has too, with its old place on the screen.
  const turn = () => {
    const { sum } = C.doc.dataset;
    const edge = height();
    const old = blocksNow().map((block) => ({ ...block, box: block.el.getBoundingClientRect() }));
    return () => {
      const now = blocksNow();
      if (C.doc.dataset.sum !== sum) {
        base = wanted?.isCompared ? old : null;
        isShown = base != null;
        if (wanted?.next) queueMicrotask(wanted.next);
        [wanted, undo] = [null, null];
        if (latest?.sum === C.doc.dataset.sum) latest = null;
      }
      drawChanges(now);
      measure();
      fill();
      const pairs = C.reviewBlocks.compare(old, now).pairs;
      const top = old.findIndex(({ box }) => box.bottom > edge);
      const [i, j] = pairs.find(([from]) => from >= top) ?? pairs.at(-1) ?? [];
      return i == null ? null : { el: now[j].el, top: old[i].box.top };
    };
  };

  // ---- What the card of a request asks for

  const choose = () => {
    const { thread, edit } = choice;
    const { place, sum } = picked;
    P.tell('place', { thread, edit, place, shown: sum });
    getSelection().removeAllRanges();
    stopChoice();
    P.go(thread);
  };
  const stopChoice = () => {
    if (!choice) return false;
    choice = null;
    drawRow();
    return true;
  };

  P.compare = {
    show: (t) => take({ isCompared: true, next: () => P.go(t.id) }),
    original: (t) => {
      const card = P.cardOf(t.id);
      if (!card?.original) return P.tell('original', { thread: t.id });
      card.original = null;
      P.draw();
    },
    // The place is for the file of now, so the person chooses it in the newest text.
    place: (t) => take({ isCompared: true, next: () => {
      choice = { thread: t.id, edit: t.edit.id };
      drawRow();
      row.querySelector('button:last-child').focus({ preventScroll: true });
    } }),
  };

  // The version in which the passage was found, as the computer has it.
  const original = (t, html, sum) => {
    const card = t && P.cardOf(t.id);
    if (!card) return;
    const found = P.passageIn(rootOf(html), t, sum);
    const side = P.edit.side(`original-${t.id}`, 'Original', { nodes: found?.blocks, text: t.place.quote }, '', P.draw);
    card.original = { el: P.make('div', 'review-edit review-original', side.el), range: null };
    P.draw();
    card.original.range = found?.range();
    side.fold();
    P.draw();
  };

  P.version = {
    latest: newer,
    take,
    undoes,
    undone,
    turn,
    original,
    close,
    stopChoice,
    fold,
    isOpen: () => isShown || choice != null,
    height,
    // True while a selection is a new place for a request, and not a passage to ask about.
    chooses: (selected) => {
      picked = selected;
      if (choice) row.querySelector('.primary').disabled = !picked;
      return choice != null;
    },
    // The card of a change shows the same Before and After, so the change under it steps back.
    drawn: (at, threads) => {
      const edit = at && threads.get(P.threadOpen())?.edit;
      for (const { el, from, to } of changes) el.hidden = P.edit.isSaved(edit) && at.last >= Math.min(from, to - 1) && at.last < Math.max(to, from);
      if (choice && !threads.get(choice.thread)?.edit?.acts?.includes('place')) stopChoice();
    },
    reset: () => {
      [latest, wanted, undo, base, isShown, choice] = [null, null, null, null, false, null];
      drawChanges([]);
      fill();
    },
  };
})();
