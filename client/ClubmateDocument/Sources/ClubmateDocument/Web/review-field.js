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

  P.field = ({ key, placeholder, send, leave, changed }) => {
    const el = P.make('div', 'review-editor');
    el.dataset.key = key;
    const tiles = P.make('div', 'review-tiles');
    const input = P.make('textarea');
    input.rows = 1;
    input.placeholder = placeholder;
    input.setAttribute('aria-label', placeholder);
    const note = P.make('div', 'review-error');
    note.setAttribute('role', 'alert');
    note.hidden = true;
    const hint = P.make('div', 'review-hint');
    hint.hidden = true;
    const pictures = P.pictures;
    const ask = P.button('Ask', () => submit(), { className: 'btn primary' });
    el.append(tiles, input, note, hint, P.make('div', 'review-buttons', ...pictures.tools(key), P.make('span', 'review-space'), ask));

    let blocked = '';
    let shown = false;
    let hinted = '';
    const isEmpty = () => input.value.trim() === '' && !pictures.has(key);
    const refresh = () => {
      el.classList.toggle('active', document.activeElement === input);
      el.classList.toggle('filled', !isEmpty());
      ask.disabled = blocked !== '' || pictures.loading(key) || isEmpty();
      ask.title = blocked;
      hint.hidden = blocked === '' || !(shown === 'typing' ? document.activeElement === input || !isEmpty() : shown);
      note.hidden = note.textContent === '' || !hint.hidden;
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
      tiles.replaceChildren(...pictures.tiles(key));
      refresh();
      changed.size();
    };
    const say = (words) => {
      note.textContent = words ?? '';
      note.hidden = !words;
      changed.size();
    };
    const submit = () => {
      refresh();
      if (ask.disabled) {
        if (blocked && !isEmpty() && hint.hidden) say(blocked);
        return;
      }
      const question = { text: input.value.trim(), pictures: pictures.take(key) };
      input.value = '';
      say('');
      fit();
      pictured();
      send(question);
    };
    input.addEventListener('input', () => {
      say('');
      fit();
      refresh();
      changed.text(input.value);
    });
    input.addEventListener('compositionstart', () => { composing ??= Promise.withResolvers(); });
    input.addEventListener('compositionend', composed);
    // The app gives a pasted picture to this field.
    input.addEventListener('focus', () => {
      focused = input;
      P.tell('field', { key });
      refresh();
    });
    input.addEventListener('blur', () => {
      left(input);
      rest();
    });
    input.addEventListener('keydown', (event) => {
      event.stopPropagation();
      // WebKit ends the word before the Return that confirms it, and only the key code tells.
      if (event.isComposing || event.keyCode === 229) return;
      if (event.key === 'Escape') {
        event.preventDefault();
        leave();
      } else if (event.key === 'Enter' && event.altKey && !event.metaKey && !event.ctrlKey) {
        event.preventDefault();
        document.execCommand('insertText', false, '\n');
      } else if (event.key === 'Enter' && !event.shiftKey && !event.ctrlKey) {
        event.preventDefault();
        submit();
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
      blur: () => input.blur(),
      hasFocus: () => document.activeElement === input,
      text: () => input.value,
      fill: (text) => {
        if (input.value !== text) input.value = text;
        fit();
        refresh();
      },
      // `words` say why nobody can ask now, and `more` makes the elements that help. 'typing' shows them only while there is something to ask.
      block: (words, when = false, more = null) => {
        if (words !== blocked && note.textContent === blocked) note.textContent = '';
        blocked = words;
        shown = when;
        if (hinted !== words || more) hint.replaceChildren(words, ...(more?.() ?? []));
        hinted = words;
        refresh();
      },
    };
  };
})();
