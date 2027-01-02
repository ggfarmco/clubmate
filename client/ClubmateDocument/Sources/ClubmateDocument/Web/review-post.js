// The small parts of a conversation: its symbols, its menu and its messages.
// The words of a person are plain text. The words of the agent come as HTML that the core made from Markdown.
(() => {
  const C = window.clubmate;
  const P = C.reviewParts;
  const glyphs = {
    bubble: 'M4 4h16a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2h-9l-6 4v-4H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2Z',
    check: 'M12 2a10 10 0 1 1-.01 0M7 12l3 3 7-7',
    clock: 'M12 3a9 9 0 1 1-.01 0M12 7v5l3 2',
    stop: 'M12 2a10 10 0 1 1-.01 0M9 9h6v6H9Z',
    person: 'M12 5a4 4 0 1 1-.01 0M4 21q0-6 8-6t8 6',
    agent: 'M5 6h14a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2ZM12 3v3M8 11v3m8-3v3',
    more: 'M5 12h.2m6.8 0h.2m6.8 0h.2',
    down: 'M6 9l6 6 6-6',
    clip: 'M19.6 10 10 19.6a5.4 5.4 0 0 1-7.6-7.5L12 2.5a3.7 3.7 0 0 1 5.3 5.2l-9.6 9.6a2 2 0 0 1-2.8-2.8l8.4-8.4',
    edit: 'M4 16L17 3l4 4L8 20l-5 1ZM14 6l4 4',
    note: 'M4 3h16v12l-6 6H4ZM14 21v-6h6M8 8h8M8 12h4',
    cross: 'M6 6l12 12M18 6 6 18',
  };
  P.icon = (name) => `<svg viewBox="0 0 24 24" aria-hidden="true" class="review-icon ${name}"><path d="${glyphs[name]}"/></svg>`;

  P.make = (tag, className, ...children) => {
    const el = document.createElement(tag);
    if (className) el.className = className;
    if (tag === 'button') el.type = 'button';
    el.append(...children);
    return el;
  };
  P.button = (label, press, { icon, className = 'btn' } = {}) => {
    const el = P.make('button', className);
    if (icon) el.innerHTML = P.icon(icon);
    el.append(label);
    el.addEventListener('click', press);
    return el;
  };
  // A person who was asked has the first letter of their name.
  P.avatar = (by, name = '') => {
    if (by === 'guest') return P.make('span', 'review-avatar guest', name.replace('@', '').slice(0, 1).toUpperCase());
    const el = P.make('span', by === 'agent' ? 'review-avatar agent' : 'review-avatar');
    el.innerHTML = P.icon(by === 'agent' ? 'agent' : 'person');
    return el;
  };

  // One menu at a time, in the row of its button.
  let menu = null;
  const close = (back = false) => {
    if (!menu) return false;
    const { el, from } = menu;
    menu = null;
    el.remove();
    from.setAttribute('aria-expanded', 'false');
    if (back) from.focus({ preventScroll: true });
    return true;
  };
  P.closeMenu = close;
  P.hasMenu = () => menu != null;
  P.menu = (from, entries) => {
    const again = menu?.from === from;
    close();
    if (again) return;
    const el = P.make('div', 'review-menu');
    el.setAttribute('role', 'menu');
    for (const { label, detail, danger, off, press } of entries) {
      const row = P.button(P.make('span', 'review-menu-label', label), () => {
        close(true);
        press();
      }, { className: danger ? 'danger' : '' });
      if (detail) row.append(P.make('span', 'review-menu-detail', detail));
      row.setAttribute('role', 'menuitem');
      row.disabled = off != null;
      if (off) row.title = off;
      el.append(row);
    }
    el.addEventListener('keydown', (event) => {
      const rows = [...el.querySelectorAll('button:enabled')];
      const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
      if (event.key === 'Escape') close(true);
      else if (step) rows[(rows.indexOf(document.activeElement) + step + rows.length) % rows.length]?.focus();
      else return;
      event.preventDefault();
      event.stopPropagation();
    });
    from.after(el);
    from.setAttribute('aria-expanded', 'true');
    menu = { el, from };
    el.querySelector('button:enabled')?.focus();
  };
  document.addEventListener('mousedown', (event) => {
    if (menu && !menu.el.contains(event.target) && !menu.from.contains(event.target)) close();
  }, true);

  const minute = 60_000;
  P.ago = (at, now = new Date()) => {
    const then = new Date(at);
    const age = now - then;
    if (age < minute) return 'Just now';
    if (age < 60 * minute) return `${Math.floor(age / minute)} min ago`;
    const days = Math.round((new Date(now).setHours(0, 0, 0, 0) - new Date(then).setHours(0, 0, 0, 0)) / (24 * 60 * minute));
    if (days === 0) return then.toLocaleTimeString('en', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
    if (days === 1) return 'Yesterday';
    return then.toLocaleDateString('en', { day: 'numeric', month: 'short', ...(then.getFullYear() === now.getFullYear() ? {} : { year: 'numeric' }) });
  };

  const callers = { agent: 'Claude', reviewer: 'Reviewer' };
  // `when` has other words for the time of the message.
  P.post = (message, { live = false, thread, when = P.ago } = {}) => {
    const name = P.make('b', '', message.by === 'guest' ? message.name : callers[message.by] ?? 'You');
    const time = P.make('time', '', live ? 'Now' : when(message.at));
    time.dateTime = message.at;
    const who = P.make('div', 'review-who', name, time);
    const words = P.make('div', 'review-words');
    if (message.html) {
      words.innerHTML = message.html;
    } else {
      words.classList.add('plain');
      words.append(...P.people.marked(message.text, message.to));
    }
    const el = P.make('div', 'review-post', P.avatar(message.by, message.name), P.make('div', '', who, words, ...P.pictures.post(message, thread)));
    el.dataset.by = message.by;
    const tick = () => {
      if (!live) time.textContent = when(message.at);
    };
    return { el, who, words, tick };
  };
})();
