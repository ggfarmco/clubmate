// Clubmate snapshot. Drafts are local to the prototype.
const titles = ['','Запасная модель агента','Память агентов','Доступ агентов к секретам','Время по карточке','Страница команды','Расход на борде','Диктовка на Mac','Задачи бэклога','Настройки приложения','Разбор кода','Замеры работы сессии','Время и токены','Удалённая борда','Общий доступ к борде','Правила слияния','Разделение карточки на части','Очередь решений','Поиск по приложению','Единый ввод','Итог сессии','Пока тебя не было','Решения на телефоне','Уведомления и колонки','Память проекта','Время и уроки ретро','Вопрос на странице карточки','Возобновление работы борды','Размер карточки','Изменения через агента','Доска с pull request','Разные ветки на одной доске','Совет экспертов','Агент на нескольких досках','Схема большого процесса','Разбор возможностей','Ошибки при проверке','Уроки для агента','Текущее действие агента','Ответы на комментарии','Запросить документ','Продолжение длинной сессии','Мои сессии и сессии борды','Доступность агентов','Единые элементы интерфейса','Очередь слияния','Изменение агента','Обсуждение на ревью','Простои из-за лимитов','Навигация в Factory','Зависимости карточек','Язык системных текстов','Сворачивание групп','Загрузка старых сессий','История решений','Ссылки на карточки','Подключение других редакторов','Ревью по частям','Ежедневное ретро команды','Упростить интерфейс борды']
const roles=[
 ['Заказчик','Принимает результат и решает, запускать ли слияние.','Вы'],
 ['Аналитик','Уточняет задачу и сверяет итог с критериями приёмки.','Analyst'],
 ['Архитектор','Определяет границы изменения и способ реализации.','Arch-1'],
 ['Проверка архитектуры','Ищет риски в предложенной архитектуре.','Arch-2'],
 ['Дизайнер','Готовит макеты и варианты взаимодействия.','Designer'],
 ['Проверка удобства','Проверяет понятность сценария и действий.','Designer-2'],
 ['Проверка дизайна','Сверяет макет с другими экранами Clubmate.','Designer-3'],
 ['Разработка','Планирует правки и пишет код.','Dev-1','Dev-2','Dev-4'],
 ['Ревью кода','Проверяет план и код. Возвращает замечания разработчику.','Dev-3'],
 ['Структура кода','Проверяет границы модулей до и после реализации.','Keeper'],
 ['Тестирование','Проверяет изменения и описывает найденные проблемы.','QA','QA-2']
]
const stages=['','Разбор задачи','Архитектура','Проверка архитектуры','Макеты','Проверка удобства','Согласование дизайна','План разработки','Проверка плана','Структура проекта','Разработка','Ревью кода','Проверка структуры','Тестирование','Приёмка','Слияние','Готово','Ретро','Проверка архитектуры']
const roleFor=[null,1,2,3,4,5,6,7,8,9,7,8,9,10,1,0]
const gates={6:'Утверждаете вы. После согласования разработчик подготовит план.',9:'Ваш ответ нужен, если меняется карта модулей проекта.',15:'Решаете вы. Через 15 минут без ответа решение перейдёт к ИИ-агенту Opus.'}
const assigned={55:'QA',56:'Dev-1',59:'Designer-3'}
const atStep={55:13,56:10,59:6}
const actions={55:'Проверка после исправлений',56:'Не прошла 1 проверка из 19',59:'Согласовать дизайн борды?'}
const pages={board:'Борда',team:'Команда',flow:'Процесс',journal:'Журнал'}
const stepGroups=[[1,3,'Подготовка'],[4,6,'Дизайн'],[7,9,'План'],[10,12,'Реализация'],[13,15,'Проверка и выпуск']]
const kindNames={move:'Переходы',back:'Возвраты',verdict:'Решения',mark:'Отметки',post:'Сообщения',retro:'Ретро'}
const personNames=roles.flatMap(r=>r.slice(2))
const eventCards=[...new Set(events.map(e=>e[0]))]
const active=[59,56,55]
const done=titles.map((_,n)=>n).filter(n=>n&&n!==46&&!active.includes(n)).reverse()
const panel=(act,body,title)=>btn(act,body,'bare',title)
const columns=[
 {name:'Ждут вас',items:[59],tone:'ask'},
 {name:'Очередь',items:[],rail:true},
 {name:'В работе',items:[56,55]},
 {name:'Заблокировано',items:[],rail:true},
 {name:'Слияние',items:[],rail:true},
 {name:'Готово',items:done,rail:true,tone:'end'}
]
const start=()=>({page:'board',lane:0,left:0,kind:'',agent:'',day:'',card:0,step:6,stack:[{kind:'card',value:59}],drafts:{}})
let s=start(),mode='phone',side=false,light=false,original=false,natural=false
const phone=()=>mode==='phone'
const boardPage=()=>s.page==='board'
const current=()=>s.stack.at(-1)
const push=(kind,value)=>{s.stack.push({kind,value})}
const number=n=>'<span class="num">№'+n+'</span>'
const tint=n=>n===59?'amber':n===56?'coral':''
const pill=(v,c='')=>`<span class="pill ${c}">${v}</span>`
const dot=(c='')=>`<i class="dot ${c}"></i>`
const empty=text=>'<div class="zero">'+text+'</div>'
const head=(name,note,tools='')=>row('<div><h2>'+name+'</h2><p>'+note+'</p></div>',tools,'pagehead')
function sidebar(){
 if(window.macStudy)return window.macStudy.boards()
 const links=Object.entries({board:'Карточки',team:'Команда',flow:'Процесс',journal:'Журнал'})
 return `<aside>${row('<i class="lights"></i>'+panel('side',icon('panel'),'Скрыть список')+'<b>Factory</b>',panel('find',icon('search'),'Найти карточку'))}
   ${btn('card:59',icon('tray')+'Ждут вас'+flex+'<b class="amber">1</b>','navitem')}
   <div class="group">Борда · Clubmate</div>
   ${links.map(([k,t],i)=>btn('page:'+k,icon(['grid','people','plan','clock'][i])+t,'navitem '+((boardPage()?'board':s.page)===k?'current':''))).join('')}
   ${flex}<div class="group">Снимок · 24 декабря</div>${mode==='pad'?companionBar():''}</aside>`
}
function dock(){
 if(window.studio)return studio.dock()
 if(mode==='pad'&&side)return ''
 if(touchMode())return companionBar()
 return `<div class="dock"><b>clubmate</b>${icon('down',12)}${icon('folder')}${icon('spark')}<span>${icon('grid')}</span>${icon('code')}${icon('term')}${flex}${btn('card:59',icon('tray',14)+'Ждут вас · 1','bare amber')}${panel('keys','⌘/','Клавиши')}</div>`
}
function shellHeader(){
 if(phone())return phoneHeader()
 const toggle=side?'':panel('side',icon('panel',17),'Показать список')
 const title=window.macStudy?macStudy.boardTitle():'Clubmate'
 const tabsHTML=window.macStudy?.secondary()||side&&!window.macStudy?'':`<div class="inner-tabs">${tabs({board:'Карточки',team:'Команда',flow:'Процесс',journal:'Журнал'},boardPage()?'board':s.page,'page')}</div>`
 const lights=!side&&['mac','small'].includes(mode)?'<i class="lights"></i>':''
 return row(lights+toggle+(title?'<b class="board-title">'+title+'</b>':'')+tabsHTML,
   (window.macStudy?(side?'':panel('newBoardCard',icon('plus',17),'Новая карточка')):panel('find',icon('search',17),'Найти по названию или номеру'))+panel('about',icon('more',18),'О макете'),'titlebar')
}
function cardLink(n){
 return btn('card:'+n,number(n)+safe(titles[n])+flex+icon('arrow',14),'line')
}
function task(n){
 const main=n===59?actions[n]:titles[n]
 const sub=n===59?titles[n]:actions[n]||''
 return btn('card:'+n,`<b class="task-title">${safe(main)}</b><span class="meta">${number(n)}${sub?' · '+safe(sub):''}</span>
 ${assigned[n]?row(n===59?'Только вы':dot()+assigned[n],n===59?'Рассмотреть '+icon('arrow',13):'','owner '+(n===59?'amber':'')):''}`,'tile')
}
function board(){
 return `${phone()?'<h2 class="board-heading">Борда</h2>':''}<div id="tracks">${columns.map((c,i)=>{
   const folded=c.rail&&s.lane!==i
   const title=safe(c.name),count=c.items.length
   const rail=c.rail?btn('enter:'+i,`<span>${count}</span><b>${title}</b>`,'rail','Раскрыть · '+title+' · '+count):''
   const header=btn('enter:'+i,`<b>${title}</b><span>${count}</span>${flex}`,'track-head')
   return `<section class="track ${c.tone||''} ${folded?'folded':''} ${s.lane===i?'selected':''}">
     ${rail}<div class="full">${header}<div class="stack">${c.items.map(n=>task(n)).join('')||empty('Нет карточек')}</div></div></section>`
 }).join('')}</div>`
}
// Keep the selected lane visible without moving the document around the mockup.
function revealLane(){
 const el=$('tracks')
 if(!el)return
 const lane=el.children[s.lane]
 const left=lane.offsetLeft, right=left+lane.offsetWidth
 if(left<el.scrollLeft)el.scrollLeft=left
 else if(right>el.scrollLeft+el.clientWidth)el.scrollLeft=right-el.clientWidth
 s.left=el.scrollLeft
}
function enter(i){
 const el=$('tracks')
 s.lane=Math.max(0,Math.min(i,columns.length-1))
 for(const [index,lane] of [...el.children].entries()){
   lane.classList.toggle('folded',!!columns[index].rail&&index!==s.lane)
   lane.classList.toggle('selected',index===s.lane)
 }
 revealLane()
}
function picker(){
 return '<input id="filter" placeholder="Название колонки…" aria-label="Найти колонку"><div class="picker">'+columns.map((col,i)=>
   btn('jump:'+i,`<span class="num">${i+1}</span>${safe(col.name)}${flex}<small>${col.items.length}</small>`,'line')).join('')+'</div>'
}
function avatar(name){
 const short=name==='Вы'?'Я':name.replace('Designer','D').replace('Dev','D').replace('Arch','A').replace('QA-','Q').replace('-','').slice(0,2)
 return '<span class="avatar">'+safe(short)+'</span>'
}
const roleSteps=i=>roleFor.flatMap((r,n)=>i===r?[n]:[])
const workFor=name=>active.filter(n=>assigned[n]===name)
function team(){
 const order=[6,7,10,0,1,2,3,4,5,8,9]
 const body=order.map(i=>{
   const [label,,...members]=roles[i]
   const names=members.map(name=>btn('person:'+name,avatar(name)+name,'person')).join('')
   const tasks=members.flatMap(workFor).map(n=>btn('card:'+n,(n===59?icon('question',14):dot())+number(n)+' '+(n===59?'Ждёт решения':stages[atStep[n]])+icon('arrow',13),'job '+(n===59?'amber':''))).join('')
   return `<div class="role-row">${btn('role:'+i,label+icon('arrow',13),'role-name')}<div class="members">${names}</div><div class="jobs">${tasks||'<small>—</small>'}</div></div>`
 }).join('')
 return head('Команда','11 ролей · 13 агентов и вы',(window.macStudy?btn('configure:newRole',icon('spark')+'Добавить роль с агентом','bare'):'')+btn('members',icon('people')+'Участники','secondary'))+
   '<div class="role-row table-head"><span>Роль</span><span>Исполняют</span><span>Сейчас</span></div>'+body
}
// Snapshot: simultaneous cards, memory note count and reasoning effort.
const agentFacts={
 'Analyst':[2,43,"Средняя"],
 'Arch-1':[2,31,"Средняя"],
 'Arch-2':[2,17,"Высокая"],
 'Designer':[1,25,"Средняя"],
 'Designer-2':[1,19,"Высокая"],
 'Designer-3':[1,7,"Средняя"],
 'Dev-1':[2,56,"Средняя"],
 'Dev-2':[2,57,"Средняя"],
 'Dev-3':[2,39,"Высокая"],
 'Dev-4':[1,18,"Средняя"],
 'Keeper':[2,18,"Средняя"],
 'QA':[2,32,"Средняя"],
 'QA-2':[1,21,"Средняя"]
}
const stepLinks=i=>roleSteps(i).map(n=>link('step:'+n,'plan',n+' · '+stages[n])).join('')
const askChange=key=>window.macStudy?btn('configure:'+key,icon('spark')+'Настроить с агентом','secondary'):btn('draft:'+key,icon('thread')+(s.drafts[key]?'Черновик для агента':'Обсудить с агентом'),'secondary')
function roleInfo(i){
 const [,desc,...people]=roles[i]
 const cards=active.filter(n=>roleFor[atStep[n]]===i)
 const points=roleSteps(i).filter(n=>gates[n])
 const workers=people.map(name=>{
   const info=name==='Вы'?'Решения':workFor(name).length+' из '+agentFacts[name][0]
   return btn('person:'+name,avatar(name)+name+flex+`<small>${info}</small>`+icon('arrow',14),'line')
 }).join('')
 return `<div class="profile">
   <div><small>Роль на борде Clubmate</small><p>${desc}</p>
   <h4>Сейчас</h4>${cards.map(cardLink).join('')||'<p class="muted">У роли нет активных карточек.</p>'}
   <h4>Шаги процесса</h4>${stepLinks(i)}
   ${points.map(n=>`<div class="rule">${gates[n]}</div>`).join('')}</div>
   <div><h4>Исполнители · ${people.length}</h4>${workers}
   ${people.length>1?'<p class="muted">Новую карточку берёт один из свободных исполнителей.</p>':''}</div>
   </div><div class="context-actions">${askChange('role-'+i)}</div>`
}
function personInfo(name){
 const i=roles.findIndex(r=>r.slice(2).includes(name))
 const jobs=workFor(name)
 if(name==='Вы')return `<p>Сейчас вас ждёт одно решение.</p>${cardLink(59)}<h4>Ваша роль</h4>${link('role:0','people',roles[0][0])}
   <h4>Где нужен ваш ответ</h4>${Object.keys(gates).map(n=>link('step:'+n,'plan',stages[n])).join('')}`
 const [cap,notes,effort]=agentFacts[name]
 const model=name==='Designer-2'?'GPT-6.3 Astra':'Claude Opus'
 const related=events.some(e=>e[3]===name)
 return `<div class="profile">
   <div><small>Агент · Clubmate</small>
   <p class="workload">${dot()}${jobs.length?'В работе':'Свободен'}${flex}<small>${jobs.length} из ${cap}</small></p>
   ${jobs.map(cardLink).join('')||'<p class="muted">Нет активных карточек.</p>'}
   <h4>Роль и шаги</h4>${link('role:'+i,'people',roles[i][0])}${stepLinks(i)}
   ${related?link('by:'+name,'clock','Карточки в журнале'):''}</div>
   <div><h4>Модель</h4><b>${model}</b>
   ${row('Глубина рассуждения',effort,'fact')}
   ${row('Одновременно',cap===1?'1 карточка':'2 карточки','fact')}
   <details class="fold"><summary>${icon('arrow',14)}Инструкции</summary><div>${roles[i][1]} Это краткое описание роли.</div></details>
   <details class="fold"><summary>${icon('arrow',14)}Память${flex}<span>${notes}</span></summary><div>Заметки из разборов работы агента. В макете показано только их количество.</div></details>
   <details class="fold"><summary>${icon('arrow',14)}База знаний</summary><div>Для этого агента не указаны страницы вики.</div></details></div>
   </div><div class="context-actions">${askChange('agent-'+name)}</div>`
}
function draftDetails(key){
 const [type,id]=key.split('-')
 let title={board:'Колонки',flow:'Процесс'}[key]
 let context='',example=''
 if(type==='role'){
   const [label,,...people]=roles[id]
   title='Роль · '+label
   const held=active.filter(n=>roleFor[atStep[n]]===Number(id))
   context=people.join(', ')+'. '+(held.length?'При замене исполнителя текущий шаг по №'+held.join(', №')+' остаётся у того, кто его начал.':'Изменение коснётся новых карточек этой борды.')
   example='Кому ещё можно поручить эту роль?'
 }else if(type==='agent'){
   const name=key.slice(6)
   title='Агент · '+name
   context='Роль · '+roles.find(r=>r.slice(2).includes(name))[0]
   example='Какие инструкции стоит уточнить после последних возвратов?'
 }else if(type==='flow'){
   context='15 шагов до завершения · 13 путей возврата'
   example='На каких шагах карточки чаще всего возвращаются?'
 }else{
   context=columns.map(c=>c.name).join(' · ')
   example='Предложи отдельную колонку для тестирования.'
 }
 return {title,context,example}
}
function draftInfo(key){
 const {title,context,example}=draftDetails(key)
 return `<small>Clubmate</small><h3>${safe(title)}</h3><p>${safe(context)}</p>
   <label for="draft">Сообщение агенту</label>
   <textarea id="draft" rows="4" placeholder="${safe(example)}">${safe(s.drafts[key]||'')}</textarea>
   <small>Черновик останется в макете. Агент его не получит.</small>
   ${row(btn('close','Назад','ghost'),btn('saveDraft','Сохранить черновик','primary','',s.drafts[key]?'':'disabled'))}`
}
function flow(){
 const rows=stepGroups.map(([lo,hi,title])=>{
   const group=[]
   for(let n=lo;n<=hi;n++){
     const returns=routes.filter(([a,,cap])=>a===n&&cap).length
     const live=active.find(id=>atStep[id]===n)
     group.push(btn('step:'+n,`<span class="sn">${n}</span><span class="step-copy"><b>${stages[n]}</b><small>${roles[roleFor[n]][0]}</small></span>${flex}
       ${live?pill('№'+live,live===59?'amber':''):''}${gates[n]?pill(n===9?'По условию':n===15?'Вы / ИИ':'Вы','amber'):''}
       ${returns?'<span class="loops" title="Варианты возврата">↶ '+returns+'</span>':''}${icon('arrow',14)}`,'step-row'))
   }
   return group.length?'<div class="phase"><strong>'+title+'</strong>'+group.join('')+'</div>':''
 }).join('')
 return head('Процесс','15 шагов до завершения · 13 путей возврата',(window.macStudy?askChange('flow'):'')+btn('rules','Правила','secondary'))+
  '<div class="paths"><div>'+rows+'</div>'+
  (!narrowPane()?'<div class="inspector" id="inspector">'+stepInfo(s.step)+'</div>':'')+'</div>'
}
function stepInfo(n){
 const targets=routes.filter(([a])=>a===n)
 const links=back=>targets.filter(([,,limit])=>!!limit===back).map(([,to,cap])=>
   btn(to===16?'completed':'step:'+to,`<span>${to===16?'Завершить карточку':to+' · '+stages[to]}</span>${flex}${cap?'<small>до '+cap+' раз</small>':''}${icon('arrow',13)}`,'line')).join('')
 const returns=links(true)
 return `<small>Шаг ${n} из 15</small><h3>${stages[n]}</h3>
  ${gates[n]?'<div class="rule">'+gates[n]+'</div>':''}
  ${active.filter(id=>atStep[id]===n).map(cardLink).join('')}
  <h4>Ответственная роль</h4>${link('role:'+roleFor[n],'people',roles[roleFor[n]][0])}
  <h4>Дальше</h4>${links(false)}${returns?'<h4>Можно вернуть</h4>'+returns:''}`
}

function eventText([n,d,time,who,kind,a,b]){
 if(kind==='back')return 'Возврат · '+stages[a]+' → '+stages[b]
 if(kind==='move')return stages[a]+' → '+stages[b]
 if(kind==='mark'&&n===59&&time==='14:12')return 'Открыто обсуждение макета'
 if(kind==='mark'&&a===15&&[57,58].includes(n)&&who==='Analyst')return 'Изменения вошли в main'
 if(kind==='retro')return 'Ретро после завершения'
 return ({post:'Сообщение',verdict:'Решение',mark:'Отметка'})[kind]+' · '+stages[a]
}
const summaries={
 56:'С приёмки вернули в разработку. Не прошла 1 проверка из 19.',
 55:'Исправления снова передали на тестирование.',
 59:'Открыто обсуждение макета. Дизайн ждёт вашего решения.',
 58:'Изменения в main. Ретро завершено.',
 57:'Ревью по частям вошло в main. Ретро завершено.',
 31:'После двух отказов слияние завершилось.'
}
const hasFilters=()=>s.card||s.kind||s.day||s.agent
const matches=({card,kind,agent,day}=s)=>events.filter(([id,d,,by,k])=>(!card||id===card)&&(!kind||kind===k)&&(!agent||agent===by)&&(!day||day===d))
const when=e=>e[1]+' дек · '+e[2]
const eventTone=e=>e[4]==='back'?'coral':e[4]==='verdict'?'amber':''
function summaryList(data){
 const rows=new Map()
 for(const e of data){
   if(!rows.has(e[0]))rows.set(e[0],[])
   rows.get(e[0]).push(e)
 }
 return [...rows].map(([n,items])=>{
   const first=items[0]
   const summary=hasFilters()?eventText(first):summaries[n]
   const tone=hasFilters()?eventTone(first):tint(n)
   return btn('story:'+n,`<span class="summary-main"><span class="sum-title">${number(n)} <b>${titles[n]}</b></span>
     <span class="summary-desc ${tone}">${summary}</span></span>
     <span class="sum-meta"><span>${when(first)}</span><span>${items.length} ${icon('plan',13)}</span></span>${icon('arrow',15)}`,'summary-item')
 }).join('')
}
function history(n,all=false){
 const filtered=!all&&hasFilters()
 const data=(all?events:matches()).filter(e=>e[0]===n)
 const groups=[]
 for(const e of data){
   // Fold the messages leading up to a transition under that transition.
   if((all||!s.kind)&&e[4]==='post'&&groups.length&&groups.at(-1)[0][1]===e[1])groups.at(-1).push(e)
   else groups.push([e])
 }
 const path=groups.map(([e,...posts])=>{
   const stamp=`<time>${e[1]} дек<br>${e[2]}</time>`
   const who=`<small>${e[3]}</small>`
   const main=`<span class="${eventTone(e)}">${eventText(e)}</span>`
   const more=posts.length?`<details class="post-group"><summary aria-label="Сообщения · ${posts.length}">${who}${icon('thread',13)}${posts.length}${icon('down',12)}</summary>
     ${posts.map(p=>`<div>${p[2]} · ${p[3]} · ${stages[p[5]]}</div>`).join('')}</details>`:''
   return `<div class="milestone">${stamp}<div>${main}${more||who}</div></div>`
 })
 return `<p class="${filtered?'':tint(n)}">${filtered?eventText(data[0]):summaries[n]}</p>
   ${all?'':link('card:'+n,'grid','Открыть карточку')}
   <h4>${filtered?'По фильтру · '+data.length+' из '+events.filter(e=>e[0]===n).length:'Путь карточки · '+data.length}</h4>
   ${path.slice(0,5).join('')}${path.length>5?'<details class="earlier"><summary>Предыдущие события</summary>'+path.slice(5).join('')+'</details>':''}`
}
function spend(){
 const parts=[['Планирование',21,'1 095,30'],['Код',41,'2 127,90'],['Проверки и слияние',35,'1 788,30'],['Ретро',3,'172,90']]
 return `<div class="spend"><small>Отдельный снимок из материалов №59 · 30 дней</small><h2>Не менее $5 275,10</h2><p>52 завершённые карточки. Это оценка по ценам API.</p>
   <h4>Структура расхода · 51 карточка с разбивкой</h4>
   ${parts.map(([k,p,v])=>`<div class="spending"><span>${k}</span><div><i style="width:${p}%"></i></div><b>${p}%</b><span>$${v}</span></div>`).join('')}
   <p>Разбивка на $5 184,40. В общий итог также входит часть расходов №10.</p></div>`
}
const criteria=()=>[
 ['kind','Событие',Object.entries(kindNames)],
 ['agent','Участник',[...new Set(events.map(e=>e[3]))].sort().map(t=>[t,t])],
 ['day','Дата',[24,23,22].map(d=>[d,d+' декабря'])],
 ['card','Карточка',eventCards.map(n=>[n,'№'+n+' · '+titles[n]])]
]
function journal(){
 const data=matches()
 const tools=btn('filters',icon('plan')+'Фильтр','secondary')
 const tags=criteria().filter(([key])=>s[key]).map(([key,,options])=>{
   const value=options.find(([v])=>v===s[key])[1]
   return btn('clear:'+key,(key==='card'?'№'+s[key]:value)+icon('close',13),'pill')
 })
 const summary=tags.length?data.length+' из '+events.length+' событий':'22–24 декабря · '+events.length+' событий по 6 карточкам'
 return head('Журнал',summary,tools)+
   (tags.length?'<div class="filterline">'+tags.join('')+btn('clear:all','Сбросить','bare')+'</div>':'')+
   (data.length?summaryList(data):empty('Совпадений нет. Измените фильтр.'))+
   link('spend','plan','Расходы за 30 дней')
}
function filters(){
 return criteria().map(([key,title,options])=>{
   const selected=options.find(([v])=>v===s[key])
   const choices=options.map(([v,label])=>{
     const count=matches({...s,[key]:v}).length
     const mark=s[key]===v?icon('check',14):''
     return btn('filter-'+key+':'+v,label+flex+mark+'<small>'+count+'</small>','criterion','',!count&&!mark?'disabled':'')
   }).join('')
   const symbol={kind:'plan',agent:'people',card:'grid',day:'clock'}[key]
   return `<details name="criteria" class="condition"><summary>${icon(symbol)}${title}${flex}<small>${selected?selected[1]:''}</small>${icon('down',14)}</summary>
     <div class="options">${choices}</div></details>`
 }).join('')+(hasFilters()?btn('clear:all','Сбросить фильтры','ghost'):'')
}
function cardInfo(n){
 if(window.studio&&n>=studio.boardSize)return studio.cardInfo(n)
 const slot=columns.find(c=>c.items.includes(n))
 return `<p>${slot?safe(slot.name):'Архив'}</p><p class="muted">В выборке нет подробной истории этой карточки.</p>
   ${slot?link('locate:'+n,'grid','К колонке на доске'):''}`
}
function sheetBody(k,v){
 switch(k){
 case 'cardMenu':return cardMenu(v)
 case 'voice':return voicePreview()
 case 'columns':return ['Перейти к колонке',picker()]
 case 'draft':return ['Обсудить с агентом',draftInfo(v)]
 case 'spend':return ['Расходы',spend()]
 case 'find':return ['Найти карточку','<input id="filter" placeholder="Название или номер…" aria-label="Поиск"><div class="picker">'+
   (window.macStudy?columns.flatMap(c=>c.items).sort((a,b)=>a-b).map(cardLink):titles.slice(1).map((_,i)=>cardLink(i+1))).reverse().join('')+'</div>']
 case 'members':return ['Участники',personNames.map(name=>link('person:'+name,'people',name)).join('')]
 case 'role':return [roles[v][0],roleInfo(v)]
 case 'person':return [v,personInfo(v)]
 case 'step':return ['Процесс',stepInfo(v)]
 case 'paper':return [v==='design'?designPaperTitle():'Экраны Factory как есть',paperInfo(v)]
 case 'enlarge':return [capture(v).alt,'<div class="full-image">'+preview(v)+'</div>']
 case 'path':return ['История · №'+v,history(v,true)]
 case 'root':return [v,'<p>В этом макете показан раздел Factory. Другие вкладки нужны для оценки места на экране.</p>'+btn('close','Вернуться','secondary')]
 case 'card':return ['№'+v+' · '+titles[v],cardInfo(v)]
 case 'story':return ['№'+v+' · '+titles[v],history(v)]
 case 'filters':return ['Фильтры журнала',filters()]
 case 'completed':return ['Готово','<p>Конечная точка процесса. Завершённые карточки остаются в истории.</p>'+link('done','done','К завершённым карточкам')]
 case 'rules':return ['Правила переходов',askChange('flow')+'<p>На доске есть обычный путь, сокращённые переходы и возвраты. Выберите шаг, чтобы увидеть его варианты.</p>'+
   Object.entries(gates).map(([n,t])=>link('step:'+n,'flag',stages[n])+'<p>'+t+'</p>').join('')]
 case 'keys':return ['Клавиши','<p>← →　Прокрутить доску<br>⌃⌘S　Список досок<br>Esc　Вернуться</p>']
 default:return ['Clubmate',(phone()?link('find','search','Найти карточку'):'')+link('columns','grid','Перейти к колонке')+link('spend','plan','Расходы за 30 дней')+(phone()?'':link('keys','term','Клавиши'))+askChange(boardPage()?'board':'flow')]
 }
}
function sheet(){
 const [title,body]=sheetBody(current().kind,current().value)
 return `<div class="veil ${current().kind==='filters'?'filter-pop':''}" data-dismiss><section class="sheet ${['role','person','spend','paper'].includes(current().kind)?'wide-sheet':current().kind==='enlarge'?'zoom-sheet':''}" role="dialog" aria-modal="true" aria-label="${safe(title)}">
  <div class="row modal-title">${s.stack.length>1?panel('close',icon('back'),'Назад'):''}<h3>${safe(title)}</h3>${flex}${panel('dismiss',icon('close'),'Закрыть')}</div>
  ${body}</section></div>`
}
const copy={
 board:['Одна доска','Нажми «Готово», затем «В работе». Узкая колонка раскроется и снова свернётся. На небольшом экране доску можно листать по горизонтали.','К команде','team'],
 team:['Роль и агент','Открой роль «Разработка», затем Dev-1. Посмотри, кто занят, кто может взять ещё одну карточку. В «Обсудить с агентом» у роли видно, что будет при замене исполнителя.','К процессу','flow'],
 flow:['Развилки у выбранного шага','Открой «Приёмку». Проследи возврат к разработчику или перейди к решению о слиянии.','К журналу','journal'],
 journal:['Одна строка на карточку','Открой №56. Сообщения собраны под переходами. Через «Фильтр» можно найти возвраты или решения и уточнить поиск по участнику.','К доске','board']
}
function ref(){
 if(current()?.kind==='card'&&briefs[current().value])return touchMode()?null:capture(mode==='small'?'card-small':'card')
 if(mode==='pad'||phone()&&!boardPage())return null
 const key=current()?.kind==='person'&&current().value!=='Вы'&&!phone()?'agent':boardPage()?(phone()?'phone':mode==='small'?'small':'board'):s.page
 return $('references').content.querySelector('[data-ref="'+key+'"]')
}
function controls(){
 if(window.studio)return studio.controls()
 const [title,text,next,dest]=phone()&&cardFrame()?['Шапка карточки','Раскрой решения и прокрути карточку. Номер и статус останутся на месте. Когда крупное название уйдёт за верхний край, оно появится рядом с номером.','К журналу','journal']:cardFrame()?.value===59?['Внутри карточки','Открой документы №59 и сравни исходные макеты. Раскрой решения команды или историю. На телефоне и планшете прокрути длинную карточку вниз.','К доске','board']:copy[s.page]
 $('views').innerHTML=btn('card:59','Карточка №59','','',`aria-pressed="${cardFrame()?.value===59}"`)+tabs(pages,cardFrame()?'':s.page,'page')
 $('devices').innerHTML=tabs(devices,mode,'mode')
 $('phone-examples').hidden=!phone()||!$('phone-examples').childElementCount
 $('theme').innerHTML=icon(light?'moon':'sun',18)
 $('theme').disabled=original
 $('compare').hidden=!ref()
 document.querySelectorAll('[data-original]').forEach(b=>b.setAttribute('aria-pressed',(b.dataset.original==='yes')===original))
 $('why').textContent=original?ref().alt:title
 $('hint').textContent=original?'Снимок приложения с другими примерами данных. Вернись к предложению для интерактивного просмотра.':text
 $('try').innerHTML=original?btn('after','К макету'):btn('page:'+dest,next+icon('arrow',14))
}
function fit(){
 if(window.macStudy)return window.macStudy.fit()
 const [w,h]=({mac:[1120,700],small:[800,668],phone:[375,812],pad:window.studio?.padSize()||[810,930]})[mode]
 const avail=$('stage').clientWidth
 const extra=phone()&&avail>760&&!natural
 $('stage').classList.toggle('beside',extra)
 const f=natural?1:Math.min(1,(avail-(extra?364:0))/w)
 const img=original?$('app').querySelector('img'):null
 const actual=img?.naturalWidth?w*img.naturalHeight/img.naturalWidth:h
 $('app').style.cssText=`width:${w}px;height:${actual}px;transform:scale(${f})`
 $('frame').style.cssText=`width:${w*f}px;height:${actual*f}px`
 $('zoom').textContent=natural?'Вписать':'1:1'
}
function draw(keep=false){
 const app=$('app')
 const frame=cardFrame()
 const modal=current()&&frame!==current()
 const prev=$('reading')
 if(prev&&prev.ownerFrame){
   prev.ownerFrame.y=prev.scrollTop
   prev.ownerFrame.open=[...prev.querySelectorAll('details[open]')].map(e=>e.className)
   prev.ownerFrame.compact=app.classList.contains('compact')
 }
 // The card replaces its source pane. Keep the reader's place when they go back.
 if(!keep)s.returnTo=null
 if(keep&&!$('reading')&&($('scroll')||$('tracks'))){
   s.returnTo={page:s.page,y:$('scroll')?.scrollTop,lanes:[...app.querySelectorAll('.stack')].map(e=>e.scrollTop)}
 }
 const pos=s.returnTo?.page===s.page?s.returnTo:null
 original=original&&!!ref()
 controls()
 app.className=[mode,'scale',light?'light':'',side?'has-side':'',original?'original':''].join(' ')
 if(original){
   const img=ref().cloneNode()
   img.onload=fit
   app.replaceChildren(img)
   fit()
   return
 }
 const drawer=side&&mode!=='mac'&&mode!=='pad'
 const status=phone()?'<div class="status">14:26'+flex+'<i></i><svg width="16" height="13" viewBox="0 0 16 13" aria-hidden="true"><path fill="none" stroke="currentColor" stroke-width="2.1" d="M1 4q7-6 14 0M3.5 7q4.5-4 9 0M6 10q2-2 4 0"/></svg><em></em></div>':''
 const body=frame?readingView(frame.value):boardPage()?board():'<div id="scroll" class="page-'+s.page+'">'+({team,flow,journal})[s.page]()+'</div>'
 app.innerHTML=status+`<div class="shell">${drawer?btn('side','','scrim','Закрыть список'):''}${side?sidebar():''}
   <div class="pane">${frame?'':shellHeader()}${body}</div></div>${dock()}${modal?sheet():''}`
 fit()
 if($('scroll'))$('scroll').scrollTop=pos?.y||0
 if(frame){
   const el=$('reading')
   el.ownerFrame=frame
   el.querySelectorAll('details').forEach(item=>item.open=!!frame.open?.includes(item.className))
   el.scrollTop=frame.y||0
   if(touchMode()&&frame.compact&&el.scrollTop>6)app.classList.add('compact')
 }
 if(drawer)app.querySelector('.pane').inert=true
 if($('tracks')){
   const tracks=$('tracks')
   tracks.scrollLeft=s.left
   tracks.onscroll=()=>{if(tracks.isConnected)s.left=tracks.scrollLeft}
   tracks.ontransitionend=e=>{if(e.propertyName==='flex-basis')revealLane()}
   app.querySelectorAll('.stack').forEach((el,i)=>el.scrollTop=pos?.lanes[i]||0)
 }
 followReading()
 if(s.page==='flow'&&!narrowPane())app.querySelector('[data-act="step:'+s.step+'"].step-row')?.classList.add('selected')
 if(modal){
   app.querySelector('.shell').inert=true
   app.querySelector('.glass-bar,.dock')?.setAttribute('inert','')
   const first=app.querySelector('.sheet input,.sheet textarea')||app.querySelector('.sheet')
   first.tabIndex=first.matches('.sheet')?-1:0
   first?.focus({preventScroll:true})
 }
}
function page(next){
 s.page=next
 s.stack=[]
 original=false
 if(mode!=='mac'&&mode!=='pad')side=false
}
function resetFilters(){
 Object.assign(s,{agent:'',kind:'',day:'',card:0})
}
function locate(col,card){
 if(!col)return
 page('board')
 s.lane=columns.indexOf(col)
 draw()
 revealLane()
 const lane=$('tracks').children[s.lane]
 if(card){
   const focus=lane.querySelector('[data-act="card:'+card+'"]')
   focus.classList.add('found')
   focus.parentElement.scrollTop=focus.offsetTop
 }
}
function act(value){
 if(window.studio?.handle(value))return
 const [a,raw]=value.split(':')
 const v=/^\d+$/.test(raw)?Number(raw):raw
 const keep=['close','dismiss','saveDraft','side','step','theme'].includes(a)
 switch(a){
 case 'pickBoard':macStudy.chooseBoard(v);page('board');break
 case 'page':page(v);break
 case 'mode':mode=v;side=mode==='mac'||mode==='pad';natural=false;break
 case 'side':side=!side;break
 case 'reset':s=start();side=mode==='mac'||mode==='pad';original=false;natural=false;break
 case 'theme':light=!light;break
 case 'zoom':natural=!natural;fit();return
 case 'before':original=true;break
 case 'after':original=false;break
 case 'close':s.stack.pop();break
 case 'dismiss':{
   const frame=cardFrame()
   s.stack=frame?s.stack.slice(0,s.stack.indexOf(frame)+1):[]
   break
 }
 case 'root':
   if($('app').classList.contains('compact')&&!(mode==='pad'&&side)){$('app').classList.remove('compact');return}
   if(v==='Factory')page('board')
   else push(a,v)
   break
 case 'card':
   if(current()?.kind==='card'&&current().value===v)return
   if(briefs[v]&&mode!=='mac'&&mode!=='pad')side=false
   push(a,v)
   break
 case 'enter':return enter(v)
 case 'jump':return locate(columns[v])
 case 'locate':return locate(columns.find(c=>c.items.includes(v)),v)
 case 'done':return locate(columns.find(c=>c.tone==='end'))
 case 'saveDraft':
   s.drafts[current().value]=$('draft').value.trim()
   s.stack.pop()
   break
 case 'step':
   if(s.page==='flow'&&!narrowPane()&&!current()){
     s.step=v
   }
   else push(a,v)
   break
 case 'by':
   resetFilters()
   s.agent=v
   page('journal')
   break
 case 'clear':
   if(v==='all')resetFilters()
   else s[v]=v==='card'||v==='day'?0:''
   s.stack=[]
   break
 case 'filter-kind':case 'filter-agent':case 'filter-card':case 'filter-day':{
   const key=a.slice(7)
   s[key]=s[key]===v?'':v
   s.stack=[]
   break
 }
 default:push(a,v)
 }
 draw(keep||!!current())
 if(a==='step'&&!current()){
   const el=document.querySelector('.step-row.selected')
   const area=$('scroll')
   if(el&&area){
     const y=el.getBoundingClientRect().top-area.getBoundingClientRect().top
     const scale=area.getBoundingClientRect().height/area.offsetHeight
     if(y<0||y/scale+el.offsetHeight>area.clientHeight)area.scrollTop+=y/scale-area.clientHeight/3
     $('inspector').scrollTop=0
   }
 }
}
document.addEventListener('click',e=>{
 const b=e.target.closest('button')
 if(e.target.hasAttribute('data-dismiss'))return act('dismiss')
 if(!b){
   const lane=e.target.closest('.track')
   if(lane)enter([...$('tracks').children].indexOf(lane))
   return
 }
 const column=b.closest('.track')
 if(column&&b.classList.contains('tile'))s.lane=[...$('tracks').children].indexOf(column)
 if(b.dataset.original)return act(b.dataset.original==='yes'?'before':'after')
 if(b.dataset.act||b.id)act(b.dataset.act||b.id)
})
document.addEventListener('input',e=>{
 if(e.target.id==='draft')document.querySelector('[data-act=saveDraft]').disabled=!e.target.value.trim()
 if(e.target.id!=='filter')return
 const q=e.target.value.trim().toLowerCase()
 const box=document.querySelector('.picker')
 for(const el of box.children)el.hidden=!el.textContent.toLowerCase().includes(q)
 if(box.querySelector(':scope > :not([hidden])'))$('no-match')?.remove()
 else if(!$('no-match'))box.insertAdjacentHTML('afterend','<small id="no-match">Совпадений нет</small>')
})
document.addEventListener('keydown',e=>{
 if(window.macStudy&&$('app').hidden)return
 if(window.studio?.key(e))return
 if(original||e.isComposing)return
 if(e.key==='Escape'){
   if(current())act('close')
   else if(side&&mode!=='mac')act('side')
   return
 }
 if(current()||e.target.matches('input,select,textarea'))return
 if(e.ctrlKey&&e.metaKey&&e.code==='KeyS'){e.preventDefault();act('side')}
 if(boardPage()&&['ArrowLeft','ArrowRight'].includes(e.key)){
   e.preventDefault()
   enter(s.lane+(e.key==='ArrowRight'?1:-1))
 }
})
if(!window.macStudy){
 window.addEventListener('resize',fit)
 draw()
}
