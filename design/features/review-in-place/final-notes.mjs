import { read } from './reader.mjs'

const table=(head,rows)=>'<table><thead><tr>'+head.map(h=>'<th>'+h+'</th>').join('')+'</tr></thead><tbody>'+
  rows.map(cols=>'<tr>'+cols.map(c=>'<td>'+c+'</td>').join('')+'</tr>').join('')+'</tbody></table>'
const fold=(title,body)=>'<details><summary>'+title+'</summary>'+body+'</details>'
const pairs=rows=>'<dl>'+rows.map(([t,d])=>'<div><dt>'+t+'</dt><dd>'+d+'</dd></div>').join('')+'</dl>'

// Include every row from the Docs passport, also those outside this release.
function inventory(){
  const rows=read('../../screens/docs.md').split('\n').filter(line=>line.startsWith('| ')).slice(1)
  const items=rows.map(line=>{
    const cols=line.slice(1,-1).split('|').map(s=>s.trim().replaceAll('&','&amp;').replaceAll('<','&lt;')
      .replaceAll('>','&gt;').replace(/\*\*(.*?)\*\*/g,'<b>$1</b>').replaceAll('`',''))
    if(cols.length!==3)throw Error('Check Docs passport row '+line)
    const [item,place,device]=cols
    let result='Stays'
    if(!place&&!device)result='Stays · group'
    if(item.startsWith('Margin,'))result='Gone in review · marks, comments, updates and local comparisons appear. No outline, general history or direct editor.'
    if(item.startsWith('Confirmations,'))result='Gone in review · drafts, unread dots and the attention count appear.'
    if(item.startsWith('The file changed:'))result='Moved in review · switch the visible text at Compare. Ordinary reading still reloads.'
    if(item.startsWith('"Ask a person"'))result='Stays · one private question. A shared thread is separate.'
    if(item.startsWith('File name'))result='Stays · thread count beside it during review.'
    return [...cols,result]
  })
  return fold('Docs passport · '+items.length+' rows including groups',table(['Today','Place','Device','In this design'],items))
}
const keys=[
  ['Type after selection','Start a draft, keeping the first character.','Only an explicit text selection takes priority over single letters. Copy and native selection still work.'],
  ['@ · ↓ ↑ · ↩','Choose a recipient at a word boundary.','The chat composer uses @ for files. In the review field the picker takes Return first. Escape leaves literal text.'],
  ['⌘V · ⌘C','Paste pictures or text into a draft. Copy a selection.','Keep the Mac edit commands. Outside a field no picture is sent.'],
  ['↩ · ⇧↩ / ⌥↩','Ask, reply or send as a guest. Add a line with a modifier.','Only in a focused field. Elsewhere activate the focused control. Find owns Return in its field.'],
  ['⌘↩','Submit the focused message.','Never apply an edit or send a batch from a field. Other sheets, terminal review and Agents keep their own bindings.'],
  ['⇥ / ⇧⇥ · Space','Focus in either direction and activate the focused control.','Include chips, Remove, Attach, thread arrows, scope, menus, Stop and Undo change. Space types in the field.'],
  ['↑ ↓ · ↩','Select a thread from the header list.','List only. Keep page scrolling, native caret motion and figure controls.'],
  ['⌘F · ⌘G / ⇧⌘G','Find and step through matches.','Keep document search and its focus. A thread never takes these keys.'],
  ['⌘= · ⌘− · ⌘0','Zoom the page or reset.','An enlarged diagram keeps its own +, − and 0. Viewer controls change only the picture.'],
  ['Esc','Close the frontmost layer first.','Viewer, diagram, picker or Find first. Leave a field with its draft saved, then fold, then close the popup. Never stop the author.'],
  ['⌘/ · ⌘W · ⇧⌘O · ⇧⌘J','Pane keys, close, pop out, switch focus.','Keep the Mac bindings. No new global shortcut.']
]
export const appendix=()=>fold('Full change list',pairs([
  ['Added','A selection bubble, draft per place, Ask, Fix this, Save note, attachments, people, unread dots, Stop answer, Open session, Resolve and Reopen. A thread list, per-person Take back, Send notes, Mark reviewed, Show change, Compare, Undo change and Looks good.'],
  ['Gone','No existing action goes away. During review, the automatic swap of a changed passage and the absence of comments and marks end.'],
  ['Moved','In review only, a new revision waits behind Updated and Compare. The normal Docs page still reloads as it does today.'],
  ['New patterns','A card anchored to a passage with a live reply, removable picture previews, multiple recipients with scoped access, an applied edit with a local undo and an unread mark in the margin.'],
  ['Unchanged','Open Doc, Materials, Ask a person, ask documents, Wiki, Factory decisions, stored copies, the session transcript and editor review keep their current behaviour.']
]))+inventory()+fold('Keys and conflicts',table(['Keys','Review','Priority and overlap'],keys))+
  fold('What the reader and core need',pairs([
    ['Today','Ask a person carries a quote, one text question of up to 700 characters and an optional temporary read-only document. It has one recipient, no shared thread and no picture attachments. Its answer can prompt the session. Keep that route separate.'],
    ['Entry','Enable inline review on Mac for Markdown with a known Claude author session. Use the same document in the popup and its own window. Without an author association keep the ordinary reader. Stored copies stay read-only.'],
    ['SDUI','No new node. Add optional document.review with source, displayed and latest revisions, capabilities, thread list and allowed actions. Reuse header buttons, menu and list. Update review state in the page without replacing its body.'],
    ['Place','Each thread needs a stable ID, block or figure, text offsets, quote, neighbouring text and original revision. Keep both versions. Move an anchor only on a unique match. Show Place changed with the original if uncertain.'],
    ['Messages','Store author, time, text, recipient IDs and token ranges, image references, delivery, unread and per-person state. Keep private notes outside the shared history. Store drafts locally by user, document and thread.'],
    ['Addressing','Show Fix this only when writing to the author alone. When people are tagged, Ask names the recipients to prevent accidental edits. Saving a note sends no invitations. Before sending a batch, review its recipients and shared pictures.'],
    ['Bridge','Send action, thread, place, expected revision, text, mentions, share scope and image IDs through the document bridge. Use a request ID for safe retries. Return progress, changes, errors and permitted actions by ID. Preserve focus and scroll.'],
    ['Agent','Ask uses an invisible read-only conversation with the author context. Fix this joins the author’s normal queue. Stop affects only the question. A human reply updates the thread without prompting the author. Include that advice in the next explicit request.'],
    ['People','Check every recipient against current workspace access. Keep one invitation and Needs you entry per person. Addressing chooses who gets a notification. All active guests can read the thread. Their answers are advice. Nobody gains editing rights.'],
    ['Access','Share the passage by default. Whole document adds a read-only copy of this version, with outside links inactive. No other threads, notes, session or local paths. Keep the same scope after resolution.'],
    ['After an answer','Clear only that person’s Needs you entry. Keep the invitation and a link back to the thread. They can read and reply with text or pictures until resolution. Closing a window leaves the thread open.'],
    ['Read only','Resolve and Looks good leave the shared material available for reading. Hide the field and reject new replies while resolved. Revocation or loss of workspace access ends all access, including picture reads. Recheck rights on every request.'],
    ['Pictures','Use composer paste, drop and File, upload references and chat thumbnails. Keep a versioned copy of each sent picture, including agent images, so later edits cannot change what was shared. Bind reads to this thread. Pending uploads stay local until ready.'],
    ['File','Order edits per document. Recheck the passage before each write. Record the actual before and after text. Undo reverses this edit only when it still matches. If edits overlap, show both requests and Compare before another write.'],
    ['Return','Persist the last read version and unread messages per viewer. A file change clears Reviewed for affected content. Resolve closes one thread. Approval stays a separate decision on a version.']
  ]))+fold('Later versions',pairs([
    ['Code','Use a diff with anchors on either side of a change.'],
    ['Design pages','Point to a region of an HTML board without triggering its controls.'],
    ['Codex sessions','Add the same read-only reply and author edit routes after checking session support.'],
    ['iPhone and iPad','Adapt the reader, attachments and conversations to touch and smaller widths.']
  ]))
