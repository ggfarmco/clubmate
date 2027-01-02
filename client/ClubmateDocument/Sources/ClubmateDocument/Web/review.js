// Conversations under the passages of a document: the bubble at a selection, the fields, the open card, the marks in the margin, and the
// bridge to the app. The app keeps the drafts and decides what became of a question. The page shows one card at a time.
(() => {
  const C = window.clubmate;
  const P = C.reviewParts;
  // The document of this page. The app can already be at the next one when a message comes.
  let path = '';
  const tell = (op, body = {}) => C.post({ type: 'review', op, path, ...body });
  P.tell = tell;
  P.folder = () => path.slice(0, path.lastIndexOf('/'));
  const id = (kind) => `${kind}_${[...crypto.getRandomValues(new Uint8Array(12))].map((b) => b.toString(16).padStart(2, '0')).join('')}`;
  const markGap = 24;
  const lineHeight = 18;
  const longWait = 120_000;

  let author = null;
  // The person was asked in the thread of another person: they see that thread and the passage, and they can only reply.
  const isGuest = () => author?.guest === true;
  // A guest comes to a question, so their page opens its thread once.
  let isArriving = true;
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
      // A new text of a note belongs to a thread that is there.
      if (q.kind !== 'noteEdit' && !shown.has(q.thread)) shown.set(q.thread, { id: q.thread, state: 'open', place: q.place, sum: q.sum, messages: [], count: 0, unread: 0 });
    }
    return shown;
  };
  // A note is in no count: only the person who wrote it reads it.
  const isNote = (q) => q.kind === 'note' || q.kind === 'noteEdit';
  const waitCount = (t) => waitsOf(t.id).filter(([key, q]) => !isNote(q) && !t.messages.some((m) => m.id === key)).length;
  const countOf = (t) => t.count + waitCount(t);
  // The words of the first question, also in the list of the app.
  const firstWords = (t) => ((t.messages[0] ?? waitsOf(t.id).find(([, q]) => q.kind !== 'noteEdit')?.[1])?.text ?? '').split('\n')[0] || 'Picture';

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
  const placeCard = (el, lost, place, at) => {
    stand(el, at.after);
    align(el);
    lost.hidden = at.range != null || at.isGone === true;
    if (!lost.hidden) lost.replaceChildren(P.make('q', '', place.quote ?? ''), P.make('span', '', 'Place changed'));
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
    const place = author && !isGuest() ? P.describe(getSelection()) : null;
    picked = place && { place, sum: C.doc.dataset.sum };
    // A new place for a request is chosen in the line over the text. It hears of an empty selection too.
    bubble.hidden = P.version.chooses(picked) || !picked;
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

  const keep = (d, text, isEmpty, field) => {
    const [to, whole] = [field?.to() ?? d.to ?? [], field?.whole() ?? d.whole ?? ''];
    if (isEmpty) drafts.delete(d.key);
    else drafts.set(d.key, { ...d, text, to, whole });
    tell('draft', { key: d.key, thread: d.thread, place: d.place, sum: d.sum, kind: d.kind, note: d.note, was: d.was, text, ...(to.length ? { to } : {}), ...(whole ? { whole } : {}), empty: isEmpty });
  };

  // The app puts pictures into a field and takes them out. Only the first and the last one change the draft: its text is known here, and the
  // app can have a newer one that is on its way.
  const tiled = (d, field) => {
    if (drafts.has(d.key) === field.isEmpty()) keep(d, field.text(), field.isEmpty(), field);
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
      field.fill(field.text() + text, { to: field.to(), whole: field.whole() });
      keep({ key, thread: key, place, sum, ...drafts.get(key) }, field.text(), false, field);
    }
    getSelection().removeAllRanges();
    field.focus();
    if (text) field.look();
    el.scrollIntoView({ block: 'nearest' });
    layout();
    keptShown = '';
    keepShown();
  };

  // The computer keeps the version under an open field: the file can change before the words go out. A field can also come to a newer version.
  let keptShown = '';
  const keepShown = () => {
    const { sum } = C.doc.dataset;
    if (!author || isGuest() || offline || !fields.size || keptShown === sum) return;
    keptShown = sum;
    tell('ready', { shown: sum });
  };

  const makeField = (d) => {
    const { key } = d;
    const el = P.make('div', 'review review-draft');
    const lost = makeLost();
    const current = () => drafts.get(key) ?? d;
    const field = P.field({
      key,
      placeholder: 'Ask about this passage…',
      send: (question, kind) => {
        const from = current();
        removeField(key);
        ask(from, question, kind);
      },
      leave: () => {
        if (field.isEmpty()) removeField(key);
        else field.blur();
        layout();
      },
      place: () => copyPlaceOf(d),
      changed: { text: (text) => keep(current(), text, field.isEmpty(), field), pictures: () => tiled(current(), field), size: () => layout() },
    });
    el.append(lost, field.el);
    const made = { key, el, field, lost, place: d.place, sum: d.sum, at: placeCard(el, lost, d.place, P.locate(d.place, d.sum)) };
    fields.set(key, made);
    field.fill(d.text, d);
    field.say(d.why);
    block(field);
    return made;
  };

  const removeField = (key) => {
    fields.get(key)?.el.remove();
    fields.delete(key);
  };

  // A new question names the version on the screen. That one can have come after the person began to write.
  const onScreen = ({ place, sum }) => {
    if (sum === C.doc.dataset.sum) return { place, sum };
    const { range } = P.locate(place, sum);
    const now = range && P.describeRange(range);
    return now ? { place: now, sum: C.doc.dataset.sum } : { place, sum };
  };

  // The passage in the version on the screen, for the people who get that version whole. Null: it is not there.
  const copyPlaceOf = ({ thread, place, sum }) => {
    const range = threads.some((t) => t.id === thread) ? card?.at.range : P.locate(place, sum).range;
    return range ? P.describeRange(range) : null;
  };

  // All that a person writes goes one way: a question, a request for a change, a note and a new text of a note. `message` is the id of what goes
  // out. A new text of a note has an id of its own, beside `note` and the digest `was` of the text that the person saw.
  // `to` has the people whom the text names, and `whole` is the version that they get with the passage.
  const ask = (draft, { text, pictures, to = [], whole = '' }, kind) => {
    // A question that perhaps arrived keeps its version. The whole document is always the one on the screen, and the question is then about it.
    const d = (draft.message == null || whole) && !threads.some((t) => t.id === draft.thread) ? { ...draft, ...onScreen(draft) } : draft;
    // The computer knows an id by its first kind, so the id of a question never brings a request for a change.
    const isAgain = d.message != null && (d.kind ?? 'ask') === kind;
    const message = isAgain ? d.message : id(kind === 'noteEdit' ? 'o' : 'm');
    const people = { ...(to.length ? { to } : {}), ...(whole ? { whole, copyPlace: copyPlaceOf(d) } : {}) };
    const more = { kind, ...people, ...(kind === 'fix' ? { edit: (isAgain && d.edit) || id('e') } : {}), ...(kind === 'noteEdit' ? { note: d.note, was: d.was } : {}) };
    drafts.delete(d.key);
    sent.set(message, { key: d.key, thread: d.thread, place: d.place, sum: d.sum, text, pictures, at: new Date().toISOString(), ...more });
    // First of all: the app puts the pictures of the draft `key` into the question, and the new field of the card then asks for what is left.
    tell(kind, { ...more, key: d.key, thread: d.thread, message, place: d.place, sum: d.sum, text, pictures, shown: threads.some((t) => t.id === d.thread) ? C.doc.dataset.sum : d.sum, at: sent.get(message).at });
    show(d.thread);
    if (kind === 'noteEdit') return;
    card.el.scrollIntoView({ block: 'nearest' });
    card.field?.focus();
  };

  // The field of a note that is there already stands in its post. Its draft has the id of the note as the key.
  const editNote = (t, m) => {
    if (waitsOf(t.id).some(([, q]) => q.note === m.id)) return;
    if (!card.notes.has(m.id) && !drafts.has(m.id)) {
      tell('noteOpen', { key: m.id, thread: t.id, pictures: m.pictures ?? [] });
      keep({ key: m.id, thread: t.id, place: t.place, sum: t.sum, kind: 'noteEdit', note: m.id, was: m.digest }, m.text, false);
    }
    draw();
    card.notes.get(m.id)?.focus();
  };
  const noteField = (t, m) => {
    const key = m.id;
    const base = { key, thread: t.id, place: t.place, sum: t.sum, kind: 'noteEdit', note: key, was: m.digest };
    const current = () => drafts.get(key) ?? base;
    const close = () => {
      card.notes.get(key)?.el.remove();
      card.notes.delete(key);
    };
    const field = P.field({
      key,
      placeholder: 'Note',
      save: { cancel: () => {
        keep(current(), '', true);
        tell('noteClose', { key });
        close();
        draw();
      } },
      send: (note) => {
        const from = current();
        close();
        ask(from, note, 'noteEdit');
      },
      leave: () => field.blur(),
      changed: { text: (text) => keep(current(), text, field.isEmpty(), field), pictures: () => tiled(current(), field), size: () => layout() },
    });
    field.fill(drafts.get(key)?.text ?? m.text);
    field.say(drafts.get(key)?.why);
    return field;
  };

  // ---- Who answers

  // A closed session can still answer, since its copy does that. A change needs an open one.
  const choices = (isFix) => (author?.choose ?? []).filter((s) => !isFix || !s.closed);
  const chooser = (thread, isFix) => {
    const el = P.button('Choose session', () => P.menu(el, choices(isFix).map((s) => ({
      label: s.title || 'Untitled session', detail: P.ago(s.at), press: () => tell('author', { ...(thread ? { thread } : {}), session: s.session }),
    }))), { className: 'btn quiet' });
    return P.make('span', 'review-anchor', el);
  };
  // `t` is the thread of a reply. The core says with each thread why the next question would not go.
  const sending = (thread) => {
    const waits = waitsOf(thread).map(([, q]) => q);
    const kinds = waits.map((q) => q.kind);
    if (kinds.includes('reply')) return 'Sending…';
    const asked = waits.map((q) => P.people.audience(q.text, q.to)).find(({ count }) => count > 0);
    if (asked) return `Asking ${asked.short}…`;
    return kinds.includes('fix') ? 'Sending the request…' : kinds.every((kind) => kind === 'note' || kind === 'noteEdit') ? 'Saving the note…' : 'Asking Claude…';
  };
  const block = (field, t, waits) => {
    if (waits) return field.block({ ask: sending(t.id), fix: sending(t.id), note: sending(t.id), invite: sending(t.id) });
    if (offline) return field.block({ ask: offline, fix: offline, note: offline, invite: offline, hint: offline, when: 'typing' });
    if (isGuest()) return field.block({});
    const fix = (t ? t.fix : author?.fix) ?? { words: '' };
    const words = (t ? t.refusal?.words : author?.state === 'known' ? '' : author?.words) ?? '';
    const isFix = !words || t?.edit?.acts?.includes('choose') === true;
    const more = choices(isFix).length && !P.hasMenu() ? () => [chooser(t?.id, isFix)] : null;
    if (words && t?.refusal?.code !== 'busy') return field.block({ ask: words, fix: fix.words, hint: words, when: true, more });
    // The card says itself that an answer or a change is on its way. Any other reason why only a change cannot go stands under the text.
    const isPlain = !fix.words || words || ['busy', 'editing'].includes(fix.code);
    return field.block({ ask: words, fix: fix.words, ...(isPlain ? {} : { hint: fix.words, when: true, more }) });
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
    const people = P.make('div');
    const body = P.make('section', 'review-card', lost, posts, status, people, foot);
    body.setAttribute('aria-label', 'Conversation');
    el.append(head, body, tail);
    const menu = P.make('button', 'review-more');
    menu.title = 'Thread menu';
    menu.setAttribute('aria-label', menu.title);
    menu.setAttribute('aria-haspopup', 'menu');
    menu.innerHTML = P.icon('more');
    menu.addEventListener('click', () => threadMenu(menu, t.id));
    const count = P.button('', () => {
      card.unfolded = !card.unfolded;
      draw();
    }, { icon: 'down', className: 'review-earlier-count' });
    count.dataset.target = 'earlier';
    return {
      thread: t.id, el, head, tail, lost, posts, status, people, foot, menu, count, earlier: P.make('div', 'review-earlier', count), edit: P.edit.make(),
      made: new Map(), notes: new Map(), original: null, live: null, field: null, problem: '', unfolded: false, compared: false, replying: null,
    };
  };

  // The edit stands after the answer of the author to its request, or after the request.
  const drawEdit = (t) => {
    P.edit.draw(card.edit, t, {
      once,
      id,
      own: t.messages.find((m) => m.id === t.edit.message)?.text,
      quote: t.place.quote,
      here: card.at.range?.toString().trim() ?? '',
      compared: card.compared,
      compare: () => {
        const show = (is) => {
          const open = P.cardOf(t.id);
          if (open) open.compared = is;
          draw();
        };
        // "Now" is the text of the newest version, so that one comes to the page first.
        if (card.compared) show(false);
        else P.version.take({ isCompared: true, next: () => show(true) });
      },
      reply: () => {
        card.replying = t.edit.id;
        draw();
        card.el.scrollIntoView({ block: 'nearest' });
        card.field?.focus();
      },
      choose: () => (choices(true).length ? [chooser(t.id, true)] : []),
      changed: layout,
      isOriginal: card.original != null,
    });
  };

  const drawPosts = (t) => {
    const shown = new Set(t.messages.map((m) => m.id));
    const waits = waitsOf(t.id);
    const news = waits.filter(([key, q]) => q.kind !== 'noteEdit' && !shown.has(key)).map(([key, q]) => ({ id: key, by: 'person', text: q.text, pictures: q.pictures, to: q.to, at: q.at, ...(q.kind === 'note' ? { note: 'private' } : {}) }));
    // The person sees the new words of a note at once.
    const changed = new Map(waits.filter(([, q]) => q.kind === 'noteEdit').map(([, q]) => [q.note, { text: q.text, pictures: q.pictures }]));
    const list = [...t.messages.map((m) => (changed.has(m.id) ? { ...m, ...changed.get(m.id) } : m)), ...news];
    const { edit } = t;
    const isChange = P.edit.isSaved(edit);
    const answer = edit ? `a-${edit.id}` : '';
    const asked = edit ? list.findIndex((m) => m.id === edit.message) : -1;
    // The author changed the file and said nothing.
    if (isChange && !shown.has(answer)) list.splice(asked + 1, 0, { id: answer, by: 'agent', text: '', at: edit.endedAt });
    const at = list.findIndex((m) => m.id === answer);
    const made = new Map();
    // The person read this answer while it came, so it does not fold under their eyes.
    if (card.live && !t.live) for (const m of t.messages) if (m.by === 'agent' && !card.made.has(m.id)) P.long.keep(m.id);
    for (const m of list) {
      const isSaved = isChange && m.id === answer;
      const json = JSON.stringify([m.text, m.to, m.html, m.pictures, m.at, m.note, isSaved && edit.endedAt]);
      const old = card.made.get(m.id);
      const post = old?.json === json ? old : { json, ...P.post(m, { thread: t.id, when: isSaved ? () => P.edit.saved(edit) : undefined }) };
      post.el.classList.toggle('saved', isSaved);
      made.set(m.id, post);
      if (m.note) drawNote(t, m, post);
    }
    card.made = made;
    const posts = [...made.values()].map((post) => post.el);
    // A change stands alone with what came after it. The talk that led to it is behind its count.
    const earlier = isChange ? at : 0;
    card.count.lastChild.data = `${earlier} earlier message${earlier === 1 ? '' : 's'}`;
    card.count.setAttribute('aria-expanded', String(card.unfolded));
    const menuAt = earlier ? card.earlier : [...made.values()][0]?.who;
    if (!isGuest() && menuAt && card.menu.parentNode !== menuAt) {
      P.closeMenu();
      menuAt.append(card.menu);
    }
    if (!edit?.acts?.includes('original')) card.original = null;
    if (edit) {
      posts.splice((at >= 0 ? at : asked >= 0 ? asked : posts.length - 1) + 1, 0, card.edit.el, ...(card.original ? [card.original.el] : []));
      drawEdit(t);
    }
    const els = [...(earlier ? [card.earlier] : []), ...posts.slice(card.unfolded ? 0 : earlier)];
    card.live?.el.remove();
    card.live = null;
    if (els.length !== card.posts.children.length || els.some((el, index) => card.posts.children[index] !== el)) card.posts.replaceChildren(...els);
    foldPosts();
    if (t.live) drawLive(t.live);
  };

  const drawNote = (t, m, post) => {
    if (drafts.get(m.id)?.kind === 'noteEdit' && !card.notes.has(m.id)) card.notes.set(m.id, noteField(t, m));
    const field = card.notes.get(m.id);
    if (field && field.el.parentNode !== post.words.parentNode) post.words.parentNode.append(field.el);
    field?.block(offline ? { ask: offline, hint: offline, when: 'typing' } : {});
    P.notes.draw(post, m, {
      t, once, id, offline,
      edit: () => editNote(t, m),
      isEditing: field != null,
      isSaving: waitsOf(t.id).some(([, q]) => q.note === m.id),
      // Another device saved other words while the person wrote.
      isMoved: drafts.get(m.id)?.why != null,
      choose: () => (choices(true).length ? [chooser(null, true)] : []),
    });
  };

  const foldPosts = () => {
    for (const [key, post] of card.made) if (post.el.dataset.by === 'agent') P.long.fold(key, post, layout);
    card.edit.fold();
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
      { label: 'Delete thread', danger: true, off: waits ? 'The question is on its way' : null, press: () => tell('delete', { thread, draft: [...drafts.values()].some((d) => d.thread === thread) }) },
    ]);
  };

  const runs = (t) => ['asked', 'answering'].includes(t.answer?.state);
  // The button waits for the next frame, so a second press does not go out. `body` can be a function, which makes a new id for each press.
  const once = (label, op, body, { icon, className = 'btn quiet' } = {}) => {
    const el = P.button(label, () => {
      P.pressed(el);
      el.disabled = true;
      card.problem = '';
      if (op === 'undo') P.version.undoes(all().get(open));
      tell(op, typeof body === 'function' ? body() : body);
      if (op === 'accept') P.version.take();
    }, { icon, className });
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
      label(sending(t.id), 'clock');
    } else if (runs(t)) {
      const age = Date.now() - new Date(answer.startedAt);
      const words = answer.state === 'asked' ? 'Asking Claude…' : 'Answering';
      label(age < longWait ? words : `${answer.activity || words.replace('…', '')} · ${Math.floor(age / 60_000)} min`, 'clock');
    } else if (answer.why || answer.retry) {
      label(answer.why || (answer.state === 'stopped' ? 'Stopped' : ''));
    }
    if (runs(t)) row.push(once('Stop answer', 'stop', body, { icon: 'stop' }));
    else if (!waits && t.state !== 'resolved') {
      if (answer.choose && choices(false).length) row.push(chooser(t.id, false));
      if (answer.retry) row.push(once('Retry', 'retry', body));
    }
    card.status.hidden = row.length === 0;
    card.status.replaceChildren(...row);
  };

  const label = (words, icon) => {
    const el = P.make('span', 'review-label');
    el.innerHTML = P.icon(icon);
    el.append(words);
    return el;
  };
  const drawGuestFoot = (t, waits) => {
    const isOpen = t.may?.reply === true;
    const state = isOpen ? 'reply' : t.may?.readOnly ?? '';
    if (card.footState !== state) {
      card.footState = state;
      card.field = null;
      if (isOpen) {
        card.field = replyField(t, { guest: { later: () => tell('later', { thread: t.id }) } });
        card.foot.replaceChildren(P.avatar('person'), card.field.el);
      } else card.foot.replaceChildren(label(state, t.state === 'resolved' ? 'check' : 'clock'));
    }
    if (!isOpen) return;
    block(card.field, t, waits);
    card.field.waits(t.may.later === true && !waits);
  };
  const replyField = (t, more = {}) => {
    const base = { key: t.id, thread: t.id, place: t.place, sum: t.sum, ...(more.guest ? { kind: 'reply' } : {}) };
    const current = () => drafts.get(t.id) ?? base;
    const field = P.field({
      key: t.id,
      placeholder: 'Reply…',
      send: (question, kind) => ask(current(), question, kind),
      leave: () => field.blur(),
      place: () => copyPlaceOf(base),
      changed: {
        text: (text) => {
          keep(current(), text, field.isEmpty(), field);
          drawFix();
        },
        pictures: () => tiled(current(), field),
        size: () => layout(),
      },
      ...more,
    });
    field.fill(drafts.get(t.id)?.text ?? '', drafts.get(t.id));
    field.say(drafts.get(t.id)?.why);
    return field;
  };
  // Only the author changes the document, so the button goes while the text names people.
  const drawFix = () => { if (card?.fix) card.fix.hidden = !card.isAnswered || card.field.isShared(); };

  const drawFoot = (t, waits) => {
    if (isGuest()) return drawGuestFoot(t, waits);
    const isResolved = t.state === 'resolved';
    const state = `${isResolved}`;
    if (card.footState !== state) {
      card.footState = state;
      card.field = null;
      if (isResolved) {
        card.fix = null;
        card.foot.replaceChildren(label('Resolved', 'check'), P.make('span', 'review-space'), once('Reopen', 'reopen', { thread: t.id }));
      } else {
        const field = replyField(t);
        card.field = field;
        card.resolve = once('Resolve', 'resolve', { thread: t.id }, { icon: 'check' });
        card.fix = P.button('Fix this', () => field.fix(), { className: 'btn primary' });
        card.foot.replaceChildren(P.avatar('person'), field.el, card.fix, card.resolve);
      }
    }
    if (!isResolved) {
      block(card.field, t, waits);
      card.resolve.disabled = waits;
      // Looks good closes a thread whose change waits for a look.
      card.resolve.hidden = t.check === true;
      const isAnswered = !waits && !runs(t) && !t.check && !P.edit.isRunning(t.edit) && t.messages.at(-1)?.by === 'agent';
      card.field.answered(isAnswered);
      card.isAnswered = isAnswered;
      drawFix();
      card.fix.disabled = offline !== '' || t.fix != null;
      card.fix.title = offline || (t.fix?.words ?? 'Ask the author to change the document');
      card.foot.hidden = t.check === true && !waits && card.replying !== t.edit?.id && card.field.isEmpty();
    } else {
      card.foot.hidden = false;
      card.foot.querySelector('button').disabled = false;
    }
  };

  const row = (t) => {
    const isOpen = t.id === open;
    const el = P.button(P.make('span', 'review-first', firstWords(t)), () => show(isOpen ? null : t.id), { icon: isOpen ? 'down' : t.check ? 'edit' : t.state === 'resolved' ? 'check' : 'bubble', className: 'review-row' });
    el.dataset.threads = t.id;
    el.dataset.target = `thread:${t.id}`;
    el.setAttribute('aria-expanded', String(isOpen));
    if (t.unread > 0) el.append(P.make('i', 'review-dot'));
    if (t.check) el.append(P.make('span', 'review-check', P.edit.check));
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
      card.at = placeCard(card.el, card.lost, t.place, P.locateThread(t));
      drawPosts(t);
      drawStatus(t, waits);
      card.people.replaceChildren(...P.people.rows(t, once));
      drawFoot(t, waits);
      card.field?.fit();
      for (const field of card.notes.values()) field.fit();
    }
    if (author && !isGuest()) for (const d of drafts.values()) if (d.kind !== 'noteEdit' && !shown.has(d.key) && !fields.has(d.key)) makeField(d);
    for (const f of fields.values()) block(f.field);
    keepShown();
    if (moved) card?.field?.focus();
    P.version.drawn(card?.at, shown);
    layout();
  };

  P.openCard = () => card?.el;
  P.cardOf = (thread) => (card?.thread === thread ? card : null);
  P.threadOpen = () => card?.thread;
  P.draw = draw;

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

  // What the list of the app says of a thread. What the person has to look at comes first.
  const wordOf = (t, isLost) => {
    if (t.check) return P.edit.check;
    if (runs(t)) return t.answer.state === 'asked' ? 'Asking Claude…' : 'Answering';
    if (waitsOf(t.id).length) return sending(t.id);
    return t.state === 'resolved' ? 'Resolved' : P.edit.line(t.edit, isLost) || P.people.line(t) || P.notes.line(t) || '';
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
      const at = t.id === open && card ? card.at : P.locateThread(t);
      const first = at.isGone ? at.after && { top: lastLine(at.after).top } : at.figure ? at.figure.getBoundingClientRect() : at.range && [...at.range.getClientRects()].find((r) => r.width > 0);
      const top = first ? first.top + window.scrollY : 0;
      const isLost = !at.range && !at.isGone;
      lines.push({ thread: t.id, words: firstWords(t), count: countOf(t), state: wordOf(t, isLost), check: t.check === true, top: Math.round(top), lost: isLost, rank: at.range || at.isGone ? [at.top, at.start] : [Infinity, 0] });
      if (!first) continue;
      const spot = markSpot(at.after, first.top, 40);
      const near = spots.find((s) => Math.abs(s.top - spot.top) < lineHeight);
      if (near) near.threads.push(t);
      else spots.push({ ...spot, after: at.after, line: first.top, threads: [t] });
    }
    swap(marks, () => spots.forEach(mark));
    marks.append(...P.notes.dots(path, column().left));
    P.notes.report();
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
    paint('review-open', [card?.at.figure ? null : card?.at.range, card?.original?.range].filter(Boolean));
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
    P.nav.tell('esc', { takes: P.hasMenu() || card != null || P.version.isOpen() || [...fields.values()].some((f) => f.field.hasFocus()) });
    // The newest answer, which can stand above an older one: each stands behind its own question.
    const last = card && all().get(open)?.messages.filter((m) => !['person', 'you'].includes(m.by)).reduce((a, b) => (a && Date.parse(a.at) > Date.parse(b.at) ? a : b), null);
    const isSeen = last && !C.lightbox.isOpen() && P.nav.isInView(card.made.get(last.id)?.el);
    P.nav.tell('seen', isSeen ? { thread: open, message: last.id } : {});
  };
  for (const name of ['focusin', 'focusout', 'mouseup', 'keyup', 'scroll']) addEventListener(name, () => setTimeout(report), { capture: true, passive: true });

  const mark = ({ after, line, threads: group }) => {
    const isOpen = group.some((t) => t.id === open);
    const [t] = group;
    const resolved = group.every((x) => x.state === 'resolved');
    const check = group.find((x) => x.check);
    const people = check || group.length > 1 || resolved ? null : P.people.mark(t);
    const note = people ?? (check || group.length > 1 ? null : P.notes.mark(t, countOf(t)));
    const count = countOf(t);
    const label = check ? P.edit.check : note ? note.label : group.length > 1 ? `${group.length} threads` : resolved ? '' : String(count);
    const words = isOpen ? 'Collapse conversation' : note ? note.title : resolved ? 'Resolved' : group.length > 1 ? `${group.length} threads` : `${count} message${count === 1 ? '' : 's'}`;
    const title = check && !isOpen ? `${P.edit.check} · ${words}` : words;
    const unread = group.some((x) => x.unread > 0);
    const el = P.button(label, () => show(isOpen ? null : (check ?? group.find((x) => x.unread > 0) ?? t).id), { icon: check ? 'edit' : isOpen ? 'bubble' : resolved ? 'check' : note ? note.icon : 'bubble', className: 'review-mark' });
    el.classList.toggle('check', check != null);
    if (unread) el.prepend(P.make('i', 'review-dot'));
    el.classList.toggle('replied', !isOpen && people != null && !people.icon);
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
    P.version.fold();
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
    if (t && P.people.has(t)) P.keepFocus(() => card.people.replaceChildren(...P.people.rows(t, once)));
    if (P.edit.isRunning(t?.edit)) P.keepFocus(() => drawEdit(t));
  }, 20_000);

  // ---- What the app says

  const apply = (state) => {
    ({ author, threads } = state);
    offline = state.offline ?? '';
    P.learn(threads);
    P.notes.take(author);
    P.people.learn(author);
    drawEnded();
    if (card) card.problem = '';
    draw();
    showBubble();
    if (!isGuest() || !isArriving || !threads.length) return;
    isArriving = false;
    go(threads[0].id);
  };

  // The passage goes with the access, also when the page under it is late.
  const gone = P.make('p', 'review review-gone');
  const drawEnded = () => {
    const words = author?.ended ?? '';
    document.body.classList.toggle('review-ended', words !== '');
    gone.textContent = words;
    if (!words) gone.remove();
    else if (C.doc.firstChild !== gone) C.doc.prepend(gone);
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
    if (path !== document) isArriving = true;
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
  const fieldOf = (key) => fields.get(key)?.field ?? card?.notes.get(key) ?? (card?.thread === key ? card.field : null);
  const returned = (was, text, d) => {
    const held = card?.el.contains(document.activeElement) || fields.get(d.key)?.field.hasFocus();
    const old = sent.get(was);
    sent.delete(was);
    const field = fieldOf(d.key);
    const typed = field ? { text: field.text(), to: field.to(), whole: field.whole() } : drafts.get(d.key) ?? { text: '' };
    const { text: words, to } = P.people.joined({ text, to: old?.to }, typed);
    // The box was for one of the two texts, and nobody saw it with the other.
    const whole = text && typed.text ? '' : (text ? old?.whole : typed.whole) ?? '';
    const next = { ...d, text: words, to, whole };
    drafts.set(d.key, next);
    field?.fill(words, next);
    field?.say(d.why);
    draw();
    if (held) fieldOf(d.key)?.focus();
    if (words !== d.text || JSON.stringify(to) !== JSON.stringify(d.to ?? []) || whole !== (d.whole ?? '')) keep(next, words, false);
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
    card?.notes.get(key)?.el.remove();
    card?.notes.delete(key);
    if (card?.thread === key) card.field?.fill('');
    draw();
  };

  // The card in view that the person works in, or else the open one, or else a field with a draft. It stays where it is when the text around
  // it changes.
  P.inHand = () => [document.activeElement?.closest?.('.review:not(.review-version, .review-change)'), card?.el, ...[...fields.values()].map(({ el }) => el)].find((el) => {
    const box = el?.getBoundingClientRect();
    return box && box.bottom > 0 && box.top < window.innerHeight;
  });

  // A new body drops the cards. They go back as they are, so a field keeps its text, its cursor and its undo. The result is where the page
  // must scroll: the open card, or else the block at the top of the screen, stays where the person sees it.
  C.hooks.keepReview = () => {
    const active = document.activeElement?.closest?.('.review') ? document.activeElement : null;
    const range = active && 'selectionStart' in active ? [active.selectionStart, active.selectionEnd] : null;
    const held = P.inHand();
    const top = held?.getBoundingClientRect().top;
    const chosen = author ? P.describe(getSelection()) : null;
    const { sum } = C.doc.dataset;
    const turn = author ? P.version.turn() : null;
    return () => {
      P.changed();
      if (!author) return null;
      const first = turn?.();
      for (const f of fields.values()) f.at = placeCard(f.el, f.lost, f.place, P.locate(f.place, f.sum));
      draw();
      if (active) active.focus({ preventScroll: true });
      if (range) active.setSelectionRange(...range);
      const words = chosen && P.locate(chosen, sum).range;
      if (words) {
        getSelection().removeAllRanges();
        getSelection().addRange(words);
      }
      showBubble();
      const now = held ? { el: held, top } : first;
      return now && window.scrollY > 0 ? Math.round(window.scrollY + now.el.getBoundingClientRect().top - now.top) : null;
    };
  };

  // Shows the passage with its card, or as much of both as the window can hold. A card under a long table can stand too far from its passage.
  const reveal = (passage, box) => {
    const edge = P.version.height();
    const gap = 8 + edge;
    const view = window.innerHeight;
    const least = Math.min(box.height, 80);
    const top = passage != null && box.top + least - passage <= view - 2 * gap ? passage : box.top;
    if (top >= edge && box.bottom <= view) return;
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
  P.go = go;

  const step = (delta) => {
    const thread = P.nav.next(lines, open, delta);
    if (thread) go(thread);
  };

  // One step back: a menu, the choice of a new place, then the field, the card and the comparison. False: there was nothing to leave.
  const dismiss = () => {
    if (P.closeMenu(true) || P.version.stopChoice()) return true;
    const field = [card?.field, ...(card?.notes.values() ?? []), ...[...fields.values()].map((f) => f.field)].find((f) => f?.hasFocus());
    if (field) field.el.querySelector('textarea').dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
    else if (card) show(null);
    else return P.version.close();
    return true;
  };

  const pictures = (key, tiles) => {
    P.pictures.set(key, tiles);
    fieldOf(key)?.pictured();
  };

  // Another document comes to this page, and nothing here is about it.
  const reset = () => {
    [author, threads, keptShown] = [null, [], ''];
    drawEnded();
    P.version.reset();
    P.forget();
    restore({ drafts: [], sent: [] }, '');
  };

  C.review = { reviewed: () => P.notes.reviewed(path), apply, append, restore, settled, returned, refused, dropped, pictures, go, step, dismiss, later: () => card?.field?.later(), reset, latest: P.version.latest, undone: P.version.undone, original: (thread, html, sum) => P.version.original(all().get(thread), html, sum) };
})();
