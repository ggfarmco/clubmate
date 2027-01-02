// The field of a question and of a reply. Each change goes to the app, which keeps the text on its disk.
(() => {
  const C = window.clubmate;
  const P = C.reviewParts;

  // A new text of the document waits for the end of a word that an input method builds, since moving the field would break it.
  let composing = null;
  C.hooks.typed = () => composing?.promise;
  const composed = () => {
    composing?.resolve();
    composing = null;
  };

  // Nothing moves under a mouse button that is down, else the click misses what the person pressed. `P.steady` holds a change until it is up.
  let isDown = false;
  const held = new Set();
  const release = () => {
    if (!isDown) return;
    isDown = false;
    const late = [...held];
    held.clear();
    late.forEach((change) => change());
  };
  P.steady = (change) => {
    if (isDown) held.add(change);
    return isDown;
  };
  document.addEventListener('mousedown', (event) => {
    release();
    isDown = event.button === 0 && !event.ctrlKey;
    // The field keeps the focus, so a reply goes on after a press of a button.
    if (event.target.closest?.('.review button, .review-mark')) event.preventDefault();
  }, true);
  // The click comes right after mouseup, before the timer.
  for (const name of ['mouseup', 'dragend', 'blur']) addEventListener(name, (event) => { if (name !== 'blur' || event.target === window) setTimeout(release); }, true);
  addEventListener('mousemove', (event) => { if (event.buttons === 0) release(); }, true);

  // WebKit sends no blur for a field that leaves the page with the focus.
  let focused = null;
  const left = (input) => {
    if (focused !== input) return;
    focused = null;
    composed();
    P.tell('field');
  };
  P.checkFocus = () => queueMicrotask(() => { if (focused && document.activeElement !== focused) left(focused); });

  // The buttons of a card are new with each frame. The focus goes to the same button again, or to the field when that is gone.
  // Buttons of one kind can have equal words, so each of them names its target in `data-target`.
  const nameOf = (el) => el.dataset.target ?? el.getAttribute('aria-label') ?? el.textContent;
  let pressed = null;
  // The Return that was meant for a button that is gone must not send the words of the field.
  const settle = 600;
  let came = -settle;
  // A button that goes off with its press can lose the focus before the next frame comes.
  P.pressed = (el) => { if (document.activeElement === el) pressed = { root: el.closest('.review'), name: nameOf(el) }; };
  P.keepFocus = (change) => {
    const el = document.activeElement;
    const root = el?.matches('button') ? el.closest('.review') : null;
    const held = root ? { root, name: nameOf(el) } : pressed;
    pressed = null;
    change();
    // The field of a note goes to the new post of that note, and a move takes the focus.
    if (el?.matches('.review textarea') && el.isConnected) return el.focus({ preventScroll: true });
    const now = document.activeElement;
    if (!held?.root.isConnected || (now && now !== document.body && !now.disabled)) return;
    const same = [...held.root.querySelectorAll('button:enabled')].find((b) => nameOf(b) === held.name && b.checkVisibility());
    if (!same) came = performance.now();
    const rest = ['.review-foot textarea', 'textarea', '.review-foot button:enabled', '.review-edit button:enabled'].map((name) => held.root.querySelector(name));
    (same ?? rest.find((el) => el?.checkVisibility()))?.focus({ preventScroll: true });
  };

  // Tab goes through a card in the order of the screen, also when the system lets Tab stop only at text fields. ⌥Tab stops at the links too.
  const stopsOf = (root) => {
    const all = [...root.querySelectorAll('button:enabled, input:enabled, textarea, .review-words a[href], .review-side-text a[href]')].filter((el) => {
      const fold = el.closest('.folded');
      return el.checkVisibility() && !(fold && el.getBoundingClientRect().top >= fold.getBoundingClientRect().bottom);
    });
    // The style puts the errors of the pictures under the text.
    const late = all.filter((el) => el.closest('.review-picture-error'));
    const stops = all.filter((el) => !late.includes(el));
    stops.splice(stops.findIndex((el) => el.matches('textarea')) + 1, 0, ...late);
    return stops;
  };
  document.addEventListener('keydown', (event) => {
    if (event.key !== 'Tab' || event.metaKey || event.ctrlKey || event.isComposing || event.keyCode === 229) return;
    const el = document.activeElement;
    // The system finds a text field by itself. An open card without one starts at its first button.
    const start = el === document.body && !event.shiftKey ? P.openCard() : null;
    const isStart = start && P.nav.isInView(start) && !stopsOf(start).some((stop) => stop.matches('textarea'));
    const root = isStart ? start : el?.closest('.review');
    if (!root || el.closest('.review-menu')) return;
    const stops = stopsOf(root);
    const at = stops.indexOf(el);
    const rest = event.shiftKey ? stops.slice(0, Math.max(at, 0)).reverse() : stops.slice(at + 1);
    const next = rest.find((stop) => event.altKey || !stop.matches('a'));
    if (!next) return;
    event.preventDefault();
    next.focus({ preventScroll: true });
    next.scrollIntoView({ block: 'nearest' });
  }, true);

  // `save` makes it the field of a note that is there already: Save in the place of the other buttons, and `save.cancel` drops the text.
  // `guest` makes it the field of a person who was asked, and `guest.later` puts the question off. `place` is the passage on the screen.
  P.field = ({ key, placeholder, send, leave, changed, save, guest, place = () => null }) => {
    const el = P.make('div', 'review-editor');
    el.dataset.key = key;
    const tiles = P.make('div', 'review-tiles');
    const input = P.make('textarea');
    input.rows = 1;
    input.placeholder = placeholder;
    input.setAttribute('aria-label', placeholder);
    // The app stores what the person typed, so nothing may change the words.
    for (const name of ['autocorrect', 'autocapitalize']) input.setAttribute(name, 'off');
    input.spellcheck = false;
    const error = P.make('div', 'review-error');
    error.setAttribute('role', 'alert');
    error.hidden = true;
    const hint = P.make('div', 'review-hint');
    hint.hidden = true;
    const pictures = P.pictures;
    const ask = P.button(save ? 'Save' : guest ? 'Send' : 'Ask', () => submit(), { className: 'btn primary' });
    const fix = P.button('Fix this', () => submit('fix'), { className: 'btn' });
    const note = P.button('Save note', () => submit('note'), { className: 'btn quiet' });
    const later = P.button('Later', () => guest.later(), { className: 'btn quiet' });
    later.title = 'Keep the question and go to the next one ⌥⌘L';
    later.hidden = true;
    const names = save ? null : P.people.names(input, (isNamed) => {
      refresh();
      changed.size();
      if (isNamed) changed.text(input.value);
    });
    const sharing = P.people.sharing(place, () => {
      refresh();
      changed.text(input.value);
    });
    const others = guest ? [later, P.make('span', 'review-space')] : save ? [P.make('span', 'review-space'), P.button('Cancel', save.cancel, { className: 'btn quiet' })] : [note, P.make('span', 'review-space'), fix];
    el.append(tiles, names?.box ?? input, ...(names ? [names.list] : []), error, hint, sharing.el, P.make('div', 'review-buttons', ...pictures.tools(key), ...others, ask));

    let blocked = '';
    let unfixable = '';
    let unsavable = '';
    // Why a question to people alone cannot go. The author does not matter for it.
    let silenced = '';
    // The thread has an answer, so Fix this goes without more words.
    let answered = false;
    let shown = false;
    let hinted = '';
    const isEmpty = () => input.value.trim() === '' && !pictures.has(key);
    // The focus goes from the text to a button of this field. The buttons must be there when it comes.
    let moves = false;
    const hasFocus = () => moves || el.contains(document.activeElement);
    const audience = () => P.people.audience(input.value, names?.to());
    const refresh = () => {
      const who = audience();
      const cannot = who.isSilent ? silenced : blocked;
      if (!save && !guest) {
        ask.textContent = who.short ? `Ask ${who.short}` : 'Ask';
        ask.setAttribute('aria-label', who.short ? `Ask ${who.all}` : 'Ask');
      }
      fix.hidden = who.count > 0;
      sharing.draw(who.count > 0);
      el.classList.toggle('active', hasFocus());
      el.classList.toggle('filled', !isEmpty());
      const isPicking = names?.isOpen() === true;
      ask.disabled = isPicking || cannot !== '' || pictures.loading(key) || isEmpty();
      ask.title = cannot || (who.count > 0 ? `Ask ${who.all}` : '');
      fix.disabled = isPicking || unfixable !== '' || pictures.loading(key) || (isEmpty() && !answered);
      fix.title = unfixable || 'Ask the author to change the document';
      note.disabled = unsavable !== '' || pictures.loading(key) || isEmpty();
      note.title = unsavable || 'Keep it for yourself';
      fix.classList.toggle('primary', answered && isEmpty());
      ask.classList.toggle('primary', !(answered && isEmpty()));
      hint.hidden = hint.childNodes.length === 0 || (who.isSilent && silenced === '') || !(shown === 'typing' ? hasFocus() || !isEmpty() : shown);
      error.hidden = error.textContent === '' || (cannot !== '' && !hint.hidden);
    };
    const rest = () => {
      if (!P.steady(rest)) refresh();
    };
    const fit = () => {
      input.style.height = 'auto';
      input.style.height = `${input.scrollHeight}px`;
      changed.size();
    };
    const pictured = () => {
      P.keepFocus(() => tiles.replaceChildren(...pictures.tiles(key)));
      refresh();
      changed.size();
    };
    // An answer that comes never scrolls, so it can push the field out of the window. The first letter brings it back with its buttons.
    const reveal = () => {
      const { top, bottom, height } = el.getBoundingClientRect();
      if ((top < 0 || bottom > window.innerHeight) && height <= window.innerHeight) el.scrollIntoView({ block: 'nearest', behavior: 'instant' });
    };
    const say = (words) => {
      error.textContent = words ?? '';
      error.hidden = !words;
      changed.size();
    };
    const submit = (kind = 'ask') => {
      const wasShared = sharing.isOn();
      refresh();
      if ({ ask, fix, note }[kind].disabled) {
        const why = audience().isSilent ? silenced : blocked;
        if (why && !isEmpty() && hint.hidden) say(why);
        return;
      }
      const isSilent = kind === 'ask' && audience().isSilent;
      const isShared = kind === 'ask' && audience().count > 0;
      // The box went off in this press, and the person did not see it.
      if (isShared && wasShared && !sharing.get()) return say('The whole document cannot go with this question now. Send again to ask without it.');
      const question = { ...(isEmpty() ? { text: 'Fix this', to: [] } : P.people.trimmed(input.value, names?.to())), pictures: pictures.take(key), whole: isShared ? sharing.get() : '' };
      input.value = '';
      names?.fill([]);
      sharing.set('');
      say('');
      fit();
      pictured();
      send(question, guest ? 'reply' : isSilent ? 'invite' : kind);
    };
    input.addEventListener('input', (event) => {
      names?.typed(event);
      // The next words are another question, and its box begins off.
      if (input.value.trim() === '') sharing.set('');
      say('');
      fit();
      refresh();
      reveal();
      changed.text(input.value);
    });
    input.addEventListener('compositionstart', () => { composing ??= Promise.withResolvers(); });
    input.addEventListener('compositionend', composed);
    // The app gives a pasted picture to this field.
    input.addEventListener('focus', () => {
      focused = input;
      P.tell('field', { key });
    });
    input.addEventListener('blur', () => left(input));
    el.addEventListener('focusin', () => {
      moves = false;
      refresh();
    });
    el.addEventListener('focusout', (event) => {
      moves = el.contains(event.relatedTarget);
      rest();
    });
    input.addEventListener('keydown', (event) => {
      event.stopPropagation();
      // WebKit ends the word before the Return that confirms it, and only the key code tells.
      if (event.isComposing || event.keyCode === 229) return;
      if (names?.key(event)) return event.preventDefault();
      if (event.key === 'Escape') {
        event.preventDefault();
        leave();
      } else if (event.key === 'Enter' && event.altKey && !event.metaKey && !event.ctrlKey) {
        event.preventDefault();
        document.execCommand('insertText', false, '\n');
      } else if (event.key === 'Enter' && !event.shiftKey && !event.ctrlKey) {
        event.preventDefault();
        if (!event.repeat && performance.now() - came > settle) submit();
      }
    });
    tiles.replaceChildren(...pictures.tiles(key));
    refresh();
    return {
      el,
      say,
      fit,
      isEmpty,
      pictured: () => {
        pictured();
        changed.pictures();
      },
      focus: () => input.focus({ preventScroll: true }),
      // The person typed the first letter before the field was there.
      look: () => names?.look(true),
      blur: () => { if (hasFocus()) document.activeElement.blur(); },
      // The focus is in the text or on a button of the field.
      hasFocus,
      text: () => input.value,
      // Whom the text names, and the version that they get whole.
      to: () => names?.to() ?? [],
      whole: () => sharing.get(),
      isShared: () => audience().count > 0,
      fill: (text, { to, whole } = {}) => {
        if (input.value !== text) input.value = text;
        names?.fill(to);
        sharing.set(whole);
        fit();
        refresh();
      },
      fix: () => submit('fix'),
      waits: (is) => {
        later.hidden = !is;
        el.classList.toggle('asked', is);
      },
      // The key of the app does what the button does, and nothing while the button is away.
      later: () => { if (!later.hidden) later.click(); },
      answered: (is) => {
        answered = is;
        refresh();
      },
      // The words say why nobody can ask, ask for a change or save now. `hint` is what stands under the text, and `more` makes the elements that
      // help. 'typing' shows it only while there is something to send.
      block: ({ ask: words = '', fix: noFix = '', note: noNote = '', invite = '', hint: said = '', when = false, more = null }) => {
        if (words !== blocked && error.textContent === blocked) error.textContent = '';
        [blocked, unfixable, unsavable, silenced, shown] = [words, noFix, noNote, invite, when];
        if (hinted !== said || more) hint.replaceChildren(...(said ? [said, ...(more?.() ?? [])] : []));
        hinted = said;
        refresh();
      },
    };
  };
})();
