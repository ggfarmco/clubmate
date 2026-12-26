(() => {
  let tracking = false;
  let touched = false;
  let place = null;
  const settle = () => {
    if (place == null) return;
    scrollTo({ left: scrollX, top: place, behavior: 'instant' });
    if (Math.abs(scrollY - place) < 1) place = null;
  };
  addEventListener('scroll', () => {
    if (tracking && place == null) window.webkit.messageHandlers.clubmatePlace.postMessage(scrollY);
  }, { passive: true });
  for (const name of ['wheel', 'keydown', 'mousedown', 'touchstart']) {
    addEventListener(name, () => {
      touched = true;
      place = null;
    }, { capture: true, passive: true });
  }
  globalThis.clubmateTrack = (y) => {
    tracking = true;
    if (y == null || touched) return;
    place = y;
    settle();
    new ResizeObserver(settle).observe(document.body ?? document.documentElement);
  };
})();
