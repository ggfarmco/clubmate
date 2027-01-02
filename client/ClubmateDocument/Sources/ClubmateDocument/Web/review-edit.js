// A change that the author of the document made, or is about to make, for a thread. The core decides the state and the buttons, and this part
// has their words and their look.
(() => {
  const P = window.clubmate.reviewParts;
  const longWait = 120_000;
  const most = 12;

  const states = {
    waiting: 'Queued',
    handed: 'Queued',
    working: 'Editing the file…',
    answered: 'The file did not change',
    failed: 'The change failed',
    stopped: 'The author was stopped',
    unread: 'Clubmate could not read the file',
    noRight: 'You may not write to this session',
    unsure: 'The request may have been sent',
    overlap: 'Same passage changed',
    lost: 'Place changed',
    closed: 'The author’s session is closed.',
    undone: 'The change was undone',
  };
  const runs = new Set(['waiting', 'handed', 'working']);
  const over = new Set(['saved', 'answered', 'undone']);
  // A reason beside these states would say the same again.
  const whole = new Set(['unread', 'closed', 'noRight']);

  const again = ({ id }) => ({ next: id('e'), shown: window.clubmate.doc.dataset.sum });
  // The buttons by the names of the core: the words, what the app is asked for, and what goes with it.
  const presses = {
    cancel: ['Cancel', 'cancelEdit'],
    openSession: ['Open session', 'openSession'],
    retry: ['Retry', 'retryEdit', again],
    again: ['Send again', 'retryEdit', again],
    accept: ['Looks good', 'accept'],
    undo: ['Undo change', 'undo'],
  };
  // What the comparison of two versions does on the page itself. A button stands here only when that part has it.
  const views = { show: 'Show change', original: 'View original', place: 'Select new place' };
  const primary = new Set(['accept', 'compare']);

  // Work that stopped or failed can have changed the file before. It shows its sides too, but the line says what happened.
  const isSaved = (edit) => edit?.state === 'saved' && edit.before != null && edit.after != null;

  const now = (at) => P.ago(at).replace(/^(Just now|Yesterday)/, (word) => word.toLowerCase()).replace(/^\d\d:/, 'at $&').replace(/^\d+ [A-Z]/, 'on $&');
  const since = (at) => (at ? Date.now() - new Date(at) : 0);
  const places = (count, other) => `${count} ${other ? 'other ' : ''}place${count === 1 ? '' : 's'} changed`;

  const wordsOf = (edit) => {
    const said = edit.words ?? '';
    const state = states[edit.state] ?? '';
    if (edit.state === 'working' && !said) {
      const age = since(edit.startedAt);
      return age < longWait ? state : `${edit.activity || state.replace('…', '')} · ${Math.floor(age / 60_000)} min`;
    }
    if (runs.has(edit.state) || whole.has(edit.state)) return said || state;
    if (edit.state === 'answered' && edit.others) return `This passage did not change · ${places(edit.others, true)}`;
    return said ? `${state}. ${said}` : state;
  };

  // The label stands beside a text that can be long, so it folds as an answer does.
  const side = (id, name, view, kind, changed) => {
    const text = P.make('div', 'review-side-text');
    if (view.html) text.innerHTML = view.html;
    else if (view.nodes?.length) text.append(...view.nodes);
    else if (view.text) text.textContent = view.text + (view.cut ? '…' : '');
    text.classList.toggle('plain', !view.html && !view.nodes?.length);
    if (!view.html && !view.text && !view.nodes?.length) text.append(P.make('i', '', view.none ?? 'Removed'));
    const el = P.make('div', '', text);
    return { el: P.make('div', `review-side ${kind}`, P.make('b', '', name), el), fold: () => P.long.fold(`${id} ${name}`, { words: text, el }, changed, most) };
  };

  // `own` is the text of this request, and `quote` is the passage that it is about.
  const sidesOf = (edit, { own, quote, here, compared }) => {
    if (edit.state === 'overlap') {
      const rival = { text: edit.rival?.text, none: 'A request of another person' };
      return compared
        ? [['Earlier', rival, ''], ['Yours', { text: own, none: 'Picture' }, ''], ['Now', { text: edit.clash?.now ?? here, none: 'The passage is gone' }, '']]
        : [['Earlier', rival, '']];
    }
    if (edit.state === 'lost') return compared ? [['Asked', { text: quote }, ''], ['Now', { text: edit.clash?.now ?? here, none: 'Not found in the document' }, '']] : [];
    if (!edit.before || !edit.after) return [];
    const sides = [['Before', { ...edit.before, none: 'Nothing stood here' }, 'before'], ['After', edit.after, 'after']];
    return edit.clash ? [...sides, ['Now', { text: edit.clash.now, none: 'The passage is gone' }, '']] : sides;
  };

  const notesOf = (edit) => [
    edit.clash && 'The passage changed after this edit, so nothing was undone.',
    edit.moved && 'The passage moved to another place.',
    edit.before && edit.others > 0 && places(edit.others, true),
  ].filter(Boolean);

  const buttonsOf = (t, context) => {
    const { edit } = t;
    const quiet = [];
    const late = [];
    const main = [];
    for (const act of edit.acts ?? []) {
      const look = { className: primary.has(act) && !(act === 'compare' && context.compared) ? 'btn primary' : 'btn quiet' };
      if (act === 'reply') late.push(P.button('Reply', context.reply, { className: 'btn quiet' }));
      else if (act === 'choose') quiet.push(...context.choose());
      else if (act === 'compare') main.push(P.button(context.compared ? 'Hide comparison' : 'Compare', context.compare, look));
      else if (views[act]) { if (P.compare[act]) quiet.push(P.button(act === 'original' && context.isOriginal ? 'Hide original' : views[act], () => P.compare[act](t), { className: 'btn quiet' })); }
      else if (presses[act]) {
        const [label, op, more] = presses[act];
        const words = act === 'cancel' && edit.state === 'overlap' ? 'Cancel request' : label;
        (primary.has(act) ? main : quiet).push(context.once(words, op, () => ({ thread: t.id, edit: edit.id, ...more?.(context) }), look));
      }
    }
    return { quiet, late, main };
  };

  const draw = (made, t, context) => {
    const { edit } = t;
    const sides = sidesOf(edit, context);
    const json = JSON.stringify([edit.id, sides]);
    if (made.json !== json) {
      made.json = json;
      made.sides = sides.map(([name, view, kind]) => side(edit.id, name, view, kind, context.changed));
      made.list.replaceChildren(...made.sides.map((s) => s.el));
    }
    made.list.hidden = sides.length === 0;
    const notes = notesOf(edit).map((words) => P.make('div', 'review-edit-note', words));
    made.notes.replaceChildren(...notes);
    const { quiet, late, main } = buttonsOf(t, context);
    const row = P.make('div', 'review-edit-row');
    if (isSaved(edit)) {
      row.append(...quiet, P.make('span', 'review-space'), ...late, ...main);
    } else {
      const label = P.make('span', 'review-label', wordsOf(edit));
      if (runs.has(edit.state)) label.insertAdjacentHTML('afterbegin', P.icon('clock'));
      label.classList.toggle('danger', edit.state === 'failed' || edit.state === 'unread');
      row.append(label, ...quiet, ...late, ...main);
    }
    made.row.replaceChildren(...(row.children.length > 1 || !isSaved(edit) ? [row] : []));
    made.el.classList.toggle('change', isSaved(edit));
  };

  const make = () => {
    const made = { el: P.make('div', 'review-edit'), list: P.make('div', 'review-sides'), notes: P.make('div'), row: P.make('div'), sides: [], json: '' };
    made.row.setAttribute('role', 'status');
    made.el.append(made.list, made.notes, made.row);
    made.fold = () => made.sides.forEach((s) => s.fold());
    return made;
  };

  P.edit = {
    make,
    draw,
    side,
    isSaved,
    isRunning: (edit) => runs.has(edit?.state),
    // When the change came, in place of the time of the answer.
    saved: (edit) => `Saved to file ${now(edit.endedAt)}`,
    check: 'Check edit',
    // What the list of the app says of a request that is not over. The others have no word. With `isLost` the list says itself that the place
    // of the thread changed.
    line: (edit, isLost) => (!edit || over.has(edit.state) || (isLost && edit.state === 'lost') ? '' : (states[edit.state] ?? '').replace(/\.$/, '')),
  };
})();
