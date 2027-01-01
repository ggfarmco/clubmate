(() => {
  const root = document.documentElement;
  const C = window.clubmate;
  if (!root.classList.contains('ask') || !C) return;
  const doc = C.doc;
  const SVG = 'http://www.w3.org/2000/svg';

  let S = null;
  let received = null;
  let echoes = [];
  let rendering = false;
  const ui = { focusQ: null, optFocus: null, cursor: null, open: new Set(), urgent: false, foldOpen: false };
  const fields = new Map();
  const restored = new Map();
  const reported = new Set();
  // Text that the person typed and did not save yet. The device keeps it, so it comes back after the page left.
  const typing = new Map();
  let chartId = 0;

  const L = (key, fallback = '') => S?.labels?.[key] ?? fallback;
  const emit = (event) => C.post({ type: 'ask', event });
  const touch = () => matchMedia('(hover: none)').matches;
  const native = () => root.classList.contains('native-chrome');
  const topHeight = () => `${native() ? 0 : top.offsetHeight}px`;

  const h = (tag, props, ...kids) => {
    const el = document.createElement(tag);
    if (typeof props === 'string') el.className = props;
    else if (props) {
      for (const [key, value] of Object.entries(props)) {
        if (value == null || value === false) continue;
        if (key.startsWith('on')) el.addEventListener(key.slice(2), value);
        else if (key === 'class') el.className = value;
        else el.setAttribute(key, value === true ? '' : value);
      }
    }
    for (const kid of kids.flat()) {
      if (kid == null || kid === false) continue;
      el.append(typeof kid === 'string' ? document.createTextNode(kid) : kid);
    }
    return el;
  };

  const put = (el, ...kids) => el.replaceChildren(...kids.flat().filter((kid) => kid != null && kid !== false));

  const ICONS = {
    claude: [['path', 'M8 1.5L9.4 6.6L14.5 8L9.4 9.4L8 14.5L6.6 9.4L1.5 8L6.6 6.6Z']],
    git: [['circle', 4.5, 3.5, 1.5], ['circle', 4.5, 12.5, 1.5], ['circle', 11.5, 6, 1.5], ['path', 'M4.5 5v6M11.5 7.5c0 2.5-4 1.5-7 4']],
    comment: [['path', 'M2.5 3.5h11v7h-5l-3 2.5v-2.5h-3z']],
    note: [['path', 'M3 2.5h10v11H3zM5.5 6h5M5.5 8.5h5M5.5 11h3']],
    aside: [['path', 'M2 3h8v5H6l-2 2V8H2zM8 8.5h5v4h-1.5v1.5l-2-1.5H8z']],
    lock: [['path', 'M4.5 7.5h7v5h-7zM6 7.5v-2a2 2 0 0 1 4 0v2']],
    warn: [['circle', 8, 8, 6], ['path', 'M8 4.5v4M8 10.8v.1']],
    chevron: [['path', 'M4 6l4 4 4-4']],
    expand: [['path', 'M9.5 2.5h4v4M6.5 13.5h-4v-4M13.5 2.5L9 7M2.5 13.5L7 9']],
    check: [['path', 'M3 8.5l3.5 3.5 6.5-8']],
    plus: [['path', 'M8 3v10M3 8h10']],
    dots: [['circle', 3.5, 8, 0.8], ['circle', 8, 8, 0.8], ['circle', 12.5, 8, 0.8]],
    doc: [['path', 'M4 2h6l3 3v9H4zM10 2v3h3M6 8h5M6 10.5h5']],
    down: [['path', 'M8 3v9M4 8.5l4 4 4-4']],
    x: [['path', 'M4 4l8 8M12 4l-8 8']],
    reject: [['circle', 8, 8, 6], ['path', 'M5.8 5.8l4.4 4.4M10.2 5.8l-4.4 4.4']],
    pen: [['path', 'M10.5 2.5l3 3-8 8h-3v-3z']],
    undo: [['path', 'M6 3.5L3 6.5l3 3M3 6.5h6.5a3 3 0 0 1 0 6H7']],
  };

  const svgEl = (tag, attrs = {}, ...kids) => {
    const el = document.createElementNS(SVG, tag);
    for (const [key, value] of Object.entries(attrs)) el.setAttribute(key, value);
    for (const kid of kids.flat()) if (kid != null) el.append(typeof kid === 'string' ? document.createTextNode(kid) : kid);
    return el;
  };

  const icon = (name) => {
    const svg = svgEl('svg', { class: 'ic', viewBox: '0 0 16 16', 'aria-hidden': 'true' });
    for (const [tag, ...args] of ICONS[name] ?? []) {
      svg.append(tag === 'circle' ? svgEl('circle', { cx: args[0], cy: args[1], r: args[2] }) : svgEl('path', { d: args[0] }));
    }
    return svg;
  };

  const kbd = (text) => (native() ? null : h('kbd', 'k', text));
  const tip = (label, key) => (native() || !key ? null : `${label} ${key}`);
  // A key stands in the tooltip and in a menu, never on a button. A device without a pointer gets no hint of a key.
  const keyHint = (...text) => (native() ? null : h('span', 'hint', ...text));
  const optionKey = (text) => (native() ? null : h('span', 'num', text));
  const spacer = () => h('span', 'ask-spacer');
  const keep = (event) => event.preventDefault();

  const questions = () => S?.questions ?? [];
  const qById = (id) => questions().find((q) => q.id === id);
  const qByBlock = (b) => questions().find((q) => q.block === b);
  const isOpenQ = (q) => !q.answered && !q.skipped;
  const ro = () => S?.readOnly === true;

  const blockEl = (target) => {
    if (!target) return null;
    const esc = CSS.escape(target);
    return doc.querySelector(`[data-b="${esc}"]`) ?? doc.querySelector(`[data-q="${esc}"]`) ?? document.getElementById(target);
  };

  const eventKey = (event) => JSON.stringify(Object.entries(event).sort(([a], [b]) => (a < b ? -1 : 1)));

  const change = (event, apply, send = emit) => {
    echoes.push({ rev: Math.max(S.rev, echoes.at(-1)?.rev ?? 0) + 1, key: eventKey(event), apply });
    send(event);
    apply();
  };

  const setAnswer = (id, edit) => {
    const q = qById(id);
    if (!q) return;
    edit(q);
    q.answered = q.options.some((o) => o.picked) || q.none?.picked === true || q.other?.picked === true;
    q.skipped = false;
    q.folded = null;
  };

  const clearOther = (q) => {
    if (q.other) q.other = { picked: false, text: '' };
  };

  const patch = {
    pick: (id, value, on) => setAnswer(id, (q) => {
      const multi = q.kind === 'multi';
      q.options.forEach((o) => {
        if (o.value === value) o.picked = on;
        else if (!multi) o.picked = false;
      });
      if (q.none) q.none.picked = false;
      if (!multi) clearOther(q);
    }),
    none: (id, on) => setAnswer(id, (q) => {
      q.none.picked = on;
      if (!on) return;
      q.options.forEach((o) => { o.picked = false; });
      clearOther(q);
    }),
    comment: (b, text) => {
      S.blocks ??= {};
      const entry = (S.blocks[b] ??= { comment: null, aside: null });
      entry.comment = text ? { id: entry.comment?.id ?? '', head: entry.comment?.head ?? L('commentNew', 'You · new comment'), text } : null;
    },
    note: (id, text) => {
      const q = qById(id);
      if (q) q.note = text;
    },
    other: (id, text) => setAnswer(id, (q) => {
      q.other = { picked: text !== '', text };
      if (!text) return;
      if (q.none) q.none.picked = false;
      if (q.kind === 'single') q.options.forEach((o) => { o.picked = false; });
    }),
    text: (id, text) => {
      const q = qById(id);
      if (!q) return;
      q.answer = text;
      q.answered = text !== '';
      q.folded = text ? { prefix: null, text: `“${text}”`, tag: null } : null;
    },
    docNote: (_, text) => {
      if (S.docNote) S.docNote.text = text;
    },
  };

  const SPECS = {
    c: { event: (id, text) => ({ op: 'comment', b: id, text }), patch: patch.comment, value: (id) => S.blocks?.[id]?.comment?.text ?? '' },
    n: { event: (id, text) => ({ op: 'note', q: id, text }), patch: patch.note, value: (id) => qById(id)?.note ?? '' },
    o: { event: (id, text) => ({ op: 'other', q: id, text }), patch: patch.other, value: (id) => qById(id)?.other?.text ?? '' },
    t: { event: (id, text) => ({ op: 'text', q: id, text }), patch: patch.text, value: (id) => qById(id)?.answer ?? '', persistent: true },
    d: { event: (id, text) => ({ op: 'docNote', text }), patch: patch.docNote, value: () => S.docNote?.text ?? '', persistent: true },
  };

  const specOf = (key) => SPECS[key[0]];
  const idOf = (key) => key.slice(2);

  const autosize = (ta) => {
    ta.style.height = 'auto';
    ta.style.height = `${Math.max(ta.scrollHeight + 2, 34)}px`;
  };

  const editEvent = (key, text, previous) => {
    const event = specOf(key).event(idOf(key), text);
    if (['comment', 'note', 'docNote'].includes(event.op)) event.previous = previous;
    return event;
  };

  const noteTyped = (key, f) => {
    const text = f.ta.value;
    if (text.trim() === f.base.trim()) return dropTyped(key);
    const previous = typing.get(key)?.previous ?? f.base.trim();
    typing.set(key, { text, previous });
    emit({ ...editEvent(key, text, previous), typed: true });
  };

  const dropTyped = (key) => {
    if (typing.delete(key)) emit({ ...editEvent(key, '', ''), typed: true, dropped: true });
  };

  const typedKey = (edit) => ({ comment: `c:${edit.b}`, note: `n:${edit.q}`, other: `o:${edit.q}`, text: `t:${edit.q}`, docNote: 'd:' })[edit.op];

  const restoreTyped = (edits) => {
    typing.clear();
    if (ro()) return;
    for (const edit of edits) {
      const key = typedKey(edit);
      const place = key && { c: () => blockEl(edit.b), n: () => qById(edit.q), o: () => qById(edit.q)?.other, t: () => qById(edit.q), d: () => S.docNote }[key[0]]();
      if (!place) continue;
      typing.set(key, { text: edit.text, previous: edit.previous });
      if (!specOf(key).persistent) ui.open.add(key);
    }
  };

  const closeEditor = (key) => {
    ui.open.delete(key);
    fields.delete(key);
  };

  const commit = (key, explicit, send = emit) => {
    const f = fields.get(key);
    if (!f || rendering) return;
    const spec = specOf(key);
    const text = f.ta.value.trim();
    // Save and Return can resubmit an undone edit. Blur and menu flush cannot.
    const changed = text !== f.base.trim() || (explicit && restored.get(key) === text);
    if (changed) {
      ui.urgent = false;
      const event = editEvent(key, text, typing.get(key)?.previous ?? f.base.trim());
      // The saved edit takes the place of the typed one on the device.
      typing.delete(key);
      // When the native screen owns drafts, its queue and Undo drive the preview.
      if (S.localEdits) {
        const prior = S.localEdits.find((e) => e.op === event.op && e.q === event.q && e.b === event.b);
        if (prior?.previous !== undefined) event.previous = prior.previous;
        restored.delete(key);
        send(event);
        spec.patch(idOf(key), text);
      } else change(event, () => spec.patch(idOf(key), text), send);
      f.base = text;
    } else dropTyped(key);
    if (spec.persistent) {
      if (explicit) f.ta.blur();
      if (changed) renderSoon(explicit);
      return;
    }
    closeEditor(key);
    renderSoon(explicit);
  };

  let pressing = false;
  let deferred = false;
  let release = null;
  const flush = () => {
    clearTimeout(release);
    pressing = false;
    if (deferred) {
      deferred = false;
      renderAll();
    }
  };
  const renderSoon = (now = false) => {
    if (pressing && !now) deferred = true;
    else renderAll();
  };
  ['mousedown', 'touchstart'].forEach((name) => document.addEventListener(name, (event) => {
    if (event.button) return;
    pressing = true;
    clearTimeout(release);
  }, { capture: true, passive: true }));
  ['mouseup', 'touchend', 'touchcancel'].forEach((name) => document.addEventListener(name, () => {
    clearTimeout(release);
    release = setTimeout(flush, 120);
  }, { capture: true, passive: true }));
  document.addEventListener('mousemove', (event) => {
    if (pressing && event.buttons === 0) flush();
  }, true);
  ['keydown', 'pointercancel', 'dragend'].forEach((name) => document.addEventListener(name, flush, true));
  addEventListener('blur', flush);

  const cancel = (key) => {
    const f = fields.get(key);
    if (!f) return;
    dropTyped(key);
    if (specOf(key).persistent) {
      f.ta.value = f.base;
      f.ta.blur();
      return;
    }
    closeEditor(key);
    renderAll();
  };

  const editor = (key, placeholder, rows = 2) => {
    const spec = specOf(key);
    let f = fields.get(key);
    if (!f) {
      const ta = h('textarea', { rows, spellcheck: 'false' });
      f = { ta, base: spec.value(idOf(key)) };
      ta.value = typing.get(key)?.text ?? f.base;
      ta.addEventListener('keydown', (event) => {
        event.stopPropagation();
        if (event.isComposing) return;
        if (event.key === 'Enter' && !event.shiftKey) {
          event.preventDefault();
          if (event.repeat) return;
          commit(key, true);
        } else if (event.key === 'Escape') {
          event.preventDefault();
          cancel(key);
        }
      });
      ta.addEventListener('blur', () => commit(key, false));
      ta.addEventListener('input', () => {
        autosize(ta);
        noteTyped(key, f);
      });
      fields.set(key, f);
    } else if (spec.persistent && document.activeElement !== f.ta) {
      f.base = spec.value(idOf(key));
      f.ta.value = typing.get(key)?.text ?? f.base;
    }
    f.ta.placeholder = placeholder;
    f.ta.readOnly = ro();
    return f.ta;
  };

  const openEditor = (key) => {
    if (ro()) return;
    ui.open.add(key);
    renderAll();
    const f = fields.get(key);
    f?.ta.focus({ preventScroll: true });
    f?.ta.scrollIntoView({ block: 'nearest' });
    if (f) f.ta.setSelectionRange(f.ta.value.length, f.ta.value.length);
  };

  const buttons = (key, saveLabel, cancelLabel) =>
    h('div', 'cm-btns',
      h('button', { class: 'btn primary', type: 'button', title: tip(saveLabel, '↩'), onmousedown: keep, onclick: () => commit(key, true) }, saveLabel),
      h('button', { class: 'btn quiet', type: 'button', title: tip(cancelLabel, '⎋'), onmousedown: keep, onclick: () => cancel(key) }, cancelLabel));

  const asideMark = (aside) => {
    if (!aside) return null;
    return h('button', {
      class: 'cm-mark',
      type: 'button',
      'data-state': aside.state ?? '',
      title: L('askAsideTip'),
      onclick: (e) => {
        e.stopPropagation();
        emit({ op: 'asideOpen', session: aside.id });
      },
    }, icon('aside'), L('asideMark', 'aside'));
  };

  const headParts = (head) => {
    const i = head.indexOf(' · ');
    return i < 0 ? [head, ''] : [head.slice(0, i), head.slice(i)];
  };

  const ring = (q) => h('span', { class: `ring${q.answered || q.skipped ? ' done' : ''}` }, String(q.number));

  // The pick replaces Other, so text that waits in its field goes too.
  const leaveOther = (q) => {
    const key = `o:${q.id}`;
    if (!fields.has(key)) return;
    dropTyped(key);
    closeEditor(key);
  };

  const pickOption = (q, value) => {
    if (ro()) return;
    ui.urgent = false;
    ui.focusQ = q.id;
    ui.optFocus = value;
    if (q.kind !== 'multi') leaveOther(q);
    const on = q.kind !== 'multi' || !qById(q.id).options.find((o) => o.value === value).picked;
    change({ op: 'pick', q: q.id, value }, () => patch.pick(q.id, value, on));
    renderAll();
  };

  const pickNone = (q) => {
    if (ro()) return;
    ui.urgent = false;
    ui.focusQ = q.id;
    leaveOther(q);
    const on = !qById(q.id).none.picked;
    change({ op: 'none', q: q.id }, () => patch.none(q.id, on));
    renderAll();
  };

  const optionRow = (q, o) => {
    const multi = q.kind === 'multi';
    return h('button', {
      class: `cq-opt${o.picked ? ' picked' : ''}`,
      type: 'button',
      role: multi ? 'checkbox' : 'radio',
      'aria-checked': o.picked ? 'true' : 'false',
      'data-value': o.value,
      disabled: ro(),
      onmouseenter: () => { ui.optFocus = o.value; },
      onclick: () => pickOption(q, o.value),
    },
    h('span', { class: `box${multi ? '' : ' radio'}` }, o.picked ? icon('check') : null),
    h('span', 'lbl', o.label),
    o.recommended ? h('span', 'tag', L('recommended', 'recommended')) : null,
    o.description ? h('span', 'desc', o.description) : null,
    asideMark(o.aside),
    optionKey(o.value));
  };

  const otherRow = (q) => {
    const key = `o:${q.id}`;
    if (ui.open.has(key)) {
      return h('div', 'cq-ed', editor(key, L('typeOther', 'Type your own answer'), 1), buttons(key, L('save', 'Save'), L('cancel', 'Cancel')));
    }
    const picked = q.other.picked;
    return h('button', {
      class: `cq-opt other${picked ? ' picked' : ''}`,
      type: 'button',
      disabled: ro(),
      onclick: () => { ui.focusQ = q.id; openEditor(key); },
    },
    h('span', { class: `box${q.kind === 'multi' ? '' : ' radio'}` }, picked ? icon('check') : null),
    h('span', 'lbl', picked ? `${L('otherPrefix', 'Other:')} ${q.other.text}` : L('other', 'Other')),
    optionKey('o'));
  };

  const noneRow = (q) =>
    h('button', {
      class: `cq-opt none${q.none.picked ? ' picked' : ''}`,
      type: 'button',
      role: 'checkbox',
      'aria-checked': q.none.picked ? 'true' : 'false',
      disabled: ro(),
      onclick: () => pickNone(q),
    },
    h('span', 'box', q.none.picked ? icon('check') : null),
    h('span', 'lbl', L('none', 'None of these')),
    h('span', 'hintw', L('noneHint')),
    optionKey('0'));

  const noteArea = (q) => {
    const key = `n:${q.id}`;
    if (ui.open.has(key)) {
      return h('div', 'cq-noteblock',
        h('div', 'cq-notehead', icon('note'), L('noteHead'), keyHint('↩ ', L('save', 'Save').toLowerCase(), ' · ⎋')),
        editor(key, L('notePlaceholder'), 1));
    }
    if (q.note) {
      return h('button', { class: 'cq-note', type: 'button', disabled: ro(), onclick: () => { ui.focusQ = q.id; openEditor(key); } }, icon('note'), q.note);
    }
    if (ro()) return null;
    return h('button', { class: 'cq-addnote', type: 'button', title: tip(L('addNote'), 'c'), onclick: () => { ui.focusQ = q.id; openEditor(key); } }, icon('note'), L('addNote'));
  };

  const foldedQuestion = (q) => {
    const f = q.folded;
    return [
      h('button', {
        class: `cq-fold${q.skipped ? ' cq-skipped' : ''}`,
        type: 'button',
        disabled: ro(),
        onclick: () => { ui.focusQ = q.id; ui.cursor = q.block; renderAll(); },
      },
      ring(q),
      h('span', 'cq-chip', q.header),
      h('span', 'ft', f.prefix ? h('span', 'pre', `${f.prefix} `) : null, f.text),
      f.tag ? h('span', 'tag', f.tag) : null,
      q.mark ? h('span', 'mark', q.mark) : null,
      q.changed ? h('span', 'cq-changed', q.changed) : null,
      q.about ? h('span', 'about', q.about) : null,
      asideMark(q.aside)),
      q.note ? h('div', 'cq-foldnote', icon('note'), q.note) : null,
    ];
  };

  const openQuestion = (q) => {
    const kids = [
      h('div', 'cq-head',
        ring(q),
        h('span', 'cq-chip', q.header),
        h('span', 'cq-text', q.text),
        q.changed ? h('span', 'cq-changed', q.changed) : null,
        h('span', 'cq-meta',
          q.kind === 'multi' ? h('span', null, L('anyThatApply')) : null,
          q.about ? h('span', 'about', q.about) : null,
          asideMark(q.aside))),
    ];
    if (q.kind === 'text') {
      kids.push(h('div', 'cq-text-field', editor(`t:${q.id}`, L('typeAnswer', 'Type the sentence'), 2)));
      return kids;
    }
    q.options.forEach((o) => kids.push(optionRow(q, o)));
    if (q.other) kids.push(otherRow(q));
    if (q.none) {
      kids.push(h('div', 'cq-rule'));
      kids.push(noneRow(q));
    }
    kids.push(noteArea(q));
    return kids;
  };

  const renderQuestions = () => {
    doc.querySelectorAll('section.cm-ask[data-q]').forEach((section) => {
      const q = qById(section.dataset.q);
      if (!q) return;
      const editing = ui.open.has(`o:${q.id}`) || ui.open.has(`n:${q.id}`) || typing.has(`t:${q.id}`);
      const focused = ui.focusQ === q.id;
      const folded = q.folded != null && (q.answered || q.skipped) && !focused && !editing;
      section.className = `cm-ask cm-b${folded ? ' is-folded' : ''}${focused ? ' is-focus' : ''}${q.skipped ? ' is-skipped' : ''}${ro() ? ' ro' : ''}`;
      section.dataset.kind = q.kind;
      section.replaceChildren(...(folded ? foldedQuestion(q) : openQuestion(q)).filter(Boolean));
    });
  };

  const bandTarget = (el, band) => {
    if (el.tagName === 'LI') {
      const nested = el.querySelector(':scope > ul, :scope > ol');
      if (nested) nested.before(band);
      else el.append(band);
    } else if (el.tagName === 'TR') {
      el.closest('table')?.after(band);
    } else {
      el.after(band);
    }
  };

  const commentBand = (b, comment) => {
    const key = `c:${b}`;
    const editing = ui.open.has(key);
    const head = comment?.head ?? L('commentNew', 'You · new comment');
    const [who, rest] = headParts(head);
    const kids = [h('div', 'cm-ch', h('b', null, who), rest.replace(/^ · /, '')), null];
    if (editing) {
      kids[0].append(keyHint('↩ ', L('save', 'Save').toLowerCase(), ' · ⇧↩ ', '⎋') ?? '');
      kids[1] = [editor(key, '', 2), buttons(key, L('save', 'Save'), L('cancel', 'Cancel'))];
    } else {
      kids[1] = h('div', 'cm-ct', comment.text);
    }
    return h('div', {
      class: `cm-comment${editing ? ' edit' : ''}${ro() ? ' ro' : ''}`,
      'data-for': b,
      onclick: editing || ro() ? null : () => openEditor(key),
    }, ...kids);
  };

  const renderBlocks = () => {
    doc.querySelectorAll('.cm-comment, .cm-mark.blk').forEach((el) => el.remove());
    doc.querySelectorAll('[data-b]:not(.cm-ask)').forEach((el) => {
      const b = el.dataset.b;
      const info = S.blocks?.[b];
      if (info?.comment || ui.open.has(`c:${b}`)) bandTarget(el, commentBand(b, info?.comment));
      const mark = asideMark(info?.aside);
      if (!mark) return;
      mark.classList.add('blk');
      const slot = el.querySelector(':scope > .fh .slot, :scope > .rh .slot') ?? (el.tagName === 'TR' ? el.querySelector('td, th') : null) ?? el;
      slot.append(mark);
    });
  };

  const outlineRows = () => {
    const rows = [];
    for (const row of S.outline ?? []) {
      if (row.kind === 'comments') {
        rows.push(h('div', 'ol-cap', row.text));
        continue;
      }
      const lead = { figure: 'claude', excerpt: 'git', remark: 'claude', comment: 'comment' }[row.kind];
      const sel = row.target && (row.target === ui.cursor || (row.kind === 'question' && qByBlock(row.target)?.id === ui.focusQ));
      rows.push(h('button', {
        class: `ol-row${row.kind === 'heading' ? ' h' : ''}${sel ? ' sel' : ''}`,
        type: 'button',
        onclick: () => go(row.target),
      },
      row.kind === 'question' ? h('span', { class: `ring${row.state === 'answered' || row.state === 'skipped' ? ' done' : ''}` }, String(row.number)) : lead ? icon(lead) : null,
      h('span', 't', row.text),
      row.note ? icon('note') : null,
      row.state === 'answered' && row.kind === 'question' ? h('span', 's', S.labels?.answered ?? 'answered') : null));
    }
    return rows;
  };

  let side;
  let top;
  let foot;
  let foldRow;
  let noteEl;
  let hover;
  let menuEl;
  let ctxEl;
  let toast;
  let sheet;
  let live;

  const headBadge = () => (S.change ? { text: S.change.badge, tone: 'accent' } : S.badge);

  const changeBanner = () => {
    const text = S.change?.banner;
    if (!text) return null;
    const cut = text.indexOf('. ') + 1;
    return h('div', 'ask-banner', icon('pen'), h('span', null, cut ? h('b', null, text.slice(0, cut)) : null, text.slice(cut)));
  };

  const reject = () => {
    if (ro() || !S.reject) return;
    menuEl.hidden = true;
    ui.urgent = false;
    emit({ op: 'reject' });
  };

  const cancelChange = () => {
    if (S.change) emit({ op: 'cancelChange' });
  };

  const rejectButton = () => {
    const r = S.reject;
    if (!r || ro()) return null;
    return h('button', { class: 'ask-iconbtn ask-reject', type: 'button', title: [r.label, r.key].filter(Boolean).join(' '), 'aria-label': r.label, onclick: reject },
      icon('reject'), h('span', 'lbl', r.label));
  };

  const renderHead = () => {
    const shown = headBadge();
    if (native()) {
      const badge = shown?.text ? h('span', `ask-lead tone-${shown.tone ?? 'muted'}`, shown.text) : null;
      const line = [badge, badge && S.meta ? ' · ' : null, S.meta || null].filter(Boolean);
      put(top, h('h1', 'ask-title', S.title), line.length ? h('div', 'ask-line', ...line) : null, S.status ? h('div', 'ask-status', S.status) : null, changeBanner());
      root.style.setProperty('--top-h', topHeight());
      return;
    }
    if (S.bar) {
      put(top, S.status ? h('div', 'ask-status', S.status) : null, changeBanner());
      top.hidden = !S.status && !S.change?.banner;
      root.style.setProperty('--top-h', topHeight());
      return;
    }
    top.hidden = false;
    const a = S.asides;
    const menuItems = S.menu ?? [];
    const row = h('div', 'ask-row',
      icon('doc'),
      h('span', 'ask-title', S.title),
      h('span', { class: `ask-badge tone-${shown?.tone ?? 'muted'}` }, shown?.text ?? ''),
      spacer(),
      h('span', 'ask-meta', S.meta ?? ''),
      ro() ? h('span', { class: 'ask-iconbtn', 'aria-label': 'read-only' }, icon('lock')) : null,
      rejectButton(),
      a && a.count > 0 && a.next ? h('button', { class: 'ask-iconbtn', type: 'button', title: a.label, onclick: () => emit({ op: 'asideOpen', session: a.next }) }, icon('aside'), a.label) : null,
      !ro() && menuItems.length ? h('button', { class: 'ask-iconbtn', type: 'button', 'aria-label': 'More', 'aria-haspopup': 'menu', onclick: (e) => { e.stopPropagation(); toggleMenu(e.currentTarget); } }, icon('dots')) : null);
    put(top, row, S.status ? h('div', 'ask-status', S.status) : null, changeBanner());
    root.style.setProperty('--top-h', topHeight());
  };

  const menuAction = (op) => {
    if (op === 'dismiss') openSheet();
    else emit({ op });
  };

  const toggleMenu = (anchor) => {
    if (!menuEl.hidden) {
      menuEl.hidden = true;
      return;
    }
    const items = S.menu ?? [];
    menuEl.replaceChildren(...items.flatMap((item, i) => {
      const rejects = item.op === 'reject';
      const row = h('button', {
        class: item.tone === 'danger' ? 'danger' : '',
        type: 'button',
        role: 'menuitem',
        onclick: () => {
          menuEl.hidden = true;
          menuAction(item.op);
        },
      }, rejects ? icon('reject') : null, item.label, rejects && S.reject?.key ? kbd(S.reject.key) : null);
      return rejects && i < items.length - 1 ? [row, h('hr')] : [row];
    }));
    menuEl.hidden = false;
    const rect = anchor.getBoundingClientRect();
    menuEl.style.top = `${rect.bottom + window.scrollY + 4}px`;
    menuEl.style.left = `${Math.max(8, Math.min(rect.right, window.innerWidth - 8) - menuEl.offsetWidth)}px`;
    menuEl.querySelector('button')?.focus({ preventScroll: true });
  };

  const renderOutline = () => {
    put(side, h('div', 'ol-cap', L('inThisDoc', 'In this doc')), ...outlineRows());
    side.className = 'ol';
    foldRow.className = `cm-fold-row${ui.foldOpen ? ' open' : ''}`;
    put(foldRow, h('button', { type: 'button', 'aria-expanded': ui.foldOpen ? 'true' : 'false', onclick: () => { ui.foldOpen = !ui.foldOpen; renderOutline(); } }, S.fold ?? '', icon('chevron')),
      h('div', 'ol', ...outlineRows()));
  };

  const renderDocNote = () => {
    const note = S.docNote;
    noteEl.hidden = !note || (ro() && !note.text);
    if (noteEl.hidden) return;
    put(noteEl, h('div', 'dh', icon('note'), note.label),
      ro() ? h('div', 'dt', note.text) : editor('d:', note.placeholder, 2));
  };

  const bar = (kind) => h('i', kind);

  const renderFooter = () => {
    const f = S.footer;
    foot.hidden = !f;
    foot.className = f?.sent ? 'sent' : ui.urgent ? 'urgent' : '';
    if (foot.hidden) {
      put(foot, );
      return;
    }
    if (f.sent) {
      const s = f.sent;
      put(foot, icon('check'),
        h('span', 'cnt', s.line),
        spacer(),
        ...(s.next ? [h('span', 'mut', s.nextLabel), h('button', { class: 'btn primary', type: 'button', title: tip(s.next.label, 'N'), onclick: () => emit({ op: 'next' }) }, h('span', 'nl', s.next.label))] : [h('span', 'mut', s.none)]),
        h('button', { class: 'btn', type: 'button', title: tip(s.back, '⌘['), onclick: () => emit({ op: 'back' }) }, h('span', 'long', s.back), h('span', 'short', L('backShort', 'Back'))));
      foot.firstChild.classList.add('ok');
      return;
    }
    const change = S.change;
    const left = ui.urgent ? f.leftUrgent : (f.left || (change ? '' : f.skipped || f.all) || '');
    put(foot, change ? icon('pen') : h('span', 'bars', ...(f.bars ?? []).map(bar)),
      h('span', 'cnt', f.count),
      f.comments ? h('span', 'mut', `· ${f.comments}`) : null,
      f.next ? h('button', { class: 'btn', type: 'button', title: tip(f.next.label, 'N'), onclick: () => focusTarget(f.next.target, false) }, icon('down'), h('span', 'long', f.next.label), h('span', 'short', f.next.short ?? f.next.label)) : null,
      spacer(),
      h('span', { class: `left${ui.urgent ? ' urgent' : ''}`, title: ui.urgent ? f.moved : null }, left),
      change
        ? h('button', { class: 'btn quiet cancel', type: 'button', title: tip(change.cancel, change.cancelKey), onclick: cancelChange }, change.cancel)
        : h('button', { class: 'btn quiet skip', type: 'button', onclick: skipRest }, f.skip),
      h('button', { class: `btn primary${f.send.ready ? '' : ' dim'}`, type: 'button', 'aria-label': f.send.a11y, title: tip(f.send.label, '⌘↩'), onclick: send }, f.send.label));
  };

  const renderToast = () => {
    toast.hidden = !S.toast;
    put(toast, ...(S.toast ? [icon('undo'), S.toast] : []));
  };

  const renderFigures = () => {
    doc.querySelectorAll('figure.cm-figure').forEach((fig) => {
      const enlarge = fig.querySelector('.fh .enlarge');
      if (enlarge) enlarge.replaceChildren(icon('expand'), L('enlarge', 'Enlarge'));
      const err = S.figures?.[fig.dataset.fig]?.error;
      if (err && !fig.classList.contains('failed')) failFigure(fig, err, fig.querySelector('pre.mermaid')?.textContent ?? '');
    });
    doc.querySelectorAll('figure.cm-excerpt').forEach((fig) => {
      const stale = fig.querySelector('.stale');
      if (stale) stale.textContent = S.excerpts?.[fig.dataset.x]?.stale ?? '';
      const open = fig.querySelector('.open-nvim');
      if (open) {
        const label = L('openInNvim');
        open.style.display = label ? '' : 'none';
        open.replaceChildren(label);
      }
    });
    doc.querySelectorAll('aside.cm-remark .rl').forEach((el) => { el.textContent = L('remark', 'Claude · note'); });
  };

  const applyCursor = () => {
    doc.querySelectorAll('.cm-cursor').forEach((el) => el.classList.remove('cm-cursor'));
    const el = blockEl(ui.cursor);
    if (el && !el.classList.contains('cm-ask')) el.classList.add('cm-cursor');
  };

  let carry = null;
  const renderAll = () => {
    if (!S) return;
    const kept = carry;
    carry = null;
    const active = kept?.f ?? [...fields.values()].find((f) => f.ta === document.activeElement);
    const range = kept?.range ?? (active ? [active.ta.selectionStart, active.ta.selectionEnd] : null);
    rendering = true;
    renderHead();
    renderOutline();
    renderQuestions();
    renderBlocks();
    renderFigures();
    renderDocNote();
    renderFooter();
    renderToast();
    applyCursor();
    fields.forEach((f) => { if (f.ta.isConnected) autosize(f.ta); });
    rendering = false;
    if (active?.ta.isConnected) {
      active.ta.focus({ preventScroll: true });
      if (range) active.ta.setSelectionRange(range[0], range[1]);
    }
    root.classList.toggle('readonly', ro());
  };

  const go = (target) => {
    const el = blockEl(target);
    if (!el) return;
    setCursor(el, 'start');
  };

  const setCursor = (el, block = 'nearest') => {
    ui.cursor = el.dataset.b ?? el.id ?? null;
    ui.focusQ = el.dataset.q ?? null;
    ui.optFocus = null;
    renderQuestions();
    renderOutline();
    applyCursor();
    el.scrollIntoView({ block, behavior: 'instant' });
  };

  const focusTarget = (target, urgent) => {
    const el = blockEl(target);
    if (!el) return false;
    ui.urgent = urgent;
    setCursor(el, 'center');
    renderFooter();
    if (urgent && S.footer?.moved) live.textContent = S.footer.moved;
    return true;
  };

  const send = () => {
    if (ro()) return;
    commitFields(emit);
    const open = questions().filter(isOpenQ);
    if (open.length && S.footer?.send?.ready === false) {
      focusTarget(open[0].block, true);
      return;
    }
    emit({ op: 'send' });
  };

  const skipRest = () => {
    commitFields(emit);
    emit({ op: 'skipRest' });
  };

  const nextOpen = () => {
    const open = questions().filter(isOpenQ);
    if (!open.length) {
      if (S.footer?.sent?.next) emit({ op: 'next' });
      return;
    }
    const order = [...doc.querySelectorAll('[data-b]')].map((el) => el.dataset.b);
    const at = order.indexOf(ui.cursor);
    const after = open.find((q) => order.indexOf(q.block) > at) ?? open[0];
    focusTarget(after.block, false);
  };

  const asideFrom = (q, b, quote) => {
    ui.urgent = false;
    if (quote) emit({ op: 'aside', b, quote });
    else if (q && ui.optFocus && q.options.some((o) => o.value === ui.optFocus)) emit({ op: 'aside', q: q.id, value: ui.optFocus });
    else if (q) emit({ op: 'aside', q: q.id });
    else if (b) emit({ op: 'aside', b });
  };

  const currentQ = () => (ui.focusQ ? qById(ui.focusQ) : null);

  const commentOn = (b) => {
    const el = blockEl(b);
    if (!el || el.classList.contains('cm-ask')) return;
    openEditor(`c:${b}`);
  };

  const copy = (text) => emit({ op: 'copy', text });

  const plainText = (el) => {
    const clone = el.cloneNode(true);
    clone.querySelectorAll('.cm-mark, .cm-comment').forEach((node) => node.remove());
    return clone.textContent.trim();
  };

  const figureSvg = (fig) => {
    const svg = fig.querySelector('.mermaid-diagram svg, svg.chart, .fb > svg');
    if (svg) return svg;
    const img = fig.querySelector('.fb img');
    if (!img) return null;
    const w = img.naturalWidth || 640;
    const hgt = img.naturalHeight || 360;
    return svgEl('svg', { viewBox: `0 0 ${w} ${hgt}`, width: w, height: hgt }, svgEl('image', { href: img.src, width: w, height: hgt }));
  };

  const enlarge = (fig) => {
    const svg = figureSvg(fig);
    if (!svg) return;
    const title = [fig.dataset.label, fig.dataset.kindWord].filter(Boolean).join(' \u00b7 ');
    C.lightbox.open(svg, ro() ? null : () => commentOn(fig.dataset.b), title);
  };

  const keyFor = (event) => (event.code?.startsWith('Digit') ? event.code.slice(5) : event.key);

  document.addEventListener('keydown', (event) => {
    if (!S || event.defaultPrevented || C.lightbox.isOpen()) return;
    if (event.target.closest?.('textarea, input')) return;
    if (!sheet.hidden) return;
    const cmd = event.metaKey || event.ctrlKey;
    if (cmd && event.key === 'Enter') {
      event.preventDefault();
      if (!event.repeat) send();
      return;
    }
    if (event.repeat && !['j', 'k'].includes(event.key)) return;
    if (cmd && event.key === '\\') {
      event.preventDefault();
      if (ro()) return;
      const sel = getSelection();
      const text = sel?.toString().trim();
      const block = sel?.anchorNode?.parentElement?.closest('[data-b]');
      if (text && block && !block.classList.contains('cm-ask')) asideFrom(null, block.dataset.b, text);
      else asideFrom(currentQ(), ui.cursor);
      return;
    }
    if (event.metaKey || event.ctrlKey) return;
    if (event.key === 'Escape') {
      if (!menuEl.hidden || !ctxEl.hidden) {
        menuEl.hidden = true;
        ctxEl.hidden = true;
      } else if (S.change) {
        cancelChange();
      } else {
        ui.focusQ = null;
        renderAll();
      }
      return;
    }
    if (event.altKey && !event.shiftKey && event.code === 'KeyX' && S.reject) {
      event.preventDefault();
      reject();
      return;
    }
    if (event.altKey && !event.code?.startsWith('Digit')) return;
    const key = keyFor(event);
    const q = currentQ();
    if (key === 'j' || key === 'k') {
      event.preventDefault();
      const list = [...doc.querySelectorAll('[data-b]')].filter((el) => el.offsetParent !== null);
      const at = list.findIndex((el) => el.dataset.b === ui.cursor);
      const next = list[Math.min(list.length - 1, Math.max(0, at + (key === 'j' ? 1 : -1)))];
      if (next) setCursor(next);
    } else if (/^[1-9]$/.test(key) && q && q.kind !== 'text') {
      event.preventDefault();
      const o = q.options.find((x) => x.value === key);
      if (o) pickOption(q, key);
    } else if (key === '0' && q?.none) {
      event.preventDefault();
      pickNone(q);
    } else if (key === 'o' && q?.other) {
      event.preventDefault();
      openEditor(`o:${q.id}`);
    } else if (key === 'c') {
      event.preventDefault();
      if (q && q.kind !== 'text') openEditor(`n:${q.id}`);
      else if (ui.cursor) commentOn(ui.cursor);
    } else if (key === 'a') {
      event.preventDefault();
      if (!ro()) asideFrom(q, ui.cursor);
    } else if (key === 'n') {
      event.preventDefault();
      nextOpen();
    } else if (key === 'Enter') {
      const fig = blockEl(ui.cursor);
      if (fig?.matches('figure.cm-figure')) {
        event.preventDefault();
        enlarge(fig);
      }
    }
  });

  // The entry that the app adds to the menu of the page.
  const appItem = () => {
    const title = document.documentElement.dataset.menuItem;
    return title ? [title, () => C.post({ type: 'menuItem' })] : null;
  };

  const showCtx = (x, y, items) => {
    if (!items.some(Boolean)) {
      ctxEl.hidden = true;
      return false;
    }
    ctxEl.replaceChildren(...items.filter(Boolean).map(([label, run, key]) => h('button', {
      type: 'button',
      onclick: () => { ctxEl.hidden = true; run(); },
    }, label, key ? kbd(key) : null)));
    ctxEl.hidden = false;
    ctxEl.style.left = `${Math.min(x, window.innerWidth - Math.max(ctxEl.offsetWidth, 178) - 12)}px`;
    ctxEl.style.top = `${Math.max(12, Math.min(y, window.innerHeight - ctxEl.offsetHeight - 12))}px`;
    return true;
  };

  const contextFor = (target, x, y) => {
    if (!S) return false;
    const optionRowEl = target.closest('.cq-opt:not(.none):not(.other)');
    const section = target.closest('section.cm-ask');
    if (section) {
      const q = qById(section.dataset.q);
      if (!q) return false;
      const items = [appItem()];
      if (optionRowEl && !ro()) {
        const value = optionRowEl.dataset.value;
        const o = q.options.find((x2) => x2.value === value);
        items.push([q.kind === 'multi' ? L('tick', 'Tick') : L('pick', 'Pick'), () => pickOption(q, value)]);
        items.push([L('askAside', 'Ask aside'), () => emit({ op: 'aside', q: q.id, value }), 'a']);
        if (o) items.push([L('addNote', 'Add a note'), () => { ui.focusQ = q.id; openEditor(`n:${q.id}`); }, 'c']);
      } else if (!ro()) {
        items.push([L('askAside', 'Ask aside'), () => emit({ op: 'aside', q: q.id }), 'a']);
        if (q.kind !== 'text') items.push([L('addNote', 'Add a note'), () => { ui.focusQ = q.id; openEditor(`n:${q.id}`); }, 'c']);
      }
      return showCtx(x, y, items);
    }
    const el = target.closest('[data-b]');
    if (!el) return false;
    const b = el.dataset.b;
    const items = [appItem()];
    if (el.matches('figure.cm-figure')) items.push([L('enlarge', 'Enlarge'), () => enlarge(el), '↩']);
    if (!ro()) {
      items.push([L('comment', 'Comment'), () => commentOn(b), 'c']);
      items.push([L('askAside', 'Ask aside'), () => emit({ op: 'aside', b }), 'a']);
    }
    if (el.matches('figure.cm-excerpt')) items.push([L('copyPath', 'Copy path'), () => copy(el.dataset.path)]);
    else items.push([L('copyText', 'Copy text'), () => copy(plainText(el))]);
    return showCtx(x, y, items);
  };

  doc.addEventListener('contextmenu', (event) => {
    if (event.target.closest('textarea, a')) return;
    if (contextFor(event.target, event.clientX, event.clientY)) event.preventDefault();
  });

  // Shorter than the long press of the system: it does not start to select text that the page has closed for selection by then.
  const PRESS = 400;
  let press = null;
  let holding = 0;
  // A long press opens this menu, so the system must not select the text under the finger too.
  const holdText = () => {
    clearTimeout(holding);
    document.documentElement.classList.add('held');
    getSelection().removeAllRanges();
  };
  const lift = () => {
    clearTimeout(holding);
    if (document.documentElement.classList.contains('held')) holding = setTimeout(() => document.documentElement.classList.remove('held'), 300);
    setTimeout(() => { press = null; }, 0);
  };
  doc.addEventListener('touchstart', (event) => {
    if (event.touches.length !== 1 || event.target.closest('textarea')) return;
    const t = event.touches[0];
    const target = event.target;
    clearTimeout(press?.timer);
    press = { x: t.clientX, y: t.clientY, fired: false };
    press.timer = setTimeout(() => {
      press.fired = contextFor(target, press.x, press.y);
      if (press.fired) holdText();
    }, PRESS);
  }, { passive: true });
  doc.addEventListener('touchmove', (event) => {
    const t = event.touches[0];
    if (press && Math.hypot(t.clientX - press.x, t.clientY - press.y) > 10) clearTimeout(press.timer);
  }, { passive: true });
  doc.addEventListener('touchend', (event) => {
    clearTimeout(press?.timer);
    if (press?.fired) event.preventDefault();
    lift();
  });
  doc.addEventListener('touchcancel', () => {
    clearTimeout(press?.timer);
    lift();
  });
  document.addEventListener('selectionchange', () => {
    const s = getSelection();
    if (document.documentElement.classList.contains('held') && !s.isCollapsed) s.removeAllRanges();
  });
  doc.addEventListener('click', (event) => {
    if (press?.fired) {
      event.stopPropagation();
      event.preventDefault();
    }
  }, true);

  document.addEventListener('click', (event) => {
    if (!menuEl.contains(event.target)) menuEl.hidden = true;
    if (!ctxEl.contains(event.target)) ctxEl.hidden = true;
  });

  doc.addEventListener('click', (event) => {
    const fig = event.target.closest('figure.cm-figure');
    if (!fig || event.target.closest('button, a, textarea')) return;
    if (!event.target.closest('.mermaid-diagram, svg.chart, .fb > svg, .fb > img')) return;
    event.stopPropagation();
    enlarge(fig);
  }, true);

  doc.addEventListener('focusin', (event) => {
    if (rendering) return;
    const section = event.target.closest?.('section.cm-ask');
    if (section && ui.focusQ !== section.dataset.q) ui.focusQ = section.dataset.q;
  });

  let hoverTimer = null;
  let hoverB = null;
  const showHover = (el) => {
    if (!S || ro() || touch()) return;
    clearTimeout(hoverTimer);
    const b = el.dataset.b;
    if (hoverB === b && !hover.hidden) return;
    hoverB = b;
    const rect = el.getBoundingClientRect();
    const docRect = doc.getBoundingClientRect();
    const padLeft = parseFloat(getComputedStyle(doc).paddingLeft) || 0;
    const y = rect.top + window.scrollY + 3;
    hover.replaceChildren(
      h('button', { type: 'button', title: L('comment', 'Comment'), 'aria-label': L('comment', 'Comment'), style: `left:${Math.max(2, docRect.left + padLeft - 30)}px;top:${y}px`, onclick: () => commentOn(b) }, icon('plus')),
      h('button', { type: 'button', title: L('askAsideTip'), 'aria-label': L('askAside', 'Ask aside'), style: `left:${Math.min(rect.right + 6, window.innerWidth - 28)}px;top:${y}px`, onclick: () => emit({ op: 'aside', b }) }, icon('aside')));
    hover.hidden = false;
  };
  const hideHover = () => {
    clearTimeout(hoverTimer);
    hoverTimer = setTimeout(() => { hover.hidden = true; hoverB = null; }, 250);
  };
  document.addEventListener('mouseover', (event) => {
    if (!S) return;
    if (event.target.closest?.('#ask-hover')) {
      clearTimeout(hoverTimer);
      return;
    }
    const el = event.target.closest?.('#doc [data-b]:not(.cm-ask)');
    if (el) showHover(el);
    else hideHover();
  });

  const failFigure = (fig, message, source) => {
    fig.classList.add('failed');
    const body = fig.querySelector('.fb');
    if (!body) return;
    const lines = source.split('\n');
    const bad = Number((/line (\d+)/.exec(message) ?? [])[1]) - 1;
    const pre = h('pre', null, h('code', null, lines.map((line, i) => h('span', i === bad ? 'bad' : null, `${line}\n`))));
    let shown = true;
    const toggle = h('button', { class: 'btn', type: 'button', onclick: () => {
      shown = !shown;
      pre.hidden = !shown;
      toggle.textContent = shown ? L('hideSource', 'Hide source') : L('showSource', 'Show source');
    } }, L('hideSource', 'Hide source'));
    body.replaceChildren(h('div', 'failed',
      h('div', 'm', icon('warn'), h('b', null, L('couldntDraw', "Couldn't draw this diagram"))),
      h('div', 'err', message),
      h('div', 'btns', toggle, h('button', { class: 'btn', type: 'button', onclick: () => copy(source) }, L('copySource', 'Copy source'))),
      pre));
  };

  const niceStep = (raw) => {
    const pow = 10 ** Math.floor(Math.log10(raw || 1));
    const f = raw / pow;
    return (f <= 1 ? 1 : f <= 2 ? 2 : f <= 5 ? 5 : 10) * pow;
  };

  const drawChart = (spec, W, title) => {
    const H = 240;
    const m = { l: 36, r: 10, t: 36, b: 26 };
    const id = `hatch${++chartId}`;
    const max = Math.max(1, ...spec.values.flat());
    const step = niceStep(max / 4);
    const yMax = Math.ceil(max / step) * step;
    const plotW = Math.max(40, W - m.l - m.r);
    const plotH = H - m.t - m.b;
    const y = (v) => m.t + plotH - (v / yMax) * plotH;
    const groups = spec.categories.length;
    const gw = plotW / groups;
    const tone = ['var(--accent)', 'var(--muted)'];
    const fill = (i) => (i < 2 ? tone[i] : `url(#${id}-${i})`);
    const defs = svgEl('defs');
    [2, 3].forEach((i) => {
      defs.append(svgEl('pattern', { id: `${id}-${i}`, width: 6, height: 6, patternUnits: 'userSpaceOnUse', patternTransform: 'rotate(45)' },
        svgEl('rect', { width: 6, height: 6, style: `fill:${tone[i - 2]};fill-opacity:0.18` }),
        svgEl('rect', { width: 2.5, height: 6, style: `fill:${tone[i - 2]}` })));
    });
    const svg = svgEl('svg', { class: 'chart', viewBox: `0 0 ${W} ${H}`, width: W, height: H, role: 'img', 'aria-label': `${title} (${spec.type} chart)` }, defs);
    svg.append(svgEl('title', {}, title));
    const text = (x, yy, s, extra = {}) => svgEl('text', { x, y: yy, style: `fill:${extra.fill ?? 'var(--muted)'};font-size:${extra.size ?? 11}px`, 'text-anchor': extra.anchor ?? 'start', ...(extra.attrs ?? {}) }, String(s));
    let lx = m.l;
    spec.series.forEach((name, i) => {
      svg.append(svgEl('rect', { x: lx, y: 11, width: 9, height: 9, rx: 2, style: `fill:${fill(i)};stroke:${tone[i % 2]};stroke-width:1` }));
      svg.append(text(lx + 14, 19.5, name, { fill: 'var(--text-2)' }));
      lx += 14 + name.length * 6.4 + 14;
    });
    if (spec.unit) svg.append(text(W - m.r, 19.5, spec.unit, { anchor: 'end' }));
    for (let v = 0; v <= yMax + 1e-9; v += step) {
      const yy = y(v);
      svg.append(svgEl('line', { x1: m.l, x2: W - m.r, y1: yy, y2: yy, style: `stroke:${v === 0 ? 'var(--border-strong)' : 'var(--border)'};stroke-width:1` }));
      svg.append(text(m.l - 6, yy + 3.5, v, { anchor: 'end' }));
    }
    const showValues = spec.series.length * groups <= 12;
    spec.categories.forEach((cat, c) => {
      const cx = m.l + gw * c + gw / 2;
      svg.append(text(cx, H - 8, cat, { anchor: 'middle' }));
      const tip = `${cat} · ${spec.series.map((s, i) => `${s} ${spec.values[i][c]}`).join(' · ')}${spec.unit ? ` ${spec.unit}` : ''}`;
      const g = svgEl('g', { class: 'grp' }, svgEl('title', {}, tip), svgEl('rect', { x: m.l + gw * c, y: m.t, width: gw, height: plotH, style: 'fill:transparent' }));
      if (spec.type === 'bar') {
        const band = Math.min(gw * 0.7, spec.series.length * 28);
        const bw = band / spec.series.length;
        spec.series.forEach((_, i) => {
          const v = spec.values[i][c];
          const x = cx - band / 2 + bw * i;
          const top2 = y(v);
          g.append(svgEl('rect', { class: 'bar', x: x + 1, y: top2, width: Math.max(1, bw - 2), height: Math.max(0, y(0) - top2), rx: 1.5, style: `fill:${fill(i)};stroke:${tone[i % 2]};stroke-width:${i > 1 ? 1 : 0}` }));
          if (showValues) g.append(text(x + bw / 2, top2 - 4, v, { anchor: 'middle', fill: 'var(--text-2)', size: 10.5 }));
        });
      }
      svg.append(g);
    });
    if (spec.type === 'line') {
      const dashes = ['', '5 4', '2 3', '8 3 2 3'];
      spec.series.forEach((_, i) => {
        const pts = spec.categories.map((__, c) => [m.l + gw * c + gw / 2, y(spec.values[i][c])]);
        svg.append(svgEl('path', { d: pts.map((p, k) => `${k ? 'L' : 'M'}${p[0]} ${p[1]}`).join(''), style: `fill:none;stroke:${tone[i % 2]};stroke-width:2;stroke-dasharray:${dashes[i] || 'none'}` }));
        pts.forEach((p, c) => {
          svg.append(svgEl('circle', { cx: p[0], cy: p[1], r: 3.5, style: `fill:var(--code-bg);stroke:${tone[i % 2]};stroke-width:2` }));
          if (showValues) svg.append(text(p[0], p[1] - 8, spec.values[i][c], { anchor: 'middle', fill: 'var(--text-2)', size: 10.5 }));
        });
      });
    }
    return svg;
  };

  const drawCharts = () => {
    doc.querySelectorAll('figure.cm-figure[data-kind="chart"]').forEach((fig) => {
      const body = fig.querySelector('.fb');
      if (!body || fig.classList.contains('failed')) return;
      let spec;
      try {
        spec = JSON.parse(fig.dataset.chart);
      } catch {
        return;
      }
      const cs = getComputedStyle(body);
      const W = Math.max(240, Math.floor(body.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight)));
      if (body.dataset.w === String(W) && body.querySelector('svg.chart')) return;
      body.dataset.w = String(W);
      body.replaceChildren(drawChart(spec, W, fig.dataset.title ?? ''));
    });
  };

  const fitDiagrams = () => {
    const fontPx = parseFloat(getComputedStyle(root).getPropertyValue('--size')) || 13;
    const min = Math.min(1, 8 / fontPx);
    doc.querySelectorAll('.fb .mermaid-diagram').forEach((box) => {
      const svg = box.querySelector('svg');
      const vb = svg?.viewBox?.baseVal;
      if (!vb?.width) return;
      const room = box.clientWidth || box.parentElement.clientWidth;
      const fit = Math.min(1, room / vb.width, 360 / vb.height);
      const scale = touch() ? Math.min(1, room / vb.width) : Math.max(min, fit);
      svg.style.width = `${vb.width * scale}px`;
      svg.style.height = `${vb.height * scale}px`;
      svg.style.maxWidth = 'none';
    });
  };

  const figureHead = (fig) =>
    h('div', 'fh',
      icon('claude'),
      h('span', null, fig.dataset.label ?? ''),
      h('span', 'ft', fig.dataset.title ?? ''),
      spacer(),
      h('span', 'fk', fig.dataset.kindWord ?? ''),
      h('span', 'slot'),
      h('button', { class: 'btn quiet enlarge', type: 'button', onclick: () => enlarge(fig) }, icon('expand'), 'Enlarge'));

  const buildFigure = (fig) => {
    const caption = fig.querySelector(':scope > figcaption');
    const body = h('div', 'fb');
    [...fig.childNodes].forEach((node) => {
      if (node !== caption) body.append(node);
    });
    if (fig.dataset.kind === 'chart') body.replaceChildren();
    fig.replaceChildren(...[figureHead(fig), body, caption].filter(Boolean));
    if (fig.dataset.kind === 'diagram') fig.append(h('button', { class: 'pill', type: 'button', onclick: () => enlarge(fig) }, icon('expand'), L('tapToEnlarge', 'Tap to enlarge')));
    const failed = body.querySelector('pre.mermaid-failed');
    if (failed) {
      const message = body.querySelector('.mermaid-error')?.textContent ?? '';
      failFigure(fig, message, failed.textContent);
    }
  };

  const buildExcerpt = (fig) => {
    const pre = fig.querySelector('pre');
    const head = h('div', 'fh',
      icon('git'),
      h('span', 'ft mono', fig.dataset.title ?? ''),
      h('span', 'fk', fig.dataset.range ?? ''),
      spacer(),
      h('span', 'slot'),
      h('button', { class: 'btn quiet open-nvim', type: 'button', onclick: () => emit({ op: 'openFile', x: fig.dataset.x }) }));
    const stale = h('div', 'stale');
    const kids = [head, stale];
    if (fig.dataset.missing) {
      kids.push(h('div', 'missing',
        h('div', 'm', icon('warn'), h('span', null, fig.dataset.missing)),
        fig.dataset.reason ? h('div', 'why', fig.dataset.reason) : null,
        h('div', 'why', L('excerptNotSent', 'the excerpt is not sent with your answers')),
        h('div', 'btns',
          h('button', { class: 'btn', type: 'button', onclick: () => emit({ op: 'aside', b: fig.dataset.b }) }, icon('aside'), L('askAside', 'Ask aside')),
          h('button', { class: 'btn', type: 'button', onclick: () => copy(fig.dataset.path) }, L('copyPath', 'Copy path')))));
    } else if (pre) {
      kids.push(pre);
    }
    fig.replaceChildren(...kids);
  };

  const buildRemark = (el) => {
    const content = [...el.childNodes];
    el.replaceChildren(h('div', 'rh', icon('claude'), h('span', 'rl', 'Claude · note'), spacer(), h('span', 'slot')), ...content);
  };

  const decorate = () => {
    doc.prepend(foldRow);
    doc.append(noteEl);
    doc.querySelectorAll('figure.cm-figure').forEach(buildFigure);
    doc.querySelectorAll('figure.cm-excerpt').forEach(buildExcerpt);
    doc.querySelectorAll('aside.cm-remark').forEach(buildRemark);
    doc.querySelectorAll('[data-b]').forEach((el) => el.classList.add('cm-b'));
    drawCharts();
    fitDiagrams();
  };

  const sheetSetup = () => {
    sheet = h('div', { class: 'ask-sheet', hidden: true, role: 'dialog', 'aria-modal': 'true' });
    sheet.addEventListener('mousedown', (event) => {
      if (event.target === sheet) closeSheet();
    });
    document.body.append(sheet);
  };

  const closeSheet = () => {
    sheet.hidden = true;
    sheet.replaceChildren();
  };

  const openSheet = () => {
    const d = S.dismiss;
    if (!d || S.reject) return;
    const ta = h('textarea', { rows: 3, spellcheck: 'false' });
    const confirm = h('button', { class: 'btn danger', type: 'button', disabled: true, title: tip(d.confirm, '⌘↩'), onclick: () => submit() }, d.confirm);
    const submit = () => {
      const reason = ta.value.trim();
      if (!reason) return;
      closeSheet();
      emit({ op: 'dismiss', reason });
    };
    ta.addEventListener('input', () => {
      confirm.disabled = ta.value.trim() === '';
      autosize(ta);
    });
    ta.addEventListener('keydown', (event) => {
      event.stopPropagation();
      if (event.key === 'Escape') {
        event.preventDefault();
        closeSheet();
      } else if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
        event.preventDefault();
        if (!event.repeat) submit();
      }
    });
    sheet.replaceChildren(h('div', 'panel',
      h('h3', null, d.title),
      h('p', null, d.body),
      h('label', null, d.field),
      ta,
      h('div', 'btns',
        h('button', { class: 'btn quiet', type: 'button', title: tip(d.cancel, '⎋'), onclick: closeSheet }, d.cancel),
        confirm)));
    sheet.hidden = false;
    ta.focus();
  };

  const mount = () => {
    if (top) return;
    top = h('header', { id: 'ask-top' });
    side = h('nav', { id: 'ask-outline', 'aria-label': 'In this doc' });
    foot = h('footer', { id: 'ask-footer', hidden: true });
    foldRow = h('div', 'cm-fold-row');
    noteEl = h('div', 'cm-docnote');
    hover = h('div', { id: 'ask-hover', hidden: true });
    menuEl = h('div', { class: 'ask-menu', role: 'menu', hidden: true });
    ctxEl = h('div', { class: 'ask-ctx', role: 'menu', hidden: true });
    live = h('div', { class: 'sr', role: 'status', 'aria-live': 'polite' });
    toast = h('div', { class: 'ask-toast', role: 'status', hidden: true });
    document.body.insertBefore(top, doc);
    document.body.append(side, foot, toast, hover, menuEl, ctxEl, live);
    sheetSetup();
    decorate();
  };

  C.hooks.beforeBody = () => {
    if (!top) return;
    const f = [...fields.values()].find((x) => x.ta === document.activeElement);
    carry = f ? { f, range: [f.ta.selectionStart, f.ta.selectionEnd] } : null;
    rendering = true;
  };

  C.hooks.afterBody = () => {
    if (!top) return;
    decorate();
    renderAll();
  };

  C.hooks.mermaidError = ({ fig, message }) => {
    const key = `${fig}:${message}`;
    if (reported.has(key)) return;
    reported.add(key);
    emit({ op: 'mermaidError', fig: fig ?? '', message });
  };

  let lastWidth = 0;
  new ResizeObserver(() => {
    if (!top) return;
    const width = doc.clientWidth;
    root.style.setProperty('--top-h', topHeight());
    if (width === lastWidth) return;
    lastWidth = width;
    drawCharts();
    fitDiagrams();
  }).observe(doc);

  C.hooks.topBlock = () => [...doc.querySelectorAll('[data-b], .cm-ask')].find((x) => x.offsetParent !== null && x.getBoundingClientRect().bottom > 0);

  C.setAsk = (json, typed = []) => {
    const next = typeof json === 'string' ? JSON.parse(json) : json;
    const same = S?.request === next.request;
    if (same && next.rev < S.rev) return false;
    S = next;
    restored.clear();
    if (!ro()) {
      for (const edit of next.queuedEdits ?? []) {
        if (Object.hasOwn(patch, edit.op)) patch[edit.op](edit.b ?? edit.q, edit.text);
      }
      // Compare against the saved and queued text before overlaying the draft.
      for (const edit of next.localEdits ?? []) {
        const key = edit.op === 'comment' ? `c:${edit.b}` : edit.op === 'note' ? `n:${edit.q}` : edit.op === 'docNote' ? 'd:' : null;
        if (key && specOf(key).value(idOf(key)).trim() !== edit.text.trim()) restored.set(key, edit.text.trim());
        if (Object.hasOwn(patch, edit.op)) patch[edit.op](edit.b ?? edit.q, edit.text);
      }
    }
    if (!same) restoreTyped(typed.map((edit) => JSON.parse(edit)));
    received = JSON.stringify(next);
    echoes = same && !ro() ? echoes.filter((echo) => echo.rev > next.rev) : [];
    echoes.forEach((echo) => echo.apply());
    mount();
    renderSoon();
    return true;
  };

  C.askRefused = (json) => {
    const key = eventKey(JSON.parse(json));
    const at = echoes.findIndex((echo) => echo.key === key);
    if (at < 0) return;
    echoes.splice(at, 1);
    echoes.slice(at).forEach((echo) => { echo.rev -= 1; });
    S = JSON.parse(received);
    echoes.forEach((echo) => echo.apply());
    renderSoon();
  };

  const typed = () => {
    const el = document.activeElement;
    if (el?.tagName !== 'TEXTAREA' || el.readOnly) return null;
    return { el, key: [...fields].find(([, f]) => f.ta === el)?.[0] ?? 'reason' };
  };

  C.askFields = () => {
    const tell = () => C.post({ type: 'field', key: typed()?.key ?? null });
    document.addEventListener('focusin', tell);
    document.addEventListener('focusout', () => queueMicrotask(tell));
  };

  C.askSpot = () => {
    const at = typed();
    if (!at) return null;
    const { left, top, width, height } = at.el.getBoundingClientRect();
    const { value, selectionStart: from, selectionEnd: to } = at.el;
    return { key: at.key, before: value.slice(0, from), after: value.slice(to), selected: to > from, rect: [left, top, width, height] };
  };

  C.askInsert = (key, text) => typed()?.key === key && document.execCommand('insertText', false, text);

  C.askFocus = (target, urgent = false) => focusTarget(target, urgent === true);
  const commitFields = (send) => [...fields.keys()].forEach((key) => commit(key, false, send));
  // Back can destroy the message handler. Return edits in the reply instead.
  C.askCommit = () => {
    const edits = [];
    commitFields((event) => edits.push(JSON.stringify(event)));
    return edits;
  };
  C.askMenu = (op) => {
    if (!S) return false;
    commitFields(emit);
    if (op === 'asideOpen') {
      if (!S.asides?.next) return false;
      emit({ op, session: S.asides.next });
      return true;
    }
    if (ro() || !(S.menu ?? []).some((item) => item.op === op)) return false;
    menuAction(op);
    return true;
  };
})();
