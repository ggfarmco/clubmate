// Local, deterministic state for the design review. No request leaves this page.
const $=id=>document.getElementById(id)
const shapes={
  arrow:'m9 6 6 6-6 6',back:'m15 6-6 6 6 6',down:'m6 9 6 6 6-6',
  plus:'M4 12h16M12 4v16',close:'m6 6 12 12M18 6 6 18',search:'M18 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0Zm-2 5 5 6',
  panel:'M3 4h18v16H3z M9 4v16',grid:'M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z',
  tray:'M3 13 7 5h10l4 8v6H3zM3 13h5l2 3h4l2-3h5',
  plan:'M9 5h12M9 12h12M9 19h12M3 5h1M3 12h1M3 19h1',
  clock:'M12 3a9 9 0 1 1-.01 0M12 7v5l3 2',

  question:'M21 11a9 8 0 0 1-9 8H8l-5 3 1-6a9 8 0 1 1 17-5ZM9.7 8.5a2.4 2.4 0 1 1 3.8 2c-1 .65-1.5 1-1.5 2M12 15.5h.01',
  approve:'M4 4h16v16H4z M8 12l3 3 5-6',merge:'M8 6a2 2 0 1 1-4 0 2 2 0 1 1 4 0ZM6 8v8m2 2a2 2 0 1 1-4 0 2 2 0 1 1 4 0ZM6 9q0 6 11 6h4m-4-4 4 4-4 4',
  alert:'M12 3 2 20h20ZM12 9v4m0 3h.01',play:'M12 3a9 9 0 1 1-.01 0M10 8l6 4-6 4z',
  check:'m4 12 5 5L20 6',done:'M21 12a9 9 0 1 1-9-9q3 0 5 1M8 12l3 3 10-10',
  doc:'M5 2h9l5 5v15H5zM14 2v6h5M9 12h6M9 16h6',
  sun:'M17 12a5 5 0 1 1-10 0 5 5 0 0 1 10 0M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1 1m12 12 1 1M5 19l1-1M18 6l1-1',
  moon:'M20 15A9 9 0 0 1 9 3a9 9 0 1 0 11 12Z',mic:'M9 5a3 3 0 0 1 6 0v6a3 3 0 0 1-6 0ZM5 10v1a7 7 0 0 0 14 0v-1m-7 8v4M9 22h6',
  thread:'M3 4h18v13H9l-5 4v-4H3ZM7 9h10M7 13h6',people:'M12 8a4 4 0 1 1-8 0 4 4 0 1 1 8 0ZM2 20a6 6 0 0 1 12 0M16 5q6 3 0 7m1 3q5 0 5 5',
  code:'m8 7-5 5 5 5m8-10 5 5-5 5M14 4l-4 16',term:'M3 4h18v16H3zM7 9l3 3-3 3m6 0h4',
  folder:'M2 6h8l2 2h10v12H2z',spark:'M11 3q0 9 9 9-9 0-9 9 0-9-9-9 9 0 9-9ZM19 2v6m-3-3h6',
  flag:'M5 21V4q4-3 8 0t7 0v10q-3 3-7 0t-8 0',more:'M5 12h.2M12 12h.2M19 12h.2'
}
const icon=(k,n=16)=>`<svg width="${n}" height="${n}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="${k==='more'?3:1.75}" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${shapes[k]}"/></svg>`
const safe=t=>String(t).replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;')
const btn=(a,t,c='',title='',attrs='')=>`<button data-act="${a}" class="${c}" ${title?`title="${title}" aria-label="${title}"`:''} ${attrs}>${t}</button>`
const flex='<span class="space"></span>'
const row=(a,b,c='')=>`<div class="row ${c}">${a}${flex}${b}</div>`
const link=(a,k,t)=>btn(a,icon(k)+t+flex+icon('arrow',14),'line')
const tabs=(list,value,action)=>Object.entries(list).map(([v,t])=>btn(action+':'+v,t,'','',`aria-pressed="${v===value}"`)).join('')
const devices={mac:'Mac',small:'800 pt',pad:'iPad',phone:'iPhone'}
