// The approved A1 card uses the same text styles as the Mac Docs popup.
import { readFileSync } from 'node:fs'

const at = file => new URL(file, import.meta.url)
const read = file => readFileSync(at(file), 'utf8')
const web = '../../../client/ClubmateDocument/Sources/ClubmateDocument/Web/'
const assets = '../../system/assets/'
const fonts = read(assets+'fonts.css').split('\n')
  .filter(line => /jetbrains.*(400|600)|inter.*(400|600|700)/.test(line)).join('\n')
  .replace(/url\('assets\/(.*?)'\)/g, (_, file) =>
    'url(data:font/woff2;base64,' + readFileSync(at(assets+file)).toString('base64') + ')')
const palette = read('../../system/tokens/roles.css').split('.cm.comp')[0] +
  read(assets+'cm.css').match(/^\.th-mate(?:light)?\{\n[^}]+\}/gm).join('\n')

// Keep the renderer's actual heading, paragraph, list, table, excerpt and comment rules.
// Scope its selectors to a frame. The simulated viewport in a sheet is its own container.
function extract(source, first, end) {
  const start = source.indexOf(first)
  const stop = source.indexOf(end, start)
  if (start < 0 || stop < 0) throw Error('Check document styles near '+first)
  return source.slice(start,stop)
}
const doc = read(web+'document.css'), ask = read(web+'ask.css')
const renderer = [
  extract(doc,':root {','pre.mermaid'),
  extract(ask,'html.ask {','html.ask #doc'),
  extract(ask,'.cm-mark {','#ask-hover {'),
  extract(ask,'.cm-comment {','.cm-ask {'),
  extract(ask,'.cm-remark {','.fh {')
].join('\n').replaceAll('#doc','.paper').replaceAll('100vw','100cqw').replace('html, body {','html {')
  .replace(/([^{}]+)\{([^{}]*)\}/g, (_, selectors, text) => {
    const scoped = selectors.trim().split(/,\s*(?![^()]*\))/).map(s =>
      /^(html|body|:root)\b/.test(s) ? s.replace(/^(html|body|:root)/,'.reader') : '.reader '+s)
    return scoped.join(', ')+'{'+text+'}\n'
  })
const inPoints = css => css.replace(/(-?[\d.]+)px/g,'calc($1 * var(--pt))')
const light = palette.match(/^\.th-matelight\{[^}]+\}/gm).join('\n')
  .replaceAll('.th-matelight','main:has(#light:checked) section .mock')
const css = [fonts,palette,light,read('page.css'),inPoints(renderer),inPoints(read('thread.css'))].join('\n')

const glyphs = {
  bubble:'M4 4h16a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2h-9l-6 4v-4H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2Z',
  edit:'M4 16L17 3l4 4L8 20l-5 1ZM14 6l4 4',
  clock:'M12 3a9 9 0 1 1-.01 0M12 7v5l3 2',
  note:'M4 3h16v12l-6 6H4ZM14 21v-6h6M8 8h8M8 12h4',
  check:'M12 2a10 10 0 1 1-.01 0M7 12l3 3 7-7',
  user:'M12 5a4 4 0 1 1-.01 0M4 21q0-6 8-6t8 6',
  agent:'M5 6h14a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2ZM12 3v3M8 11v3m8-3v3',
  more:'M5 12h.2m6.8 0h.2m6.8 0h.2', up:'M6 15l6-6 6 6', down:'M6 9l6 6 6-6',
  find:'M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0M15 15l6 6',
  pop:'M9 4h11v13H9zM6 8H4v13h11v-1', close:'M5 5l14 14m0-14L5 19',
  stop:'M12 2a10 10 0 1 1-.01 0M9 9h6v6H9Z', reply:'M10 6l-7 6 7 6v-4q7 0 11 5-1-10-11-10Z',
  arrow:'M4 12h16m-6-6 6 6-6 6', unfold:'M6 10l6-6 6 6m-12 4 6 6 6-6',
  file:'M5 2h9l5 5v15H5ZM14 2v6h5M9 12h6m-6 4h6'
}
const icon = (id,label='')=>`<svg class="symbol" viewBox="0 0 24 24" ${label?'role="img" aria-label="'+label+'"':'aria-hidden="true"'}>${label?'<title>'+label+'</title>':''}<path stroke-width="${id==='more'?3.6:1.75}" d="${glyphs[id]}"/></svg>`
const gap = '<span class="space"></span>'
const row = (html,cls='')=>'<div class="row '+cls+'">'+html+'</div>'
const btn = (label,kind='quiet')=>'<span class="btn '+kind+'">'+label+'</span>'
const avatar = me => '<span class="avatar '+(me?'human':'bot')+'">'+icon(me?'user':'agent')+'</span>'
const caret = '<span class="caret"></span>'
const name = 'session-switch.md'
export const editLabel='Check edit'
const pins = {
  ready:['edit',editLabel,editLabel], person:['clock','@dana','Waiting for @dana · 2 h'],
  note:['note','Note','Saved note · Only you'], done:['check','','Resolved'],
  shut:['bubble','4','Four messages'], open:['bubble','','Collapse conversation']
}
function pin(id){
  const [symbol,label,title]=pins[id]
  return '<span class="pin '+id+'" title="'+title+'">'+icon(symbol,title)+label+'</span>'
}
const sentence = 'Once it appears, keep it on screen for at least 300 ms.'
const revision = 'Keep the spinner visible for at least 300 ms, even if the session is ready sooner.'
const words = [
  ['You','2 min ago','Why keep the spinner for 300 ms?'],
  ['Claude','1 min ago','A brief flash is distracting. Fast sessions skip the spinner.'],
  ['You','Just now','What if the session is ready after 210 ms?'],
  ['Claude','Now','The spinner appears at 200 ms. It stays until 500 ms.']
]
function thread(){
  const posts=words.map(([who,when,text],n)=>{
    const live=n===words.length-1
    const head='<b>'+who+'</b> <time>'+when+'</time>'+gap+
      (live?icon('stop','Stop answer'):n===0?icon('more','Thread menu'):'')
    return '<div class="post">'+avatar(who==='You')+'<div>'+row(head,'who')+
      '<div class="words">'+text+(live?caret:'')+'</div></div></div>'
  }).join('')
  return '<div class="conversation a1 live">'+posts+
    row(avatar(true)+'<span class="replyBox">Reply…</span>'+btn(icon('check')+'Resolve'),'response')+'</div>'
}
const toolbar = (title=name,nav=false)=> row('<b>'+title+'</b>'+gap+
  (nav?icon('up','Previous thread')+icon('down','Next thread'):'')+
  '<span class="jump '+(nav?'chosen':'')+'">'+icon('bubble')+'5 threads <span class="waiting">1 needs you · '+editLabel+'</span>'+icon('down')+'</span>'+
  icon('find','Find')+icon('pop','Pop out')+icon('close','Close'),'toolbar')
function board(body,{width=1000,height=800,light=false,cls=''}={}){
  return `<div class="size" style="max-width:${width}px"><div class="cm mock ${cls} th-${light?'matelight':'mate'}" style="--pt:${100/width}cqw;${height?'height:calc('+height+' * var(--pt))':''}">${body}</div></div>`
}
const reader = (content,cls='')=>'<div class="reader column sheet '+cls+'"><div class="paper">'+content+'</div></div>'

// A plan edited from docs/ui-latency.md sections The rule, Session switch, Measure and Numbers.
const heading = '<h1>Switching sessions on Mac</h1>'
const intro = '<p>A click on a session row changes the screens at once. The main area shows the last view the client has for that session. The highlight and the view must change in the same pass, even when the connection is slow.</p>'
const toggle = ()=>'<label class="fold"><input type="checkbox" aria-label="Fold the conversation">'+pin('open')+pin('shut')+'</label>'
const excerpt = (state='live')=>'<p class="passage">If there is no saved view, show the frame immediately. After 200 ms, show a small spinner in the centre. '+
  (state==='shut'?sentence:'<mark>'+sentence+'</mark>')+' '+
  (state==='live'?toggle():pin('shut'))+'</p>'
function plan(){
  return heading+intro+
    '<ol><li class="place">Select the session locally. '+pin('done')+'</li><li>Show the saved view without waiting for a network reply. If there is no connection, keep that copy available to read.</li>'+
    '<li class="place">Replace the saved copy when the live view arrives. '+pin('ready')+'</li></ol>'+
    '<h2>Opening a session for the first time</h2>'+excerpt()+thread()+
    '<p class="place">Fade in the content over 150 ms. Skip the fade with Reduce Motion. '+pin('person')+'</p>'+
    '<p class="place">Keep keyboard focus in the prompt during the transition. '+pin('note')+'</p>'+
    '<div class="continuation"><h2>What to keep between visits</h2>'+
    '<p>When a page leaves the screen, keep its model and its copy on disk. Keep the transcript data in memory. No view of that session stays mounted. The live answer replaces the copy in place.</p>'+
    '<h2>After a software update</h2><p>The saved labels can be out of date. Wait for the live answer before showing the copy. If the connection drops or the page fails to open, show the copy. With no connection, show it at once.</p>'+
    '<figure class="cm-figure"><div class="pathway">Select a row '+icon('arrow')+'Show saved view '+icon('arrow')+'Apply live update</div><figcaption>Returning to a session with a saved view</figcaption></figure>'+
    '<h2>Check the result</h2><p>Measure the time from the click to the end of the pass that handled it. Run the same sequence of warm switches on both builds. Check the first opening separately.</p>'+
    '<pre><code>cm ui latency</code></pre>'+
    '<table><thead><tr><th>Session switch</th><th>Before</th><th>After</th></tr></thead><tbody>'+
    '<tr><td>Content shown after a click</td><td>177–194 ms</td><td>83–84 ms</td></tr>'+
    '<tr><td>Apply the live update</td><td>63–109 ms</td><td>2–3 ms</td></tr>'+
    '<tr><td>First opening after launch</td><td>182–200 ms</td><td>97–104 ms</td></tr></tbody></table>'+
    '<p>These are the medians of two starts in the Mac transcript test on 8 December. Track the longest later pass as well. A fast click can still lead to a slow redraw.</p></div>'
}
const choice = (group,id,label,checked=false)=>`<input type="radio" name="${group}" id="${id}" ${checked?'checked':''}><label for="${id}">${label}</label>`
export { at, read, css, inPoints, icon, gap, row, btn, avatar, caret, name, pin, sentence,
  revision, thread, toolbar, board, reader, plan, excerpt, choice }
