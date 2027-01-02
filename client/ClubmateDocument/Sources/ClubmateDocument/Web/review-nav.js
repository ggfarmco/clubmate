// The way from thread to thread, and what the app must know of the page before a key or a frame comes: what Esc leaves here, and which answer
// the person has before their eyes.
(() => {
  const C = window.clubmate;
  const P = C.reviewParts;
  const least = 24;

  // The thread before or after the open one in the order of the text. With none open, the one nearest to the top of the screen.
  const next = (lines, open, delta) => {
    const threads = lines.filter((line) => !line.draft);
    if (threads.length === 0) return null;
    const at = threads.findIndex((line) => line.thread === open);
    if (at >= 0) return threads[(at + delta + threads.length) % threads.length].thread;
    const isBelow = (line) => line.lost || line.top >= window.scrollY;
    return (delta > 0 ? threads.find(isBelow) ?? threads[0] : threads.findLast((line) => !isBelow(line)) ?? threads.at(-1)).thread;
  };

  // The app gets a state once, until it changes or the app starts again with this page.
  const told = new Map();
  const tell = (op, body) => {
    const json = JSON.stringify(body);
    if (told.get(op) === json) return;
    told.set(op, json);
    P.tell(op, body);
  };

  const isInView = (el) => {
    const box = el?.getBoundingClientRect();
    return box != null && el.checkVisibility() && Math.min(box.bottom, window.innerHeight) - Math.max(box.top, 0) >= Math.min(least, box.height);
  };

  P.nav = { next, tell, isInView, reset: () => told.clear() };
})();
