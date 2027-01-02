// The people of a conversation: the names that a person picks with @ in a field, who gets a question, and who waits for an answer.
// A picked name is a place in the text with the id of its person. A name that is typed or pasted is only text and calls nobody.
(() => {
  const C = window.clubmate;
  const P = C.reviewParts;
  const author = 'author';
  const agent = 'Claude';
  const nobody = 'No other people in this workspace.';
  const cannot = 'Only the reviewer can invite people.';
  // The word at the cursor that starts with @, after a space or at the start of a line.
  const asking = /(?:^|[\s(])@([\p{L}\p{N}_.-]*)$/u;

  let people = [];
  let isGuest = false;
  // Who can be asked here. A guest invites nobody.
  const learn = (facts) => {
    people = facts?.people ?? [];
    isGuest = facts?.guest === true;
  };

  const and = (names) => (names.length < 2 ? names.join('') : `${names.slice(0, -1).join(', ')} and ${names.at(-1)}`);
  // Each person once, in the order of the text, and the author after them.
  const audience = (text, to) => {
    const seen = new Map();
    for (const { person, start, end } of to ?? []) if (!seen.has(person)) seen.set(person, person === author ? agent : text.slice(start, end));
    const hasAuthor = seen.delete(author);
    const names = [...seen.values()];
    const all = hasAuthor ? [...names, agent] : names;
    return {
      count: names.length, isSilent: names.length > 0 && !hasAuthor, all: and(all),
      short: names.length === 0 ? '' : all.length > 2 ? `${all[0]} +${all.length - 1}` : and(all),
    };
  };

  // ---- The ranges

  // The text went from `old` to `now`, and the cursor stands after the change. A name lives on only when no letter of it was touched.
  const moved = (to, old, now, cursor) => {
    if (!to.length || old === now) return to;
    let tail = Math.min(now.length - cursor, old.length);
    while (tail > 0 && old.slice(old.length - tail) !== now.slice(now.length - tail)) tail -= 1;
    let head = 0;
    const most = Math.min(old.length, now.length) - tail;
    while (head < most && old[head] === now[head]) head += 1;
    const end = old.length - tail;
    const by = now.length - old.length;
    return to.flatMap((m) => {
      if (m.end <= head) return [m];
      const next = { ...m, start: m.start + by, end: m.end + by };
      return m.start >= end && now.slice(next.start, next.end) === old.slice(m.start, m.end) ? [next] : [];
    });
  };
  const shifted = (to, by) => (to ?? []).map((m) => ({ ...m, start: m.start + by, end: m.end + by }));
  // The text of one draft over that of another, as the app joins them too.
  const gap = '\n\n';
  const joined = (first, second) => (first.text && second.text
    ? { text: first.text + gap + second.text, to: [...(first.to ?? []), ...shifted(second.to, first.text.length + gap.length)] }
    : first.text ? { text: first.text, to: first.to ?? [] } : { text: second.text, to: second.to ?? [] });
  // The app keeps the spaces at the ends, and a question goes without them.
  const trimmed = (text, to) => ({ text: text.trim(), to: shifted(to, text.trimStart().length - text.length) });

  // A text with its names marked.
  const marked = (text, to) => {
    const out = [];
    let at = 0;
    for (const { start, end } of to ?? []) {
      if (start < at || end <= start || end > text.length) continue;
      out.push(text.slice(at, start), P.make('span', 'review-token', text.slice(start, end)));
      at = end;
    }
    out.push(text.slice(at));
    return out.filter((part) => part !== '');
  };

  // ---- The names in a field

  let count = 0;
  // `changed` hears of a name that came or went while the text stayed as it was.
  const names = (input, changed) => {
    let to = [];
    let old = input.value;
    const under = P.make('div', 'review-under');
    under.setAttribute('aria-hidden', 'true');
    const box = P.make('div', 'review-typing', under, input);
    const list = P.make('div', 'review-names');
    list.id = `review-names-${count += 1}`;
    list.hidden = true;
    const line = P.make('div', 'review-hint', cannot);
    line.setAttribute('role', 'status');
    line.hidden = true;
    let rows = [];
    let chosen = 0;
    // The @ whose list the person closed.
    let closed = -1;
    let opened = {};

    const draw = () => {
      input.classList.toggle('tokened', to.length > 0);
      // The last empty line of a text has no height without a character.
      under.replaceChildren(...(to.length ? [...marked(input.value, to), '\u200b'] : []));
    };
    const word = () => {
      if (input.selectionStart !== input.selectionEnd) return null;
      const end = input.selectionStart;
      const found = asking.exec(input.value.slice(0, end));
      if (!found) return null;
      const start = end - found[1].length - 1;
      return to.some((m) => m.start < end && m.end > start) ? null : { start, end, query: found[1].toLowerCase() };
    };
    const close = () => {
      if (list.hidden) return false;
      list.hidden = true;
      rows = [];
      input.removeAttribute('aria-activedescendant');
      input.setAttribute('aria-expanded', 'false');
      changed(false);
      return true;
    };
    const choose = (at) => {
      chosen = (at + rows.length) % rows.length;
      rows.forEach(({ el }, i) => el.setAttribute('aria-selected', String(i === chosen)));
      rows[chosen].el.scrollIntoView({ block: 'nearest' });
      input.setAttribute('aria-activedescendant', rows[chosen].el.id);
    };
    const pick = ({ person, handle }) => {
      const at = word();
      if (!at) return close();
      input.focus({ preventScroll: true });
      input.setSelectionRange(at.start, at.end);
      // The system keeps this in its undo. The next letter must not touch the name, so a space comes with it.
      document.execCommand('insertText', false, `${handle} `);
      to = [...to, { person, start: at.start, end: at.start + handle.length }].sort((a, b) => a.start - b.start);
      draw();
      close();
      changed(true);
    };
    const open = (at) => {
      const fits = (...words) => words.some((w) => w?.toLowerCase().split(/\s+/).some((part) => part.startsWith(at.query)) || w?.toLowerCase().startsWith(at.query));
      const found = people.filter((p) => fits(p.handle, p.name)).map((p) => ({ person: p.id, handle: `@${p.handle}`, name: p.name, what: 'Workspace' }));
      if (fits(agent)) found.push({ person: author, handle: `@${agent}`, what: 'Author' });
      if (!found.length) return close();
      rows = found.map((row, i) => {
        const el = P.make('div', 'review-name', P.avatar(row.person === author ? 'agent' : 'guest', row.handle), P.make('span', '', row.person === author ? agent : row.handle), P.make('span', 'review-menu-detail review-menu-label', row.name ?? ''), P.make('span', 'review-menu-detail', row.what));
        el.id = `${list.id}-${i}`;
        el.setAttribute('role', 'option');
        el.addEventListener('mousemove', () => { if (chosen !== i) choose(i); });
        el.addEventListener('mousedown', (event) => event.preventDefault());
        el.addEventListener('click', () => pick(row));
        return { ...row, el };
      });
      list.replaceChildren(...rows.map(({ el }) => el), ...(people.length ? [] : [P.make('div', 'review-names-none', nobody)]));
      opened = at;
      const wasHidden = list.hidden;
      list.hidden = false;
      input.setAttribute('aria-expanded', 'true');
      choose(0);
      if (wasHidden) changed(false);
      return true;
    };
    // `isTyped`: a paste opens nothing, so the Return after it picks nobody.
    const look = (isTyped) => {
      const at = word();
      if (isGuest) {
        if (line.hidden === (at != null)) {
          line.hidden = at == null;
          changed(false);
        }
        return;
      }
      if (!at || at.start !== closed) closed = -1;
      // The release of an arrow key comes here too, and it must not move the choice back.
      if (at && !list.hidden && at.start === opened.start && at.query === opened.query) return;
      if (!at || closed >= 0) close();
      else if (isTyped || !list.hidden) open(at);
    };
    const typed = (event) => {
      to = moved(to, old, input.value, input.selectionStart);
      old = input.value;
      draw();
      look(!/^insertFrom/.test(event?.inputType ?? ''));
    };

    if (!isGuest) {
      input.setAttribute('role', 'combobox');
      input.setAttribute('aria-autocomplete', 'list');
      input.setAttribute('aria-expanded', 'false');
      input.setAttribute('aria-controls', list.id);
      list.setAttribute('role', 'listbox');
      list.setAttribute('aria-label', 'People');
    }
    // One press at the edge of a name takes all of it.
    input.addEventListener('beforeinput', (event) => {
      const at = input.selectionStart;
      if (at !== input.selectionEnd || !/^deleteContent(Back|For)ward$/.test(event.inputType)) return;
      const m = to.find(event.inputType === 'deleteContentBackward' ? ({ end }) => end === at : ({ start }) => start === at);
      if (!m) return;
      // The browser has taken its range already, so the press goes on as a deletion of the selection.
      event.preventDefault();
      input.setSelectionRange(m.start, m.end);
      document.execCommand('delete');
    });
    for (const name of ['keyup', 'mouseup']) input.addEventListener(name, () => look(false));
    input.addEventListener('blur', () => {
      close();
      line.hidden = true;
    });
    return {
      box,
      list: P.make('div', '', list, line),
      typed,
      look,
      to: () => to,
      isOpen: () => !list.hidden,
      fill: (next) => {
        to = (next ?? []).filter(({ start, end }) => input.value[start] === '@' && end <= input.value.length);
        old = input.value;
        draw();
        close();
      },
      // The list takes these keys before the field does.
      key: (event) => {
        if (list.hidden) return false;
        const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
        if (event.key === 'Escape') {
          closed = word()?.start ?? -1;
          close();
        } else if (event.key === 'Enter' && !event.shiftKey && !event.altKey && !event.metaKey && !event.ctrlKey) pick(rows[chosen]);
        else if (step) choose(chosen + step);
        else return false;
        return true;
      },
    };
  };

  // ---- What the people who get a question see

  const share = 'They’ll see the passage, thread and all pictures, including old ones.';
  // `place` is the passage in the version on the screen, or null. The box stands for that version only, so a newer one clears it.
  const sharing = (place, changed) => {
    let sum = '';
    const box = P.make('input');
    box.type = 'checkbox';
    const why = P.make('span', 'review-share-why');
    const label = P.make('label', 'review-scope', box, 'Include whole document');
    const el = P.make('div', 'review-share', P.make('span', '', share), P.make('span', 'review-space'), label, why);
    el.hidden = true;
    const get = () => (sum !== '' && sum === C.doc.dataset.sum && place() ? sum : '');
    box.addEventListener('change', () => {
      sum = box.checked ? C.doc.dataset.sum : '';
      changed();
    });
    return {
      el,
      get,
      // What the person sees in the box.
      isOn: () => box.checked,
      set: (next) => { sum = next ?? ''; },
      draw: (isShown) => {
        el.hidden = !isShown;
        if (!isShown) return;
        const can = place() != null;
        box.checked = get() !== '';
        box.disabled = !can;
        why.textContent = can ? '' : 'The passage is not in this version.';
      },
    };
  };

  // ---- Who waits and who answered

  const since = (at, now = Date.now()) => {
    const age = now - new Date(at);
    const [min, hour, day] = [60_000, 3_600_000, 86_400_000];
    const many = (n, word) => `${n} ${word}${n === 1 ? '' : 's'}`;
    if (age < min) return '';
    return age < hour ? `${Math.floor(age / min)} min` : age < day ? many(Math.floor(age / hour), 'hour') : many(Math.floor(age / day), 'day');
  };
  // A row for each person, in the order of the questions. A row never moves, so a second click on Take back cannot reach another person.
  const rows = (t, once) => (t.people?.guests ?? []).map((g) => {
    const label = P.make('span', 'review-label');
    const row = P.make('div', 'review-status review-person', label);
    if (g.state === 'waiting') {
      const age = since(g.since);
      label.innerHTML = P.icon('clock');
      label.append(g.words + (age && ` · ${age}`));
    } else label.append(g.words);
    if (g.state === 'waiting' || g.state === 'reads') {
      const back = once('Take back', 'takeBack', { thread: t.id, person: g.person }, { className: 'btn' });
      back.dataset.target = `takeBack:${g.person}`;
      back.title = `Take the question back. @${g.handle} can no longer open this thread.`;
      row.append(back);
    } else row.append(P.make('span', '', g.state === 'left' ? 'Access ended' : P.ago(g.since)));
    return row;
  });
  const has = (t) => (t.people?.guests ?? []).length > 0;
  // The words of the list of the app, and of the mark in the margin.
  const line = (t) => [t.people?.replied, t.people?.waiting?.words].filter(Boolean).join(' · ');
  const mark = (t) => {
    if (t.people?.replied) return { label: t.people.replied, title: line(t) };
    return t.people?.waiting ? { label: t.people.waiting.short, title: t.people.waiting.words, icon: 'clock' } : null;
  };

  P.people = { learn, audience, joined, trimmed, marked, names, sharing, rows, has, line, mark };
})();
