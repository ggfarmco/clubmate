// node design/features/review-in-place/final.mjs
import { writeFileSync } from 'node:fs'
import { at, read, css, inPoints, icon, gap, row, btn, name, pin, sentence, revision, caret, editLabel,
  thread, toolbar, board, reader, plan, excerpt, choice } from './reader.mjs'
import { frame, card, foot, message, place, field, exchange,
  duo, marks, statusRow, pictures, people, guestAccess, changed, resolved } from './cards.mjs'
import { viewer, preview } from './pictures.mjs'
import { appendix } from './final-notes.mjs'

const p=s=>'<p>'+s+'</p>'
const section=(id,title,copy,body)=>'<section id="'+id+'"><h2>'+title+'</h2>'+p(copy)+body+'</section>'
const pair=(n,title,copy,before,after)=>'<article class="compare"><h3><span>0'+n+'</span>'+title+'</h3>'+p(copy)+
  '<div class="twins">'+[before,after].map((image,i)=>'<figure><figcaption>'+(i?'With review':'Today')+'</figcaption>'+image+'</figure>').join('')+'</div></article>'
const selected='<p class="passage"><mark class="selected">'+sentence+'</mark></p>'
const before=body=>frame(body,712,'baseline')
const simpleHeader=row('<b>'+name+'</b>'+gap+icon('find')+icon('pop')+icon('close'),'toolbar')
const notify=row(icon('edit')+'Updated · 2 passages'+gap+btn('Compare','secondary'),'update')
const why='Why keep the spinner for 300 ms?'
const ask=field(why)
const one=message('You','Just now',why,[],true)
const quiet=p('After 200 ms, show a small spinner in the centre.')
const oldMenu='<div class="names">'+row('Ask a person')+row('Copy')+'</div>'
const oldForm=whole=>before(row('<b>Ask a person</b>'+gap+icon('close'),'who')+
  row('To &nbsp; @dana'+gap+btn('Change'),'status')+p('“'+sentence+'”')+
  (whole?row(icon('file')+'Switching sessions on Mac · Whole document'+gap+btn('Remove','secondary'),'status'):'')+
  row(whole?'@dana can read it until they answer or you take the question back.':'@dana sees only this quote.','hint')+
  '<div class="plainField">Does this match what you see?</div>'+row(gap+btn('Send','primary'),'cm-btns'))
function compare(){
  return pair(1,'Ask where you read','Select a passage and type. Claude answers under the text. Save note keeps a private draft for later.',
    before(quiet+selected+oldMenu),frame(quiet+selected+ask))+
  pair(2,'Put a picture beside the question','Paste, drop or use the paperclip. Open pictures in the chat viewer. A message can be just a picture.',
    oldForm(false),frame(place()+field('Does this match what you see?',['trace','list','view'])))+
  pair(3,'Bring two colleagues into one thread','Type @ in any message. Each person gets the passage, this thread and its pictures, including older ones. A larger share requires your choice.',
    oldForm(true),
    frame(card(message('Claude','1 min ago','Here is the timing.',['trace'],true)+duo)))+
  pair(4,'Inspect an edit and keep a way back','Fix this lets the author edit the file immediately because later work can depend on it. Looks good closes the thread. Undo change reverses just this edit.',
    before('<h2>Opening a session for the first time</h2>'+quiet+p(revision)+p('Fade in the content over 150 ms.')),
    frame(changed()))+
  pair(5,'Return to the passage without losing your place','Keep the version you are reading until you compare. A dot means a new reply. Amber means a decision. Find both in the header.',
    before(simpleHeader+quiet+p(revision)+p('Skip the fade with Reduce Motion.')),
    frame(toolbar(name,true)+notify+place(sentence,marks(true))+statusRow(true,'Spinner timing'),880))
}

const tab=(id,label,first=false)=>choice('screen',id,label,first)
function screens(){
  const base=plan()
  const live=thread()
  const withPeople=base.replace(live,exchange)
    .replace(excerpt(),place(sentence,marks(true))).replace(pin('person'),pin('shut'))
  const list='<div class="popover">'+row('<b>All threads</b>'+icon('down')+gap+'5','group')+
    row(icon('edit')+'Replacing the saved copy'+gap+'<span class="label">'+editLabel+'</span>','current')+
    row(icon('bubble')+'Spinner timing'+gap+'Answering')+statusRow(true)+
    row(icon('note')+'Keyboard focus'+gap+'Private note')+row(icon('check')+'Local selection'+gap+'Resolved')+
    row('Send 1 note'+gap+'Mark reviewed','end')+'</div>'
  const views=[
    ['popup','Popup',toolbar()+reader(withPeople,'a1'),1000,800],
    ['window','Own window',row('<b>Switching sessions on Mac</b>'+gap+icon('close'),'windowTitle')+
      toolbar().replace(icon('pop','Pop out'),'')+reader(base,'a1'),900,760],
    ['threads','Thread list',toolbar(name,true)+reader(base.replace(pin('person'),marks(true)),'a1')+list,1000,800]
  ]
  return '<div class="select">'+views.map(([id,label],i)=>tab(id,label,i===0)).join('')+'</div>'+
    views.map(([id,,body,width,height])=>'<div class="screen '+id+'">'+board(body,{width,height,cls:'scene'})+'</div>').join('')+
    p('Use the arrows in the header to move in reading order. Filter the list by state. Mark reviewed records your place in this version. Send notes includes only unsent notes. Open session in the thread menu takes you to the original author.')
}
const item=(title,copy,body,width)=>'<article><h3>'+title+'</h3>'+p(copy)+frame(body,width)+'</article>'
const grid=body=>'<div class="gallery">'+body+'</div>'
function cycle(){
  return grid(
    item('Select','Copy stays available. The bubble opens a field at the end of the selected block.',selected.replace('</p>','<span class="pin start">'+icon('bubble','Discuss passage')+'</span></p>'),832)+
    item('Draft','Start typing at the selection. Keep the draft here while you read other passages.',selected+ask)+
    item('0.2 s · Asked','Show the message immediately. Continue reading or write five more notes.',place()+card(one+row(icon('clock')+'Asking Claude…','status')+foot()))+
    item('3 s · Answering','The answer appears as it arrives. Stop only ends this answer.',place()+
      card(one+message('Claude','Now','A shorter flash can distract the reader.'+caret)+row(icon('stop')+'Stop answer','status')+foot()))+
    item('Answered','Reply to clarify. Fix this sends the discussion and requested change to the author.',place()+
      card(one+message('Claude','Just now','A shorter flash can distract the reader. Here the spinner stays until 500 ms.',['trace'])+foot(btn('Fix this','primary'))))+
    item('Fix this · Queued','The author finishes the current operation first. The menu leads to the author session.',
      card(message('You','Just now','Add the minimum time to the plan.',['trace'],true)+row(icon('clock')+'After the current operation'+gap+btn('Cancel'),'status')+
        '<div class="names threadMenu">'+row('Open session')+row('Delete thread')+'</div>'))+
    item('20 s · Saved to file','The file has changed. Show change opens the new revision at this passage.',changed())+
    item('Looks good · Resolved','The check opens history and Reopen. It grants no approval.',resolved+p('Fade in the content over 150 ms. Skip the fade with Reduce Motion.')+
      '<h2>Folded conversation</h2>'+excerpt('shut'),840)+
    item('Still working after two minutes','Show elapsed time and the last real activity. The author keeps working if you stop a question.',
      card(one+row(icon('clock')+'Reading the timing table · 2 min'+gap+btn('Stop answer'),'status')+foot()))+
    item('A new version arrived','Compare keeps the draft and scroll position. Neither an edit nor a reply moves you to another passage.',
      notify+place()+field('What about a slow first frame?',['view']))+
    item('Overlapping requests','Pause only the second edit. Compare both instructions against the latest wording before continuing.',
      card(message('You','Earlier','Keep the spinner visible for 300 ms.',[],true)+message('You','Queued','Hide it as soon as the session is ready.')+
        row('Same passage changed'+gap+btn('Cancel request')+btn('Compare','primary'),'status')))+
    item('The quote moved','When the match is uncertain keep the original quote. Compare before choosing a new place. Never undo over later edits.',
      card(message('Claude','Earlier','“'+sentence+'”',[],true)+row('Place changed'+gap+btn('Compare','primary'),'status'))))
}
function longReply(){
  const lines=[
    'Show the frame at once. Start the timer at the click.',
    'Use a single clock for both the click and the live reply.',
    'A saved session has a drawing ready.',
    'Put that drawing on screen first.',
    'Keep focus in the field.',
    'On the first visit there is no drawing.',
    'Show an empty frame while the session loads.',
    'Start the spinner after 200 ms.',
    'Here is the rule for an empty frame.'
  ]
  const code=['if ready < 200:','    show_content(ready)','else:','    show_spinner(200)','    show_content(max(ready, 500))']
  const checks=[
    'At 90 ms the first frame already has content.',
    'At 199 ms the spinner never appears.',
    'At 200 ms the spinner starts.',
    'At 210 ms the live reply is ready.',
    'At 499 ms the spinner is still visible.',
    'At 500 ms the minimum hold ends.',
    'At 610 ms the session can appear immediately.'
  ]
  const tail=['Keep the content ready while the spinner is visible.',
    'Do not apply a second delay when the timer ends.',
    'A later reply needs no extra timer.',
    'A second click cancels the previous timer.',
    'Use the session ID to reject a late reply.',
    'Measure the click and the first visible frame together.',
    'Record the first visit separately from later visits.',
    'Test a slow connection as well as a fast one.',
    'Check the same sequence with Reduce Motion enabled.']
  if(lines.length+code.length+checks.length+tail.length!==30)throw Error('Check reply length')
  return frame(place()+card(message('Claude','1 min ago',lines.slice(0,6).join('<br>')+
    '<details class="long"><summary><span>Show 24 more lines</span><span>Show less</span></summary>'+lines.slice(6).join('<br>')+
    '<pre><code>'+code.join('\n').replace('<','&lt;')+'</code></pre><ul>'+checks.map(t=>'<li>'+t+'</li>').join('')+
    '</ul>'+tail.join('<br>')+'</details>',[],true)+foot(btn('Fix this','primary'))))
}
function anchors(){
  const small=card(message('You','Just now','Does this include the first visit?',[],true)+foot())
  return grid(
    item('Two paragraphs','Use the last selected paragraph so the card never splits the quote.',
      '<p>Restore the saved view. <mark>Keep its focus.</mark></p>'+place('Show the live result when ready.')+small)+
    item('A list','Put the card after the last selected item, before the next number. Align it with the document.',
      '<ol><li>Select the session.</li><li><mark>Show the saved view.</mark></li></ol>'+small+'<ol start="3"><li>Apply the update.</li></ol>')+
    item('A table','Keep rows together. Highlight the selected cells and put the card below the table.',
      '<table><tr><th>Switch</th><th>Before</th><th>After</th></tr><tr><td>First frame</td><td>177 ms</td><td><mark>83 ms</mark></td></tr></table>'+small)+
    item('A code block','Keep the code intact for copying. Place the card below the entire block.',
      '<pre><code>select_session()\n<mark>show_cached_view()</mark>\nrequest_live_view()</code></pre>'+small)+
    item('A diagram','Anchor the whole figure. Keep click to enlarge and place the card below the caption.',
      '<figure class="cm-figure"><div class="pathway">Select a row '+icon('arrow')+'Show saved view '+icon('arrow')+'Apply live update</div><figcaption>Returning to a session</figcaption></figure>'+small)+
    item('Two threads at one place','One margin count opens a list of first lines. Expand one at a time to keep the passage in view.',
      place(sentence,'<span class="pin">'+icon('bubble')+'2 threads</span>')+
      row(icon('down')+'Does this include the first visit?'+gap+'1','indexRow')+small+
      row(icon('bubble')+'What if the session is ready sooner?'+gap+'4','indexRow'),880))
}

const style=css+'\n'+read('final.css')+'\n'+inPoints(read('card.css'))
const theme='<div class="select">'+choice('theme','dark','Dark',true)+choice('theme','light','Light')+'</div>'
function write(file,title,body,cls=''){
  const html=`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>${title} · Clubmate</title><style>${style}</style><body><main class="cm th-mate ${cls}">${body}</main>${viewer}<script>(${preview})()</script></body></html>`
  if(Buffer.byteLength(html)>=4*1024*1024||/\bzoom\s*:|url\((?!data:)/i.test(html))throw Error(file)
  writeFileSync(at(file+'.html'),html)
}
const head=(title,subtitle,toggle='')=>'<header class="mast"><div class="eyebrow">Clubmate &nbsp; / &nbsp; Mac &nbsp; / &nbsp; Markdown review</div>'+toggle+
  '<h1>'+title+'</h1>'+p(subtitle)+'</header>'
const picTitle='Pictures in the conversation'
const teamTitle='Ask people at the passage'
const picCopy='Use the same pictures as chat. Select a thumbnail to open the viewer.'
const teamCopy='The passage is enough context for most questions. Keep the rest of the document private by default.'
write('direction-pictures',picTitle,head(picTitle,picCopy)+pictures(),'direction')
write('direction-people',teamTitle,head(teamTitle,teamCopy)+people(true),'direction')
write('final','Review a plan in place',head('Review a plan in place','A1 · The conversation stays under the text, in the Docs popup or its own window.',theme)+
  '<nav>'+[['changes','Five changes'],['reader','In the plan'],['pictures','Pictures'],['people','People'],['cycle','Ask to resolve'],['places','Long replies and selections'],['notes','Scope and keys']].map(([id,t])=>'<a href="#'+id+'">'+t+'</a>').join('')+'</nav>'+
  '<section id="changes">'+compare()+'</section>'+
  section('reader','In the plan','Switch between the two Mac views and the thread list. Scroll the plan to see its diagram, command and table.',screens())+
  section('pictures',picTitle,picCopy,pictures())+
  section('people',teamTitle,teamCopy,people()+guestAccess())+
  section('cycle','From a question to a saved change','Example times illustrate the order of events. Reading can continue at every step.',cycle())+
  section('places','Keep the passage in sight','A 680 pt card shows six lines first. Expand the 30-line reply in place so the code and list keep their formatting.',longReply()+anchors())+
  section('notes','Scope and keys','Mac Markdown documents with a Claude author session. The examples use fictional participants and drawings.',appendix()))
