// Run with node design/work/needs-you-dismiss/boards.mjs from any checkout.
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs'

const read = file => readFileSync(new URL(file, import.meta.url), 'utf8')
const out = new URL('../../../build/design/needs-you-dismiss/', import.meta.url)
mkdirSync(out, { recursive: true })
const fonts = read('../../system/assets/fonts.css').split('\n').filter(line => /jetbrains.*(400|600)|inter.*(400|600|700)/.test(line))
  .join('\n').replace(/url\('assets\/(.*?)'\)/g, (_, file) =>
    'url(data:font/woff2;base64,' + readFileSync(new URL('../../system/assets/' + file, import.meta.url)).toString('base64') + ')')
// Keep both appearances in the same static document. The viewer needs no scripts.
const roles = read('../../system/tokens/roles.css') + '\n' + read('../../system/assets/c.css').split('.cm.comp{font-family')[0]
const light = roles.match(/^\.(?:th-matelight|th-clight|cm\.comp\.th-clight)\{[^}]*\}/gm)
  .map(line => 'body:has(#light:checked) ' + line.replace('.th-matelight', '.th-mate').replace('.th-clight', '.th-cdark')).join('\n')
const css = [fonts, roles, light, read('boards.css')].join('\n')

const shapes = {
  down: 'M6 9l6 6 6-6', right: 'M9 5l7 7-7 7', back: 'M15 4l-8 8 8 8',
  plus: 'M12 4v16M4 12h16', search: 'M16.5 10.5a6.5 6.5 0 1 1-13 0 6.5 6.5 0 1 1 13 0ZM15 15l6 6',
  check: 'M5 12l5 5 9-11', ask: 'M5 4h14q2 0 2 2v10q0 2-2 2h-6l-4 3v-3H5q-2 0-2-2V6q0-2 2-2ZM10 9a2 2 0 1 1 3 1.7L12 12m0 2.5h.01',
  hand: 'M6 13V6a1.5 1.5 0 0 1 3 0v5-8a1.5 1.5 0 0 1 3 0v8-7a1.5 1.5 0 0 1 3 0v7-5a1.5 1.5 0 0 1 3 0v8q0 8-7 8-4 0-6-4l-3-6q1-3 4 1Z',
  tray: 'M2 12l4-7h12l4 7v7H2ZM2 12h6l2 3h4l2-3h6',
  mic: 'M9 5a3 3 0 0 1 6 0v7a3 3 0 0 1-6 0ZM5 11a7 7 0 0 0 14 0M12 18v4m-3 0h6',
  photo: 'M3 4h18v16H3ZM3 17l6-6 5 5 3-3 4 4M15 8h.1',
  up: 'M12 20V4m-7 7 7-7 7 7', paper: 'M5 2h9l5 5v15H5ZM14 2v6h5M9 12h6m-6 4h6',
  clip: 'M18 10 9 19a4 4 0 0 1-6-6L13 3a5 5 0 0 1 7 7L10 20M7 14l9-9',
  panel: 'M2 4h20v16H2ZM9 4v16', info: 'M12 3a9 9 0 1 0 .1 0ZM12 11v5m0-9v.3',
  send: 'M2 10 22 2l-8 20-3-9ZM11 13 22 2',
  bell: 'M4 17h16q-3-3-3-8a5 5 0 1 0-10 0q0 5-3 8ZM10 20q2 2 4 0',
  more: 'M5 12h.2m6.8 0h.2m6.8 0h.2',
}
const icon = name => `<svg aria-hidden="true" viewBox="0 0 24 24"><path stroke-width="${name === 'more' ? 3.8 : 1.8}" d="${shapes[name]}"/></svg>`
const action = '<span class="action">No reply needed</span>'
const undo = '<div class="undo"><span>Removed from Needs you</span><strong>Undo</strong></div>'
const name = 'Welcome text', other = 'Check receipts', question = 'How are you?'
const request = 'Which greeting did you use?', answer = 'I used the shorter version.'
const mt = (title, line, cls = '', button = '') => `<div class="mr ${cls}"><div>${title}<small>${line}</small></div>${button}</div>`
const group = (title, n, mobile = false) => `<div class="group ${title === 'Needs you' ? 'needs' : ''}">${mobile ? '' : icon('down')}${title}${mobile ? ' · ' : ''}<b>${n}</b>${mobile ? (title === 'Needs you' ? '' : '<strong>＋</strong>') + icon('down') : ''}</div>`
const search = `<div class="search">${icon('search')} Search sessions</div>`
const macList = after => `<div class="mList">
  <div class="mBar"><i></i><i></i><i></i>${icon('panel')}<b>Agents</b>${icon('bell')}${icon('plus')}</div>
  ${search}
  ${after ? undo : ''}
  ${group('Needs you', after ? 1 : 2)}
  ${after ? '' : mt(name, question, 'hot selected', action)}
  ${mt(other, 'Run make test?', 'hot')}
  ${group('My sessions', after ? 3 : 2)}
  ${after ? mt(name, 'Done', 'selected') : ''}
  ${mt('Update the price labels', 'Done')}
  ${mt('Check the empty state', 'Done')}
  <div class="mFoot">${icon('right')} Other runs <span>3</span></div>
</div>`
const macSession = after => `<div class="mChat">
  <div class="mHead"><span class="state ${after ? '' : 'warn'}">${after ? icon('check') : '!'}</span><b>${name}</b>${icon('down')}
    <small class="${after ? '' : 'warn'}">${after ? 'Done' : 'Needs you'}</small><span class="materials">${icon('paper')} Materials</span>${icon('info')}</div>
  <div class="mBody"><div class="bubble">${request}</div>
    <div class="tool">${icon('right')} 3 actions: read 2 files, edited 1 file</div>
    <div>${answer}</div><div>${question}</div>
  </div>
  <div class="mDock">${after ? undo : `<div class="askline"><span>Needs you</span>${action}</div>`}
    <div class="mInput">${after ? 'Message' : 'Answer'} Claude…<div>Claude <span>Ask before edits · Ask when done</span> ${icon('clip')}<span class="send">${icon('send')} Send</span></div></div>
  </div></div>`
const glyph = kind => `<span class="glyph ${kind}">${icon(kind)}</span>`
const row = (kind, title, detail = '', extra = '', cls = '') => `<div class="row ${cls}">${glyph(kind)}<div class="copy">${title}${detail ? '<small>' + detail + '</small>' : ''}</div>${extra}${icon('right')}</div>`
const toolbar = `<div class="tools"><i></i>shop ${icon('down')}<span class="glass"><span class="dot">${icon('tray')}</span>${icon('mic')}${icon('plus')}</span></div>`
const mobileList = (after, pad) => `<div class="pList">${toolbar}<div class="large">Agents</div>${search}
  ${after && !pad ? undo : ''}
  ${group('Needs you', after ? 1 : 2, true)}
  <div class="rows">${after ? '' : row('ask', name, question, action, 'hot' + (pad ? ' picked' : ''))}
    ${row('hand', other, 'Run make test?', '', 'hot')}</div>
  ${group('main', 4, true)}
  <div class="rows">${row(after ? 'check' : 'ask', name, after ? '' : '↑ asks', '', after ? (pad ? 'picked' : '') : 'points')}
    ${row('hand', other, '↑ asks', '', 'points')}
    ${row('check', 'Update the price labels')}${row('check', 'Check the empty state')}</div>
</div>`
const pInput = after => `<div class="pInput"><span>${icon('mic')}</span><span>${icon('photo')}</span><span>${after ? 'Message Claude' : 'Answer Claude…'}</span><span>${icon('up')}</span></div>`
const mobileChat = (after, pad) => `<div class="pChat">
  <div class="pHead">${pad ? '' : '<span class="glass">' + icon('back') + '</span>'}
    <div><b>${name}</b><small><span class="${after ? '' : 'warn'}">${after ? 'Done' : 'Asking you'}</span> · shop${pad ? ' · Ask before edits' : ''}</small></div>
    <span class="glass">${icon('more')}</span></div>
  <div class="banner">${glyph('hand')}<div><b>${other}</b><small>shop · wants to run make test</small></div>${icon('right')}</div>
  <div class="pBody"><div class="bubble">${request}</div><div class="tool">${icon('right')} 3 actions</div>
    <div>${answer}</div>${after ? '<div>' + question + '</div>' : ''}</div>
  ${after ? undo : `<div class="qCard"><div>${glyph('ask')} Claude is asking</div><b>${question}</b><div class="qFoot"><small>Paused until you answer.</small>${action}</div></div>`}
  ${pInput(after)}
</div>`
const mac = body => '<div class="cm th-mate mac">' + body + '</div>'
const phone = body => '<div class="cm comp th-cdark phone">' + body + '</div>'
const pad = after => `<div class="cm comp th-cdark pad">${mobileList(after, true)}${mobileChat(after, true)}</div>`
const pair = (key, render, before = 'Before the press', after = 'After the press') => `<div class="pair ${key}">${[false, true].map(done =>
  `<figure><figcaption>${done ? after : before}</figcaption>${render(done)}</figure>`).join('')}</div>`
const label = (title, note) => `<div class="label"><h3>${title}</h3><p>${note}</p></div>`
const doc = after => `<div class="doc ${after ? 'kept' : ''}">
  <div class="docTitle">${icon('paper')}<div>Greeting options<small>1 of 3 answered · 1 comment</small></div><b>Open</b></div>
  ${after ? '' : '<div class="docAction">' + action + '</div>'}</div>`
const quiet = 'Should we keep both sizes?'
const preview = after => `<div class="samples">${mac(group('My sessions', 2) + mt('Label sizes', 'Done' + (after ? ' · ' + quiet : '')) + mt('Update prices', 'Done'))}
  ${phone(group('main', 2, true) + '<div class="rows">' + row('check', 'Label sizes', after ? quiet : '') + row('check', 'Update prices') + '</div>')}</div>`
const boards = [
  { id: 'mac', title: 'Mac', note: 'Hover over the question or focus its row. Click No reply needed. The same action is in the row menu.',
    body: label('Agents sidebar', 'The row moves to My sessions. The permission to run a command stays in Needs you.') +
      pair('sidebar', a => mac(macList(a))) +
      label('Open session', 'Click the action above the composer. The session stays open and the draft stays in the field.') +
      pair('chat', a => mac(macSession(a))) },
  { id: 'iphone', title: 'iPhone', note: 'Tap the button on the question row. A tap on the title still opens the session.',
    body: label('Agents list', 'The extra row disappears. The row under main keeps its place and shows the usual check mark.') +
      pair('phones', a => phone(mobileList(a, false))) +
      label('Open session', 'The same button sits on the question above the composer. The sentence returns to the message after the tap.') +
      pair('phones', a => phone(mobileChat(a, false))) },
  { id: 'ipad', title: 'iPad', note: 'Tap in either pane. Both update together. Here the tap was in the session, so Undo appears above the composer.',
    body: pair('tablets', pad) },
  { id: 'document', title: 'A question in a document', note: 'No reply needed clears the reminder. Open still works. The questions, picks and comments stay in the session.',
    body: label('Mac · above the composer', 'The document stays available after Undo expires.') + pair('docs', a => mac(doc(a)), 'Before the press', 'Later in the session') +
      label('iPhone and iPad · above the composer', 'You can still open the document and send your answers later.') + pair('phones docs', a => phone(doc(a)), 'Before the press', 'Later in the session') },
  { id: 'preview', title: 'Last sentence of an unopened result', note: 'This can reveal a question that Clubmate missed. Today an ordinary finished row shows its status or a check mark, without the last sentence.',
    body: label('Mac, then iPhone and iPad', 'Show one muted line in the usual group until you open that result. Keep the existing status, order and counts. Skip results you cleared yourself.') +
      pair('phones optional', preview, 'Today', 'With the preview') +
      '<p class="footnote">No alert, amber highlight or new group. A long sentence ends in an ellipsis. A later unread result can show its own sentence.</p>' },
]

const changes = [
  ['Appeared', 'No reply needed on text questions and waiting documents. Press Undo within five seconds to restore the reminder.'],
  ['Gone', 'The current reminder leaves Needs you and the waiting list in Inbox. No existing command or message goes away.'],
  ['Moved', 'On Mac the session returns to My sessions. On iPhone and iPad its regular row stays in its worktree.'],
  ['New pattern', 'Clear a reminder without sending a reply. The same question stays cleared. A new question in a later turn can bring the session back.'],
]
const summary = items => '<dl>' + items.map(([term, value]) => `<div><dt>${term}</dt><dd>${value}</dd></div>`).join('') + '</dl>'
const table = (title, rows) => `<details><summary>${title}</summary><table><thead><tr><th>Today</th><th>Place</th><th>In this design</th></tr></thead><tbody>${rows.map(([item, place, state]) =>
  `<tr><td>${item.replaceAll('**', '')}</td><td>${place}</td><td>${state || 'Stays'}</td></tr>`).join('')}</tbody></table></details>`
function passport(file) {
  return read('../../screens/' + file + '.md').split('\n').filter(l => l.startsWith('| ')).slice(1).map(l => {
    const [item, place] = l.slice(1, -1).split('|').map(v => v.trim())
    const state = item === 'Needs you' ? 'Stays · cleared row gone' : item.startsWith('Group per worktree') ? 'Stays · ↑ asks clears' :
      item.startsWith('Title and status') ? 'Stays · Done' : item.startsWith('Cards that wait') ? 'Stays · action on text and waiting docs only' : ''
    return [item, place, state]
  })
}
const inventory = JSON.parse(read('inventory.json'))
const audit = `<details class="audit"><summary>All changes and screen passports</summary>
  ${summary(changes)}
  <p>Undo restores the same reminder and its count on every connected device. It expires after five seconds or when a later turn replaces the request. The action never changes the transcript, sends a message or closes the session.</p>
  <p>Only a question in the agent’s text or a waiting ask document gets this action. A permission, tool question, connection request, landing, gate or browser handoff keeps its own controls. If one also waits in the same session, it still needs you.</p>
  <p>Inbox follows the waiting count. Notification history stays. A device with an older Companion sees the reminder disappear on refresh. On an older Mac the new Companion hides the action. Offline, the button is unavailable.</p>
  <p>Use warning ink for a waiting request, accent for the action and Undo, and secondary text for Done. Keep existing keys. The new action has no shortcut.</p>
  ${table('Mac · Agents sidebar', inventory.sidebar)}
  ${table('Mac · session, header and composer', inventory.session)}
  ${table('iPhone and iPad · Agents list', passport('companion-agents-list'))}
  ${table('iPhone and iPad · session', passport('companion-session'))}
  ${table('Inbox · Mac, iPhone and iPad', inventory.inbox)}
  ${table('Ask document · all devices', inventory.doc)}
</details>`
const previewRows = rows => rows.map(([item, place]) => [item, place,
  /^(My sessions|Group per worktree)/.test(item) ? 'Stays · preview on unopened results' : 'Stays'])
const previewAudit = `<details class="audit"><summary>Optional change and screen passports</summary>
  ${summary([['Appeared', 'Last sentence under the title of an unopened result.'], ['Gone', 'Only the preview disappears when you open the result.'], ['Moved', 'Nothing.'], ['New pattern', 'A quiet preview for an unread result.']])}
  ${table('Mac · Agents sidebar', previewRows(inventory.sidebar))}${table('iPhone and iPad · Agents list', previewRows(passport('companion-agents-list')))}
</details>`
function page(file, items) {
  const onlyPreview = items[0].id === 'preview'
  const title = onlyPreview ? 'A quiet preview' : 'No reply needed'
  const intro = onlyPreview ? 'An independent option for finished sessions.' :
    'One press removes the reminder from Needs you on all devices. Nothing goes to the agent.'
  const body = items.map(({id, title, note, body}, i) =>
    `<section id="${id}"><header><span>${id === 'preview' ? 'Optional' : '0' + (i + 1)}</span><div><h2>${title}</h2><p>${note}</p></div></header>${body}
      ${id === 'preview' ? previewAudit : ''}</section>`).join('')
  const html = `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>${title} · Agents</title>
  <style>${css}</style><body><main class="cm th-mate">
    <div class="top"><b>Agents <span>/</span> Needs you</b><div class="switch" role="group" aria-label="Appearance">
      <input type="radio" name="theme" id="dark" checked><label for="dark">Dark</label><input type="radio" name="theme" id="light"><label for="light">Light</label></div></div>
    <h1>${title}</h1><p class="lead">${intro}</p>
    ${onlyPreview ? '' : `<p class="pick">I recommend “No reply needed” because it describes the choice without suggesting that the session will close. Use it on the row or above the composer.</p>
    ${summary(changes)}`}
    ${items.length > 1 ? '<nav>' + items.map(b => `<a href="#${b.id}">${b.id === 'preview' ? 'Optional · Last sentence on unread rows' : b.id === 'document' ? 'Ask document' : b.title}</a>`).join('') + '</nav>' : ''}
    ${body}${onlyPreview ? '' : audit}
  </main></body></html>`
  if (Buffer.byteLength(html) >= 4 * 1024 * 1024 || /\bzoom\s*:/.test(html)) throw Error('Unsupported board format')
  writeFileSync(new URL(file + '.html', out), html)
}
page('round-1', boards)
page('action', boards.slice(0, -1))
for (const board of boards) page(board.id, [board])
