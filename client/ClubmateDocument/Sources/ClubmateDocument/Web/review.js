// Conversations under the passages of a document: the bubble at a selection, the fields, the open card, the marks in the margin, and the
// bridge to the app. The app keeps the drafts and decides what became of a question. The page shows one card at a time.
(() => {
  const C = window.clubmate;
  const P = C.reviewParts;
  // The document of this page. The app can already be at the next one when a message comes.
  let path = '';
  const tell = (op, body = {}) => C.post({ type: 'review', op, path, ...body });
  P.tell = tell;
  const id = (kind) => `${kind}_${[...crypto.getRandomValues(new Uint8Array(12))].map((b) => b.toString(16).padStart(2, '0')).join('')}`;
  const markGap = 24;
  const lineHeight = 18;
  const longWait = 120_000;

  let author = null;
  let offline = '';
  let threads = [];
  // The text that is not sent, by its field. `key` is the thread whose card has the field, or the id for a new thread. It stays when `thread` changes.
  const drafts = new Map();
  // Questions that no frame has shown yet. The page draws them itself, so a person sees their words at once.
  const sent = new Map();
  // The fields of new questions, by key.
  const fields = new Map();
  let open = null;
  let card = null;

  const waitsOf = (thread) => [...sent].filter(([, q]) => q.thread === thread);
  const all = () => {
    const shown = new Map(threads.map((t) => [t.id, t]));
    for (const q of sent.values()) {
      if (!shown.has(q.thread)) shown.set(q.thread, { id: q.thread, state: 'open', place: q.place, sum: q.sum, messages: [], count: 0, unread: 0 });
    }
    return shown;
  };
  const waitCount = (t) => waitsOf(t.id).filter(([key]) => !t.messages.some((m) => m.id === key)).length;
  const countOf = (t) => t.count + waitCount(t);
  // The words of the first question, also in the list of the app.
  const firstWords = (t) => ((t.messages[0] ?? waitsOf(t.id)[0]?.[1])?.text ?? '').split('\n')[0] || 'Picture';

  // ---- Places

  const column = () => {
    const box = C.doc.getBoundingClientRect();
    const style = getComputedStyle(C.doc);
    const left = box.left + parseFloat(style.paddingLeft);
    const probe = P.blocks().find((el) => el.matches('p, h1, h2, h3, ul, ol'));
    const measure = probe ? parseFloat(getComputedStyle(probe).maxWidth) : NaN;
    const width = box.right - parseFloat(style.paddingRight) - left;
    return { left, right: left + (measure > 0 ? Math.min(measure, width) : width) };
  };

  // The right edge of what a person sees of a wide block. The box of a table or a diagram goes on to the edge of the page.
  const rightOf = (block) => {
    const { right } = block.getBoundingClientRect();
    const inner = [...block.querySelectorAll(block.matches('table') ? 'tr' : 'svg')].map((el) => el.getBoundingClientRect().right);
    return inner.length && !block.matches('pre') ? Math.min(right, Math.max(...inner)) : right;
  };
  // The last line of the words of a block, without the cards in it.
  const lastLine = (block) => {
    const range = document.createRange();
    range.selectNodeContents(P.nodesOf(block).findLast((node) => node.data.trim() !== '') ?? block);
    return [...range.getClientRects()].at(-1) ?? block.getBoundingClientRect();
  };

  // Where a mark of this width stands: in the margin, or at the end of the block when the margin is too narrow.
  const markSpot = (block, top, width) => {
    const edge = document.documentElement.clientWidth - 4;
    const box = block.getBoundingClientRect();
    const wide = block.matches('pre, table, .mermaid-diagram') ? rightOf(block) : 0;
    const left = Math.max(column().right, wide) + markGap;
    if (left + width <= edge) return { left, top };
    const line = lastLine(block);
    if (wide && wide + 8 + width <= edge) return { left: wide + 8, top };
    if (!wide && line.right + 8 + width <= edge) return { left: line.right + 8, top: line.top };
    return { left: edge - width, top: box.bottom - (wide ? 24 : 4) };
  };

  // A card in a list stands in the column of the document, not of the list.
  const align = (el) => {
    const inner = (node) => node.getBoundingClientRect().left + parseFloat(getComputedStyle(node).paddingLeft);
    const isDeep = el.isConnected && el.parentNode !== C.doc;
    el.style.marginLeft = isDeep ? `${inner(C.doc) - inner(el.parentNode)}px` : '';
    el.style.width = isDeep ? `${column().right - column().left}px` : '';
  };

  const stand = (el, after) => {
    let before = el.previousElementSibling;
    while (before?.classList.contains('review')) before = before.previousElementSibling;
    if (!after || (el.isConnected && before === after)) return;
    while (after.nextElementSibling?.classList.contains('review')) after = after.nextElementSibling;
    after.after(el);
  };

  // The passage of a card that lost its place stands over the card, so a person still knows what it is about.
  const placeCard = (el, lost, place, sum) => {
    const at = P.locate(place, sum);
    stand(el, at.after);
    align(el);
    lost.hidden = at.range != null;
    if (!at.range) lost.replaceChildren(P.make('q', '', place.quote ?? ''), P.make('span', '', 'Place changed'));
    return at;
  };
  const makeLost = () => P.make('div', 'review-lost');

  // ---- The bubble at a selection

  const bubble = P.make('button', 'review-bubble');
  bubble.title = 'Ask about this passage';
  bubble.setAttribute('aria-label', bubble.title);
  bubble.innerHTML = P.icon('bubble');
  bubble.hidden = true;
  const marks = P.make('div', 'review-marks');
  document.body.append(marks, bubble);
  let picked = null;

  const showBubble = () => {
    const place = author ? P.describe(getSelection()) : null;
    picked = place && { place, sum: C.doc.dataset.sum };
    bubble.hidden = !picked;
    placeBubble();
  };
  // At the end of the block. Where a mark stands there, the bubble goes to the right of it, or under it when the page ends.
  const placeBubble = () => {
    const after = picked && P.locate(picked.place, picked.sum).after;
    if (!after) return;
    const size = 26;
    const gap = 8;
    let { left, top } = markSpot(after, after.getBoundingClientRect().bottom - size, size);
    const boxes = [...marks.children].map((el) => el.getBoundingClientRect());
    const hit = () => boxes.find((b) => b.left < left + size && b.right > left && b.top < top + size && b.bottom > top);
    for (let b = hit(); b; b = hit()) {
      if (b.right + gap + size <= document.documentElement.clientWidth - 4) left = b.right + gap;
      else top = b.bottom + 2;
    }
    bubble.style.left = `${left + window.scrollX}px`;
    bubble.style.top = `${top + window.scrollY}px`;
  };
  document.addEventListener('selectionchange', showBubble);
  bubble.addEventListener('mousedown', (event) => event.preventDefault());
  bubble.addEventListener('click', () => openDraft());

  document.addEventListener('keydown', (event) => {
    if (event.isComposing) return;
    // One press closes one thing: the large diagram has taken this one.
    if (event.key === 'Escape' && !event.defaultPrevented && !C.lightbox.isOpen() && dismiss()) return event.preventDefault();
    if (event.target.closest?.('.review') || bubble.hidden || event.metaKey || event.ctrlKey || event.altKey || event.key.length !== 1 || event.key === ' ') return;
    event.preventDefault();
    openDraft(event.key);
  });
  // A selection that begins in the text leaves the cards out, so a copy has only the words of the document.
  document.addEventListener('mousedown', (event) => C.doc.classList.toggle('review-picking', !event.target.closest?.('.review')), true);

  // ---- New questions

  const keep = (d, text, isEmpty) => {
    if (isEmpty) drafts.delete(d.key);
    else drafts.set(d.key, { ...d, text });
    tell('draft', { key: d.key, thread: d.thread, place: d.place, sum: d.sum, text, empty: isEmpty });
  };

  // The app puts pictures into a field and takes them out. Only the first and the last one change the draft: its text is known here, and the
  // app can have a newer one that is on its way.
  const tiled = (d, field) => {
    if (drafts.has(d.key) === field.isEmpty()) keep(d, field.text(), field.isEmpty());
  };

  const openDraft = (text = '') => {
    if (!picked) return;
    const { place, sum } = picked;
    for (const [key, f] of fields) if (f.field.isEmpty()) removeField(key);
    const here = P.locate(place, sum);
    const old = [...fields.values()].find(({ at }) => at.range && ['top', 'start', 'last', 'end'].every((side) => at[side] === here[side]));
    const key = old?.key ?? id('th');
    const { field, el } = old ?? makeField({ key, thread: key, place, sum, text: '' });
    if (text) {
      field.fill(field.text() + text);
      keep({ key, thread: key, place, sum, ...drafts.get(key) }, field.text(), false);
    }
    getSelection().removeAllRanges();
    field.focus();
    el.scrollIntoView({ block: 'nearest' });
    layout();
    tell('ready');
  };

  const makeField = (d) => {
    const { key } = d;
    const el = P.make('div', 'review review-draft');
    const lost = makeLost();
    const current = () => drafts.get(key) ?? d;
    const field = P.field({
      key,
      placeholder: 'Ask about this passage…',
      send: (question) => {
        const from = current();
        removeField(key);
        ask(from, question);
      },
      leave: () => {
        if (field.isEmpty()) removeField(key);
        else field.blur();
        layout();
      },
      changed: { text: (text) => keep(current(), text, field.isEmpty()), pictures: () => tiled(current(), field), size: () => layout() },
    });
    el.append(lost, field.el);
    const made = { key, el, field, lost, place: d.place, sum: d.sum, at: placeCard(el, lost, d.place, d.sum) };
    fields.set(key, made);
    field.fill(d.text);
    field.say(d.why);
    block(field);
    return made;
  };

  const removeField = (key) => {
    fields.get(key)?.el.remove();
    fields.delete(key);
  };

  const ask = (d, { text, pictures }) => {
    const message = d.message ?? id('m');
    drafts.delete(d.key);
    sent.set(message, { key: d.key, thread: d.thread, place: d.place, sum: d.sum, text, pictures, at: new Date().toISOString() });
    // First of all: the app puts the pictures of the draft `key` into the question, and the new field of the card then asks for what is left.
    tell('ask', { key: d.key, thread: d.thread, message, place: d.place, sum: d.sum, text, pictures, shown: threads.some((t) => t.id === d.thread) ? C.doc.dataset.sum : d.sum, at: sent.get(message).at });
    show(d.thread);
    card.el.scrollIntoView({ block: 'nearest' });
    card.field?.focus();
  };

  // ---- Who answers

  const chooser = (thread) => {
    const el = P.button('Choose session', () => P.menu(el, author.choose.map((s) => ({
      label: s.title || 'Untitled session', detail: P.ago(s.at), press: () => tell('author', { ...(thread ? { thread } : {}), session: s.session }),
    }))), { className: 'btn quiet' });
    return P.make('span', 'review-anchor', el);
  };
  const canChoose = () => author?.choose?.length > 0;
  // `t` is the thread of a reply. The core says with each thread why the next question would not go.
  const block = (field, t, waits) => {
    if (waits) return field.block('Asking Claude…');
    if (offline) return field.block(offline, 'typing');
    const words = t ? t.refusal?.words : author?.state === 'known' ? '' : author?.words;
    if (!words || t?.refusal.code === 'busy') return field.block(words ?? '');
    return field.block(words, true, canChoose() && !P.hasMenu() ? () => [chooser(t?.id)] : null);
  };

  // ---- The open card

  const makeCard = (t) => {
    const el = P.make('div', 'review review-stack');
    const head = P.make('div');
    const tail = P.make('div');
    const lost = makeLost();
    const posts = P.make('div', 'review-posts');
    const status = P.make('div', 'review-status');
    status.setAttribute('role', 'status');
    const foot = P.make('div', 'review-foot');
    const body = P.make('section', 'review-card', lost, posts, status, foot);
    body.setAttribute('aria-label', 'Conversation');
    el.append(head, body, tail);
    return { thread: t.id, el, head, tail, lost, posts, status, foot, made: new Map(), live: null, field: null, problem: '' };
  };

  const drawPosts = (t) => {
    const shown = new Set(t.messages.map((m) => m.id));
    const waits = waitsOf(t.id).filter(([key]) => !shown.has(key)).map(([key, q]) => ({ id: key, by: 'person', text: q.text, pictures: q.pictures, at: q.at }));
    const list = [...t.messages, ...waits];
    const made = new Map();
    // The person read this answer while it came, so it does not fold under their eyes.
    if (card.live && !t.live) for (const m of t.messages) if (m.by === 'agent' && !card.made.has(m.id)) P.long.keep(m.id);
    for (const [index, m] of list.entries()) {
      const json = JSON.stringify([m.text, m.html, m.pictures, m.at]);
      const old = card.made.get(m.id);
      const post = old?.json === json ? old : { json, ...P.post(m, { thread: t.id }) };
      if (index === 0 && !post.menu) {
        post.menu = P.make('button', 'review-more');
        post.menu.title = 'Thread menu';
        post.menu.setAttribute('aria-label', post.menu.title);
        post.menu.setAttribute('aria-haspopup', 'menu');
        post.menu.innerHTML = P.icon('more');
        post.menu.addEventListener('click', () => threadMenu(post.menu, t.id));
        post.who.append(post.menu);
      }
      made.set(m.id, post);
    }
    card.made = made;
    const els = [...made.values()].map((post) => post.el);
    card.live?.el.remove();
    card.live = null;
    if (els.length !== card.posts.children.length || els.some((el, index) => card.posts.children[index] !== el)) card.posts.replaceChildren(...els);
    foldPosts();
    if (t.live) drawLive(t.live);
  };

  const foldPosts = () => {
    for (const [key, post] of card.made) if (post.el.dataset.by === 'agent') P.long.fold(key, post, layout);
  };

  const drawLive = (text) => {
    if (!card.live) {
      card.live = P.post({ by: 'agent', text: '', at: new Date().toISOString() }, { live: true });
      card.live.words.classList.add('live');
      card.posts.append(card.live.el);
    }
    card.live.words.textContent = text;
  };

  const threadMenu = (from, thread) => {
    const t = all().get(thread);
    const waits = waitsOf(thread).length > 0;
    P.menu(from, [
      { label: 'Open session', off: waits || !t?.author ? '' : null, press: () => tell('openSession', { thread }) },
      { label: 'Delete thread', danger: true, off: waits ? 'The question is on its way' : null, press: () => tell('delete', { thread, draft: drafts.has(thread) }) },
    ]);
  };

  const runs = (t) => ['asked', 'answering'].includes(t.answer?.state);
  // The button waits for the next frame, so a second press does not go out.
  const once = (label, op, body, icon) => {
    const el = P.button(label, () => {
      P.pressed(el);
      el.disabled = true;
      card.problem = '';
      tell(op, body);
    }, { icon, className: 'btn quiet' });
    return el;
  };

  const drawStatus = (t, waits) => {
    const answer = t.answer ?? {};
    const row = [];
    const label = (words, icon) => {
      const el = P.make('span', 'review-label');
      if (icon) el.innerHTML = P.icon(icon);
      el.append(words);
      row.push(el);
    };
    const body = { thread: t.id, message: answer.message };
    if (card.problem) {
      label(card.problem);
      row[0].classList.add('danger');
    } else if (waits && !runs(t)) {
      label('Asking Claude…', 'clock');
    } else if (runs(t)) {
      const age = Date.now() - new Date(answer.startedAt);
      const words = answer.state === 'asked' ? 'Asking Claude…' : 'Answering';
      label(age < longWait ? words : `${answer.activity || words.replace('…', '')} · ${Math.floor(age / 60_000)} min`, 'clock');
    } else if (answer.why || answer.retry) {
      label(answer.why || (answer.state === 'stopped' ? 'Stopped' : ''));
    }
    if (runs(t)) row.push(once('Stop answer', 'stop', body, 'stop'));
    else if (!waits && t.state !== 'resolved') {
      if (answer.choose && canChoose()) row.push(chooser(t.id));
      if (answer.retry) row.push(once('Retry', 'retry', body));
    }
    card.status.hidden = row.length === 0;
    card.status.replaceChildren(...row);
  };

  const drawFoot = (t, waits) => {
    const isResolved = t.state === 'resolved';
    const state = `${isResolved}`;
    if (card.footState !== state) {
      card.footState = state;
      card.field = null;
      if (isResolved) {
        const label = P.make('span', 'review-label');
        label.innerHTML = P.icon('check');
        label.append('Resolved');
        card.foot.replaceChildren(label, P.make('span', 'review-space'), once('Reopen', 'reopen', { thread: t.id }));
      } else {
        const base = { key: t.id, thread: t.id, place: t.place, sum: t.sum };
        const current = () => drafts.get(t.id) ?? base;
        const field = P.field({
          key: t.id,
          placeholder: 'Reply…',
          send: (question) => ask(current(), question),
          leave: () => field.blur(),
          changed: { text: (text) => keep(current(), text, field.isEmpty()), pictures: () => tiled(current(), field), size: () => layout() },
        });
        card.field = field;
        card.resolve = once('Resolve', 'resolve', { thread: t.id }, 'check');
        card.foot.replaceChildren(P.avatar('person'), field.el, card.resolve);
        field.fill(drafts.get(t.id)?.text ?? '');
        field.say(drafts.get(t.id)?.why);
      }
    }
    if (!isResolved) {
      block(card.field, t, waits);
      card.resolve.disabled = waits;
    } else {
      card.foot.querySelector('button').disabled = false;
    }
  };

  const row = (t) => {
    const isOpen = t.id === open;
    const el = P.button(P.make('span', 'review-first', firstWords(t)), () => show(isOpen ? null : t.id), { icon: isOpen ? 'down' : t.state === 'resolved' ? 'check' : 'bubble', className: 'review-row' });
    el.dataset.threads = t.id;
    el.dataset.target = `thread:${t.id}`;
    el.setAttribute('aria-expanded', String(isOpen));
    if (t.unread > 0) el.append(P.make('i', 'review-dot'));
    el.append(P.make('span', 'review-count', String(countOf(t))));
    return el;
  };

  const draw = () => P.keepFocus(redraw);
  const redraw = () => {
    const shown = all();
    let moved = false;
    // The thread of a new question came, so its field is the one of its card.
    for (const [key, f] of fields) {
      if (author && !shown.has(key)) continue;
      const hadFocus = f.field.hasFocus();
      removeField(key);
      if (!author || !hadFocus) continue;
      open = key;
      tell('open', { thread: key });
      moved = true;
    }
    // A thread that is not here can come with the next frame, so `open` stays.
    const isHere = author && shown.has(open);
    if (card && (!isHere || card.thread !== open)) {
      P.closeMenu();
      card.el.remove();
      card = null;
    }
    if (isHere) {
      const t = shown.get(open);
      card ??= makeCard(t);
      const waits = waitsOf(open).length > 0;
      card.at = placeCard(card.el, card.lost, t.place, t.sum);
      drawPosts(t);
      drawStatus(t, waits);
      drawFoot(t, waits);
      card.field?.fit();
    }
    if (author) for (const d of drafts.values()) if (!shown.has(d.key) && !fields.has(d.key)) makeField(d);
    for (const f of fields.values()) block(f.field);
    if (moved) card?.field?.focus();
    layout();
  };

  const show = (thread) => {
    if (open !== thread) {
      open = thread;
      tell('open', { thread });
    }
    draw();
  };

  // ---- The marks in the margin

  // New buttons in the place of the old ones, with the focus where it was.
  const swap = (parent, make) => {
    const held = parent.contains(document.activeElement) ? document.activeElement.dataset.threads : null;
    parent.replaceChildren();
    make();
    if (held) [...parent.children].find((el) => el.dataset.threads === held)?.focus({ preventScroll: true });
  };

  // WebKit can lose the paint of a range that is set again, so a highlight changes only with its ranges.
  const highlights = Object.fromEntries(['review-open', 'review-pick'].map((name) => [name, new Highlight()]));
  for (const [name, highlight] of Object.entries(highlights)) CSS.highlights.set(name, highlight);
  const isSame = (a, b) => a.startContainer === b.startContainer && a.startOffset === b.startOffset && a.endContainer === b.endContainer && a.endOffset === b.endOffset;
  const paint = (name, ranges) => {
    const old = [...highlights[name]];
    for (const range of old) if (!ranges.some((next) => isSame(range, next))) highlights[name].delete(range);
    for (const range of ranges) if (!old.some((next) => isSame(range, next))) highlights[name].add(range);
  };

  let lines = [];
  const layout = () => {
    P.checkFocus();
    if (!author) {
      marks.replaceChildren();
      paint('review-open', []);
      paint('review-pick', []);
      return;
    }
    if (P.steady(layout)) return;
    const spots = [];
    lines = [];
    for (const t of all().values()) {
      const at = t.id === open && card ? card.at : P.locate(t.place, t.sum);
      const first = at.figure ? at.figure.getBoundingClientRect() : at.range && [...at.range.getClientRects()].find((r) => r.width > 0);
      const top = first ? first.top + window.scrollY : 0;
      lines.push({ thread: t.id, words: firstWords(t), count: countOf(t), waits: waitCount(t) > 0, top: Math.round(top), lost: !at.range, rank: at.range ? [at.top, at.start] : [Infinity, 0] });
      if (!first) continue;
      const spot = markSpot(at.after, first.top, 40);
      const near = spots.find((s) => Math.abs(s.top - spot.top) < lineHeight);
      if (near) near.threads.push(t);
      else spots.push({ ...spot, after: at.after, line: first.top, threads: [t] });
    }
    swap(marks, () => spots.forEach(mark));
    placeBubble();
    if (card) {
      const group = spots.find((s) => s.threads.some((t) => t.id === open))?.threads ?? [];
      const at = group.findIndex((t) => t.id === open);
      const isGroup = group.length > 1;
      swap(card.head, () => isGroup && card.head.append(...group.slice(0, at + 1).map(row)));
      swap(card.tail, () => isGroup && card.tail.append(...group.slice(at + 1).map(row)));
    }
    for (const el of C.doc.querySelectorAll('.review-figure')) el.classList.remove('review-figure');
    for (const at of [card?.at, ...[...fields.values()].map((f) => f.at)]) at?.figure?.classList.add('review-figure');
    paint('review-open', card?.at.range && !card.at.figure ? [card.at.range] : []);
    paint('review-pick', [...fields.values()].filter((f) => !f.at.figure).map((f) => f.at.range).filter(Boolean));
    // A new question whose place is gone stands only in the list of the app.
    for (const f of fields.values()) if (!f.at.range) lines.push({ thread: f.key, top: 0, lost: true, draft: true, rank: [Infinity, 1] });
    lines.sort((a, b) => (a.rank[0] === b.rank[0] ? a.rank[1] - b.rank[1] : a.rank[0] - b.rank[0]));
    P.nav.tell('order', { threads: lines.map(({ rank, ...line }) => line) });
    report();
  };

  // ---- What the app must know

  const report = () => {
    if (!author) return;
    P.nav.tell('esc', { takes: P.hasMenu() || card != null || [...fields.values()].some((f) => f.field.hasFocus()) });
    const last = card && all().get(open)?.messages.findLast((m) => m.by === 'agent');
    const isSeen = last && !C.lightbox.isOpen() && P.nav.isInView(card.made.get(last.id)?.el);
    P.nav.tell('seen', isSeen ? { thread: open, message: last.id } : {});
  };
  for (const name of ['focusin', 'focusout', 'mouseup', 'keyup', 'scroll']) addEventListener(name, () => setTimeout(report), { capture: true, passive: true });

  const mark = ({ after, line, threads: group }) => {
    const isOpen = group.some((t) => t.id === open);
    const [t] = group;
    const resolved = group.every((x) => x.state === 'resolved');
    const count = countOf(t);
    const label = group.length > 1 ? `${group.length} threads` : resolved ? '' : String(count);
    const title = isOpen ? 'Collapse conversation' : resolved ? 'Resolved' : group.length > 1 ? label : `${count} message${count === 1 ? '' : 's'}`;
    const unread = group.some((x) => x.unread > 0);
    const el = P.button(label, () => show(isOpen ? null : (group.find((x) => x.unread > 0) ?? t).id), { icon: resolved && !isOpen ? 'check' : 'bubble', className: 'review-mark' });
    if (unread) el.prepend(P.make('i', 'review-dot'));
    el.classList.toggle('open', isOpen);
    el.title = title;
    el.dataset.threads = group.map((x) => x.id).join(' ');
    el.setAttribute('aria-label', unread ? `${title}, unread` : title);
    el.setAttribute('aria-expanded', String(isOpen));
    marks.append(el);
    // The number goes away while the card is open, and the mark stays where it was.
    const spot = markSpot(after, line, el.offsetWidth);
    if (isOpen && group.length === 1) el.lastChild.remove();
    el.style.left = `${spot.left + window.scrollX}px`;
    el.style.top = `${spot.top + window.scrollY}px`;
  };

  const relay = () => {
    for (const el of [card?.el, ...[...fields.values()].map((f) => f.el)]) if (el) align(el);
    if (card) foldPosts();
    showBubble();
    layout();
  };
  new ResizeObserver(relay).observe(C.doc);
  addEventListener('resize', relay);
  setInterval(() => {
    if (!card) return;
    for (const post of card.made.values()) post.tick();
    const t = all().get(open);
    if (t && runs(t)) P.keepFocus(() => drawStatus(t, waitsOf(open).length > 0));
  }, 20_000);

  // ---- What the app says

  const apply = (state) => {
    ({ author, threads } = state);
    offline = state.offline ?? '';
    if (card) card.problem = '';
    draw();
    showBubble();
  };

  const append = (thread, text) => {
    const t = threads.find((x) => x.id === thread);
    if (!t) return;
    t.live = (t.live ?? '') + text;
    if (card?.thread !== thread) return;
    const height = card.el.offsetHeight;
    drawLive(t.live);
    if (card.el.offsetHeight !== height) layout();
  };

  // All that the app keeps of this document. The page is new, or another window changed it.
  const restore = (kept, document) => {
    path = document;
    P.nav.reset();
    drafts.clear();
    sent.clear();
    for (const d of kept.drafts) drafts.set(d.key, d);
    for (const q of kept.sent) sent.set(q.message, q);
    for (const key of [...fields.keys()]) removeField(key);
    if (card) {
      card.el.remove();
      card = null;
    }
    open = kept.open ?? null;
    draw();
  };

  // The computer has this question.
  const settled = (message) => {
    sent.delete(message);
    draw();
  };

  // The text of the question `was` comes back to its field, over what the person wrote since. `d` has the numbers that the draft has now.
  const fieldOf = (key) => fields.get(key)?.field ?? (card?.thread === key ? card.field : null);
  const returned = (was, text, d) => {
    const held = card?.el.contains(document.activeElement) || fields.get(d.key)?.field.hasFocus();
    sent.delete(was);
    const field = fieldOf(d.key);
    const words = [text, field?.text() ?? drafts.get(d.key)?.text].filter(Boolean).join('\n\n');
    drafts.set(d.key, { ...d, text: words });
    field?.fill(words);
    field?.say(d.why);
    draw();
    if (held) fieldOf(d.key)?.focus();
    if (words !== d.text) keep(drafts.get(d.key), words, false);
  };

  const refused = (thread, words) => {
    if (card?.thread !== thread && thread) return;
    if (!card) return [...fields.values()].find((f) => f.field.hasFocus())?.field.say(words);
    card.problem = words;
    draw();
  };

  const dropped = (key) => {
    drafts.delete(key);
    removeField(key);
    if (card?.thread === key) card.field?.fill('');
    draw();
  };

  // A new body drops the cards. They go back as they are, so a field keeps its text, its cursor and its undo. The result is where the page
  // must scroll: the open card, or else the block at the top of the screen, stays where the person sees it.
  C.hooks.keepReview = () => {
    const active = document.activeElement?.closest?.('.review') ? document.activeElement : null;
    const range = active && 'selectionStart' in active ? [active.selectionStart, active.selectionEnd] : null;
    const inView = (el) => {
      const box = el?.getBoundingClientRect();
      return box && box.bottom > 0 && box.top < window.innerHeight;
    };
    const held = [active?.closest('.review'), card?.el].find(inView);
    const block = author && !held ? P.blocks().find((el) => el.getBoundingClientRect().bottom > 0) : null;
    const anchor = held ?? block;
    const top = anchor?.getBoundingClientRect().top;
    const words = block && P.textOf(block);
    const number = block && P.blocks().indexOf(block);
    return () => {
      P.changed();
      if (!author) return null;
      for (const f of fields.values()) f.at = placeCard(f.el, f.lost, f.place, f.sum);
      draw();
      if (active) active.focus({ preventScroll: true });
      if (range) active.setSelectionRange(...range);
      showBubble();
      const same = block && P.blocks().map((el, index) => [Math.abs(index - number), el]).filter(([, el]) => P.textOf(el) === words).sort(([a], [b]) => a - b)[0]?.[1];
      const now = held ?? same;
      return now && window.scrollY > 0 ? window.scrollY + now.getBoundingClientRect().top - top : null;
    };
  };

  // Shows the passage with its card, or as much of both as the window can hold. A card under a long table can stand too far from its passage.
  const reveal = (passage, box) => {
    const gap = 8;
    const view = window.innerHeight;
    const least = Math.min(box.height, 80);
    const top = passage != null && box.top + least - passage <= view - 2 * gap ? passage : box.top;
    if (top >= 0 && box.bottom <= view) return;
    const at = Math.max(gap, Math.min(view / 4, view - gap - (box.bottom - top)));
    window.scrollBy({ top: top - at, behavior: 'instant' });
  };

  // To a thread, or to the field of a question that is not sent.
  const go = (thread) => {
    const draft = fields.get(thread);
    if (draft) {
      draft.el.scrollIntoView({ block: 'center', behavior: 'instant' });
      draft.field.focus();
      return;
    }
    if (!all().has(thread)) return;
    P.closeMenu();
    show(thread);
    if (!card) return;
    reveal(card.at.range?.getBoundingClientRect().top, card.el.getBoundingClientRect());
  };

  const step = (delta) => {
    const thread = P.nav.next(lines, open, delta);
    if (thread) go(thread);
  };

  // One step back: a menu, then the field, then the card. False: there was nothing to leave.
  const dismiss = () => {
    if (P.closeMenu(true)) return true;
    const field = [card?.field, ...[...fields.values()].map((f) => f.field)].find((f) => f?.hasFocus());
    if (field) field.el.querySelector('textarea').dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
    else if (card) show(null);
    else return false;
    return true;
  };

  const pictures = (key, tiles) => {
    P.pictures.set(key, tiles);
    fieldOf(key)?.pictured();
  };

  // Another document comes to this page, and nothing here is about it.
  const reset = () => {
    [author, threads] = [null, []];
    restore({ drafts: [], sent: [] }, '');
  };

  C.review = { apply, append, restore, settled, returned, refused, dropped, pictures, go, step, dismiss, reset };
})();
