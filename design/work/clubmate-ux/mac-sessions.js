// Session sources in the Mac prototype. The shared document uses fictional examples.
window.macSessions=(()=>{
const sample=window.macSample
const demo=[
 ['Проверка уведомлений за ночь','closed','Astra','2026-12-24T01:12:00Z','cron','Ночная проверка','2026-12-24T01:00:00Z',0,'reopen',0],
 ['Проверка уведомлений за ночь','closed','Astra','2026-12-23T01:08:00Z','cron','Ночная проверка','2026-12-23T01:00:00Z',0,'reopen',0],
 ['Команда и роли','closed','Claude','2026-12-24T11:10:00Z','board','№59 · Интерфейс борды','2026-12-24T10:00:00Z'],
 ['Выбор рабочего пространства','closed','Astra','2026-12-23T10:22:00Z','mine','','2026-12-23T10:00:00Z',0,'reopen']
]
const archive=sample?.archive||[['Лимиты подписок','closed','Astra','2026-12-12T12:00:00Z','archive','','2026-12-12T09:00:00Z',0,'reopen']]
const states={running:'В работе',paused:'Приостановлена',open:'Открыта',done:'Ход завершён',service:'Служебная',closed:'Закрыта'}
const stamp=new Intl.DateTimeFormat('ru-RU',{timeZone:sample?.timeZone||'Europe/Berlin',day:'2-digit',month:'2-digit',hour:'2-digit',minute:'2-digit'})
const when=t=>stamp.format(new Date(t)).replace('24.12, ','')
let scope='',limit=10,loaded=0,make,expanded=false
const openGroups=new Set()
document.addEventListener('toggle',e=>{
 const group=e.target.dataset?.sessionGroup
 if(!group||!e.target.isConnected)return
 if(e.target.open)openGroups.add(group)
 else openGroups.delete(group)
},true)
function disclosure(key,name,count,body,query){
 if(!count)return ''
 // Search results expand temporarily, without changing the saved sidebar state.
 const attrs=query?'open':`data-session-group="${key}" ${openGroups.has(key)?'open':''}`
 return `<details class="session-group" ${attrs}><summary class="session-head">${icon('arrow',13)}${name}${flex}${count}</summary>${body}</details>`
}
function append(w,rows){
 for(const [title,group,model,updated,source,label,start,run,restore,children] of rows){
   const c=make(w.chats.length+1,title,group==='running'?'work':'later',null)
   w.chats.push({...c,snapshot:true,group,model,updated,source,label,start,run,restore,children})
 }
}
function seed(w,makeChat){
 make=makeChat
 if(sample)for(const c of w.chats){c.demo=true;c.task=null}
 append(w,sample?.agents||demo)
 if(sample){
   const current=w.chats.find(c=>c.source==='mine'&&c.group==='running')||w.chats.find(c=>c.source==='mine')
   current.main=true
   w.chat=current.id
 }
}
const action=(a,t,cls='bare')=>btn('sessions:'+a,t,cls)
const head=(name,n)=>`<div class="session-head">${name}${flex}${n}</div>`
function line(c,w,title,info,iconName=''){
 const active=w.area==='agents'&&!w.times&&w.chat===c.id
 return btn('chat:'+c.id,(iconName?icon(iconName,14):'')+`<b title="${safe(title)}">${safe(title)}</b>${flex}<small>${safe(info)}</small>`,'session-line '+(active?'here':''))
}
function buckets(list,field){
 const map=new Map()
 for(const c of list){
   const key=field(c)
   if(!map.has(key))map.set(key,[])
   map.get(key).push(c)
 }
 return [...map.values()]
}
function runs(list){
 return buckets(list,c=>c.run||'s'+c.id).sort((a,b)=>b[0].start.localeCompare(a[0].start))
}
const report=run=>run.find(x=>x.title.endsWith(' · Report'))||run[0]
const archived=()=>sample?.archiveTotal||archive.length
function rows(w,query,item,status){
 const current=w.chats.find(c=>c.id===w.chat)
 const list=w.chats.filter(c=>(!c.demo||c.example||c.permission||c===current)&&(!query||[c.title,c.label,c.model,c.phase==='doc'?'Ask Document документ':''].join(' ').toLowerCase().includes(query)))
 const by=key=>list.filter(c=>c.source===key)
 const section=(name,rows)=>rows.length?head(name,rows.length)+rows.join(''):''
 const personal=c=>line(c,w,c.title,when(c.updated),c.group==='closed'?'clock':'spark')
 const recent=by('mine').filter(c=>c.group==='closed')
 const own=by('mine').filter(c=>c.group!=='closed')
 const cards=buckets(by('board'),c=>c.label).sort((a,b)=>parseInt(b[0].label.slice(1))-parseInt(a[0].label.slice(1)))
 const jobs=buckets(by('cron'),c=>c.label).map(set=>report(runs(set)[0]))
 jobs.sort((a,b)=>b.start.slice(0,10).localeCompare(a.start.slice(0,10))||a.start.localeCompare(b.start))
 const archiveLink=action('archive',icon('clock')+'Архив моих сессий'+flex+archived()+icon('arrow',12),'session-link')
 const back=action('back',icon('back')+'Все сессии','session-link')
 if(scope==='archive'){
   const more=loaded<archive.length?action('archive','Ещё 10','bare'):'<p class="archive-note">Это все примеры в макете.</p>'
   return back+head('Архив',archived())+by('archive').map(personal).join('')+more
 }
 if(scope==='board'||scope==='other'){
   const board=scope==='board',sets=board?cards:buckets(by('other'),c=>c.label)
   return back+head(board?'Борда · карточки':'Другие запуски',sets.length)+sets.slice(0,limit).map(set=>
   `<details class="session-tree" ${set.includes(current)?'open':''}><summary>${icon('arrow',12)}<b>${safe(set[0].label)}</b>${flex}${set.length}</summary>${set.map(c=>line(c,w,c.title,when(c.start))).join('')}</details>`).join('')+(sets.length>limit?action('more','Ещё 10'):'')
 }
 const fresh=list.filter(c=>!c.snapshot)
 const asks=fresh.filter(c=>['question','doc','permission'].includes(c.phase))
 const need=section('Ждут вас',asks.map(c=>item('chat:'+c.id,c.title,c.phase==='doc'?`Ask Document · ${c.requestedDoc?3:2} решения`:status(c),!w.times&&current===c,true)))
 const mine=section('Мои сессии',[...fresh.filter(c=>!asks.includes(c)).map(c=>item('chat:'+c.id,c.title,status(c),!w.times&&current===c)),...own.map(personal)])
 const n=query||expanded?limit:3
 const closed=disclosure('recent','Недавно закрытые',recent.length,recent.slice(0,n).map(personal).join('')+
 (recent.length>n?action('more',icon('down',12)+'Ещё '+Math.min(recent.length-n,expanded||query?10:7),'session-more'):''),query)
 const cron=disclosure('scheduled','По расписанию',jobs.length,jobs.map(c=>line(c,w,c.label,when(c.start))).join(''),query)
 const jump=(key,label,count,symbol)=>count?action(key,icon(symbol,15)+label+flex+count+icon('arrow',12),'session-link'):''
 return need+mine+closed+cron+`<div class="session-bottom">${jump('board','Борда · карточки',cards.length,'grid')}${jump('other','Другие запуски',by('other').length,'merge')}${archiveLink}</div>`
}
function log(w,c){
 let html=''
 if(c.main)html=`${macLibrary.history(c)}<div class="bubble">Как утром найти ночную проверку, если сессия уже закрыта?</div>
 <p>Открой «По расписанию» и выбери задание. Время в списке показывает, когда оно запустилось. Предыдущие запуски остаются внутри.</p>`
 if(c.source==='cron'){
   const history=runs(w.chats.filter(x=>x.source==='cron'&&x.label===c.label))
   const run=history.find(r=>r.includes(c))
   html=`<div class="session-meta">${icon('clock')} По расписанию · ${safe(when(c.start))}</div><h3>${safe(c.label)}</h3>`
   html+=sample?`<p>${run.length>1?'Этапов в запуске — '+run.length+'. ':''}${run.every(x=>x.group==='closed')?run.length===1?'Сессия закрыта.':'Все сессии закрыты.':'Есть открытая сессия.'}</p>`:
    '<p>Проверила доставку уведомлений. Ошибки приходят сразу, остальные сообщения собраны в сводку.</p>'
   if(run.length>1)html+=run.map(x=>line(x,w,x.title,states[x.group])).join('')
   html+=`<details class="action-log"><summary>${icon('arrow',14)}Запуски этого задания · ${history.length}</summary>${history.map(r=>line(report(r),w,when(r[0].start),r.every(x=>x.group==='closed')?'Закрыто':'Открыто')).join('')}</details>`
 }else if(!c.main)html=`<h3>${safe(c.title)}</h3><p>${safe(c.label||'Мои сессии')} · ${safe(c.model)} · ${when(c.updated)}</p>`
 if(sample&&!c.main)html+='<p class="session-meta">В локальной копии есть только сведения о сессии. Текст разговора остался в Clubmate.</p>'
 if(c.restored)html+='<p class="receipt">Сессия открыта повторно в макете.</p>'
 return `<div class="log">${html}${c.messages.map(m=>`<div class="bubble">${safe(m)}</div>`).join('')}</div>`
}
function composer(c){
 return c.group==='closed'?row('Сессия закрыта',c.restore?action('restore',c.restore==='restore'?'Восстановить':'Продолжить','secondary'):'Только чтение','session-closed'):''
}
function act(w,a,c){
 if(a==='restore'){
   c.restored=true;c.phase='work';c.group='open'
   if(c.source==='archive')c.source='mine'
   scope='';w.search=''
 }else if(a==='more'){
   limit=scope||expanded||w.search?limit+10:10;expanded=true
 }else{
   if(a==='archive'&&(!loaded||scope==='archive')){
     append(w,archive.slice(loaded,loaded+10))
     loaded=Math.min(loaded+10,archive.length)
   }
   if(a==='back')w.search=''
   scope=a==='back'?'':a
   limit=10;expanded=false
 }
}
return {seed,rows,log,composer,act,states,reset(){scope='';limit=10;expanded=false}}
})()
