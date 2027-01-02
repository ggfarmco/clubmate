// What a person keeps for themselves: notes that wait for Send N notes, and which blocks they read. The core says what is sent and who gets it.
(() => {
  const C = window.clubmate;
  const P = C.reviewParts;

  // ---- Notes

  const states = {
    waiting: 'Queued', handed: 'Queued', working: 'Answering', stopped: 'The author was stopped', unsure: 'The notes may have been sent',
  };
  const runs = new Set(['waiting', 'handed', 'working']);
  // A batch that failed with a way on is in the session of the author. Without one it never got there.
  const stateOf = (batch) => states[batch.state] ?? (batch.state === 'failed' && batch.acts ? 'The author could not finish' : 'Not sent');
  const wordsOf = (batch) => {
    if (batch.state === 'working') return batch.words || batch.activity || stateOf(batch);
    if (runs.has(batch.state)) return batch.words || stateOf(batch);
    return batch.words ? `${stateOf(batch)}. ${batch.words}` : stateOf(batch);
  };
  const sendLabel = (count) => `Send ${count} note${count === 1 ? '' : 's'}`;
  const scope = (notes) => notes.refusal?.words ?? `To ${notes.title || 'Untitled session'}${notes.pictures ? ` · ${notes.pictures} picture${notes.pictures === 1 ? '' : 's'}` : ''}`;

  let notes = null;
  const has = (batch, id) => batch?.items?.includes(id) === true;

  const actsOf = (t, context) => (notes.batch.acts ?? []).map((act) => (act === 'cancel'
    ? context.once('Cancel', 'cancelEdit', { thread: t.id, edit: notes.batch.id })
    : context.once('Open session', 'openSession', { thread: t.id })));

  // `saved` is the digest that the note had when its field came. Other words of another device stand above the field then.
  const draw = (post, m, context) => {
    const { t, isEditing } = context;
    post.note ??= { el: P.make('div', 'review-note') };
    const { note } = post;
    // A new row would take the menu of sessions away from under the pointer.
    const isHeld = P.hasMenu() && note.el.querySelector('.review-menu') != null;
    if (!isEditing) opened.delete(m.id);
    else if (!opened.has(m.id)) opened.set(m.id, context.isMoved ? '' : m.digest);
    const isHidden = isEditing && opened.get(m.id) === m.digest;
    for (const el of [post.words, post.el.querySelector('.review-pictures')]) if (el) el.hidden = isHidden;

    const isPrivate = m.note === 'private';
    const isLast = t.messages.findLast((other) => other.note === m.note)?.id === m.id;
    const label = P.make('span', 'review-label');
    label.innerHTML = P.icon('note');
    label.append(isPrivate ? 'Only you' : has(notes?.batch, m.id) ? wordsOf(notes.batch) : 'Sent');
    const row = P.make('div', 'review-note-row', label, P.make('span', 'review-space'));
    const lines = [];
    // A note without a digest is still on its way to the computer.
    if (isPrivate && m.digest && !context.isSaving && !isEditing) {
      const edit = P.button('Edit', context.edit, { className: 'btn quiet' });
      edit.dataset.target = `edit:${m.id}`;
      row.append(edit);
      if (isLast && notes?.count) {
        const send = context.once(sendLabel(notes.count), 'sendNotes', () => ({ thread: t.id, batch: context.id('b'), notes: notes.items, session: notes.session ?? '' }), { className: 'btn' });
        send.disabled = context.offline !== '' || notes.refusal != null;
        send.title = context.offline || (notes.refusal?.words ?? '');
        row.append(send);
        if (notes.refusal) {
          const choose = context.choose();
          // The field of the reply can have a button with the same words.
          for (const el of choose) el.querySelector('button').dataset.target = 'note-session';
          lines.push(P.make('div', 'review-note-line', notes.refusal.words, ...choose));
        }
        else lines.push(P.make('div', 'review-note-line', scope(notes)));
        if (has(notes.batch, m.id)) lines.unshift(P.make('div', 'review-note-line', wordsOf(notes.batch)));
      }
    } else if (!isPrivate && isLast && has(notes?.batch, m.id)) {
      row.append(...actsOf(t, context));
    }
    note.el.hidden = isEditing;
    if (!isHeld) note.el.replaceChildren(row, ...lines);
    const body = post.words.parentNode;
    if (body.lastElementChild !== note.el) body.append(note.el);
  };
  const opened = new Map();

  // A thread with nothing but notes has no count to show.
  const mark = (t, count) => (count === 0 && t.state !== 'resolved' ? { label: 'Note', title: 'Saved note · Only you', icon: 'note' } : null);
  const line = (t) => {
    if (t.messages.some((m) => m.note === 'private')) return 'Private note';
    return t.messages.some((m) => has(notes?.batch, m.id)) ? stateOf(notes.batch) : '';
  };

  // ---- What changed since the person read it

  let read = null;
  let blocks = null;
  let changes = null;
  const folder = (path) => path.slice(0, path.lastIndexOf('/'));

  // A new body has new elements, also when its words are the same.
  const blocksOf = (path) => {
    if (blocks?.path !== path || blocks.sum !== C.doc.dataset.sum || !blocks.list.every(({ el }) => el.parentNode === C.doc)) {
      blocks = { path, sum: C.doc.dataset.sum, list: C.reviewBlocks.blocksOf(C.doc, folder(path)) };
      changes = null;
    }
    return blocks.list;
  };

  // The blocks with a dot, by number. Text that is gone has no block, so the one that stands in its place has the dot.
  const changesOf = (now) => {
    const { pairs, added, removed } = C.reviewBlocks.compare((read.blocks ?? []).map((sign) => ({ sign })), now);
    const dots = new Map(added.map((i) => [i, 'Changed since you read it']));
    for (const gone of removed) {
      const next = pairs.find(([i]) => i > gone)?.[1];
      const at = next ?? now.length - 1;
      if (now.length && !dots.has(at) && !dots.has(at - 1)) dots.set(at, next == null ? 'Text after this was removed since you read it' : 'Text before this was removed since you read it');
    }
    return { dots, isSame: added.length + removed.length === 0 };
  };

  // Left of the text: the marks of the threads are on the right.
  const dots = (path, left) => {
    if (!read) return [];
    const now = blocksOf(path);
    changes ??= changesOf(now);
    return [...changes.dots].map(([i, words]) => {
      const { el } = now[i];
      const style = getComputedStyle(el);
      const dot = P.make('span', 'review-dot review-changed');
      dot.title = words;
      dot.setAttribute('role', 'img');
      dot.setAttribute('aria-label', words);
      dot.style.left = `${left - 14 + window.scrollX}px`;
      dot.style.top = `${el.getBoundingClientRect().top + window.scrollY + parseFloat(style.paddingTop) + (parseFloat(style.lineHeight) || 20) / 2 - 3}px`;
      return dot;
    });
  };

  // The list of the app has these words too.
  const report = () => P.nav.tell('kept', {
    isRead: read != null && changes?.isSame === true, batch: notes?.batch ? wordsOf(notes.batch) : '',
    send: notes?.count ? sendLabel(notes.count) : '', scope: notes?.count ? scope(notes) : '',
  });

  const reviewed = (path) => P.tell('reviewed', { sum: C.doc.dataset.sum, blocks: blocksOf(path).map(({ sign }) => sign) });

  const take = (author) => {
    notes = author?.notes ?? null;
    if (JSON.stringify(read) !== JSON.stringify(author?.reviewed ?? null)) changes = null;
    read = author?.reviewed ?? null;
  };

  P.notes = { take, draw, mark, line, dots, report, reviewed };
})();
