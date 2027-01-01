import { icon, row, gap, btn, avatar, caret, board, reader, sentence, revision, pin } from './reader.mjs'
import { images, clip } from './pictures.mjs'

export const frame=(body,width=712,cls='')=>board(reader(body,'a1'),{width,height:0,cls:'crop sample '+cls})
export const card=body=>'<div class="conversation a1">'+body+'</div>'
export const foot=extra=>row(avatar(true)+'<span class="replyBox">Reply…</span>'+(extra||'')+btn(icon('check')+'Resolve'),'response')
export const handle=name=>'<span class="token">@'+name+'</span>'
const who=name=>['You','Reviewer','Claude'].includes(name)?avatar(name!=='Claude'):
  '<span class="avatar guest">'+name[1].toUpperCase()+'</span>'
export const message=(name,time,body,pics=[],more=false)=>
  '<div class="post">'+who(name)+'<div>'+row('<b>'+name+'</b><time>'+time+'</time>'+gap+
    (more?icon('more','Thread menu'):''),'who')+'<div class="words">'+body+'</div>'+
  images(pics,{named:name==='Claude'})+'</div></div>'
export const place=(text=sentence,mark='')=>'<p class="passage"><mark>'+text+'</mark>'+mark+'</p>'
const muted=text=>'<span class="minor">'+text+'</span>'
const disclosure='<label class="scope"><input type="checkbox">Include whole document</label>'
const share=row('<span>They’ll see the passage, thread and all pictures, including old ones.</span>'+gap+disclosure,'share')
export function field(text='',pics=[],opts={}){
  const {to='',guest=false,menu='',notice='',offline=false,drop=false,full=''}=opts
  const actions=guest?btn('Later'):btn('Save note')
  const go=guest?'Send':to?'Ask '+to:'Ask'
  const locked=offline||pics.includes('loading')||menu
  return '<div class="editor'+(drop?' drop':'')+'">'+images(pics,{draft:true})+
    '<div class="typing">'+text+caret+'</div>'+menu+notice+(to?share:'')+
    row(clip+actions+gap+(!to&&!guest?btn('Fix this',locked?'dim':'secondary'):'')+
      (full?'<span class="btn primary" aria-label="'+full+'" title="'+full+'">'+go+'</span>':btn(go,locked?'dim':'primary')),'cm-btns')+'</div>'
}

export const question='Does the spinner stay up after the session is ready?'
export const pictureQuestion=message('You','2 min ago',question,['view'],true)
export const answer=message('Claude','1 min ago','Yes. The session is ready at 210 ms. The spinner stays until 500 ms.',['trace'])
export const tagBoth=handle('dana')+' '+handle('sam')+' Does this match what you see?'
const earlier=message('Claude','13 min ago','The spinner stays up for 300 ms.',['trace'],true)
export const invited=earlier+message('You','12 min ago',tagBoth)
export const person=message('@dana','Just now','Yes. I still see the spinner after the row changes.',['list'])
export const pending=row(icon('clock')+'Waiting for @sam · 12 min'+gap+btn('Take back'),'status')
export const exchange=card(invited+person+pending+foot())
export const duo=field(tagBoth,[],{to:'@dana and @sam'})
export const marks=(fresh=false)=>'<span class="pin '+(fresh?'fresh':'')+'">'+
  (fresh?'<i class="unread"></i>@dana replied':icon('clock')+'2 people')+'</span>'
export const where=fresh=>place('Skip the fade with Reduce Motion.',marks(fresh))
export const statusRow=(fresh,title='Reduce Motion')=>row((fresh?'<i class="unread"></i>':icon('clock'))+
  title+gap+muted(fresh?'@dana replied · Waiting for @sam':'Waiting for 2 people'),'indexRow')
const names='<div class="names">'+['@dana','@sam','Claude'].map((n,i)=>
  row(who(n)+n+gap+muted(i===2?'Author':'Workspace'),i?'':'chosen')).join('')+'</div>'
const gallery=(title,desc,body)=>'<article><h3>'+title+'</h3><p>'+desc+'</p>'+body+'</article>'
const group=items=>'<div class="gallery">'+items.map(args=>gallery(...args)).join('')+'</div>'
const info=(title,text)=>'<p class="rule"><strong>'+title+'</strong> '+text+'</p>'
const strip=(body)=>'<div class="strip">'+body+'</div>'
export function pictures(){
  const three=['trace','list','view']
  return group([
    ['One picture, no text','Paste into the field or choose File from the paperclip. A picture alone is enough.',
      frame(place()+field('', ['view']))],
    ['Three pictures','Drop on the card. Remove one picture with its ×. The other two stay with the draft.',
      frame(place()+field('Which frame takes the longest?',three))],
    ['Question and answer','Your picture sits below your words. Claude names timing.png in its reply. Open either picture to see it in full.',
      frame(card(pictureQuestion+answer+foot(btn('Fix this','primary'))))],
    ['Three in one message','A wide trace, a tall list and the empty session. The viewer shows the full height of the list.',
      frame(card(message('You','Just now','',three,true)+foot()))+
      info('One size rule from chat.','At the default font each row is 20 pt. Sent tiles are four rows tall. The trace is 160 × 80 pt, the list 80 × 80 pt and the session 128 × 80 pt. Crop from the top and wrap as needed.')+
      info('In the field.','Use the same tiles at two rows high, 40–80 × 40 pt, in the composer’s removable chips above the text.')],
    ['Drop on a reply','The outline follows the target. An attachment stays with Ask, Fix this or Save note.',
      frame(card(message('Claude','Now','I can add the timing diagram here.')+field('Use this example.',[],{drop:true,notice:row(clip+'Drop pictures here','dropzone')})))],
    ['Saved for later','The private note keeps its picture. Only unsent notes go in the batch. Show the audience before sending.',
      frame(card(message('You','Private note','Check the timing on a slow connection.',['trace'],true)+row(icon('note')+'Only you'+gap+btn('Edit')+btn('Send 1 note','secondary'),'status')))],
    ['Still loading','Wait for the upload before sending. Reading other passages is still possible.',
      frame(field('Is the session ready?',['view','loading'],{notice:row('Wait for the attachments to finish uploading.','hint')}))],
    ['Over 8 MB','Refuse that file at once. Keep the others. Dismiss the error or send the valid pictures.',
      frame(field('What happens here?',['list','view'],{notice:row('Could not attach trace.png. Image is over 8 MB.'+gap+icon('close','Dismiss'),'error')}))],
    ['Offline draft','Keep the text and local pictures. Reconnect and send explicitly to avoid a surprise invitation.',
      frame(field('Please check this frame.',['view'],{offline:true,notice:row('Offline · Draft kept on this Mac','hint')}))],
    ['Image unavailable','Retry a failed fetch on reconnect. Keep a missing image’s place so the rest of the answer stays readable.',
      frame(card(message('Claude','Yesterday','The timing changed.'+row('<span class="unavailable">Image not loaded</span><span class="unavailable">Image not found</span>','pictures'))+foot()))]
  ])
}
const guestReply=row(avatar(true)+'<span class="replyBox">Reply…</span>','response')
const guestReadOnly=row(icon('check')+'Resolved · Read only','status')
const compactGuest=(title,body)=>'<article><h3>@dana · '+title+'</h3>'+frame(card(body))+'</article>'
export function people(compact=false){
  return group([
    ['Start with @','Choose people in this workspace or the author. A picked name stays together in the text. Plain text never invites anyone.',
      frame(place()+field('@',[],{menu:names}))],
    ['Ask two people','Check the audience before sending. They can see the earlier image too. The whole document stays private unless you include it.',
      frame(card(earlier+duo))],
    ['One of two has replied','@dana can still add a reply. Only @sam has a question in Needs you. Take back here applies to @sam.',
      frame(exchange)],
    ['From Needs you · @dana’s view','Open the same passage. Answer with a picture or choose Later. Typing @ explains who can invite someone else.',
      frame(place()+card(message('Claude','13 min ago','The spinner stays up for 300 ms.',['trace'])+
        message('Reviewer','12 min ago',tagBoth)+
        field('Here is my screen. @',['list'],{guest:true,notice:row('Only the reviewer can invite people.','hint')})))],
    ['Waiting and unread','The margin mark and thread list change together. A dot marks an unread answer. Advice requires no decision, so it gets no amber.',
      frame(where(false)+statusRow(false)+where(true)+statusRow(true),880,'pairs')],
    ['One recipient or a mixed group','With no mention, Ask goes to Claude. With people only, Claude stays silent. Add Claude explicitly for an answer now.',
      frame(field(handle('dana')+' Can you check the delay?',[],{to:'@dana'})+
        field(handle('dana')+' '+handle('Claude')+' Which timing is clearer?',[],{to:'@dana and Claude'}))],
    ['No other people yet','Keep the author available. A free-text name cannot grant access.',
      frame(field('@',[],{menu:'<div class="names">'+row(avatar(false)+'Claude'+gap+'Author','chosen')+row('No other people in this workspace.')+'</div>'}))],
    ['After two days','The question stays open without blocking the edit. Take back removes it from Needs you and ends access.',
      frame(card(message('You','2 days ago',handle('sam')+' Is the delay visible?',[],true)+
        row(icon('clock')+'Waiting for @sam · 2 days'+gap+btn('Take back'),'status')+foot()))],
    ['Access ended','Recheck membership before delivery and on every read. Keep the history. Never pick a replacement automatically.',
      frame(card(message('You','Yesterday',tagBoth,[],true)+
        row('@dana left the workspace'+gap+'Access ended','status')+
        row('Question to @sam taken back'+gap+'Just now','status')+foot()))],
    ['More than two recipients','Name the first person and count everyone else. Keep all tokens visible in the field and the full list in the accessible label.',
      frame(field(handle('dana')+' '+handle('sam')+' '+handle('Claude')+' Is this clear?',[],{to:'@dana +2',full:'Ask @dana, @sam and Claude'}))]
  ])+(compact?'<div class="gallery compactGuest">'+
    compactGuest('After answering',message('You','Just now','I still see the spinner.')+guestReply)+
    compactGuest('After Resolve',message('Reviewer','Just now','I added the timing to the plan.')+guestReadOnly)+'</div>':'')+
    strip(info('People advise.','Their replies never run the agent, approve work or change a file. Claude sees them the next time you ask. Guests can reply or defer. They cannot edit, accept, resolve or invite.')+
    info('After a reply.','Guests can keep writing while the thread is open. After it closes they can still read what you shared. Access ends only if you take back the question or they leave the workspace.'))
}

export function guestAccess(){
  const history=message('You','12 min ago','I still see the spinner after the row changes.',['list'])+
    message('Reviewer','2 min ago','Does it also happen when you open a saved session?')
  return group([
    ['@dana · After sending an answer','The question leaves Needs you. Return to this thread to read new messages and add a follow-up.',
      frame(place()+card(history+guestReply))],
    ['@dana · After the reviewer resolves the thread','The same shared passage, messages and pictures stay readable. The reply field goes away.',
      frame(place()+card(history+message('You','1 min ago','No. I only see it on the first visit.')+
        guestReadOnly))]
  ])
}

export function changed(){
  return card('<div class="change">'+row(icon('down')+'4 earlier messages'+gap+icon('more','Thread menu'),'earlier')+
    row(avatar(false)+'<b>Claude</b> <time>Saved to file just now</time>','who')+
    '<div class="comparison"><div><b>Before</b>'+sentence+'</div><div><b>After</b>'+revision+'</div></div>'+
    row(btn('Show change')+btn('Undo change')+gap+btn('Reply')+btn('Looks good','primary'),'cm-btns')+'</div>')
}
export const resolved=place(revision,pin('done'))
