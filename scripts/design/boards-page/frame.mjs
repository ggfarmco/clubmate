const rootHeight = (board) => +(/^\s*<[^>]*\bstyle="(?:[^"]*[;\s])?height:\s*([\d.]+)px/i.exec(board)?.[1] || 0);

export const frame = (board, w, fit) => {
  const s = Math.min(1, fit / w);
  const h = rootHeight(board);
  return `<div class="frame" style="max-width:${Math.round(w * s)}px${h ? `;height:${Math.ceil(h * s)}px` : ''}"><div class="bp-board" data-w="${w}" style="width:${w}px;transform:scale(${s.toFixed(4)})">${board}</div></div>`;
};

export const fitter = `<style id="bp-fit-css">.page .frame>.bp-board{transform-origin:0 0}</style><script id="bp-fit">(()=>{const fit=f=>{const b=f.firstElementChild,s=Math.min(1,f.clientWidth/b.dataset.w);b.style.transform='scale('+s+')';f.style.height=Math.ceil(b.offsetHeight*s)+'px'};const ro=new ResizeObserver(es=>es.forEach(e=>fit(e.target.classList.contains('frame')?e.target:e.target.parentElement)));document.querySelectorAll('.page .frame').forEach(f=>{ro.observe(f);ro.observe(f.firstElementChild)})})()</script>`;

export const zooms = (html) => html.replace(/url\(data:[^)]*\)/g, '').match(/.{0,60}\bzoom\s*:[^;"}]*/g) || [];
