// Prototype 10 reuses the Factory renderer for its board and shared device shell.
window.studio=(()=>{
'use strict'
const labels={home:'Старт',agents:'Agents',tasks:'Backlog',wiki:'Wiki',factory:'Factory',editor:'Neovim',term:'Терминал'}
const symbols={home:'plus',agents:'spark',tasks:'plan',wiki:'doc',factory:'grid',editor:'code',term:'term'}
const sample='Позже собрать уведомления о сборке в одну сводку. Ошибки важно увидеть сразу.'
const sampleName='Собрать уведомления о сборке в одну сводку'
const statusNames={active:'В работе',todo:'К выполнению',idea:'Идеи',later:'Не сейчас',done:'Готово'}
const reference={agents:'agents',tasks:'tasks',wiki:'wiki'}
const notes={
 home:['Быстрый ввод','Нажми микрофон и «Готово». Проверь, куда попадёт текст. Создай задачу и запусти агента.','Открыть Backlog','tasks'],
 tasks:['Задача без лишних полей','Открой задачу о сборке. Запусти агента или сначала обсуди задачу. В списке можно найти номер или часть названия.','Перейти в Agents','agents'],
 agents:['Вопросы в контексте','В списке сессий есть короткий вопрос, Ask Document и завершённый ход. Нажми на процент, чтобы посмотреть расход.','Открыть Wiki','wiki'],
 wiki:['От решения к источнику','Найди страницу по слову «сборка». Открой историю, посмотри предыдущую версию и вернись к чтению.','К задаче','tasks'],
 factory:['Борда из макета 09','Раскрой колонку, открой карточку №59 или загляни в журнал. Возвращайся через нижнюю панель.','К началу','home'],
 editor:['Редактор на всю ширину','Нажми плюс внизу или ⌥⌘N. Закрой ввод через Esc и открой снова. Черновик останется.','К терминалу','term'],
 term:['Ввод поверх терминала','Создай задачу через плюс внизу. Терминал останется на месте, а подтверждение позволит перейти к задаче.','К редактору','editor']
}
const makeTask=(id,title,status,body,tag='',note='')=>({id,title,status,body,tag,note})
const version=(body,author='Астра',date='Сегодня, 14:12')=>({body,author,date})
const makePage=(id,title,folder,body)=>({id,title,folder,versions:[version(body)]})
const makeChat=(id,title,phase,task,example=false)=>({id,title,phase,task,example,answers:{},messages:[],draft:'',comment:'',fold:false,postponed:false})
function initial(){
 const tasks=[
  makeTask(2604,'Сократить число повторных уведомлений о сборке','todo','Если сборка присылает 20 событий за минуту, сообщения других проектов теряются. Сохрани важные ошибки и сократи повторы.','Уведомления'),
  makeTask(2598,'Сохранить положение в длинной переписке после возврата из документа','active','После чтения документа вернись к той строке, на которой остановился.','iPhone'),
  makeTask(2595,'Показывать причину остановки агента в свернутой панели','active','Видеть вопрос, не открывая каждую сессию.','Agents'),
  makeTask(2586,'Проверить длинные названия в переключателе рабочих пространств','todo','Для похожих проектов важно различать окончание имени.','Mac'),
  makeTask(2582,'Открывать связанную карточку из заметки в Wiki','todo','Показать номер карточки и дать вернуться к исходному абзацу.','Wiki'),
  makeTask(2573,'Подсветить изменения, которые появились со вчерашнего дня','idea','Дать краткий обзор перед чтением страницы.','Wiki'),
  makeTask(2566,'Общий поиск по сессиям и задачам','idea','Включать в результаты текст последнего ответа.'),
  makeTask(2534,'Собрать примеры клавиатурных команд для редактора','later','Проверить команды в узком окне.'),
  makeTask(2503,'Сохранить источник решения на странице проекта','done','Дать читателю ссылку на задачу.','Wiki','Ссылка появилась под текстом.')]
 const articles=[
  makePage(1,'Как доставляем уведомления','Правила команды','Ошибки сборки отправляем сразу. Обычные события пока приходят по одному.\n\nОткрытый вопрос\nКак убрать повторы, сохранив сообщения других проектов?'),
  makePage(2,'Как проходит сборка','Разработка / Выпуск','Перед выпуском проверяем основную ветку на Mac и iPhone.\n\nЕсли проверка не прошла\nСохрани имя шага и первую ошибку. Приложи ссылку на запуск к задаче.'),
  makePage(3,'Кто принимает решение о выпуске','Разработка / Выпуск','Команда проверяет сборку. Ответственный за выпуск смотрит итог и согласует публикацию.'),
  makePage(4,'Проверка на узком экране','Дизайн','Открой задачу рядом с редактором. В окне шириной 800 точек боковая панель не должна сдвигать текст.'),
  makePage(5,'Как связать решение, карточку и задачу','Правила команды','Добавь ссылку на первоисточник. Читатель сможет вернуться к основаниям решения и найти автора.'),
  makePage(6,'Как мы храним заметки о проверках и возвращаемся к ним после выпуска','Разработка','Запиши наблюдение, условия проверки и результат. Добавь ссылку на задачу.')]
 articles[0].versions.push(version('Сборка отправляет каждое событие отдельно. Нет исключений для ошибок.','Вы','Вчера, 17:20'))
 articles[0].task=2604
 articles[1].stale=true
 articles[4].card=59
 const chats=[makeChat(1,'Лимит уведомлений','question',null,true),makeChat(2,'Сводка и ошибки','doc',null,true),
  makeChat(3,'Возврат из документа','work',2598),makeChat(4,'Причина остановки','later',2595)]
 return {area:'home',tasks,articles,chats,task:2604,article:1,chat:1,overlay:'',quick:false,draft:'',dest:'',record:'',search:'',detail:true,toast:null,edits:{},cardTasks:{},listY:{},nextTask:2605}
}
let w=initial()
let wide=true
const landscape=()=>mode==='pad'&&wide
const padSize=()=>wide?[1210,834]:[834,1210]
const task=()=>w.tasks.find(t=>t.id===w.task)
const chat=()=>w.chats.find(c=>c.id===w.chat)
const article=()=>w.articles.find(p=>p.id===w.article)
const activeArea=()=>w.area==='factory'
const toolArea=()=>['term','editor'].includes(w.area)
const waiting=c=>['doc','question'].includes(c.phase)
const status=c=>waiting(c)?'Ждёт ответа':c.phase==='later'?'Ход завершён':c.phase==='stopped'?'Остановлено':'В работе'
const mini=(a,k,title)=>panel(a,icon(k,18),title)
const mainButton=(a,label,off=false)=>btn(a,label,'primary','',off?'disabled':'')
const muted=t=>`<small>${t}</small>`
const clipTitle=t=>`<b class="ws-title" title="${safe(t)}">${safe(t)}</b>`
const textField=(id,txt,placeholder,rows=2)=>`<textarea rows="${rows}" id="${id}" placeholder="${safe(placeholder)}" aria-label="${safe(placeholder)}">${safe(txt)}</textarea>`
const linkRow=(act,k,title,sub='')=>btn(act,icon(k,17)+`<span>${clipTitle(title)}${sub?muted(safe(sub)):''}</span>`+flex+icon('arrow',14),'ws-link')
const fields=['tasks','wiki','agents']
const boardSize=titles.length
function controls(){
 $('app').toggleAttribute('data-landscape',landscape())
 const refKey=mode==='pad'?null:phone()?({wiki:'phoneWiki',tasks:'phoneTasks'})[w.area]:reference[w.area]
 const snap=activeArea()?(!current()&&boardPage()&&mode!=='pad'&&capture(phone()?'phone':'board')):refKey&&capture(refKey)
 $('compare').hidden=!snap
 $('devices').innerHTML=tabs(devices,mode,'mode')
 $('views').innerHTML=tabs(touchMode()?Object.fromEntries(Object.entries(labels).slice(0,5)):labels,w.area,'open')
 if(mode==='pad')$('views').innerHTML+=btn('rotate',icon('rotate',16)+'Повернуть iPad','rotate-pad',wide?'Повернуть вертикально':'Повернуть горизонтально')
 $('theme').innerHTML=icon(light?'moon':'sun',18)
 $('theme').disabled=original
 $('phone-examples').hidden=true
 document.querySelectorAll('[data-original]').forEach(b=>b.setAttribute('aria-pressed',(b.dataset.original==='yes')===original))
 const [title,note,next,dest]=notes[w.area]
 $('why').textContent=original?'Снимок приложения':title
 $('hint').textContent=original?'Снимок из реестра Clubmate. Данные и размер окна могут отличаться от примера.':note
 $('try').innerHTML=original?btn('after','К макету'):btn('open:'+dest,next+icon('arrow',14))
 return snap
}
function bar(){
 const roots={agents:'Agents',factory:'Factory',tasks:'Backlog',wiki:'Wiki',home:'Ещё'}
 return `<nav class="glass-bar" aria-label="Clubmate">${Object.entries(roots).map(([k,label])=>btn('open:'+k,icon(k==='home'?'more':symbols[k],19)+label,'root-item',label,`aria-current="${k===w.area?'page':'false'}"`)).join('')}</nav>`
}
// The provider account is shared across sessions. Numbers here are example data.
const plans=[
 {name:'Codex',host:'MacBook',used:[82,43],reset:['через 48 мин','в пятницу, 10:00']},
 {name:'Claude',host:'Сервер',used:[32,18],reset:['через 3 ч','в среду, 09:00']}
]
function limitLink(){
 const p=plans[0]
 return btn('limits',icon('clock',15)+p.name+' · 5 ч '+p.used[0]+'%'+(touchMode()?icon('arrow',13):''),'ws-limit','Лимиты подписок · использовано '+p.used[0]+'% за 5 часов')
}
function planUsage(p){
 const lines=p.used.map((value,i)=>`<div class="quota-line">
   ${row('<b>'+(i?'7 дней':'5 часов')+'</b>',muted('Сброс '+p.reset[i]))}
   <div class="row"><progress value="${value}" max="100" aria-label="Использовано за ${i?'7 дней':'5 часов'}" class="${value>=75?'warn':''}"></progress><b>${value}%</b></div></div>`).join('')
 return `<section class="quota-block">${row('<h3>'+p.name+'</h3>',muted(p.host))}${lines}</section>`
}
function dock(){
 if(mode==='pad'&&side&&!toolArea()&&w.area!=='home')return ''
 if(phone()&&w.area==='agents'&&w.detail)return ''
 if(touchMode())return bar()
 const count=w.chats.filter(waiting).length+1
 const entries=['agents','factory','tasks','wiki','editor','term']
 return `<div class="dock ws-dock">${btn('open:home','clubmate '+icon('down',12),'','К началу')}
 ${mini('quick','plus','Быстрый ввод · ⌥⌘N')}
 ${entries.map(k=>btn('open:'+k,icon(symbols[k],17),w.area===k?'is-active':'',labels[k])).join('')}
 ${flex}${limitLink()}${btn('inbox',icon('tray',15)+'Ждут вас · '+count,'bare amber')}${mini('keys','more','Быстрые команды')}</div>`
}
const destinations={tasks:'В Backlog',agents:'В Agents',wiki:'В Wiki',factory:'В Factory'}
function destination(){
 if(w.dest)return w.dest
 const text=w.draft.toLowerCase()
 if(/потом|позже|отложи|бэклог|backlog/.test(text))return 'tasks'
 if(/вики|wiki/.test(text))return 'wiki'
 if(/борд|доск[уе]|factory/.test(text))return 'factory'
 return 'agents'
}
function compose(){
 const d=destination()
 const sending={tasks:'Создать задачу',agents:'Начать чат',wiki:'Создать черновик',factory:'Подготовить карточку'}
 return `<div class="ws-capture">
 ${w.record==='capture'?voice():textField('capture',w.draft,'Напиши или продиктуй задачу…',2)}
 ${w.record?'':row(btn('dest',icon(symbols[d])+destinations[d]+icon('down',12),'destination'),
 mini('record:capture','mic','Диктовка')+mainButton('captureSend',sending[d],!w.draft.trim()))}
 </div><div class="ws-caption">${({tasks:'Сохранить без запуска агента',agents:'Открыть новую сессию',wiki:'Проверить текст до публикации',factory:'Проверить перед добавлением на борду'})[d]} · clubmate</div>`
}
function speech(){
 if(w.record==='capture')return sample
 if(w.record.startsWith('own'))return ['По одному лимиту на проект и канал.','В конце каждой минуты.','Критические ошибки отправлять сразу.'][+w.record.at(-1)]
 return 'Сохрани это решение и укажи источник.'
}
function voice(){
 return `<div class="ws-record">${row(dot()+'Пример диктовки',btn('cancelVoice','Отмена','bare')+mainButton('acceptVoice','Готово'))}<p>${safe(speech())}</p></div>`
}
function home(){
 return `<div class="ws-home"><div class="row">${touchMode()?'': '<i class="lights"></i>'}${icon('down',14)} clubmate${flex}${touchMode()?btn('inbox',icon('tray')+'Ждут вас · '+(w.chats.filter(waiting).length+1),'bare amber'):''}</div>
  <div class="ws-start"><div class="ws-logo">${icon('spark',28)}</div><h2>С чего начнём?</h2>
  ${compose()}
  <div class="samples">${btn('sample:0','Отложить задачу')}${btn('sample:1','Задать вопрос')}${btn('sample:2','Записать в Wiki')}</div>
  <h4>Продолжить</h4>
  ${linkRow('chat:'+w.chat,'spark',chat().title,status(chat()))}
  ${linkRow('task:'+w.task,'plan',task().title,'Backlog · №'+task().id)}
  ${linkRow('article:'+w.article,'doc',article().title,'Wiki · '+article().folder)}
  </div></div>`
}
function rows(){
 const query=w.search.trim().toLowerCase().replace(/^[#№]/,'')
 const hits=t=>!query||t.toLowerCase().includes(query)
 const group=(title,items,closed=false)=>items.length?`<details class="ws-group" ${closed&&!query?'':'open'}><summary>${icon('arrow',12)}${safe(title)}${flex}${items.length}</summary>${items.join('')}</details>`:''
 const item=(act,title,meta,on,attention=false)=>btn(act,`<span>${clipTitle(title)}${muted(safe(meta))}</span>`,'ws-item '+(on&&!phone()?'here ':'')+(attention?'attention':''))
 let html=''
 if(w.area==='tasks'){
   for(const [key,label] of Object.entries(statusNames)){
     const list=w.tasks.filter(t=>t.status===key&&hits([t.id,t.title,t.tag,t.note,t.body].join(' ')))
     html+=group(label,list.map(t=>{
       const owner=w.chats.find(c=>c.task===t.id)
       const ask=owner&&waiting(owner)
       return item('task:'+t.id,t.title,'№'+t.id+(ask?' · Нужен ответ':t.tag?' · '+t.tag:''),w.task===t.id,ask)
     }),['done','later'].includes(key))
   }
 }else if(w.area==='wiki'){
   const tree={folders:new Map(),pages:[]}
   for(const p of w.articles){
     if(!hits([p.title,p.folder,p.versions[0].body].join(' ')))continue
     let node=tree
     for(const name of p.folder.split('/').map(s=>s.trim()).filter(Boolean)){
       if(!node.folders.has(name))node.folders.set(name,{folders:new Map(),pages:[]})
       node=node.folders.get(name)
     }
     node.pages.push(item('article:'+p.id,p.title,p.stale?'Проверить актуальность':p.versions[0].date,p.id===w.article))
   }
   const children=node=>[...node.pages,...[...node.folders].map(([name,child])=>group(name,children(child)))]
   html=children(tree).join('')
 }else{
   for(const ask of [true,false]){
     const list=w.chats.filter(c=>waiting(c)===ask&&hits(c.title))
     html+=group(ask?'Ждут вас':'Сессии',list.map(c=>item('chat:'+c.id,c.title,c.phase==='doc'?'Документ · 2 решения':status(c),c.id===w.chat,ask)))
   }
 }
 return html||empty('Ничего не найдено')
}
function collection(){
 const name=labels[w.area]
 return `${phone()?'<h2>'+name+'</h2>':row(mode==='pad'?'':'<i class="lights"></i>',mini('toggleList','panel','Свернуть список')+'<b>'+name+'</b>'+flex+mini('createItem','plus','Создать'))}
 ${touchMode()&&w.area==='agents'?limitLink():''}
 <label class="ws-search">${icon('search',15)}<input type="search" id="searchBox" aria-label="Поиск" value="${safe(w.search)}" placeholder="${w.area==='tasks'?'Задача, номер или тег':w.area==='wiki'?'Найти в Wiki':'Найти сессию'}"></label>
 <div id="results">${rows()}</div>`
}
function titleInfo(){
 if(w.area==='tasks')return ['№'+w.task,statusNames[task().status]]
 if(w.area==='wiki')return [article().title,article().folder]
 return [chat().title,status(chat())]
}
function toolbar(){
 const [name,sub]=titleInfo()
 const context=w.area==='agents'?btn('usage','<span class="meter"></span>38%<span class="usage-extra"> · Astra · $1,24</span>','ws-usage','Модель, контекст и расход'):''
 const menu=mini('actions','more','Действия')
 if(phone()){
   if(!w.detail)return `<div class="mobile-header section-header">${btn('open:home','<i></i><span>clubmate</span>'+icon('down',14),'workspace-name')}<b class="short-name">${labels[w.area]}</b>
     <div class="header-actions">${mini('inbox','tray','Ждут вас')}${mini('voiceQuick','mic','Продиктовать')}${mini('createItem','plus','Создать')}</div></div>`
   return `<div class="mobile-header detail-header">${mini('showList','back','К списку')}
   <div class="mobile-identity"><b class="${w.area==='wiki'?'short-name':''}">${safe(name)}</b><small class="${w.area==='agents'&&waiting(chat())?'amber':''}">${safe(sub)}</small></div>
   ${context}<div class="header-actions">${mini('recordHere','mic','Голосовой ввод')}${menu}</div></div>`
 }
 return `<div class="row titlebar">${side?'':(mode==='pad'?'':'<i class="lights"></i>')+mini('toggleList','panel','Показать список')}
 ${clipTitle(w.area==='wiki'?article().folder:name)}${muted(w.area==='wiki'?'Wiki':sub)}${flex}${context}${mini('quick','plus','Быстрый ввод')}${menu}</div>`
}
function taskView(){
 const t=task(), c=w.chats.find(c=>c.task===t.id)
 const pages=w.articles.filter(p=>p.task===t.id)
 const primary=t.status==='done'?mainButton('reopen','Вернуть в работу'):c?mainButton('chat:'+c.id,waiting(c)?'Ответить агенту':'Открыть сессию'):mainButton('startTask','Запустить агента')
 return `<div class="ws-content"><h2>${safe(t.title)}</h2>
 <div class="ws-summary">${safe(t.body||'Описание пока не добавлено.')}</div>
 ${c?`<div class="owner-state ${waiting(c)?'amber':''}">${dot()} Астра · ${status(c)}</div>`:''}
 <div class="ws-actions">${primary}${!c&&t.status!=='done'?btn('discuss','Сначала обсудить','secondary'):''}${btn('editTask','Изменить','bare')}</div>
 ${t.note?`<h4>Заметка</h4><p>${safe(t.note)}</p>`:''}
 ${t.tag?`<p class="ws-tag">${icon('tag',15)}${safe(t.tag)}</p>`:''}
 ${pages.length||t.id===2582||t.card?'<h4>Связанные материалы</h4>':''}
 ${pages.map(p=>linkRow('article:'+p.id,'doc',p.title,'Wiki · '+p.folder)).join('')}
 ${t.card?linkRow('boardCard:'+t.card,'grid',titles[t.card],'Factory · №'+t.card):''}
 ${t.id===2582?linkRow('boardCard','grid','Упростить интерфейс борды','Factory · №59'):''}
 <details class="ws-group more-task"><summary>${icon('arrow',14)}Ещё действия</summary>
 ${linkRow('taskNote','doc',t.note?'Изменить заметку':'Добавить заметку')}${t.card?'':linkRow('toBoard','grid','Подготовить карточку Factory')}
 ${t.status==='done'?'':linkRow('finishTask','done','Отметить выполненной')}</details>
 </div>`
}
function wikiView(){
 const p=article(),v=p.versions[0]
 const blocks=v.body.split(/\n\n+/).map((part,i)=>{
   const [line,...rest]=part.split('\n')
   return rest.length&&(i||p.chat)?`<h3>${safe(line)}</h3><p>${safe(rest.join('\n'))}</p>`:`<p>${safe(part)}</p>`
 }).join('')
 return `<div class="ws-content wiki-reader">
 ${p.stale?'<div class="amber ws-alert">'+icon('alert')+' Источник изменился. Проверьте инструкцию перед использованием.</div>':''}
 <h2>${safe(p.title)}</h2>${muted(safe(v.author+' · '+v.date))}
 <div class="ws-actions">${btn('editPage','Изменить','secondary')}${btn('versions',icon('clock')+'История · '+p.versions.length,'bare')}</div>
 <div class="prose">${blocks}</div>
 ${p.task||p.card||p.chat?'<h4>Источники</h4>':''}
 ${p.task?linkRow('task:'+p.task,'plan',w.tasks.find(t=>t.id===p.task).title,'Backlog · №'+p.task):''}
 ${p.chat?linkRow('chat:'+p.chat,'spark','Решения в сессии','Agents · Астра'):''}
 ${p.card?linkRow('boardCard','grid','Упростить интерфейс борды','Factory · №59'):''}
 </div>`
}
const questions=[
 ['Где считать лимит?','Общий лимит проще, но сборка может заглушить сообщения чата.',['Отдельно для каждого проекта','Один лимит на все проекты']],
 ['Когда отправлять сводку?','За минуту пришло 20 событий. Если ждать тишины, непрерывная сборка задержит сводку.',['Раз в минуту','Когда поток стихнет']],
 ['Что делать с ошибками?','Среди 20 событий есть одна ошибка выпуска. В сводке её можно заметить с опозданием.',['Показывать сразу','Включать в сводку']]
]
function choices(c,i){
 const [title,why,choices]=questions[i]
 return `<section class="ws-question" id="decision${i}"><h3>${title}</h3><p>${why}</p>
 ${choices.map((t,j)=>btn('pick:'+i+':'+j,`<i></i>${t}${j===0?muted('Рекомендуется'):''}`,'ws-option','',`aria-pressed="${c.answers[i]===t}"`)).join('')}
 ${w.record==='own'+i?voice():`<div class="own-field"><input id="own${i}" value="${safe(choices.includes(c.answers[i])?'':c.answers[i]||'')}" placeholder="Свой ответ" aria-label="Свой ответ · ${title}">${mini('record:own'+i,'mic','Продиктовать свой ответ')}</div>`}</section>`
}
function documentView(){
 const proof='<div class="proof"><div>За минуту <b>20 событий</b></div><i></i><div>Сразу при ошибке <b>1 ошибка + сводка</b></div><i></i></div>'
 const c=chat(),n=[1,2].filter(i=>c.answers[i]).length
 return `<div class="ws-source">${muted('Из переписки')}<h3>${safe(c.title)}</h3>
   <div class="bubble">${safe(c.prompt||sample)}</div>
   <p>Сейчас каждое событие приходит отдельно. За минуту сборка прислала 19 обычных уведомлений и одну ошибку.</p>
   ${proof}<div class="decision-receipt">${muted('Уже решили')}<p>${questions[0][0]}</p><b>${safe(c.answers[0]||questions[0][2][0])}</b></div></div>
 <div class="ws-document"><div class="row ws-docbar">${mini('close','back','К переписке')}<b>Ask Document</b>${flex}${muted('Черновик · '+n+' из 2')}</div>
 <div class="ws-body" id="docScroll"><div class="ws-content"><h2>Как доставлять уведомления</h2>
 <p>Когда отправлять сводку и какие события нельзя задерживать?</p>
 ${proof}
 ${choices(c,1)}${choices(c,2)}
 <label>Комментарий к решениям${textField('comment',c.comment,'Дополнительные условия')}</label></div></div>
 <div class="row submit-row">${muted(n===2?'Оба ответа готовы':'Сессия ждёт оба ответа')}${flex}${mainButton('sendDoc',n===2?'Отправить решения':'К вопросу ↓')}</div></div>`
}
function logView(c){
 const name=c.example?'Правила уведомлений':'Материалы задачи'
 const lead=c.discuss?'Обсудим задачу до запуска. Что важно сохранить?':c.example?'Просмотрела настройки сборки. Сейчас каждое событие приходит отдельно.':'Собрала контекст. Сверяю задачу со связанными материалами.'
 return `<div class="log"><div class="bubble">${safe(c.prompt||w.tasks.find(t=>t.id===c.task)?.body||sample)}</div>
 <p>${lead}</p>${c.discuss?mainButton('begin','Запустить агента'):''}
 <details class="action-log" ${c.expanded?'open':''}><summary>${icon('arrow',14)}${name} · 3 действия${flex}${icon('check',14)}</summary>
 <p>Прочитала описание задачи<br>Проверила связанные страницы<br>Сопоставила последние изменения</p>
 ${c.example?'<pre>notify/settings.go\n<span>+ window = time.Minute</span></pre>':''}</details>
 ${c.answers[0]&&c.phase!=='question'?`<p class="receipt">${icon('check')} ${safe(c.answers[0])}</p>`:''}
 ${c.phase==='doc'?'<p>Подготовила два решения с примерами. После ответа смогу зафиксировать правила.</p>':''}
 ${c.phase==='work'&&!c.discuss?'<details class="action-log"><summary>'+icon('arrow',14)+'План · 1 из 3</summary><p>✓ Собрать контекст<br>○ Проверить поведение<br>○ Подвести итог</p></details>':''}
 ${c.phase==='later'?`<h3>Итог</h3><p>${c.example?'Решения собраны. Проверь текст перед сохранением в Wiki.':'Проверила состояния работы и ожидания. Причина остановки теперь видна в примере.'}</p>
 ${c.example?`<div class="decision-receipt">${brief(c)}</div>`+mainButton('saveResult',c.published?'Открыть в Wiki':'Подготовить страницу Wiki'):''}
 ${c.optional?`<p class="receipt">${safe(c.optional)}</p>`:c.postponed?btn('resumeOffer','Отложенный вопрос','bare'):`<section class="optional">${muted('Необязательно · работа завершена')}<p>${c.example?'Добавить пример для ночной сборки?':'Показать ещё и время остановки?'}</p>${btn('acceptOffer','Да, добавить','secondary')}${btn('defer','Позже','bare')}</section>`}`:''}
 ${c.task?linkRow('task:'+c.task,'plan','К задаче №'+c.task,'Backlog'):''}
 ${c.messages.map(m=>`<div class="bubble">${safe(m)}</div>`).join('')}
 ${c.messages.length?muted('Сообщение добавлено только в макете'):''}</div>`
}
function brief(c){
 return [0,1,2].map(i=>`<p>${questions[i][0]}<br><b>${safe(c.answers[i]||questions[i][2][0])}</b></p>`).join('')+(c.comment?'<p>'+safe(c.comment)+'</p>':'')
}
function composer(c){
 if(waiting(c)){
   const doc=c.phase==='doc'
   return `<div class="ws-pending">
    ${row(icon(doc?'doc':'question')+(doc?'Документ · 2 решения':'Нужен ответ'),btn('fold',c.fold?'Развернуть':'Свернуть','bare'))}
    ${c.fold?'':doc?`<div class="doc-call"><b>Как доставлять уведомления</b>${muted('Выбрано '+[1,2].filter(i=>c.answers[i]).length+' из 2')}
     ${mainButton('doc','Открыть документ')}</div>`:choices(c,0)+row(muted('Агент ждёт'),mainButton('answer','Ответить',!c.answers[0]))}</div>`
 }
 return `<div class="ws-write">${w.record==='say'?voice():`${textField('say',c.draft,'Сообщение агенту',1)}
 ${row(mini('attach','clip','Прикрепить материал')+mini('record:say','mic','Диктовка')+muted('Astra'),(c.phase==='work'?btn('stop','Остановить','bare'):c.phase==='stopped'?btn('stop','Продолжить','bare'):'')+mainButton('sendMsg',icon('up',17),!c.draft.trim()))}`}</div>`
}
function session(){
 const c=chat()
 return `<div class="ws-body" id="body">${logView(c)}</div><div class="compose-area">${composer(c)}</div>`
}
function input(id,label,value=''){
 return `<label>${label}<input id="${id}" value="${safe(value)}"></label>`
}
const savedField=(id,label,value,rows=3)=>`<label>${label}${textField(id,value,label,rows)}</label>`
function dialog(){
 const t=task(),p=article(),c=chat()
 switch(w.overlay){
 case 'quick':return ['Быстрый ввод',compose()]
 case 'dest':return ['Куда отправить',Object.entries(destinations).map(([k,label])=>linkRow('route:'+k,symbols[k],label,({agents:'Новая сессия',tasks:'Без запуска агента',wiki:'Сначала черновик',factory:'Сначала проверка'})[k])).join('')]
 case 'inbox':return ['Ждут вас',w.chats.filter(waiting).map(c=>linkRow('chat:'+c.id,c.phase==='doc'?'doc':'question',c.phase==='doc'?'Как доставлять уведомления':questions[0][0],c.title)).join('')+linkRow('boardCard','grid','Согласовать дизайн борды?','Factory · №59')]
 case 'limits':return ['Лимиты подписок','<p class="quota-note">Использовано всеми сессиями аккаунта</p>'+plans.map(planUsage).join('')+muted('Пример · обновлено в 14:26')]
 case 'usage':return ['Контекст и расход',`<h3>GPT-6.3 Astra</h3><p>Использовано 38% контекста</p><progress value="38" max="100"></progress><p>48 640 из 128 000 токенов</p>${row('Этот ход','$0,18','fact')}${row('Вся сессия','$1,24','fact')}${muted('Условная оценка для примера')}<h4>Подписка · все сессии аккаунта</h4>${planUsage(plans[0])}${linkRow('limits','clock','Все подписки','Лимиты аккаунтов и время сброса')}`]
 case 'keys':return ['Команды',linkRow('quick','plus','Быстрый ввод','⌥⌘N')+linkRow('voiceQuick','mic','Диктовка','⌥Пробел')+(fields.includes(w.area)?linkRow('toggleList','panel','Боковая панель','⌃⌘S'):'')+linkRow('open:home','spark','Старт')]
 case 'actions':return [labels[w.area],w.area==='wiki'?linkRow('versions','clock','История версий')+linkRow('editPage','doc','Изменить страницу'):w.area==='tasks'?linkRow('editTask','plan','Изменить задачу')+linkRow('toBoard','grid','На борду'):linkRow('usage','spark','Модель и расход')+linkRow('attach','clip','Прикрепить материал')+linkRow('open:home','plus','Начать другую задачу')]
 case 'editTask':return ['Задача №'+t.id,input('editTitle','Название',t.title)+savedField('editBody','Описание',t.body)+input('tag','Тег',t.tag)+input('progressNote','Заметка',t.note)+mainButton('applyTask','Сохранить')]
 case 'taskNote':return ['Заметка к задаче',savedField('progressNote','Результат или следующий шаг',t.note)+mainButton('applyTask','Сохранить')]
 case 'boardDraft':return ['Новая карточка',muted('Factory · Clubmate · Очередь')+savedField('boardText','Задача',w.boardText)+mainButton('applyBoard','Добавить в очередь')]
 case 'wikiEdit':{
   const d=w.edits[w.editKey]
   return [w.editKey==='new'?'Новая страница':w.editKey.startsWith('chat')?'Решения из сессии':'Изменить страницу',
     input('wikiTitle','Название',d.title)+input('folder','Папка',d.folder)+savedField('wikiText','Текст',d.body,8)+
     (d.chat?'<p>Источник · сессия Астры'+(d.task?' и задача №'+d.task:'')+'</p>':'')+mainButton('applyWiki','Сохранить в Wiki')]
 }
 case 'versions':return ['История страницы',p.versions.map((v,i)=>linkRow('version:'+i,'clock',(i===0?'Текущая · ':'')+v.date+' · '+v.author,v.body.slice(0,82))).join('')]
 case 'version':{
   const v=p.versions[w.version]
   return [v.date+' · '+v.author,`<div class="prose"><p>${safe(v.body)}</p></div>`+btn('versions','К истории','bare')+(w.version?mainButton('confirmRestore','Восстановить…'):'')]
 }
 case 'confirmRestore':return ['Восстановить эту версию?','<p>Появится новая версия. Текущий текст останется в истории.</p>'+mainButton('restore','Восстановить')]
 case 'attach':return ['Материалы проекта',linkRow('addRef:task','plan',t.title,'Backlog')+linkRow('addRef:wiki','doc',p.title,'Wiki')]
 }
}
function toolView(){
 const img=capture(w.area)
 const example=w.area==='term'?'$ git status\nOn branch main\n\n$ ▌':'  1   package notify\n  2\n  3   import "time"\n  4\n  5   const window = time.Minute'
 return `<div class="tool-image ${w.area}">${img?'<img alt="'+labels[w.area]+'" src="'+img.src+'">':'<div class="row titlebar"><i class="lights"></i>'+labels[w.area]+'</div><pre>'+example+'</pre>'}</div>`
}
function render(keep=false){
 const app=$('app')
 const y=keep?$('body')?.scrollTop:0
 const docY=$('docScroll')?.scrollTop??chat().docY??0
 const listY=$('results')?.scrollTop||0
 const snap=controls()
 if(original&&snap){
   const img=snap.cloneNode()
   img.onload=fit
   app.className='original'
   app.replaceChildren(img)
   fit()
   return
 }
 original=false
 if(activeArea()){
   draw(keep)
 }else{
   const hasList=fields.includes(w.area)
   const big=side&&(mode==='mac'||mode==='pad')&&hasList
   const over=hasList&&side&&mode==='small'
   app.className=[mode,'scale studio',light?'light':'',big?'has-side':''].join(' ')
   const statusBar=phone()?'<div class="status">14:26'+flex+'<i></i> Wi-Fi <em></em></div>':''
   const list=hasList&&phone()&&!w.detail
   const main=w.area==='home'?home():toolArea()?toolView():
    `<div class="shell">${over?btn('toggleList','','scrim','Скрыть список'):''}
    ${big||over?`<aside>${collection()}${mode==='pad'?bar():''}</aside>`:''}
    <div class="pane">${toolbar()}${list?`<div class="ws-body ws-list" id="body">${collection()}</div>`:
    w.area==='agents'?session():`<div class="ws-body" id="body">${w.area==='wiki'?wikiView():taskView()}</div>`}</div></div>`
   app.innerHTML=statusBar+main+dock()
   if(over)app.querySelector('.pane').inert=true
   fit()
   if($('body')){
     const el=$('body')
     el.scrollTop=keep?y||0:list?w.listY[w.area]||0:w.area==='agents'?el.scrollHeight:0
     if(list&&el.scrollTop>39)app.classList.add('titled','compact')
     let last=el.scrollTop
     el.onscroll=()=>{
       const pos=el.scrollTop
       if(pos<8||pos<last-4)app.classList.remove('compact')
       else if(pos>36&&pos>last)app.classList.add('compact')
       app.classList.toggle('titled',pos>39)
       last=pos
     }
   }
   if(keep&&$('results'))$('results').scrollTop=listY
   else if($('results')){
     const selected=$('results').querySelector('.here')
     if(selected){
       selected.closest('details').open=true
       const list=$('results')
       list.scrollTop=Math.max(0,selected.offsetTop-list.clientHeight+selected.offsetHeight)
     }
   }
 }
 if(w.overlay){
   const doc=w.overlay==='doc'
   const [label,body]=doc?['Документ',documentView()]:dialog()
   const veil=document.createElement('div')
   veil.className='veil studio ws-veil'
   veil.dataset.dismiss=''
   veil.innerHTML=`<section role="dialog" aria-modal="true" aria-label="${safe(label)}" class="${doc?'doc-panel':'sheet'}">${doc?'':row('<h3>'+safe(label)+'</h3>',mini('close','close','Закрыть'),'modal-title')}${body}</section>`
   for(const node of app.children)node.inert=true
   app.append(veil)
   if(doc)$('docScroll').scrollTop=docY
   if(!phone())(veil.querySelector('#capture')||veil.querySelector('button'))?.focus({preventScroll:true})
 }
 if(w.toast){
   const [text,act]=w.toast
   app.insertAdjacentHTML('beforeend',`<div class="ws-toast">${safe(text)}${btn(act,'Открыть','bare')}${mini('toastClose','close','Закрыть')}</div>`)
 }
}
function go(area,detail=true){
 w.overlay='';w.record='';w.quick=false;w.toast=null
 if(area!==w.area){w.search='';w.listY[area]=0}
 if(area!==w.area||phone()||mode==='small')side=mode==='mac'||mode==='pad'
 if(area==='editor'||area==='term')side=false
 w.area=area;w.detail=detail
 original=false
 if(area==='factory')page('board')
}
function editor(key,seed){
 w.editKey=key
 w.edits[key]??=seed
 w.overlay='wikiEdit'
}
function openObject(kind,id){
 if(kind==='boardOpen'){
   go('factory')
   locate(columns.find(c=>c.items.includes(id)),id)
   return
 }
 if(phone()&&!w.detail&&$('body'))w.listY[w.area]=$('body').scrollTop
 w[kind]=id
 go(({task:'tasks',article:'wiki',chat:'agents'})[kind])
}
function launch(t,discuss=false){
 const example=t.id===2604||t.example
 const c=makeChat(w.chats.length+1,t.title,discuss?'work':example?'question':'work',t.id,example)
 c.discuss=discuss
 c.prompt=t.body||t.title
 w.chats.unshift(c)
 if(!discuss)t.status='active'
 openObject('chat',c.id)
}
function invalid(...ids){
 const blank=ids.map($).find(el=>el&&!el.value.trim())
 if(blank){blank.placeholder='Заполни поле';blank.focus();return true}
 return false
}
function captureSend(){
 const d=destination(),text=w.draft.trim()
 if(!text)return
 const quick=w.quick
 if(d==='factory'){w.boardText=text;w.fromCapture=true;w.overlay='boardDraft';return}
 if(d==='wiki'){
   if(w.edits.new?.source!==text)delete w.edits.new
   editor('new',{title:text.split('\n')[0].slice(0,70),body:text,folder:'Заметки',capture:true,source:text})
   return
 }
 let kind,id
 if(d==='tasks'){
   const example=text===sample
   const t=makeTask(w.nextTask++,example?sampleName:text.split('\n')[0].slice(0,95),'todo',text,example?'Уведомления':'')
   t.example=example
   w.tasks.unshift(t)
   kind='task';id=t.id
 }else{
   const c=makeChat(w.chats.length+1,text.slice(0,65),'work',null)
   c.prompt=text;w.chats.unshift(c)
   kind='chat';id=c.id
 }
 w.draft='';w.dest='';w.quick=false;w.overlay=''
 if(quick)w.toast=[kind==='task'?'Задача №'+id+' в Backlog':'Чат создан',kind+':'+id]
 else openObject(kind,id)
}
function toggleSide(){
 if(phone())w.detail=!w.detail
 else side=!side
}
function handle(value){
 const [a,v,index]=value.split(':')
 // Inside Factory, leave board actions and its own dialogs to the board renderer.
 const global=['open','rotate','limits','before','after','reset','mode','theme','zoom','quick','voiceQuick','inbox','keys','toastClose','backlogSource']
 if(activeArea()&&!w.overlay&&!global.includes(a)&&value!==w.toast?.[1]){
   w.toast=null;document.querySelector('.ws-toast')?.remove();return false
 }
 const c=chat(),p=article(),t=task()
 if($('docScroll'))c.docY=$('docScroll').scrollTop
 let keep=true
 if(a!=='open'&&a!=='toastClose')w.toast=null
 switch(a){
 case 'open':
   if(touchMode()&&$('app').classList.contains('compact')&&v===w.area){$('app').classList.remove('compact');return true}
   go(v,!phone()||!fields.includes(v));keep=false;break
 case 'reset':
   w=initial();s=start();s.stack=[];original=false;natural=false;side=mode==='mac'||mode==='pad'
   columns[1].items.splice(0);titles.splice(boardSize);keep=false;break
 case 'rotate':
   wide=!wide;natural=false
   if(!activeArea()){controls();fit();return true}
   // A card or workflow changes structure when rotated. Keep an unsent board prompt.
   {
     const draft=$('draft')?.value
     render(true)
     if(draft!==undefined&&$('draft')){
       $('draft').value=draft
       $('draft').dispatchEvent(new Event('input',{bubbles:true}))
     }
   }
   return true
 case 'mode':mode=v;side=mode==='mac'||mode==='pad';natural=false;original=false
   if(!phone())w.detail=true
   if(touchMode()&&toolArea())go('home')
   keep=false;break
 case 'before':case 'after':original=a==='before';break
 case 'theme':light=!light;break
 case 'zoom':natural=!natural;fit();return true
 case 'toggleList':w.overlay='';toggleSide();break
 case 'showList':w.detail=false;keep=false;break
 case 'task':case 'chat':case 'article':case 'boardOpen':openObject(a,+v);keep=false;break
 case 'backlogSource':openObject('task',+v);keep=false;break
 case 'boardCard':go('factory');push('card',+v||59);keep=false;break
 case 'quick':
   if(w.area==='home'){w.overlay='';render();$('capture')?.focus();return true}
   // fall through to the shared capture sheet
 case 'voiceQuick':case 'createItem':
   if(w.area==='home'){w.overlay='';w.record='capture';break}
   w.record='';w.quick=true;w.overlay='quick'
   if(a==='voiceQuick')w.record='capture'
   if(a==='createItem')w.dest=w.area
   break
 case 'close':case 'dismiss':
   if(w.record){w.record='';break}
   if(w.overlay==='dest'&&w.quick)w.overlay='quick'
   else{w.overlay='';w.quick=false}
   break
 case 'toastClose':w.toast=null;break
 case 'sample':w.draft=[sample,'Почему тест проходит локально, но падает в CI?','В Wiki записать порядок проверки сборки перед выпуском.'][+v];w.dest='';break
 case 'recordHere':
   if(w.area==='agents'&&!waiting(c))w.record='say'
   else {w.overlay='quick';w.quick=true;w.record='capture'}
   break
 case 'record':w.record=v;break
 case 'cancelVoice':w.record='';break
 case 'acceptVoice':
   if(w.record==='capture')w.draft=[w.draft,sample].filter(Boolean).join(' ')
   else if(w.record.startsWith('own')){
     const i=+w.record.at(-1)
     const prev=questions[i][2].includes(c.answers[i])?'':c.answers[i]
     c.answers[i]=[prev,speech()].filter(Boolean).join(' ')
   }else c.draft=[c.draft,speech()].filter(Boolean).join(' ')
   w.record='';break
 case 'route':w.dest=v;w.overlay=w.quick?'quick':'';break
 case 'captureSend':captureSend();keep=w.toast!==null;break
 case 'begin':c.discuss=false;c.phase=c.example?'question':'work';w.tasks.find(t=>t.id===c.task).status='active';break
 case 'startTask':case 'discuss':launch(t,a==='discuss');keep=false;break
 case 'finishTask':case 'reopen':t.status=a==='reopen'?'todo':'done';break
 case 'applyTask':
   if(invalid('editTitle'))return true
   if($('editTitle'))Object.assign(t,{title:$('editTitle').value.trim(),body:$('editBody').value,tag:$('tag').value})
   t.note=$('progressNote').value;w.overlay='';break
 case 'toBoard':w.boardText=t.title;w.fromCapture=false;w.overlay='boardDraft';break
 case 'applyBoard':{
   if(invalid('boardText'))return true
   const id=titles.push($('boardText').value.trim())-1
   columns[1].items.unshift(id)
   if(w.fromCapture){w.draft='';w.dest=''}
   else{t.card=id;w.cardTasks[id]=t.id}
   go('factory');locate(columns[1],id);return true
 }
 case 'pick':w.record='';c.answers[v]=questions[v][2][index];break
 case 'fold':w.record='';c.fold=!c.fold;break
 case 'answer':w.record='';if(c.answers[0]){c.phase='doc';keep=false}break
 case 'sendDoc':{
   w.record=''
   const missing=[1,2].find(i=>!c.answers[i])
   if(missing){$('docScroll').scrollTop=$('decision'+missing).offsetTop;return true}
   c.phase='later';w.overlay='';keep=false;break
 }
 case 'defer':case 'resumeOffer':c.postponed=a==='defer';break
 case 'acceptOffer':{
   c.optional=c.example?'Пример для ночной сборки · одна сводка вместо двадцати отдельных событий.':'Время остановки · 14:26.'
   const draft=w.edits['chat'+c.id]
   if(draft)draft.body+='\n\n'+c.optional
   break
 }
 case 'stop':c.phase=c.phase==='stopped'?'work':'stopped';break
 case 'sendMsg':if(c.draft.trim()){c.messages.push(c.draft);c.draft='';keep=false}break
 case 'addRef':c.draft+=' '+(v==='task'?'№'+t.id+' '+t.title:'Wiki · '+p.title);w.overlay='';break
 case 'editPage':editor('p'+p.id,{title:p.title,folder:p.folder,body:p.versions[0].body});break
 case 'saveResult':
   if(c.published){openObject('article',c.published);keep=false;break}
   editor('chat'+c.id,{title:'Правила доставки уведомлений',folder:'Решения',chat:c.id,task:c.task,
     body:[0,1,2].map(i=>questions[i][0]+'\n'+(c.answers[i]||questions[i][2][0])).join('\n\n')+
     (c.comment?'\n\nКомментарий\n'+c.comment:'')+(c.optional?'\n\nНочная сборка\nОдна сводка вместо двадцати отдельных событий.':'')})
   break
 case 'applyWiki':{
   if(invalid('wikiTitle','wikiText'))return true
   const d=w.edits[w.editKey]
   const dest=w.editKey.startsWith('p')?p:makePage(w.articles.length+1,d.title,d.folder,d.body)
   if(dest===p)p.versions.unshift(version(d.body,'Вы','Только что'))
   else {dest.versions=[version(d.body,'Вы','Только что')];w.articles.unshift(dest)}
   dest.title=d.title;dest.folder=d.folder||'Заметки'
   if(d.chat){dest.task=d.task;dest.chat=d.chat;c.published=dest.id}
   if(d.capture){w.dest='';w.draft=''}
   delete w.edits[w.editKey];openObject('article',dest.id);keep=false;break
 }
 case 'version':w.version=+v;w.overlay='version';break
 case 'restore':p.versions.unshift(version(p.versions[w.version].body,'Вы','Восстановлено сейчас'));w.overlay='';break
 default:w.overlay=a
 }
 render(keep)
 return true
}
function key(e){
 if(original||e.isComposing)return true
 if(e.altKey&&e.code==='Space'&&!e.repeat){
   e.preventDefault()
   if(w.record)handle('acceptVoice')
   else if(e.target.id?.startsWith('own'))handle('record:'+e.target.id)
   else if(e.target.id==='say')handle('record:say')
   else if($('capture'))handle('record:capture')
   else if(!w.overlay)handle('voiceQuick')
   return true
 }
 if(e.altKey&&e.metaKey&&e.code==='KeyN'&&!w.overlay){
   e.preventDefault();handle('quick');return true
 }
 if(activeArea()&&!w.overlay)return false
 if(e.key==='Escape'){
   if(w.overlay||w.record)handle('close')
   else if(mode==='small'&&side)handle('toggleList')
 }else if(e.ctrlKey&&e.metaKey&&e.code==='KeyS'&&!w.overlay&&fields.includes(w.area)){
   e.preventDefault();handle('toggleList')
 }else if(e.key==='Enter'&&!e.shiftKey&&['say','capture'].includes(e.target.id)){
   e.preventDefault();handle(e.target.id==='say'?'sendMsg':'captureSend')
 }
 return true
}
document.addEventListener('input',e=>{
 const {id,value}=e.target
 const box=e.target.closest('.studio')
 if(!box)return
 if(id==='capture'){
   w.draft=value
   const next=document.createElement('template')
   next.innerHTML=compose()
   const capture=e.target.closest('.ws-capture')
   capture.querySelector('.row').replaceWith(next.content.querySelector('.row'))
   capture.nextElementSibling.replaceWith(next.content.querySelector('.ws-caption'))
 }else if(id==='searchBox'){
   w.search=value
   w.listY[w.area]=0
   $('results').innerHTML=rows()
 }else if(id==='say'){
   chat().draft=value
   box.querySelector('[data-act=sendMsg]').disabled=!value.trim()
 }else if(/^own[012]$/.test(id)){
   const i=+id.slice(-1), c=chat()
   c.answers[i]=value.trim()
   box.querySelectorAll(`[data-act^="pick:${i}:"]`).forEach(b=>b.setAttribute('aria-pressed','false'))
   if(i===0)box.querySelector('[data-act=answer]').disabled=!c.answers[0]
   else{
     const n=[1,2].filter(j=>c.answers[j]).length
     box.querySelector('.ws-docbar small').textContent='Черновик · '+n+' из 2'
     box.querySelector('.submit-row small').textContent=n===2?'Оба ответа готовы':'Сессия ждёт оба ответа'
     box.querySelector('[data-act=sendDoc]').textContent=n===2?'Отправить решения':'К вопросу ↓'
   }
 }else if(id==='comment')chat().comment=value
 else if(['wikiTitle','folder','wikiText'].includes(id))w.edits[w.editKey][({wikiTitle:'title',folder:'folder',wikiText:'body'})[id]]=value
})
document.addEventListener('toggle',e=>{
 if(e.target.matches('.log .action-log:first-of-type')&&e.target.isConnected)chat().expanded=e.target.open
},true)
Object.assign(shapes,{
 rotate:'M4 13V6a2 2 0 0 1 2-2h10m-3-3 3 3-3 3M20 11v7a2 2 0 0 1-2 2H8m3-3-3 3 3 3M9 10h6v4H9z',
 up:'M12 19V5m-6 6 6-6 6 6',
 tag:'M3 3h8l10 10-8 8L3 11zM8 8h.1',
 clip:'M9 13l7-7a3 3 0 0 1 4 4L10 20a5 5 0 0 1-7-7l10-10'
})
function cardInfo(id){
 const source=w.cardTasks[id]
 return '<p>Очередь · ожидает запуска</p>'+(source?link('backlogSource:'+source,'plan','К задаче №'+source):'')+link('locate:'+id,'grid','К колонке на доске')
}
return {dock,bar,controls,handle,key,cardInfo,boardSize,padSize,landscape,init(){
 mode=innerWidth<600?'phone':navigator.maxTouchPoints>1?'pad':innerWidth<990?'small':'mac'
 side=mode==='mac'||mode==='pad'
 s.stack=[]
 render()
}}
})()
window.studio.init()
