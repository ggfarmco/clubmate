Object.assign(shapes,{
 mac:'M2 4h20v13H2zM12 17v4M8 21h8',
 laptop:'M4 5h16v13H4zM2 19h20',
 info:'M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0M12 11v5m0-9v.3',
 scan:'M3 9V3h6m6 0h6v6m0 6v6h-6m-6 0H3v-6M7 7h3v3H7zM14 7h3v3h-3zM7 14h3v3H7zM14 14h1v1h2v2',
 pulse:'M2 12h5l3-8 4 16 3-8h5',
 lock:'M5 10h14v11H5zM8 10V7a4 4 0 0 1 8 0v3',
 up:'M12 20V4m-6 6 6-6 6 6'
})
const examples={
 change:['Сменить Mac','Открой Mac Studio. На двух компьютерах есть проект clubmate. Имя Mac останется в шапке после перехода.'],
 first:['Первое подключение','На Mac открой Clubmate → Pair iPhone or iPad… В макете можно пройти пример с кодом или ссылкой.'],
 offline:['Нет связи','Проверка покажет, где прервалась связь. Повтори её или сразу перейди на доступный Mac.'],
 denied:['Доступ отозван','Проверь, чем замена существующей пары отличается от добавления нового Mac.'],
 refs:['Снимки приложения','В реестре есть и другие состояния. Здесь собраны экраны, связанные с подключением и проверкой связи.']
}
const photos={'C-MacInfo':'Параметры Mac','P-Connection':'Проверка связи','C-Offline':'Нет связи','P-Pair':'Добавить Mac','P-More':'Ещё','P-Report':'Отчёт','Pad-Agents':'Сессия на iPad','Mac-Settings-Remote':'Устройства на Mac'}
const app=$('app')
const phone=()=>device==='phone'
let device=innerWidth<700?'phone':'pad',wide=true,light=false,zoom=false,example='change',photo='C-MacInfo'
let machines,active,stack,side,detail,tab,drafts,selected,notice,timer
const current=()=>machines[active]
const key=()=>active+'/'+current().project
const topicKey=()=>key()+'/'+(selected[key()]||0)
const target=()=>stack.at(-1)?.id??active
const pane=()=>stack.at(-1)?.name
const machine=(name,color,path,projects,status='ok')=>({name,color,path,projects,project:0,status,checks:0})
const studio=()=>machine('Mac Studio','#73b7f9','Ретранслятор Clubmate',['clubmate','Выпуски'])
const book=()=>machine('MacBook Pro','#addb74','Tailscale',['clubmate','Личный сайт'])
const mini=()=>machine('Mac mini','#cf9cf2','Tailscale',['Архив'],'offline')
const statusText=m=>({ok:'В сети',offline:'Нет связи',denied:'Доступ отозван'})[m.status]
const ready=m=>m.status==='ok'
const project=m=>m.projects[m.project]
const dot=m=>`<i class="machine-dot ${ready(m)?'':'hollow'}" style="--identity:${m.color}"></i>`
const glyph=m=>m.name.includes('Book')?'laptop':'mac'
const bare=(act,k,title)=>btn(act,icon(k,20),'round',title)
const primary=(act,t)=>btn(act,t,'primary full')
const block=(title,body)=>`<section class="block">${title?`<h4>${title}</h4>`:''}<div class="groupbox">${body}</div></section>`
const text=(title,note='')=>`<span class="copy"><b>${safe(title)}</b>${note?`<small>${safe(note)}</small>`:''}</span>`
const line=(act,k,title,note='',after=icon('arrow',15))=>btn(act,icon(k,19)+text(title,note)+flex+after,'option')
function reset(which){
 clearTimeout(timer)
 example=which
 machines=which==='first'?[]:[book(),studio(),mini()]
 if(which==='denied')machines[0].status='denied'
 active=which==='offline'?2:0
 side=true;detail=false;tab='agents';drafts={};selected={};notice=''
 stack=which==='change'?[{name:'macs'}]:which==='first'?[{name:'pair'}]:[]
 draw()
}
function fit(){
 const [width,height]=phone()?[375,812]:wide?[1210,834]:[834,1210]
 const avail=$('stage').clientWidth
 const beside=phone()&&avail>760&&!zoom
 $('stage').classList.toggle('beside',beside)
 const ratio=zoom?1:Math.min(1,(avail-(beside?364:0))/width)
 app.style.cssText=`width:${width}px;height:${height}px;transform:scale(${ratio})`
 $('frame').style.cssText=`width:${width*ratio}px;height:${height*ratio}px`
 $('zoom').textContent=zoom?'Вписать':'1:1'
}
function controls(){
 $('views').innerHTML=tabs(Object.fromEntries(Object.entries(examples).map(([k,v])=>[k,v[0]])),example,'example')
 $('devices').innerHTML=tabs({pad:'iPad',phone:'iPhone'},device,'device')
 $('theme').innerHTML=icon(light?'moon':'sun',18)
 $('rotate').hidden=phone()||example==='refs'
 $('why').textContent=examples[example][0]
 $('hint').textContent=examples[example][1]
 $('try').innerHTML=example==='refs'?btn('example:change','К макету'):btn('example:refs','Снимки приложения')
}
function capsule(){
 const m=current()
 return btn('macs',dot(m)+text(project(m),m.name)+icon('down',14),'capsule','Выбрать Mac и проект · '+m.name+' · '+project(m))
}
function topics(){
 if(current().project)return [['Проверить публикацию','Что изменилось перед выпуском?','Собрала список изменений. Последняя сборка готова к проверке.'],['Итоги недели','Собери результаты за неделю.','Сверяю закрытые задачи и заметки.']]
 return [
  [['Лимит уведомлений','Убери повторы в уведомлениях о сборке. Ошибки важно увидеть сразу.','Проверила настройки. За минуту пришло 19 обычных уведомлений и одна ошибка. Предлагаю объединить обычные сообщения в одну сводку.'],['Ссылки на задачи','Где хранится решение по ссылкам?','В Wiki есть страница с примерами и исходной задачей.'],['Проверить сборку','Сверь сборку на двух устройствах.','Проверяю последние изменения в проекте.']],
  [['Сборка для iPad','Проверь поворот экрана в карточке.','На широком экране помещаются и описание, и этапы. Проверяю, остаётся ли видимым выбранный шаг после поворота.'],['Журнал выпусков','Обнови журнал.','Подготовила заметку к выпуску.']],
  [['Последний архив','Когда обновлялась копия?','Последняя копия сохранена сегодня в 13:45.'],['Фото за декабрь','Собери папки по датам.','Проверяю даты файлов.']],
  [['Первый запуск','Проверь новый Mac.','Связь установлена. Можно начать работу в проекте.']]
 ][active]
}
function disconnected(){
 const m=current()
 if(ready(m))return ''
 const revoked=m.status==='denied'
 return `<div class="lost">${icon(revoked?'lock':'alert',19)}${text(statusText(m),revoked?'Нужен новый код с Mac':'Данные на 14:08')}${btn(revoked?'pair:'+active:'check:'+active,revoked?'Привязать':'Проверить')}</div>`
}
const tabNames={agents:'Agents',factory:'Factory',backlog:'Backlog',wiki:'Wiki',more:'Ещё'}
function tabsBar(){
 return `<nav class="tabsbar" aria-label="Разделы">${Object.entries(tabNames).map(([k,label],i)=>btn('tab:'+k,icon(['spark','grid','plan','doc','more'][i],19)+label,'','',`aria-current="${tab===k?'page':'false'}"`)).join('')}</nav>`
}
function list(){
 const m=current()
 const content=tab==='more'?block('Компьютеры',line('info:'+active,'mac',m.name,statusText(m))+line('macs','panel','Сменить Mac')+line(machines.length>3?'pair:3':'pair','plus',machines.length>3?'Обновить привязку MacBook Air':'Добавить Mac')):
  tab==='agents'?`<h4>Сессии · ${topics().length}</h4>`+topics().map(([title],i)=>btn('topic:'+i,icon('thread')+text(title,i?'Ход завершён':'14:08')+flex+icon('arrow',14),'option '+(!phone()&&i===(selected[key()]||0)?'selected':''))).join(''):
  block('Текущий проект',line('macs','folder',project(m),m.name))+`<p class="sub">В этом примере можно проверить переключение между компьютерами. Содержимое раздела показано в макете 11.</p>`
 return `<div class="list">
 ${row(phone()?'':bare('side','panel','Скрыть список'),capsule()+flex+bare('info:'+active,'info','Об этом Mac'),'list-top')}
 <div class="list-scroll"><h2>${tabNames[tab]}</h2>${disconnected()}${content}</div>
 ${tabsBar()}</div>`
}
function session(){
 const m=current()
 const [title,prompt,result]=topics()[selected[key()]||0]
 const toggle=phone()?bare('back','back','К списку'):side?'':bare('side','panel','Показать список')
 const titleBar=row(toggle+(phone()||!side?capsule():text(title)),bare('check:'+active,'pulse','Проверить соединение'),'topbar')
 const draft=drafts[topicKey()]||''
 return `<section class="conversation">${titleBar}<div class="transcript">
 ${phone()||!side?`<h2>${safe(title)}</h2>`:''}${disconnected()}
 <p class="bubble">${safe(prompt)}</p>
 <small>Астра · ${safe(m.name)}</small><p>${safe(result)}</p>
 <details><summary>Действия · 2</summary><p>Открыла проект<br>Проверила последние изменения</p></details>
 </div><div class="entry"><div class="draft"><textarea rows="2" id="draft" aria-label="Черновик" placeholder="Написать сообщение…">${safe(draft)}</textarea>
 ${row(icon(ready(m)?'mac':'lock')+`<small>${safe(m.name)} · ${safe(project(m))}</small>`,icon('up',17))}</div>
 <small>${ready(m)?'Учебный черновик · отправка отключена':'Черновик сохранён на устройстве'}</small></div></section>`
}
function shell(){
 if(!machines.length&&stack.length)return ''
 if(!machines.length)return `<div class="empty">${icon('mac',42)}<h2>Подключись к Mac</h2><p>Сессии и проекты останутся на компьютере.</p>${primary('pair','Добавить Mac')}</div>`
 if(phone())return detail?session():list()
 return (side?list():'')+(tab==='agents'?session():`<div class="empty">${capsule()}<h2>${tabNames[tab]}</h2><p>${current().name} · ${safe(project(current()))}</p>${btn('tab:agents','К сессиям','secondary')}</div>`)
}
function switcher(){
 const tile=(m,i)=>{
   const chosen=active===i
   const dest=ready(m)?'choose:'+i:m.status==='denied'?'pair:'+i:'check:'+i
   return `<div class="host ${chosen?'selected':''}">
    ${btn(dest,dot(m)+text(m.name,ready(m)?project(m)+' · В сети':statusText(m))+(chosen&&ready(m)?icon('check',18):!ready(m)?icon('alert',17):''),'switch-host')}
    ${bare('info:'+i,'info','Об этом Mac · '+m.name)}</div>`
 }
 const other=machines.map((m,i)=>i===active?'':tile(m,i)).join('')
 return block('Сейчас',tile(current(),active)+(ready(current())?line('projects:'+active,'folder','Проекты',project(current())):line('check:'+active,'pulse','Проверить связь')))+
  (other?block('Другие Mac',other)+`<p class="sub">Нажми на Mac, чтобы открыть его последний проект. Через ⓘ можно проверить связь без переключения.</p>`:'')+
  line(machines.length>3?'pair:3':'pair','plus',machines.length>3?'Обновить привязку MacBook Air':'Добавить Mac')
}
function info(m,i){
 return `<div class="identity">${icon(glyph(m),34)}<div>${dot(m)}${statusText(m)}</div></div>
 ${block('Соединение',line('check:'+i,'pulse','Проверить связь',ready(m)?m.path:'Последняя связь в 14:08')+
 (m.status==='denied'?line('pair:'+i,'scan','Привязать заново','Нужен новый код с Mac'):'')+
 line('report:'+i,'doc','Сообщить о проблеме'))}
 ${ready(m)?block('Работа',line('projects:'+i,'folder','Проекты',project(m))+(i!==active?line('choose:'+i,'mac','Перейти на этот Mac') :'')):''}
 <details class="prefs"><summary>Параметры Mac</summary>${row('Подключаться через',m.path)}${row('Не давать уснуть','Выкл.')}${row('Метка',dot(m)+m.name)}<p class="sub">Изменение настроек и удаление Mac в этом примере недоступны.</p></details>`
}
function check(m,i){
 const busy=m.busy
 const failed=m.checks&&!ready(m)
 const steps=m.path==='Tailscale'?['Tailscale на устройстве','Mac доступен','Clubmate отвечает','События поступают']:['Ретранслятор доступен','Ключ Mac подтверждён','Clubmate отвечает','События поступают']
 const rows=steps.map((label,j)=>{
   const error=failed&&j===2,skip=failed&&j>2
   return `<div class="checkrow ${error?'amber':skip?'dim':''}">${icon(skip?'clock':error?'alert':'done',17)}${error?(m.status==='denied'?'Доступ отклонён':'Нет ответа от Clubmate'):skip?'Получение событий':label}${flex}${skip?'Пропущено':''}</div>`
 }).join('')
 const result=ready(m)?'Соединение работает':m.status==='denied'?'Mac отклонил доступ':'Mac доступен, Clubmate не отвечает'
 const help=ready(m)?'Связь с '+m.name+' установлена.':m.status==='denied'?'Получи новый код на этом Mac.':'Открой Clubmate на Mac mini. Затем повтори проверку.'
 return `${row(dot(m)+m.name,`<small>${m.path}</small>`,'path')}
 ${!m.checks||busy?`<div class="identity">${icon('pulse',35)}<h3>${busy?'Проверяем связь…':statusText(m)}</h3></div>`:`<h2 class="result">${result}</h2><p class="sub">${help}</p>${block('Проверка',rows)}`}
 ${busy?'':m.checks&&ready(m)?primary('choose:'+i,active===i?'Вернуться к проекту':'Открыть '+project(m)):failed&&m.status==='denied'?primary('pair:'+i,'Привязать заново'):primary('run:'+i,m.checks?'Проверить ещё раз':'Запустить проверку')}
 ${!busy&&failed&&m.status==='offline'?'<p class="sub">В примере повторная проверка покажет результат после запуска приложения.</p>':''}
 ${!busy&&m.checks&&ready(m)?line('run:'+i,'pulse','Проверить ещё раз'):''}
 <details class="prefs"><summary>Последние попытки</summary>
 ${m.checks?row('14:26',statusText(m)):''}
 ${m.recovered?row('14:25','Нет ответа'):''}
 ${row('14:08',m.path)}<p class="sub">Журнал хранится на этом устройстве.</p></details>
 ${line('report:'+i,'doc','Сообщить о проблеме')}${machines.length>1?line('macs','panel','Выбрать другой Mac'):''}`
}
function pairing(i){
 return `<div class="identity">${icon('scan',39)}<h2>${i===undefined?'Подключить Mac':'Новый код для '+machines[i].name}</h2></div>
 <ol><li>Открой Clubmate на ${i===undefined?'нужном Mac':machines[i].name}.</li><li>В меню Clubmate выбери <b>Pair iPhone or iPad…</b></li><li>Отсканируй код с экрана Mac.</li></ol>
 ${primary('scan','Сканировать код')}${line('paste','doc','Использовать ссылку','Если камера недоступна')}
 <p class="sub">Учебный пример. Камера и буфер обмена не используются.</p>`
}
function panelBody(){
 const {name,id}=stack.at(-1),i=target(),m=machines[i]
 switch(name){
 case 'macs':return ['Mac и проект',switcher()]
 case 'info':return [m.name,info(m,i)]
 case 'projects':return ['Проекты',block(m.name,m.projects.map((p,j)=>line('choose:'+i+':'+j,'folder',p,j===m.project?'Последний проект':'',active===i&&m.project===j?icon('check',18):icon('arrow',15))).join(''))]
 case 'check':return ['Соединение',check(m,i)]
 case 'pair':return [id===undefined?'Добавить Mac':'Вернуть доступ',pairing(id)]
 case 'scan':return ['Сканирование',`<div class="scan">${icon('scan',74)}<span>Образец</span></div><p>Наведи камеру на код в Clubmate на Mac.</p>${primary('review','Показать результат сканирования')}${line('paste','doc','Камера недоступна')}`]
 case 'paste':return ['Ссылка с Mac',`<p>Скопируй ссылку в окне подключения на Mac.</p><div class="sample-link">clubmate://pair?…</div>${primary('review','Проверить пример ссылки')}<p class="sub">Настоящая ссылка не требуется. Она даёт доступ к Mac, не пересылай её другим людям.</p>`]
 case 'review':{
   const next=id===undefined?candidate():m
   return [id===undefined?'Проверь компьютер':'Заменить привязку?',`<div class="identity">${icon(glyph(next),35)}<h2>${next.name}</h2></div>
   <p>${id===undefined?'Продолжай, только если ты только что запросил код на этом Mac.':'Новая привязка заменит прежний доступ на этом устройстве.'}</p>
   ${block('Способ подключения',`<div class="checkrow">${icon('lock')}${next.path}</div>`)}
   ${primary('confirm',id===undefined?'Подключить Mac':'Заменить привязку')}${btn('cancelPair','Отмена','full')}`]
 }
 case 'report':return ['Сообщить о проблеме',`<p>${m.name} · ${statusText(m)}</p>${block('Перед отправкой',line('check:'+i,'pulse','Результат проверки',m.checks?'Проверка выполнена':'Проверка не запускалась'))}<p class="sub">В приложении здесь можно описать проблему и проверить вложения. Макет ничего не собирает и не отправляет.</p>${btn('close','Закрыть','secondary full')}`]
 }
}
function overlay(){
 const [title,body]=panelBody()
 return `<div class="shade" data-shade><section tabindex="-1" role="dialog" aria-modal="true" aria-label="${safe(title)}" class="mac-sheet">
 ${row((stack.length>1?bare('back','back','Назад'):'')+`<h3>${safe(title)}</h3>`,bare('close','close','Закрыть'),'modal-head')}
 <div class="sheet-scroll">${body}</div></section></div>`
}
function draw(){
 controls()
 if(example==='refs'){
   $('stage').classList.remove('beside')
   $('frame').style.cssText='width:100%;height:auto'
   app.className='reference'
   app.style.cssText='width:100%;height:auto'
   app.innerHTML=`<div class="photo-list">${tabs(photos,photo,'ref')}</div><img src="${window.registry?.[photo]||'../../../build/design-registry/'+photo+'.png'}" alt="${photos[photo]}">`
   $('zoom').hidden=true
   return
 }
 $('zoom').hidden=false
 app.className='connect '+device+(light?' light':'')+(wide?' landscape':'')+(!machines.length?' initial':'')
 app.innerHTML=(phone()?`<div class="status">14:26${flex}Wi-Fi　▰</div>`:'')+
  `<div class="split" ${stack.length?'inert':''}>${shell()}</div>`+(stack.length?overlay():'')+
  (notice?`<div class="flash" role="status">${safe(notice)}</div>`:'')
 fit()
 if(stack.length)app.querySelector('.mac-sheet')?.focus({preventScroll:true})
}
function candidate(){
 if(!machines.length)return book()
 if(machines.length===1)return studio()
 if(machines.length===2)return {...mini(),status:'ok'}
 return machine('MacBook Air','#fab36b','Ретранслятор Clubmate',['Личный сайт'])
}
function choose(i,j){
 if(i===active&&j===undefined&&ready(current())){stack=[];return}
 const m=machines[i]
 if(!ready(m))return
 if(j!==undefined)m.project=j
 stack=[];active=i;detail=false;tab='agents'
 notice=m.name+' · '+project(m)
 clearTimeout(timer)
 timer=setTimeout(()=>{notice='';app.querySelector('.flash')?.remove()},2400)
}
function run(i){
 const m=machines[i]
 m.busy=true
 setTimeout(()=>{
   if(machines[i]!==m)return
   m.busy=false
   m.checks++
   if(m.status==='offline'&&m.checks>1){m.status='ok';m.recovered=true}
   if(pane()==='check'&&target()===i)draw()
 },650)
}
function act(value){
 const [a,v,j]=value.split(':')
 const id=v===undefined?undefined:+v
 notice=''
 switch(a){
 case 'device':device=v;zoom=false;break
 case 'rotate':wide=!wide;zoom=false;break
 case 'zoom':zoom=!zoom;fit();return
 case 'reset':return reset(example)
 case 'theme':light=!light;break
 case 'example':return reset(v)
 case 'ref':photo=v;break
 case 'side':side=!side;break
 case 'topic':selected[key()]=id;detail=true;break
 case 'tab':tab=v;detail=false;break
 case 'close':stack=[];break
 case 'back':if(stack.length)stack.pop();else detail=false;break
 case 'macs':stack=[{name:a}];break
 case 'choose':choose(id,j===undefined?undefined:+j);break
 case 'run':run(id);break
 case 'pair':case 'projects':case 'info':case 'check':case 'report':stack.push({name:a,id});break
 case 'scan':case 'paste':case 'review':stack.push({name:a,id:stack.at(-1).id});break
 case 'cancelPair':stack=[];break
 case 'confirm':{
   let chosen=stack.at(-1).id
   if(chosen===undefined)chosen=machines.push(candidate())-1
   else{machines[chosen].status='ok';machines[chosen].checks=0}
   choose(chosen);break
 }
 }
 draw()
}
document.addEventListener('click',e=>{
 const button=e.target.closest('button')
 if(button)act(button.dataset.act||button.id)
 else if(e.target.hasAttribute('data-shade'))act('close')
})
document.addEventListener('input',e=>{if(e.target.id==='draft')drafts[topicKey()]=e.target.value})
document.addEventListener('keydown',e=>{if(e.key==='Escape'&&stack.length)act('back')})
window.addEventListener('resize',()=>{if(example!=='refs')fit()})
reset(example)
