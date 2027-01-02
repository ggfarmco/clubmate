// The pictures of questions and answers. The app keeps the files and says what each field holds. This part draws the previews, the errors, the
// place of a drop and the tiles of the messages.
// `key` is the field: the id of its thread, which a new conversation has before the first question. An empty key is about the pictures of messages.
(() => {
  const C = window.clubmate;
  const P = C.reviewParts;
  const patience = 400;
  const waiting = 'Wait for the attachments to finish uploading.';

  const fields = new Map();
  // One element for each picture, so that a new frame does not load it again.
  const tiles = new Map();
  const missing = new Set();

  const button = (className, label, press, target) => {
    const el = P.make('button', className);
    el.setAttribute('aria-label', label);
    if (target) el.dataset.target = target;
    el.addEventListener('click', press);
    return el;
  };
  const icon = (className, label, glyph, press, target) => {
    const el = button(className, label, press, target);
    el.title = label;
    el.innerHTML = P.icon(glyph);
    // The cursor stays in the field.
    el.addEventListener('mousedown', (event) => event.preventDefault());
    return el;
  };

  const aspect = (width, height) => (width && height ? Math.min(2, Math.max(1, width / height)) : null);

  // `name` is the address of the picture: draft/<id>, or <thread>/<sum>. One picture can stand at several places, and `place` tells them apart.
  const tileOf = (name, { width, height, name: title = '' }, place = '') => {
    const old = tiles.get(place + name);
    if (old) return old.el;
    const el = button('review-tile loading', title ? `Open ${title}` : 'Open the image', () => P.tell('pictureOpen', { name, title }), `open:${place}${name}`);
    el.dataset.title = title;
    el.style.setProperty('--aspect', aspect(width, height) ?? 1);
    const img = document.createElement('img');
    img.alt = '';
    img.draggable = false;
    const load = () => {
      el.className = 'review-tile loading';
      el.replaceChildren(img);
      tile.failed = false;
      img.src = `clubmate-document://review/${name}?${tile.tries++}`;
    };
    const tile = { name, el, load, tries: 0, failed: false };
    const fail = () => {
      tile.failed = true;
      el.disabled = true;
      el.className = 'review-tile unavailable';
      el.textContent = missing.has(name) ? 'Image not found' : 'Image not loaded';
    };
    tile.fail = fail;
    img.addEventListener('load', () => {
      el.disabled = false;
      el.classList.remove('loading');
      if (!aspect(width, height)) el.style.setProperty('--aspect', aspect(img.naturalWidth, img.naturalHeight) ?? 1);
    });
    img.addEventListener('error', fail);
    tiles.set(place + name, tile);
    load();
    return el;
  };

  const chip = (key, item) => {
    const what = item.width ? tileOf(`draft/${item.id}`, item) : P.make('span', 'review-tile loading');
    what.classList.toggle('busy', item.loading);
    const remove = icon('review-remove', `Remove ${item.name}`, 'cross', () => P.tell('pictureRemove', { key, id: item.id }), `remove:${item.id}`);
    return P.make('span', 'review-chip', what, remove);
  };

  const set = (key, state) => {
    if (key !== '') {
      const old = fields.get(key);
      const now = { ...state, slow: old?.slow && state.items.some((i) => i.loading) };
      fields.set(key, now);
      if (!now.slow && now.items.some((i) => i.loading)) {
        setTimeout(() => {
          if (fields.get(key) !== now) return;
          now.slow = true;
          C.review.pictures(key, now);
        }, patience);
      }
      return;
    }
    for (const name of state.missing) missing.add(name);
    for (const tile of tiles.values()) {
      if (!tile.failed) continue;
      if (missing.has(tile.name)) tile.fail();
      else if (state.retry) tile.load();
    }
  };

  // Files that the person drags go to the field of the card under them.
  let over = null;
  const zone = P.make('div', 'review-dropzone');
  zone.innerHTML = `${P.icon('clip')}<span>Drop pictures here</span>`;
  const aim = (editor) => {
    if (editor === over) return;
    over?.classList.remove('drop');
    zone.remove();
    over = editor;
    over?.classList.add('drop');
    over?.append(zone);
    P.tell('drop', { key: editor?.dataset.key ?? null });
  };
  const drag = (event) => {
    const editor = [...event.dataTransfer.types].includes('Files') ? event.target.closest?.('.review')?.querySelector('.review-editor') : null;
    aim(editor ?? null);
    if (!editor) return;
    event.preventDefault();
    event.dataTransfer.dropEffect = 'copy';
  };
  document.addEventListener('dragenter', drag);
  document.addEventListener('dragover', drag);
  document.addEventListener('dragleave', (event) => { if (!event.relatedTarget) aim(null); });
  document.addEventListener('drop', () => aim(null));

  // A link of an answer to a picture that stands under it opens the picture, not the file.
  document.addEventListener('click', (event) => {
    const link = event.target.closest?.('.review-words a[href]');
    if (!link) return;
    let name = link.getAttribute('href').split(/[?#]/)[0].split('/').pop();
    try { name = decodeURIComponent(name); } catch { /* The name has a bare %. */ }
    const tile = [...link.closest('.review-post').querySelectorAll('.review-tile')].find((t) => name && t.dataset.title === name);
    if (!tile) return;
    event.preventDefault();
    event.stopPropagation();
    tile.click();
  }, true);

  P.pictures = {
    // The draft holds a picture, so it can leave without words.
    has: (key) => (fields.get(key)?.items.length ?? 0) > 0,
    // A picture still loads, so the draft waits.
    loading: (key) => fields.get(key)?.items.some((i) => i.loading) ?? false,
    // The previews above the text of a field. The style puts the errors below it.
    tiles: (key) => {
      const state = fields.get(key);
      if (!state) return [];
      const out = state.items.length ? [P.make('div', 'review-chips', ...state.items.map((item) => chip(key, item)))] : [];
      for (const { id, words } of state.errors) {
        const dismiss = icon('review-remove', 'Dismiss', 'cross', () => P.tell('pictureDismiss', { key, id }), `dismiss:${id}`);
        const el = P.make('div', 'review-picture-error', P.make('span', '', words), dismiss);
        el.setAttribute('role', 'alert');
        out.push(el);
      }
      if (state.slow) out.push(P.make('div', 'review-picture-hint', waiting));
      return out;
    },
    // The elements before Ask. The field also asks for the pictures that its draft has.
    tools: (key) => {
      P.tell('pictures', { key });
      return [icon('review-attach', 'Attach', 'clip', () => P.tell('attach', { key }))];
    },
    // The app says what the draft holds now.
    set,
    // The pictures leave the draft with its question. What comes back stands in `pictures` of the message that the page draws until the frame comes.
    take: (key) => {
      const items = fields.get(key)?.items ?? [];
      fields.delete(key);
      return items.map(({ id, width, height }) => ({ draft: id, width, height }));
    },
    // The elements under the words of a message. `message.pictures` comes from `take` or from the core.
    post: (message, thread) => {
      const pictures = message.pictures ?? [];
      if (!pictures.length) return [];
      return [P.make('div', 'review-pictures', ...pictures.map((p, i) => {
        const tile = p.draft ? tileOf(`draft/${p.draft}`, p) : tileOf(`${thread}/${p.sum}`, p, `${message.id} ${i} `);
        const el = P.make('span', 'review-picture', tile);
        if (p.name && message.by === 'agent') {
          const name = P.make('span', 'review-picture-name', p.name);
          name.title = p.name;
          el.append(name);
        }
        return el;
      }))];
    },
  };
})();
