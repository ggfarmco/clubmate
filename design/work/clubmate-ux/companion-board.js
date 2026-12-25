// Companion adaptation of the approved #59 frames. The board belongs to the project,
// while open cards, scroll positions and the selected section belong to each device.
const factoryState=(root=false)=>({root,card:0,page:'lanes',lane:0,left:0,draft:'',query:'',pick:'',document:false})
const sections={lanes:'Доска',team:'Команда',flow:'Процесс',journal:'Журнал'}
const factoryData=()=>({
  cards:{
   55:['Карточку можно прикрепить к странице Wiki, документу, задаче и другой карточке','Общий код. Как сделать?','Спрашивает Keeper'],
   58:['Ретро раз в день, где агенты обсуждают работу команды','Перейти к плану?','Только вы'],
   57:['Ревью большой карточки по частям','Влить в main?','Opus решит в 13:26'],
   59:['Борда проще. Убираем подсказки, клавиши и лишние экраны','Дизайн','Читает view_board.go'],
   56:['Любой редактор вместо привязки к nvim','Разработка · Dev-1','Запустил проверки'],
   31:['Одна борда для разных веток','Дважды отказано в слиянии','Нужна проверка'],
   53:['Восстановление связи с Mac','Проверка · QA','Сверяет список сессий'],
   52:['Поиск по тексту карточки','Разработка · Dev-2','Обновляет индекс'],
   51:['Сводка за ночь','Дизайн · Designer','Собирает примеры'],
   50:['Зависимости между карточками','Ревью · Dev-3','Проверяет переходы'],
   49:['Голосовой ввод в новом чате','Проверка · QA','Проверяет диктовку'],
   48:['Переключение рабочих папок','План · Analyst','Уточняет сценарии'],
   46:['Длинные названия в Wiki','Разработка · Dev-1','Правит переносы'],
   45:['Переход из уведомления к вопросу','Дизайн · Designer','Сравнивает макеты'],
   44:['Отчёт по расходам','Разработка · Dev-4','Собирает статистику'],
   43:['Архив закрытых сессий','Ревью · Dev-3','Проверяет загрузку'],
   54:['Решения и документы','Влито в main','12:23'],
   47:['Доставка обновлений','Влито в main','10:06']
  },
  lanes:[['Ждут вас',[55,58,57]],['Очередь',[]],['В работе',[59,56,53,52,51,50,49,48,46,45,44,43]],['Заблокировано',[31]],['Слияние',[]],['Готово',[54,47]]],
  replies:{},log:[57,56,59,58,55,31,54,47,53,52,51,50,49,48,46,45,44,43]
})
const boardBtn=(what,text,cls='fold',label='',attr='')=>btn('factory:'+what,text,cls,label,attr)
const boardAnswers=n=>n===55?['Один общий пакет','Общий список без нового пакета']:['Согласовать','Вернуть на доработку']
const boardIcon=(what,sym,label)=>tool('factory:'+what,sym,label,'')
const boardRow=(what,sym,text,extra='')=>boardBtn(what,icon(sym,18)+text+flex+extra+icon('arrow',14))
const laneOf=n=>project.factory.lanes.findIndex(([,ids])=>ids.includes(n))
function boardRoot(v){
 const {lanes}=project.factory
 const query=v.board.query
 const search='<label class="search">'+icon('search',18)+'<input type="search" data-board-search aria-label="Поиск карточек" placeholder="Найти карточку" value="'+safe(query)+'"></label>'
 const tools='<div class="tools glass">'+tool('sheet:inbox','tray','Входящие','')+boardIcon('new','plus','Новая карточка')+'</div>'
 const heading=btn('sheet:space','<i class="online"></i>clubmate'+icon('down',13),'spaceName','Рабочее пространство и Mac')
 return `<aside class="factoryRoot"><div class="listTop">${heading}<b class="tinyTitle">Factory</b>${flex}${tools}</div>
 <div class="scroll list" data-scroll="factoryRoot"><h1>Factory</h1>${search}
 <div class="matches">${boardMatches(query)}</div>
 <div class="rootRows" ${query?'hidden':''}>${group('',boardRow('lane:0','tray','Ждут вас','<b class="amber">'+lanes[0][1].length+'</b>')+
 boardRow('lane:3','alert','Заблокировано','<b class="blocked">'+lanes[3][1].length+'</b>')+
 boardRow('card:58','people','Ретро команды','<small>23 дек.</small>'))}
 ${group('Доски',boardRow('page:lanes','grid','Борда','<small>В работе · '+lanes[2][1].length+'</small>')+boardRow('setup','spark','Настроить с агентом'))}</div></div>${bar(v)}</aside>`
}
function boardMatches(q){
 if(!q)return ''
 const rows=Object.entries(project.factory.cards).filter(([id,data])=>(id+' '+data.join(' ')).toLowerCase().includes(q.trim().toLowerCase().replace(/^№|^#/,'')))
 return group('Карточки',rows.map(([id,[title]])=>boardBtn('card:'+id,'№'+id+' · '+safe(title),'cell')).join('')||'<p>Совпадений нет</p>')
}
function filterBoard(v,input){
 v.board.query=input.value
 const root=input.closest('aside')
 root.querySelector('.matches').innerHTML=boardMatches(input.value)
 root.querySelector('.rootRows').hidden=!!input.value
}
function boardTile(n,index){
 const [title,action,by]=project.factory.cards[n],ask=index===0
 return boardBtn('card:'+n,`<b>${safe(ask||index===3?action:title)}</b>
 <small>№${n} · ${safe(ask||index===3?title:action)}</small>
 <span>${safe(by)}${ask?flex+(n===55?'Ответить':'Решить')+icon('arrow',13):''}</span>`,'boardTile')
}
function boardLanes(v){
 return '<div class="tracks">'+project.factory.lanes.map(([title,ids],i)=>{
   const folded=i!==v.board.lane&&(!ids.length||i===5)
   const head=title+'<small>'+ids.length+'</small>'
   const stack=ids.map(n=>boardTile(n,i)).join('')||'<p class="empty">Нет карточек</p>'
   return `<section class="track col${i} ${folded?'folded':''}">${folded?boardBtn('lane:'+i,'<span>'+ids.length+'</span><b>'+title+'</b>','rail','Раскрыть · '+title):
    '<div class="laneTitle">'+head+'</div><div class="scroll" data-scroll="lane'+i+'">'+stack+'</div>'}</section>`
 }).join('')+'</div>'
}
const teamRows=[['Заказчик','Вы'],['Аналитик','Analyst'],['Архитектор','Arch-1'],['Ревью архитектуры','Arch-2'],['Дизайнер','Designer'],['Ревью дизайна','Designer-2'],['Единство дизайна','Designer-3'],['Разработка','Dev-1, Dev-2, Dev-4'],['Ревью кода','Dev-3'],['Структура кода','Keeper'],['Тестирование','QA']]
const flowRows=['Анализ','Архитектура','Проверка архитектуры','Дизайн','Проверка удобства','Согласование дизайна','План разработки','Проверка плана','Структура проекта','Разработка','Ревью кода','Проверка структуры','Тестирование','Приёмка','Слияние']
function boardSection(v){
 const page=v.board.page
 if(page==='lanes')return boardLanes(v)
 const team=page==='team',journal=page==='journal'
 const {log,cards}=project.factory
 const body=journal?log.map(n=>boardBtn('card:'+n,'<span class="copy"><strong>№'+n+' · '+safe(cards[n][0])+'</strong><small>'+safe(cards[n][1]+' · '+cards[n][2])+'</small></span>'+icon('arrow',15),'cell')).join(''):
 (team?teamRows:flowRows.map((name,i)=>[(i+1)+'. '+name,teamRows[[1,2,3,4,5,6,7,8,9,7,8,9,10,1,0][i]][1]])).map(([name,who])=>'<div class="cell"><span class="copy"><strong>'+name+'</strong><small>'+who+'</small></span></div>').join('')
 return `<div class="scroll boardSection" data-scroll="${page}">${group(journal?'По карточкам · 24 декабря':team?'11 ролей':'15 шагов',body)}${journal?'':boardRow('setup','spark','Настроить с агентом')}</div>`
}
function boardCard(v){
 const b=v.board,n=b.card,{cards,lanes,replies}=project.factory
 const [title,action,by]=cards[n],lane=laneOf(n)
 const question=n===55
 const answers=boardAnswers(n)
 const context=question?'Wiki, Backlog и документы получают один список карточек. Сейчас каждый раздел отдельно обрабатывает нажатия и ошибки. Общий пакет позволит исправлять это в одном месте.':n===58?'Дизайн готов. После согласования разработчик подготовит план.':'Проверки завершены. Можно отправить изменения в очередь слияния.'
 const choices=answers.map((a,i)=>boardBtn('pick:'+i,'<i></i>'+a,'option','',selected(a,b.pick===a))).join('')
 const detail=b.document?'<h2>Что изменится</h2><p>Один пакет объединит список, открытие карточки и обработку ошибок. Следующий раздел подключится к нему целиком.</p><h2>Если оставить только список</h2><p>Изменений сейчас меньше. При следующей правке открытие карточки придётся снова проверять в трёх разделах.</p>':''
 const body=lane===0?`<div class="result boardQuestion"><small class="amber">${by}</small><h2>${action}</h2><p>${context}</p>${detail}${choices}</div>`:
 `<div class="result"><b>${safe(action)}</b><p>${safe(replies[n]||by)}</p></div>`
 const foot=lane===0?'<div class="line boardFoot">'+(question?boardBtn('doc',icon('doc')+(b.document?'К вопросу':'В документе'),'soft'):'')+flex+boardBtn('reply','Отправить','primary','',b.pick?'':'disabled')+'</div>':''
 return `<div class="heading">${panelButton(v)}${tool('factory:back','back','К доске','round glass')}<div class="headingText"><strong>№${n}</strong><small>${lanes[lane][0]} · Борда</small></div>${tool('factory:discuss','thread','Обсудить с агентом','round glass')}</div>
 <div class="scroll boardSection" data-scroll="card${n}"><article><h1>${safe(title)}</h1>${body}
 ${n===55?group('Принятые решения',[
   ['Ссылки в тексте','Показываем номер и название карточки. Если название изменится, ссылка по номеру останется рабочей.'],
   ['Возврат к документу','После просмотра карточки открываем документ на том же месте. Сохраняем выбранные ответы.'],
   ['Удалённая карточка','Оставляем номер в тексте и пометку «Удалена». Переход по ссылке отключаем.']
 ].map(([label,text])=>'<div class="cell"><span class="copy"><strong>'+label+'</strong><small>'+text+'</small></span></div>').join(''))+group('История',[
   ['12:38','Keeper запросил решение о структуре кода.'],
   ['12:31','Ревью выявило повтор кода при открытии ссылок.'],
   ['12:19','Dev-1 добавил переход в карточку из документа.'],
   ['11:56','QA проверил ссылки на удалённые карточки.'],
   ['11:42','Dev-2 связал задачи Backlog с доской.'],
   ['11:20','Согласовано отображение ссылки в Wiki.'],
   ['11:04','Designer подготовил два варианта ссылки.'],
   ['10:37','Аналитик описал переходы между разделами.']
 ].map(([t,msg])=>'<p class="historyLine"><time>'+t+'</time>'+msg+'</p>').join('')):''}</article></div>${foot}`
}
function factoryView(v){
 const b=v.board
 if(!v.pad&&b.root)return boardRoot(v)
 const lead=v.pad?panelButton(v):tool('factory:root','back','Список досок','round glass')
 const nav='<div class="segments">'+tabs(sections,b.page,'factory:page')+'</div>'
 const header=`<div class="boardTop">${lead}<b>Борда</b>${v.pad?nav:''}${flex}<div class="glass tools">${v.pad&&v.panel?'':boardIcon('new','plus','Новая карточка')}${boardIcon('more','more','Действия доски')}</div></div>`
 return (v.pad&&v.panel?boardRoot(v):'')+`<section class="detail factoryBoard">${b.card?boardCard(v):header+(v.pad?'':nav)+boardSection(v)}${!b.card&&(!v.pad||!v.panel)?bar(v):''}</section>`
}
function boardSheet(v){
 const b=v.board
 if(v.sheet==='boardMenu')return ['Борда',project.factory.lanes.map(([name,ids],i)=>boardRow('lane:'+i,'grid',name,'<small>'+ids.length+'</small>')).join('')+boardRow('setup','spark','Настроить с агентом')]
 if(v.sheet==='newCard')return ['Новая карточка',`<textarea data-card-draft rows="4" placeholder="Опиши задачу" aria-label="Задача для доски">${safe(b.draft)}</textarea><div class="line">Борда · Очередь${flex}${boardBtn('add','Добавить','primary','',b.draft.trim()?'':'disabled')}</div>`]
}
function boardAction(v,k,j){
 const b=v.board,f=project.factory,n=b.card
 v.sheet=''
 switch(k){
 case 'root':b.root=true;break
 case 'page':b.page=j;b.root=false;b.card=0;break
 case 'lane':b.page='lanes';b.lane=+j;b.reveal=true;b.root=false;b.card=0;break
 case 'doc':b.document=!b.document;v.offset['card'+n]=0;break
 case 'card':b.document=false;b.fromRoot=b.root;b.root=false;b.card=+j;b.pick='';break
 case 'back':b.card=0;b.root=b.fromRoot;break
 case 'more':v.sheet='boardMenu';break
 case 'new':v.sheet='newCard';break
 case 'add':{
   if(!b.draft.trim())return
   const id=Math.max(...f.log)+1
   f.cards[id]=[b.draft.trim(),'В очереди','Создана сейчас'];f.lanes[1][1].unshift(id);f.log.unshift(id);b.draft=''
   boardAction(v,'lane',1);break
 }
 case 'pick':b.pick=boardAnswers(n)[j];break
 case 'reply':{
   if(!b.pick||laneOf(n)!==0)return
   f.replies[n]=b.pick;f.lanes[0][1]=f.lanes[0][1].filter(id=>id!==n)
   const destination=n===57&&b.pick==='Согласовать'?4:2
   f.lanes[destination][1].unshift(n)
   f.cards[n]=[f.cards[n][0],'Ответ отправлен',b.pick];f.log=[n,...f.log.filter(id=>id!==n)]
   break
 }
 case 'discuss':case 'setup':
   v.drafts.new=k==='discuss'?'Давай обсудим карточку №'+n+'. '+f.cards[n][0]:'Помоги настроить раздел «'+(b.root?'Доски':sections[b.page])+'» в Factory.'
   v.sheet='new';break
 }
}
function restoreBoard(v,el){
 const tracks=el.querySelector('.tracks'),b=v.board
 if(!tracks)return
 tracks.scrollLeft=b.left
 if(b.reveal&&!el.parentElement.hidden){
   const lane=tracks.children[b.lane]
   tracks.scrollLeft=lane.offsetLeft
   b.left=tracks.scrollLeft;b.reveal=false
 }
 tracks.onscroll=()=>{
   if(!tracks.isConnected)return
   b.left=tracks.scrollLeft
 }
}
