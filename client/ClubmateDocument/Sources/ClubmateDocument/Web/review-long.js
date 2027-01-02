// A long answer shows its first lines and a button for the rest. An answer that the person opened, or saw while it came, stays whole as long
// as the page lives.
(() => {
  const P = window.clubmate.reviewParts;
  const most = 6;
  const whole = new Set();

  // The lines of the text from top to bottom. Cells of one table row are one line.
  const linesOf = (words) => {
    const walker = document.createTreeWalker(words, NodeFilter.SHOW_TEXT);
    const range = document.createRange();
    const rects = [];
    while (walker.nextNode()) {
      range.selectNodeContents(walker.currentNode);
      rects.push(...[...range.getClientRects()].filter((r) => r.width > 0 && r.height > 0));
    }
    const lines = [];
    for (const { top, bottom } of rects.sort((a, b) => a.top - b.top)) {
      const last = lines.at(-1);
      if (last && (top + bottom) / 2 < last.bottom) last.bottom = Math.max(last.bottom, bottom);
      else lines.push({ top, bottom });
    }
    return lines;
  };

  const fold = (id, { words, el }, changed, lineCount = most) => {
    const size = `${words.clientWidth}|${getComputedStyle(words).fontSize}`;
    if (words.dataset.size === size) return;
    words.dataset.size = size;
    const lines = linesOf(words);
    const more = lines.length - lineCount;
    const old = el.querySelector('.review-more-lines');
    if (more <= 0) {
      old?.remove();
      words.classList.remove('folded');
      return;
    }
    const top = words.getBoundingClientRect().top;
    words.style.setProperty('--lines', `${Math.ceil(Math.min(lines[lineCount - 1].bottom + 1, lines[lineCount].top) - top)}px`);
    const button = old ?? P.make('button', 'review-more-lines');
    button.dataset.target = `lines:${id}`;
    const draw = () => {
      const isWhole = whole.has(id);
      words.classList.toggle('folded', !isWhole);
      button.textContent = isWhole ? 'Show less' : `Show ${more} more line${more === 1 ? '' : 's'}`;
      button.setAttribute('aria-expanded', String(isWhole));
    };
    const turn = () => {
      if (!whole.delete(id)) whole.add(id);
      draw();
      changed();
    };
    button.onclick = () => {
      const from = button.getBoundingClientRect().top;
      turn();
      // The end of the answer goes away over the button, so the page follows it.
      if (!whole.has(id)) window.scrollBy({ top: button.getBoundingClientRect().top - from, behavior: 'instant' });
    };
    // Find and Tab reach text that is not in view.
    words.reveal = (rect) => { if (!whole.has(id) && rect.bottom > words.getBoundingClientRect().bottom + 1) turn(); };
    if (!old) {
      words.addEventListener('focusin', (event) => words.reveal(event.target.getBoundingClientRect()));
      words.addEventListener('clubmate-found', (event) => words.reveal(event.target.getBoundingClientRect()));
      words.after(button);
    }
    draw();
  };

  P.long = { fold, keep: (id) => whole.add(id) };
})();
