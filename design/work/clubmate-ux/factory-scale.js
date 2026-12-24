// A snapshot of Clubmate and an independent wide-board exercise. All edits are in memory.
const titles = ['','Запасная модель агента','Память агентов','Доступ агентов к секретам','Время по карточке','Страница команды','Расход на борде','Диктовка на Mac','Задачи бэклога','Настройки приложения','Разбор кода','Замеры работы сессии','Время и токены','Удалённая борда','Общий доступ к борде','Правила слияния','Разделение карточки на части','Очередь решений','Поиск по приложению','Единый ввод','Итог сессии','Пока тебя не было','Решения на телефоне','Уведомления и колонки','Память проекта','Время и уроки ретро','Вопрос на странице карточки','Возобновление работы борды','Размер карточки','Изменения через агента','Доска с pull request','Разные ветки на одной доске','Совет экспертов','Агент на нескольких досках','Схема большого процесса','Разбор возможностей','Ошибки при проверке','Уроки для агента','Текущее действие агента','Ответы на комментарии','Запросить документ','Продолжение длинной сессии','Мои сессии и сессии борды','Доступность агентов','Единые элементы интерфейса','Очередь слияния','Изменение агента','Обсуждение на ревью','Простои из-за лимитов','Навигация в Factory','Зависимости карточек','Язык системных текстов','Сворачивание групп','Загрузка старых сессий','История решений','Ссылки на карточки','Подключение других редакторов','Ревью по частям','Ежедневное ретро команды','Упростить интерфейс борды']
const roles=[
 ['Заказчик','Принимает результат и решает, запускать ли слияние.','Вы'],
 ['Аналитик','Уточняет задачу и сверяет итог с критериями приёмки.','Analyst'],
 ['Архитектор','Определяет границы изменения и способ реализации.','Arch-1'],
 ['Проверка архитектуры','Ищет риски в предложенной архитектуре.','Arch-2'],
 ['Дизайнер','Готовит макеты и варианты взаимодействия.','Designer'],
 ['Проверка удобства','Проверяет понятность сценария и действий.','Designer-2'],
 ['Проверка дизайна','Сверяет макет с другими экранами Clubmate.','Designer-3'],
 ['Разработка','Планирует правки и пишет код. На роль назначены три агента.','Dev-1','Dev-2','Dev-4'],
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
const pages={board:'Борда',wide:'Много колонок',team:'Команда',flow:'Процесс',journal:'Журнал'}
const stepGroups=[[1,3,'Подготовка'],[4,6,'Дизайн'],[7,9,'План'],[10,12,'Реализация'],[13,15,'Проверка и выпуск']]
const kindNames={move:'Переходы',back:'Возвраты',verdict:'Решения',mark:'Отметки',post:'Сообщения',retro:'Ретро'}
const personNames=roles.flatMap(r=>r.slice(2))
const eventCards=[...new Set(events.map(e=>e[0]))]
const active=[59,56,55]
const done=titles.map((_,n)=>n).filter(n=>n&&n!==46&&!active.includes(n)).reverse()
const panel=(act,body,title)=>btn(act,body,'bare',title)
const cols=(name,items=[],tone='')=>({name,items,tone})
function columns(wide){
  if(!wide)return [cols('Ждут вас',[59],'ask'),cols('Очередь'),cols('В работе',[56,55]),cols('Заблокировано',[],'stop'),cols('Слияние'),cols('Готово',done,'end')]
  const list=[cols('Ждут вас',[59],'ask'),cols('Входящие',[54,53,52,51]),cols('Разбор задачи',[50,49,48]),cols('Архитектура',[47,45]),cols('Дизайн',[44,43]),cols('Проверка удобства и согласование дизайна',[42]),cols('Планирование'),cols('Разработка',[56,41,40]),cols('Ревью кода',[39,38]),cols('Тестирование',[55,37,36]),cols('Заблокировано',[35],'stop')]
  const seen=new Set(list.flatMap(c=>c.items))
  return [...list,cols('Готово',done.filter(n=>!seen.has(n)),'end')]
}
const start=()=>({page:'journal',wide:false,sets:[columns(false),columns(true)],left:[0,0],skip:[true,false],tab:'summary',kind:'',agent:'',day:'',card:0,team:'all',step:6,flowFilter:'',stack:[],limit:40})
let s=start(),mode=innerWidth<600?'phone':innerWidth<990?'small':'mac',side=mode==='mac',light=false,original=false,natural=false
const phone=()=>mode==='phone'
const boardPage=()=>s.page==='board'||s.page==='wide'
const list=()=>s.sets[+s.wide]
const visible=()=>list().filter(c=>!s.skip[+s.wide]||c.items.length)
const current=()=>s.stack.at(-1)
const push=(kind,value)=>{s.stack.push({kind,value})}
const number=n=>'<span class="num">№'+n+'</span>'
const tint=n=>n===59?'amber':n===56?'coral':''
const pill=(v,c='')=>`<span class="pill ${c}">${v}</span>`
const dot=(c='')=>`<i class="dot ${c}"></i>`
const filterBtn=(a,t,on)=>btn(a,t,'filter','',`aria-pressed="${on}"`)
const empty=text=>'<div class="zero">'+text+'</div>'
const head=(name,note,tools='')=>row('<div><h2>'+name+'</h2><p>'+note+'</p></div>',tools,'pagehead')
function sidebar(){
 const links=Object.entries({board:'Карточки',team:'Команда',flow:'Процесс',journal:'Журнал'})
 return `<aside>${row('<i class="lights"></i>'+panel('side',icon('panel'),'Скрыть список')+'<b>Factory</b>',panel('find',icon('search'),'Найти карточку'))}
   ${btn('card:59',icon('tray')+'Ждут вас'+flex+'<b class="amber">1</b>','navitem')}
   <div class="group">Борда · Clubmate</div>
   ${links.map(([k,t],i)=>btn('page:'+k,icon(['grid','people','plan','clock'][i])+t,'navitem '+((boardPage()?'board':s.page)===k?'current':''))).join('')}
   ${flex}<div class="group">Снимок · 24 декабря</div></aside>`
}
function dock(){
 if(mode==='pad')return ''
 if(phone())return '<div class="tabs">'+Object.entries({board:'Борда',team:'Команда',flow:'Процесс',journal:'Журнал'}).map(([v,t],i)=>filterBtn('page:'+v,icon(['grid','people','plan','clock'][i],19)+t,(boardPage()?'board':s.page)===v)).join('')+'</div>'
 return `<div class="dock"><b>clubmate</b>${icon('down',12)}${icon('folder')}${icon('spark')}<span>${icon('grid')}</span>${icon('code')}${icon('term')}${flex}${btn('card:59',icon('tray',14)+'Ждут вас · 1','bare amber')}${panel('keys','⌘/','Клавиши')}</div>`
}
function shellHeader(){
 const toggle=side?'':panel('side',icon('panel',17),'Показать список')
 const title=phone()?(boardPage()?'Борда':pages[s.page]):'Clubmate'
 const tabsHTML=side||phone()?'':`<div class="inner-tabs">${tabs({board:'Карточки',team:'Команда',flow:'Процесс',journal:'Журнал'},boardPage()?'board':s.page,'page')}</div>`
 const lights=!side&&['mac','small'].includes(mode)?'<i class="lights"></i>':''
 return row(lights+toggle+'<b class="board-title">'+title+'</b>'+tabsHTML,
   (phone()?btn('card:59',icon('tray')+'1','bare amber'):'')+panel('find',icon('search',17),'Найти по названию или номеру')+panel('about',icon('more',18),'О макете'),'titlebar')
}
function cardLink(n){
 return btn('card:'+n,number(n)+safe(titles[n])+flex+icon('arrow',14),'line')
}
function task(n,c){
 const main=n===59?actions[n]:titles[n]
 const sub=n===59?titles[n]:actions[n]||(c.tone==='stop'?'Ждёт другую карточку':'')
 return btn('card:'+n,`<b class="task-title">${safe(main)}</b><span class="meta">${number(n)}${sub?' · '+safe(sub):''}</span>
 ${assigned[n]?row(n===59?'Только вы':dot()+assigned[n],n===59?'Рассмотреть '+icon('arrow',13):'','owner '+(n===59?'amber':'')):''}`,'tile')
}
function board(){
 const lanes=visible(),wide=+s.wide
 const bar=btn('columns',icon('grid')+'Колонки · '+list().length+icon('down',12),'secondary')+
   filterBtn('skip',s.skip[wide]?'Только с карточками':'Все колонки',s.skip[wide])
 return `<div class="b-tools">${bar}${flex}
   <small id="range"></small>${panel('prev',icon('back'),'Предыдущая колонка')}${panel('next',icon('arrow'),'Следующая колонка')}</div>
  <div id="tracks">${lanes.map(c=>`<section class="track ${c.tone}">
   ${btn('edit:'+list().indexOf(c),'<b>'+safe(c.name)+'</b><span>'+c.items.length+'</span>'+flex+icon('more',14),'track-head','')}
   <div class="stack">${c.items.map(n=>task(n,c)).join('')||empty('Нет карточек')}</div></section>`).join('')}</div>
   <div class="ruler">${lanes.map((c,i)=>btn('jump:'+list().indexOf(c),'<i></i>','tick '+c.tone,safe(c.name)+' · '+c.items.length)).join('')}</div>`
}
function syncBoard(){
 const el=$('tracks')
 if(!el)return
 const step=el.children[0].offsetWidth+10
 const left=Math.round(el.scrollLeft/step)
 const count=Math.max(1,Math.floor((el.clientWidth+10)/step+.05))
 const last=Math.min(visible().length,left+count)
 s.left[+s.wide]=left
 $('range').textContent=(count>1?left+1+'–'+last:left+1)+' / '+visible().length
 document.querySelectorAll('.tick').forEach((t,i)=>t.classList.toggle('seen',i>=left&&i<last))
 document.querySelector('[data-act=prev]').disabled=left===0
 document.querySelector('[data-act=next]').disabled=el.scrollLeft+el.clientWidth>=el.scrollWidth-2
}
function jump(i){
 const el=$('tracks')
 el.scrollLeft=Math.max(0,i)*(el.children[0].offsetWidth+10)
 syncBoard()
}
function picker(){
 const c=list()
 return '<input id="filter" placeholder="Найти колонку…" aria-label="Поиск колонок"><div class="picker">'+c.map((col,i)=>
   row(btn('jump:'+i,'<span class="num">'+(i+1)+'</span>'+safe(col.name)+flex+'<small>'+col.items.length+'</small>','pick-col'),panel('edit:'+i,icon('more'),'Изменить колонку'),'pick-row')).join('')+
   '</div>'+btn('edit:new',icon('plus')+'Добавить колонку','secondary')
}
function editColumn(index){
 const c=list()[index]
 return `<label for="col-name">Название</label><input id="col-name" maxlength="100" placeholder="Например, проверка на устройствах" value="${safe(c?.name||'')}">
 <label for="col-pos">Место на доске</label><select id="col-pos">${Array.from({length:list().length+(c?0:1)},(_,i)=>
   `<option value="${i}" ${i===(c?index:list().length)?'selected':''}>${i+1}</option>`).join('')}</select>
 <p class="muted">Меняется только раскладка этого примера. Порядок шагов процесса остаётся прежним.</p>
 ${row(btn('close','Отмена','ghost'),btn('saveCol',c?'Сохранить':'Добавить','primary','',c?'':'disabled'))}`
}
function avatar(name){
 const short=name==='Вы'?'Я':name.replace('Designer','D').replace('Dev','D').replace('Arch','A').replace('QA-','Q').replace('-','').slice(0,2)
 return '<span class="avatar">'+safe(short)+'</span>'
}
const roleSteps=i=>roleFor.flatMap((r,n)=>i===r?[n]:[])
const workFor=name=>active.filter(n=>assigned[n]===name)
function team(){
 const order=[6,7,10,0,1,2,3,4,5,8,9]
 const filter=Object.entries({all:'Все роли',busy:'С карточками',idle:'Без карточек'}).map(([k,t])=>filterBtn('team:'+k,t,s.team===k)).join('')
 const body=order.map(i=>{
   const [label,,...members]=roles[i]
   const busy=members.some(name=>workFor(name).length)
   if(s.team!=='all'&&busy!==(s.team==='busy'))return ''
   const names=members.map(name=>btn('person:'+name,avatar(name)+name,'person')).join('')
   const tasks=members.flatMap(workFor).map(n=>btn('card:'+n,(n===59?icon('question',14):dot())+number(n)+' '+(n===59?'Ждёт решения':stages[atStep[n]])+icon('arrow',13),'job '+(n===59?'amber':''))).join('')
   return `<div class="role-row">${btn('role:'+i,label+icon('arrow',13),'role-name')}<div class="members">${names}</div><div class="jobs">${tasks||'<small>—</small>'}</div></div>`
 }).join('')
 return head('Команда','11 ролей · 13 агентов и вы',btn('members',icon('people')+'Участники','secondary'))+
   '<div class="filters">'+filter+'</div><div class="role-row table-head"><span>Роль</span><span>Исполняют</span><span>Сейчас</span></div>'+body
}
function roleInfo(i){
 const [name,desc,...people]=roles[i]
 return `<p>${desc}</p><h4>Кто выполняет</h4>${people.map(p=>link('person:'+p,'people',p)).join('')}
   <h4>Шаги процесса</h4>${roleSteps(i).map(n=>link('step:'+n,'plan',n+' · '+stages[n])).join('')}`
}
function personInfo(name){
 const i=roles.findIndex(r=>r.slice(2).includes(name))
 const jobs=workFor(name)
 const user=name==='Вы',cap=['Designer','Designer-2','Designer-3','Dev-4','QA-2'].includes(name)?1:2
 return `<p>${roles[i][1]}</p>${link('role:'+i,'people',roles[i][0])}
 ${user?'<p>Ваши решения доступны из любой колонки.</p>':
   row('Модель',name==='Designer-2'?'GPT-6.3 Astra':'Claude Opus','fact')+
   row('Карточки в работе',jobs.length+' из '+cap,'fact')}
 ${jobs.map(cardLink).join('')}${user?cardLink(59):''}
 <h4>Ответственность</h4>${roleSteps(i).map(n=>link('step:'+n,'plan',n+' · '+stages[n])).join('')}
 ${events.some(e=>e[3]===name)?link('by:'+name,'clock','Действия в журнале'):''}`
}
function flow(){
 const nav=filterBtn('flow:all','Весь путь',!s.flowFilter)+filterBtn('flow:gates','Ваши решения · 3',s.flowFilter==='gates')+
   filterBtn('flow:back','С возвратом',s.flowFilter==='back')
 const rows=stepGroups.map(([lo,hi,title])=>{
   const group=[]
   for(let n=lo;n<=hi;n++){
     const returns=routes.filter(([a,,cap])=>a===n&&cap).length
     if(s.flowFilter==='back'&&!returns||s.flowFilter==='gates'&&!gates[n])continue
     const live=active.find(id=>atStep[id]===n)
     group.push(btn('step:'+n,`<span class="sn">${n}</span><span class="step-copy"><b>${stages[n]}</b><small>${roles[roleFor[n]][0]}</small></span>${flex}
       ${live?pill('№'+live,live===59?'amber':''):''}${gates[n]?pill(n===9?'По условию':n===15?'Вы / ИИ':'Вы','amber'):''}
       ${returns?'<span class="loops" title="Варианты возврата">↶ '+returns+'</span>':''}${icon('arrow',14)}`,'step-row'))
   }
   return group.length?'<div class="phase"><strong>'+title+'</strong>'+group.join('')+'</div>':''
 }).join('')
 return head('Процесс','15 шагов до завершения · 13 путей возврата',btn('rules','Правила','secondary'))+
  '<div class="filters">'+nav+'</div><div class="paths"><div>'+rows+'</div>'+
  (!phone()?'<div class="inspector" id="inspector">'+stepInfo(s.step)+'</div>':'')+'</div>'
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
const matches=()=>events.filter(([id,d,,by,k])=>(!s.card||id===s.card)&&(!s.kind||s.kind===k)&&(!s.agent||s.agent===by)&&(!s.day||s.day===d))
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
function eventList(data,cap){
 let day=0
 return data.slice(0,cap).map(e=>{
   const [id,d,t,by]=e
   const title=d===day?'':'<h4 class="date">'+d+' декабря</h4>'
   day=d
   return title+btn('card:'+id,`<time>${t}</time>${number(id)}<span class="event-desc ${eventTone(e)}">${eventText(e)}</span><small>${by}</small>`,'event-row')
 }).join('')
}
const countKind=(data,k)=>data.filter(e=>e[4]===k).length
function history(n){
 const data=matches().filter(e=>e[0]===n)
 const milestones=data.filter(e=>e[4]!=='post'&&e[4]!=='mark')
 const path=milestones.length?milestones:data
 const desc=hasFilters()?'События по фильтру':summaries[n]
 const label=milestones.length?'Путь карточки':'События'
 const row=e=>`<div class="milestone"><time>${e[1]} дек<br>${e[2]}</time>
   <div><span class="${eventTone(e)}">${eventText(e)}</span><small>${e[3]}</small></div></div>`
 const rest=path.length-5
 return `<p class="${hasFilters()?'':tint(n)}">${desc}</p>
   ${link('only:'+n,'clock','Лента этой карточки · '+data.length)}${link('card:'+n,'grid','Открыть карточку')}
   <h4>${label} · сначала новые</h4>${path.slice(0,5).map(row).join('')}
   ${rest>0?'<details class="earlier"><summary>Ранее · '+rest+'</summary>'+path.slice(5).map(row).join('')+'</details>':''}`
}
function spend(){
 const parts=[['Планирование',21,'1 095,30'],['Код',41,'2 127,90'],['Проверки и слияние',35,'1 788,30'],['Ретро',3,'172,90']]
 return `<div class="spend"><small>Отдельный снимок из материалов №59 · 30 дней</small><h2>Не менее $5 275,10</h2><p>52 завершённые карточки. Это оценка по ценам API.</p>
   <h4>Структура расхода · 51 карточка с разбивкой</h4>
   ${parts.map(([k,p,v])=>`<div class="spending"><span>${k}</span><div><i style="width:${p}%"></i></div><b>${p}%</b><span>$${v}</span></div>`).join('')}
   <p>Разбивка на $5 184,40. В общий итог также входит часть расходов №10.</p></div>`
}
function journal(){
 const data=matches()
 const tabsHTML=tabs({summary:'По карточкам',feed:'Лента',spend:'Расход'},s.tab,'tab')
 const filter=btn('filters',icon('plan')+'Фильтры','secondary')
 const tags=[['card',s.card?'№'+s.card:''],['kind',kindNames[s.kind]],['agent',s.agent],['day',s.day?s.day+' дек':'']].filter(([,v])=>v)
 const note=s.tab==='spend'?'Оценка расходов за 30 дней':'22–24 декабря · '+events.length+' событий по 6 карточкам'
 return head('Журнал',note,s.tab==='spend'?'':filter)+
   '<div class="filters journal-nav">'+tabsHTML+'</div>'+
   (s.tab==='spend'?spend():`
    <div class="filterline">${tags.length?tags.map(([k,t])=>btn('clear:'+k,t+icon('close',12),'pill')).join('')+btn('clear:all','Сбросить','bare'):
      btn('kind:back','↶ Возвраты · '+countKind(events,'back'),'bare')+btn('kind:verdict','Решения · '+countKind(events,'verdict'),'bare')}
      ${flex}<small>${tags.length?data.length+' из '+events.length:s.tab==='summary'?'Последнее изменение':'Сначала новые'}</small></div>
    ${!data.length?empty('Совпадений нет. Измените фильтры.'):s.tab==='summary'?summaryList(data):eventList(data,s.limit)+
       (data.length>s.limit?btn('more','Показать ещё · осталось '+(data.length-s.limit),'secondary'):'')}
   `)
}
function selectField(id,title,options,value){
 return `<label for="${id}">${title}</label><select id="${id}"><option value="">Все</option>${options.map(([k,t])=>`<option value="${k}" ${k===value?'selected':''}>${t}</option>`).join('')}</select>`
}
function filters(){
 return selectField('theCard','Карточка',eventCards.map(n=>[n,'№'+n+' · '+titles[n]]),s.card)+
   selectField('theAgent','Участник',[...new Set(events.map(e=>e[3]))].sort().map(t=>[t,t]),s.agent)+
   selectField('theKind','Тип события',Object.entries(kindNames),s.kind)+
   selectField('theDay','Дата',[24,23,22].map(d=>[d,d+' декабря']),s.day)+
   row(btn('clear:all','Сбросить','ghost'),btn('apply','Показать','primary'))
}
function cardInfo(n){
 const slot=list().find(c=>c.items.includes(n))
 const step=atStep[n]
 const sub=slot?safe(slot.name):'Архив'
 return `<p>${sub}${s.wide?' · Учебная раскладка':''}</p>
   ${step?'<h4>Состояние на снимке Clubmate</h4><p>'+summaries[n]+'</p>'+link('step:'+step,'plan',stages[step])+link('person:'+assigned[n],'people',assigned[n]):''}
   ${slot?link('locate:'+n,'grid','К колонке на доске'):''}
   ${eventCards.includes(n)?link('log:'+n,'clock','История · '+events.filter(e=>e[0]===n).length+' событий'):''}`
}
function sheetBody(k,v){
 switch(k){
 case 'columns':return ['Все колонки',picker()]
 case 'edit':return [v==='new'?'Новая колонка':'Изменить колонку',editColumn(v)]
 case 'find':return ['Найти карточку','<input id="filter" placeholder="Название или номер…" aria-label="Поиск"><div class="picker">'+
   titles.slice(1).map((_,i)=>cardLink(i+1)).reverse().join('')+'</div>']
 case 'members':return ['Участники',personNames.map(name=>link('person:'+name,'people',name)).join('')]
 case 'role':return [roles[v][0],roleInfo(v)]
 case 'person':return [v,personInfo(v)]
 case 'step':return ['Процесс',stepInfo(v)]
 case 'card':return ['№'+v+' · '+titles[v],cardInfo(v)]
 case 'story':return ['№'+v+' · '+titles[v],history(v)]
 case 'filters':return ['Фильтры журнала',filters()]
 case 'completed':return ['Готово','<p>Конечная точка процесса. Завершённые карточки остаются в истории.</p>'+link('done','done','К завершённым карточкам')]
 case 'rules':return ['Правила переходов','<p>На доске есть обычный путь, сокращённые переходы и возвраты. Выберите шаг, чтобы увидеть его варианты.</p>'+
   Object.entries(gates).map(([n,t])=>link('step:'+n,'flag',stages[n])+'<p>'+t+'</p>').join('')]
 case 'keys':return ['Клавиши','<p>← →　Прокрутить доску<br>⌃⌘S　Список досок<br>Esc　Вернуться</p>']
 default:return ['Clubmate · Борда','<p>Состояние на 24 декабря. В архиве одна карточка, на борде 58.</p>'+link('page:wide','grid','Учебная раскладка')+link('page:flow','plan','Этапы процесса')+link('keys','term','Клавиши')]
 }
}
function sheet(){
 const [title,body]=sheetBody(current().kind,current().value)
 return `<div class="veil" data-dismiss><section class="sheet" role="dialog" aria-modal="true" aria-label="${safe(title)}">
  <div class="row modal-title">${s.stack.length>1?panel('close',icon('back'),'Назад'):''}<h3>${safe(title)}</h3>${flex}${panel('dismiss',icon('close'),'Закрыть')}</div>
  ${body}</section></div>`
}
const copy={
 journal:['Сначала результат, затем события','Открой №56 и посмотри, почему карточка вернулась. Фильтры работают и в сводке, и в ленте. Вкладка «Расход» открывает отдельный отчёт.','К команде','team'],
 team:['От роли к исполнителю','Нажми «Разработка», чтобы увидеть назначенных агентов. В профиле Dev-1 можно перейти к его карточке и действиям в журнале.','К процессу','flow'],
 flow:['Развилки видны у выбранного шага','Открой «Приёмку». Можно проследить возврат к разработчику, перейти к роли или проверить, кто решит вопрос о слиянии.','К колонкам','wide'],
 board:['Срез Clubmate · 24 декабря','Шесть колонок, три заполнены. Нажми «Только с карточками», чтобы увидеть пустые, или перейди к учебной раскладке.','Много колонок','wide'],
 wide:['Пользовательские колонки','Открой «Колонки», найди тестирование или добавь свой этап. Нажми заголовок колонки, чтобы изменить название и позицию. Нижняя шкала переносит к нужной колонке.','К журналу','journal']
}
function ref(){
 if(mode==='pad'||phone()&&!boardPage())return null
 const key=boardPage()?(phone()?'phone':mode==='small'?'small':'board'):s.page
 return $('references').content.querySelector('[data-ref="'+key+'"]')
}
function controls(){
 const [title,text,next,dest]=copy[s.page]
 $('views').innerHTML=tabs(pages,s.page,'page')
 $('devices').innerHTML=tabs(devices,mode,'mode')
 $('theme').innerHTML=icon(light?'moon':'sun',18)
 $('theme').disabled=original
 $('compare').hidden=!ref()
 document.querySelectorAll('[data-original]').forEach(b=>b.setAttribute('aria-pressed',(b.dataset.original==='yes')===original))
 $('why').textContent=original?ref().alt:title
 $('hint').textContent=original?'Снимок приложения с другими примерами данных. Вернись к предложению для интерактивного просмотра.':text
 $('try').innerHTML=original?btn('after','К макету'):btn('page:'+dest,next+icon('arrow',14))
}
function fit(){
 const [w,h]=({mac:[1120,700],small:[800,668],phone:[375,812],pad:[810,930]})[mode]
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
 const y=keep?$('scroll')?.scrollTop:0
 const scrolls=keep?[...app.querySelectorAll('.stack')].map(e=>e.scrollTop):[]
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
 const drawer=side&&mode!=='mac'
 const status=phone()?'<div class="status">14:26'+flex+'<i></i> Wi-Fi　▰</div>':''
 const body=boardPage()?board():'<div id="scroll" class="page-'+s.page+'">'+({team,flow,journal})[s.page]()+'</div>'
 app.innerHTML=status+`<div class="shell">${drawer?btn('side','','scrim','Закрыть список'):''}${side?sidebar():''}
   <div class="pane">${shellHeader()}${body}</div></div>${dock()}${current()?sheet():''}`
 fit()
 if($('scroll'))$('scroll').scrollTop=y||0
 if(drawer)app.querySelector('.pane').inert=true
 if($('tracks')){
   jump(s.left[+s.wide])
   $('tracks').onscroll=syncBoard
   app.querySelectorAll('.stack').forEach((el,i)=>el.scrollTop=scrolls[i]||0)
 }
 if(s.page==='flow')app.querySelector('[data-act="step:'+s.step+'"].step-row')?.classList.add('selected')
 if(current()){
   app.querySelector('.shell').inert=true
   app.querySelector('.tabs,.dock')?.setAttribute('inert','')
   const first=app.querySelector('.sheet input')||app.querySelector('.sheet button')
   first?.focus({preventScroll:true})
 }
}
function page(next){
 s.page=next
 s.wide=next==='wide'
 s.stack=[]
 original=false
 if(mode!=='mac')side=false
}
function resetFilters(){
 Object.assign(s,{agent:'',kind:'',day:'',card:0,limit:40})
}
function locate(col,card){
 if(!col)return
 page(s.wide?'wide':'board')
 if(!col.items.length)s.skip[+s.wide]=false
 s.left[+s.wide]=visible().indexOf(col)
 draw()
 const lane=$('tracks').children[visible().indexOf(col)]
 const focus=card?lane.querySelector('[data-act="card:'+card+'"]'):lane.querySelector('button')
 focus?.classList.add('found')
 if(focus&&card)focus.parentElement.scrollTop=focus.offsetTop
}
function act(value){
 const [a,raw]=value.split(':')
 const v=/^\d+$/.test(raw)?Number(raw):raw
 const keep=['close','dismiss','more','side','step','theme'].includes(a)
 switch(a){
 case 'page':page(v);break
 case 'mode':mode=v;side=mode==='mac';natural=false;break
 case 'side':side=!side;break
 case 'reset':s=start();side=mode==='mac';original=false;natural=false;break
 case 'theme':light=!light;break
 case 'zoom':natural=!natural;fit();return
 case 'before':original=true;s.stack=[];break
 case 'after':original=false;break
 case 'close':s.stack.pop();break
 case 'dismiss':s.stack=[];break
 case 'skip':s.skip[+s.wide]=!s.skip[+s.wide];s.left[+s.wide]=0;break
 case 'next':case 'prev':jump(s.left[+s.wide]+(a==='next'?1:-1));return
 case 'jump':return locate(list()[v])
 case 'locate':return locate(list().find(c=>c.items.includes(v)),v)
 case 'done':return locate(list().find(c=>c.tone==='end'))
 case 'saveCol':{
   const name=$('col-name').value.trim()
   if(!name)return
   const i=current().value
   const col=i==='new'?cols(name):list().splice(i,1)[0]
   col.name=name
   list().splice(Number($('col-pos').value),0,col)
   return locate(col)
 }
 case 'team':s.team=v;break
 case 'flow':s.flowFilter=v==='all'?'':v;s.step=({all:6,gates:6,back:3})[v];break
 case 'step':
   if(s.page==='flow'&&!phone()&&!current()){
     s.step=v
     if(!document.querySelector('.step-row[data-act="step:'+v+'"]'))s.flowFilter=''
   }
   else push(a,v)
   break
 case 'tab':s.tab=v;s.limit=40;break
 case 'kind':s.kind=v;s.limit=40;break
 case 'by':case 'only':case 'log':
   if(a!=='only')resetFilters()
   s[a==='by'?'agent':'card']=v
   s.tab='feed'
   page('journal')
   break
 case 'more':s.limit+=40;break
 case 'clear':
   if(v==='all')resetFilters()
   else s[v]=v==='card'||v==='day'?0:''
   s.stack=[];s.limit=40
   break
 case 'apply':
   Object.assign(s,{card:Number($('theCard').value),kind:$('theKind').value,day:Number($('theDay').value),agent:$('theAgent').value,stack:[],limit:40})
   break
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
 if(!b)return
 if(b.dataset.original)return act(b.dataset.original==='yes'?'before':'after')
 if(b.dataset.act||b.id)act(b.dataset.act||b.id)
})
document.addEventListener('input',e=>{
 if(e.target.id==='col-name')document.querySelector('[data-act=saveCol]').disabled=!e.target.value.trim()
 if(e.target.id!=='filter')return
 const q=e.target.value.trim().toLowerCase()
 const box=document.querySelector('.picker')
 for(const el of box.children)el.hidden=!el.textContent.toLowerCase().includes(q)
 if(box.querySelector(':scope > :not([hidden])'))$('no-match')?.remove()
 else if(!$('no-match'))box.insertAdjacentHTML('afterend','<small id="no-match">Совпадений нет</small>')
})
document.addEventListener('keydown',e=>{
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
   act(e.key==='ArrowRight'?'next':'prev')
 }
})
window.addEventListener('resize',fit)
draw()
