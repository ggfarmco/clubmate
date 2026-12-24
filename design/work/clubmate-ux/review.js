const app=$('app')
let device=innerWidth<600?'phone':'mac',wide=true,light=false,zoom=false,photo=false
let area,key,s,visible,showList,collapsed,scrolls,armed
const phone=()=>device==='phone',mac=()=>['mac','small'].includes(device)
const group=()=>sections[area]
const item=()=>group().rows.find(x=>x[0]===key)
const project=()=>s.project||'clubmate'
const field=(id,label,placeholder='')=>`<div class="dictation"><label class="inputlabel">${label}<textarea data-field="${id}" placeholder="${placeholder}">${safe(s[id]||'')}</textarea></label>${btn('dictate:'+id,icon('mic',18),'','Вставить пример диктовки')}</div>`
const select=(id,label,opts)=>`<select aria-label="${label}" data-select="${id}">${opts.map(v=>`<option ${v===s[id]?'selected':''}>${v}</option>`).join('')}</select>`
const heading=(label,title,detail='')=>`<div class="over">${label}</div><h2>${title}</h2>${detail?`<p>${detail}</p>`:''}`
const block=(title,body)=>`<h3>${title}</h3>${body}`
const fold=(title,body,open=false)=>`<details class="disclosure" ${open?'open':''}><summary>${title}</summary>${body}</details>`
const actions=(...buttons)=>`<div class="actions">${buttons.join('')}</div>`
const go=(a,t,c='secondary',enabled=true)=>btn(a,t,c,'',enabled?'':'disabled')
const main=(a,t,enabled=true)=>go(a,t,'primary',enabled)
const info=(t,sub='',end='',cls='')=>row(`<div><strong>${t}</strong><small>${sub}</small></div>`,end,'datum '+cls)
const jump=(id,t,sub='',mark='arrow')=>btn('open:'+id,`<div>${t}<small>${sub}</small></div>`+flex+icon(mark),'jump')
const note=(t,c='')=>`<div class="notice ${c}">${t}</div>`
const snippet=t=>`<pre>${safe(t)}</pre>`
const choice=(id,list)=>list.map((v,i)=>btn(`pick:${id}:${i}`,`<i>${s[id]===i?icon('check',14):''}</i><span>${v}</span>`,'pick','',`aria-pressed="${s[id]===i}"`)).join('')
const confirmBox=(title,copy,act,label)=>note(`<strong>${title}</strong><p>${copy}</p>`+actions(go('cancel','Отмена'),go(act,label,'secondary red')),'warning')
function fit(){
 const [width,height]=phone()?[375,812]:device==='small'?[800,668]:mac()?[1120,700]:wide?[1210,834]:[834,1210]
 const avail=$('stage').clientWidth
 const beside=phone()&&avail>760&&!zoom
 $('stage').classList.toggle('beside',beside)
 const ratio=zoom?1:Math.min(1,(avail-(beside?364:0))/width)
 app.style.cssText=`width:${width}px;height:${height}px;transform:scale(${ratio})`
 $('frame').style.cssText=`width:${width*ratio}px;height:${height*ratio}px`
 $('zoom').textContent=zoom?'Вписать':'1:1'
}
function start(){
 s={history:{},attachments:[true,true,true,false,false],count:0}
 scrolls={};collapsed=false
 change('inbox')
}
function change(id,selected){
 area=id
 if(group().mac&&!mac())device='mac'
 if(group().mobile&&mac())device='phone'
 collapsed=area==='desk'&&device==='small'
 showList=phone()&&!selected
 openRow(selected||group().rows[0][0],showList)
}
function openRow(id,list=false){
 if(id.endsWith('Link'))return change('auto',id.slice(0,-4))
 photo=false;showList=list;key=id;s.confirm='';s.search=''
 if(area==='desk'&&device==='small')collapsed=true
 if(id==='aside')s.full=false
 draw()
}
function entries(){
 const rows=group().rows.filter(([id])=>mac()||!['hooks','graph'].includes(id))
 if(area==='inbox')return inboxGroups(rows)
 if(area==='settings')return [['',rows.filter(matchesSettings)]]
 if(area==='auto')return [['По времени',rows.slice(0,2)],['По событию',rows.filter(([id])=>['trigger','graph'].includes(id))],['На этом Mac',rows.filter(([id])=>id==='process'||id==='hooks')]]
 if(area==='more')return [['Компьютеры и помощь',rows.slice(0,3)],['Инструменты',rows.slice(3)]]
 return [['',rows]]
}
function listHTML(){
 return entries().map(([name,rows])=>!rows.length?'':(name?`<div class="label">${name}</div>`:'')+rows.map(([id,t,sub,k])=>{
  const urgent=area==='inbox'&&needsAnswer(id)
  const desc=rowCaption(id,sub)
  return btn('open:'+id,icon(k,17)+`<div>${t}${desc?`<small>${desc}</small>`:''}</div>`+(phone()?flex+icon('arrow',14):''),'entry '+(key===id&&!phone()?'here ':'')+(urgent?'wait':''),'',key===id&&!phone()?'aria-current="true"':'')
 }).join('')).join('')||note('Совпадений нет')
}
function sidebar(){
 const search=area==='settings'?'<input id="find" type="search" aria-label="Поиск по настройкам" placeholder="Поиск                       ⌘F">':''
 return `<div class="index">${search}<div id="rows">${listHTML()}</div></div>`
}
function toolbar(){
 const back=phone()&&!showList?btn('list',icon('back',20)+group().name,'return'):phone()?'':btn('side',icon('panel',18),'','Показать или скрыть список')
 const title=phone()&&!showList?'':`<strong>${group().name}</strong>`
 const scope=area==='desk'?btn('open:switch',shortProject()+icon('down',12)):area==='inbox'&&!mac()?(showList?'Все Mac':''):'Mac Studio'
 return row((mac()?'<i class="lights"></i>':'')+back+title,`<span class="scope">${scope}</span>`+btn('area:inbox',icon('tray',18)+`<b class="amber">${pending()||''}</b>`,'','Входящие'),'bar')
}
function macFooter(){
 const tools={cron:'Cron',empty:'Cron',trigger:'Triggers',graph:'Agents',process:'Processes',hooks:'Hooks'}
 const active={session:'Agents',inbox:'Входящие',desk:key==='term'?'Terminals':'Neovim',
  tasks:key==='ways'?'Backlog':'Factory',settings:'Настройки',auto:tools[key]}[area]
 const dock=[['session','spark','Agents'],['tasks:boards','grid','Factory'],['desk:edit','code','Neovim'],['desk:term','term','Terminals']]
 const menu=[['tasks:ways','Backlog'],['auto:cron','Cron'],['auto:trigger','Triggers'],['auto:process','Processes'],['auto:hooks','Hooks'],['settings','Настройки']]
 const buttons=dock.map(([id,k,t])=>btn('area:'+id,icon(k,16),active===t?'current':'',t)).join('')
 const extra=menu.some(([,t])=>active===t)
 const more=`<details class="dockMenu"><summary aria-label="Другие разделы" class="${extra?'current':''}">${icon('more')}</summary><div>${menu.map(([id,t])=>btn('area:'+id,t+flex+(active===t?icon('check'):''))).join('')}</div></details>`
 return `<div class="foot">${btn('area:desk:switch',(project().length>12?project().slice(0,5)+'…'+project().slice(-5):project())+icon('down',12),'project',project())}${buttons}${more}<b>${active}</b>${flex}${btn('area:inbox',icon('tray',15)+(pending()||''),'amber','Входящие')}${btn('area:desk:palette',icon('search')+'⌘K','','Палитра команд')}</div>`
}
function footer(){
 if(mac())return macFooter()
 const locations=[['session','thread','Агенты'],['factory','grid','Factory'],['tasks','plan','Backlog'],['wiki','doc','Wiki'],['more','more','Ещё']]
 const links=locations.map(([id,k,t])=>{
   const active=area==='tasks'?(key==='ways'?id==='tasks':id==='factory'):key==='document'?id==='wiki':area===id||(area==='auto'&&id==='more')
   const act=id==='wiki'?'area:session:document':id==='factory'?'area:tasks:boards':id==='tasks'?'area:tasks:ways':'area:'+id
   return btn(act,icon(k,17)+t,active?'active':'',t)
 }).join('')
 return `<div class="foot">${links}</div>`
}
function ref(){
 if(area==='inbox'&&showList)return 'C-Inbox'
 if(area==='more'&&showList)return 'P-More'
 if(area==='session'&&showList)return 'C-Workspace'
 if(area==='auto'&&showList)return 'P-Cron'
 if(area==='tasks'&&showList)return 'P-Factory-Pages'
 if(key==='permit'&&s.confirm==='rule')return 'Mac-AlwaysAllow'
 if(area==='inbox'&&key==='done'&&device==='pad')return 'Pad-Inbox'
 if(area==='desk'&&key==='edit'&&collapsed)return 'NT-Hidden-1280'
 const all=item()[4].split(' ')
 return all.find(id=>phone()?/^(C-|P-)/.test(id):device==='pad'?id.startsWith('Pad-'):device==='small'?/-(640|800)$/.test(id):false)||all[0]
}
function controls(){
 $('views').innerHTML=tabs(Object.fromEntries(Object.entries(sections).map(([k,v])=>[k,v.name])),area,'area')
 $('devices').innerHTML=tabs(group().mac?{mac:'Mac',small:'800 pt'}:group().mobile?{pad:'iPad',phone:'iPhone'}:devices,device,'device')
 $('theme').innerHTML=icon(light?'moon':'sun',18)
 $('rotate').hidden=device!=='pad'
 $('heading').textContent=group().title
 $('why').textContent=showList?group().name:item()[1]
 $('hint').textContent=group().hint
 $('try').innerHTML=btn('photo',photo?'К макету · '+ref():'Снимок')+(photo?'':examples())
 $('spec').innerHTML=group().spec.map(p=>`<p>${p}</p>`).join('')
}
function draw(keep=false){
 visible=!phone()?!collapsed&&!(key==='aside'&&!s.full&&device!=='small'):showList
 const prev=$('reader'),last=prev?.scrollTop||0,idx=$('rows')?.scrollTop||0
 const parentTop=app.querySelector('.parent')?.scrollTop??scrolls.questions??0
 const folds=keep?[...app.querySelectorAll('.disclosure')].map(e=>e.open):[]
 app.className=[keep&&app.classList.contains('compact')?'compact':'',mac()?'mac':device,device==='small'?'small':'',light?'light':'',area+'-view'].join(' ')
 controls()
 if(photo){
   app.innerHTML=`<img class="reference" alt="${ref()}" src="${window.registry?.[ref()]||'../../../build/design-registry/'+ref()+'.png'}">`
 }else{
   const status=phone()?`<div class="status">9:41${flex}<i></i> ▰</div>`:''
   const beside=key==='aside'&&!phone()&&device!=='small'&&!s.full
   const detail=phone()&&showList?'':`${beside?`<div class="parent"><div class="paper">${questionBody()}</div></div>`:''}<div id="reader"><div class="paper">${({inbox:decision,session:conversation,auto:automation,tasks:tasks,desk:desk,settings:settings,more:more})[area]()}</div></div>`
   app.innerHTML=status+toolbar()+`<div class="split">${visible?sidebar():''}${detail}</div>`+footer()
   app.querySelectorAll('.disclosure').forEach((el,i)=>{if(i<folds.length)el.open=folds[i]})
   if($('reader'))$('reader').scrollTop=keep?last:scrolls[key]||0
   if(beside)app.querySelector('.parent').scrollTop=parentTop
   if($('rows')&&!phone()){
    $('rows').scrollTop=idx
    const cur=app.querySelector('.here')
    if(cur&&(cur.offsetTop<idx||cur.offsetTop+cur.offsetHeight>idx+$('rows').clientHeight))$('rows').scrollTop=cur.offsetTop-60
   }
   if($('find'))$('find').value=s.search||''
   if($('command')&&!keep)$('command').focus({preventScroll:true})
   clearTimeout(armed)
   armed=setTimeout(()=>app.querySelectorAll('[data-arm]').forEach(x=>x.disabled=false),600)
 }
 fit()
}
function handle(action){
 const [a,v,w]=action.split(':')
 if($('reader'))scrolls[key]=$('reader').scrollTop
 if(app.querySelector('.parent'))scrolls.questions=app.querySelector('.parent').scrollTop
 if(a==='area')return change(v,w)
 if(a==='device'){
  if(key==='remoteRun'&&['mac','small'].includes(v))key='permit'
  device=v;photo=false;collapsed=area==='desk'&&device==='small'
  if(!mac()&&['graph','hooks'].includes(key))return change(area)
  showList=phone();s.confirm=''
 }else if(a==='open')return openRow(v)
 else if(a==='list'){showList=true;s.confirm=''}
 else if(a==='side'){if(key==='aside')s.full=true;collapsed=!visible}
 else if(a==='photo')photo=!photo
 else if(a==='cancel')s.confirm=''
 else if(a==='confirm')s.confirm=v
 else if(a==='set'&&v==='answers'&&key==='aside'){s.answers=true;return openRow('questions')}
 else if(a==='dictate'){
   const sample={reason:'Проверьте узкое окно.',idea:'Показать время обновления страницы.',comment:'Сохранить текст при потере связи.',report:'После смены сети пропало соединение.',asideText:'Сохранять локальный черновик.',follow:'Покажи список заметок.'}
   s[v]=[s[v],sample[v]].filter(Boolean).join(' ')
 }
 else if(a==='pick')s[v]=+w
 else if(a==='flip')s[v]=!s[v]
 else if(a==='set')s[v]=w
 else if(handleDecisions(a,v)||handleOperations(a,v)||handleDesk(a,v))return
 draw(!['device','photo','list'].includes(a))
}
document.addEventListener('click',e=>{
 const b=e.target.closest('button[data-act]')
 if(!e.target.closest('.dockMenu'))app.querySelector('.dockMenu')?.removeAttribute('open')
 if(b&&!b.disabled)handle(b.dataset.act)
})
app.addEventListener('input',e=>{
 const input=e.target
 if(input.dataset.field)s[input.dataset.field]=input.value
 if(input.id==='find'){s.search=input.value;$('rows').innerHTML=listHTML()}
 if(input.id==='command')filterCommands(input.value)
 app.querySelectorAll('[data-required]').forEach(b=>b.disabled=!s[b.dataset.required]?.trim())
})
app.addEventListener('change',e=>{
 const id=e.target.dataset.select
 if(id){s[id]=e.target.value;draw(true)}
})
document.addEventListener('keydown',e=>{
 if(photo)return
 if(e.key==='Escape'&&app.querySelector('.dockMenu[open]')){app.querySelector('.dockMenu').open=false;return}
 if(area==='settings'&&(e.metaKey||e.ctrlKey)&&e.key.toLowerCase()==='f'){
  e.preventDefault();if(!$('find')){collapsed=false;draw(true)}$('find').select()
 }else if(e.key==='Enter'&&e.target.id==='find')$('rows').querySelector('button')?.click()
 else if(area==='desk')deskKey(e)
})
app.addEventListener('scroll',e=>{
 if(!mac()&&['reader','rows'].includes(e.target.id)){
  const compact=app.classList.contains('compact')
  if(e.target.scrollTop>(compact?6:38))app.classList.add('compact')
  else if(e.target.scrollTop<6)app.classList.remove('compact')
 }
},true)
$('reset').onclick=()=>{const id=area;start();change(id)}
$('theme').onclick=()=>{light=!light;draw(true)}
$('rotate').onclick=()=>{wide=!wide;fit()}
$('zoom').onclick=()=>{zoom=!zoom;fit()}
window.addEventListener('resize',fit)
start()
