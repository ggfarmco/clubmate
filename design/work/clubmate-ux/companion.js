// A shared project, with per-device navigation, selection and drafts.
Object.assign(shapes,{
  send:'M12 20V4m-7 7 7-7 7 7',bell:'M4 17h16l-2-3V9a6 6 0 0 0-12 0v5z M10 20q2 3 4 0',
  display:'M3 4h18v13H3z M9 21h6m-3 0v-4',book:'M12 6Q7 3 2 5v14q5-2 10 1 5-3 10-1V5q-5-2-10 1v14',
  archive:'M3 4h18v4H3z M5 8v12h14V8 M10 12h4',wave:'M3 10v4m4-8v12m5-15v18m5-14v10m4-7v4',
  attach:'M9 13l6-6a2 2 0 0 1 3 3l-8 8a4 4 0 0 1-6-6l9-9a6 6 0 0 1 9 9L12 22',
  layers:'M12 3 2 8l10 5 10-5z M2 12l10 5 10-5M2 16l10 5 10-5'
})
const examples={
  factory:['Factory','На доске шапка остаётся на месте. Открой №55 или «Журнал» и прокрути вниз.'],
  list:['Agents','Один проект, два устройства. Ответь на iPad и проверь список на iPhone.'],
  reading:['Чтение','Листай переписку вниз. Коснись текста или прокрути немного назад, чтобы вернуть шапку.'],
  question:['Вопрос','Агент ждёт ответа. Выбор можно изменить до отправки.'],
  doc:['Ask Document','Выбери ответы в документе. Закрой и открой его снова до отправки.'],
  optional:['После ответа','Агент уже закончил работу. Можно пропустить его предложение или написать сообщение.'],
  night:['Ночной запуск','Отчёт за 02:00 доступен после закрытия сессии.'],
  new:['Новая сессия','Нажми микрофон, поправь текст и отправь его агенту.']
}
const areas={agents:['Agents','spark'],factory:['Factory','grid'],tasks:['Backlog','plan'],wiki:['Wiki','book'],more:['Ещё','more']}
const base={
  build:['Ночная сборка','Проверить сборку перед публикацией','question'],
  policy:['Правила уведомлений','Два решения в документе','doc'],
  talk:['Беседа с Астрой','Проверяем макет для iPad','live'],
  search:['Поиск по истории Wiki','Индекс обновлён','done'],
  notes:['Голосовой ввод','Диктовка проверена','done'],
  limit:['Лимиты подписки','Сравниваю данные двух моделей','live'],
  recent:['Переход к карточке из Wiki','Закрыта вчера','closed'],
  cleanup:['Уборка веток','Закрыта в понедельник','closed'],
  cron:['Ночная проверка','Сегодня, 02:00 · Закрыта','closed'],
  previous:['Ночная проверка','Вчера, 02:00 · Закрыта','closed'],
  board:['№59 · Интерфейс борды','Проверка макета','live'],
  auto:['Ревью изменений','Граф проверки · Завершён','done'],
  archive:['Сводка за неделю','Закрыта 12 декабря','closed']
}
const questions=[
 ['Когда отправлять сводку?','Вчера за пять минут пришло 18 сообщений об одной ошибке.','Раз в пять минут','В конце каждого запуска'],
 ['Что делать с первой ошибкой?','Если ждать сводки, ты узнаешь об остановке сборки на несколько минут позже.','Прислать сразу','Включить в сводку']
]
const short=['Запустить полную проверку?','Проверка займёт около 12 минут. Сборку можно оставить на Mac и вернуться позже.','Проверить сейчас','Отложить до вечера']
const device=pad=>({pad,board:factoryState(),area:'agents',id:pad?'build':'',panel:true,expanded:new Set(),search:'',sheet:'',drafts:{},offset:{},fold:false,mic:false})
let project,views,scene,light=false,display=innerWidth<740?'phone':innerWidth<1120?'pad':'both'
const selected=(label,state)=>'aria-label="'+label+'" aria-pressed="'+state+'"'
const tool=(act,symbol,name,style='round')=>btn(act,icon(symbol,20),style,name)
const clock=(pad)=>`<div class="status"><b>9:41${pad?'　 Чт, 24 дек.':''}</b>${pad?'':'<i></i>'}${flex}<svg viewBox="0 0 58 16" width="58" height="16" fill="currentColor"><path d="M1 12v-2h2v2zm4 0V8h2v4zm4 0V6h2v6zm4 0V4h2v8zm5-6q7-7 14 0l-2 2q-5-5-10 0zm3 3q4-4 8 0l-2 2q-2-2-4 0zm3 3q1-2 2 0l-1 1z"/><rect x="36" y="3" width="19" height="10" rx="3" stroke="currentColor" fill="none"/><rect x="38" y="5" width="14" height="6" rx="1"/><path d="M56 6h1v4h-1z"/></svg></div>`
function start(next='factory'){
  const panel=views?.[1].panel??true
  scene=next
  project={factory:factoryData(),items:structuredClone(base),answers:{},messages:{},sent:{},personal:['talk','search','limit','notes'],optional:true}
  views=[device(false),device(true)]
  views[1].panel=panel
  for(const v of views){
    if(next==='factory')v.area='factory'
    if(next==='reading')v.id='talk'
    if(next==='doc'){v.id='policy';v.document=true}
    if(next==='question')v.id='build'
    if(next==='optional')v.id='search'
    if(next==='night'){v.id='cron';v.expanded.add('night')}
    if(next==='new')v.sheet='new'
  }
  render()
}
const waiting=()=>['build','policy'].filter(id=>!project.sent[id])
function bar(v){
  return `<div class="bar glass">${Object.entries(areas).map(([id,[label,sym]])=>btn('tab:'+id,icon(sym,21)+'<span>'+label+'</span>','',label,selected(label,id===v.area))).join('')}</div>`
}
function sessionRow(v,id){
  const [name,info,kind]=project.items[id]
  const wait=waiting().includes(id)
  const symbol=wait?kind==='doc'?'doc':'question':kind==='live'?'play':kind==='closed'?'clock':'done'
  const note=wait?(kind==='doc'?'Ask Document · '+answered()+' из 2':'Нужен ответ'):(project.sent[id]?'Ответ отправлен':info)
  const when=({build:'9:39',policy:'9:31',talk:'9:24',search:'Вчера',limit:'Пн',notes:'Вс'})[id]||''
  return btn('open:'+id,`<i class="state ${wait?'amber':kind==='live'?'lime':''}">${icon(symbol,20)}</i>
    <span class="copy"><strong>${safe(name)}</strong><small class="${wait?'amber':''}">${safe(note)}</small></span><time>${when}</time>${icon('arrow',14)}`,'cell '+(v.pad&&v.id===id?'chosen':''))
}
const group=(title,body,n='')=>body?`<section class="group">${title?`<h3>${title}<span>${n}</span></h3>`:''}<div class="block">${body}</div></section>`:''
const sets=[['recent','Недавно закрытые','archive',['recent','cleanup']],['night','По расписанию','clock',['cron','previous']],['board','Сессии борды','grid',['board']],['auto','Другие запуски','merge',['auto']],['old','Архив личных сессий','layers',['archive']]]
function rows(v){
 const match=id=>project.items[id].join(' ').toLowerCase().includes(v.search.trim().toLowerCase())
 const entries=ids=>ids.filter(match).map(id=>sessionRow(v,id)).join('')
 const asked=waiting().filter(match)
 const mine=[...project.personal,...Object.keys(project.sent)].filter(match)
 const groups=sets.map(([key,title,sym,ids])=>{
   const open=v.expanded.has(key)||!!v.search.trim()
   const found=ids.filter(match)
   if(!found.length)return ''
   return btn('expand:'+key,icon(sym,18)+title+flex+'<small>'+found.length+'</small>'+icon(open?'down':'arrow',14),'fold','',`aria-expanded="${open}"`)+(open?entries(found):'')
 }).join('')
 return group('Ждут вас',entries(asked),asked.length)+group('Мои сессии',entries(mine),mine.length)+group('',groups)||'<p class="empty">Сессий не найдено</p>'
}
function sidebar(v){
 const title=areas[v.area][0]
 return `<aside>
 <div class="listTop">${btn('sheet:space','<i class="online"></i>clubmate'+icon('down',13),'spaceName','Рабочее пространство и Mac')}
 <b class="tinyTitle">${title}</b>${flex}
 <div class="glass tools">${tool('sheet:inbox','tray','Входящие',waiting().length?'unread':'')}${tool('dictate','mic','Продиктовать поручение','')}${tool('sheet:new','plus','Новая сессия','')}</div></div>
 <div class="scroll list" data-scroll="list-${v.area}"><h1>${title}</h1>
 ${v.area==='agents'?`<label class="search">${icon('search',18)}<input type="search" aria-label="Найти сессию" placeholder="Найти сессию" value="${safe(v.search)}"></label><div class="results">${rows(v)}</div>`:secondary(v)}</div>
 ${bar(v)}</aside>`
}
const secondaryRows={
 tasks:[['Проверить ночную сборку','В работе','build'],['Собрать уведомления в сводку','Обсуждение','policy']],
 wiki:[['Правила уведомлений','Решения команды','policy'],['Как проверить сборку','Выпуск','cron']],
 more:[['Mac Studio','Подключён','space'],['Входящие','Запросы и отчёты','inbox'],['Ночные запуски','Последняя проверка в 02:00','cron']]
}
function secondary(v){
 return group(v.area==='more'?'Подключение и события':'Связанные сессии',secondaryRows[v.area].map(([title,sub,id])=>
 btn((['space','inbox'].includes(id)?'sheet:':'open:')+id,icon(areas[v.area][1],18)+'<span class="copy"><strong>'+title+'</strong><small>'+sub+'</small></span>'+icon('arrow',15),'cell')).join(''))
}
const answered=()=>questions.filter((_,i)=>project.answers[i]!=null).length
function options(i,q){
 const pick=project.answers[i]
 if(i!=='short'&&project.sent.policy)return '<p class="lime">'+icon('check')+' '+q[2+pick]+'</p>'
 return q.slice(2).map((text,j)=>btn('pick:'+i+':'+j,'<i></i>'+text,'option','',selected(text,pick===j))).join('')
}
function decision(v){
 if(project.sent[v.id]||!['build','policy'].includes(v.id))return ''
 const doc=v.id==='policy'
 const custom=project.answers.short==='custom'
 const input=custom?`<textarea class="custom" aria-label="Свой ответ" placeholder="Напиши свой ответ…" rows="2">${safe(v.drafts.custom||'')}</textarea>`:''
 const ready=custom?v.drafts.custom?.trim():project.answers.short!=null
 return `<section class="decision"><div class="line amber">${icon(doc?'doc':'question',18)}<b>${doc?'Ask Document':'Нужен ответ'}</b>${flex}
 ${tool('fold',v.fold?'down':'minus',v.fold?'Развернуть вопрос':'Свернуть вопрос','compact')}</div>
 ${v.fold?'':doc?`<h2>Как сократить число уведомлений?</h2><p>Два решения · Выбрано ${answered()} из 2</p>${btn('document','Открыть документ'+icon('arrow',16),'primary')}`:
 `<h2>${short[0]}</h2><p>${short[1]}</p>${options('short',short)}${btn('custom',custom?'Убрать свой ответ':'Свой ответ…','other')}${input}${btn('answer','Ответить и продолжить','primary','',ready?'':'disabled')}`}</section>`
}
function documentView(v){
 return `<div class="scroll reader" data-scroll="document"><article><div class="eyebrow">ASK DOCUMENT · 2 РЕШЕНИЯ</div>
 <h1>Как убрать повторы?</h1><p>Выбери правила уведомлений для всех сборок проекта.</p>
 ${questions.map((q,i)=>`<section><h2>${i+1}. ${q[0]}</h2><details ${v.expanded.has('hide'+i)?'':'open'} data-note="${i}"><summary>Почему это важно</summary><p>${q[1]}</p></details>${options(i,q)}</section>`).join('')}
 </article></div><div class="docFoot glass">${icon('doc',18)}<b>${project.sent.policy?'Решения отправлены':answered()+' из 2'}</b>${flex}${project.sent.policy?btn('back','К сессии','primary'):btn('submitDoc','Отправить решения','primary','',answered()===2?'':'disabled')}</div>`
}
const discussion=[
 ['А если я хочу просто читать длинную сессию?', 'Листай вниз. Шапка уйдёт с экрана, и на её месте появится ещё несколько строк переписки. Поле ввода останется доступным.'],
 ['Как потом вернуться к списку?', 'Коснись текста или чуть прокрути назад. Слева в шапке появится кнопка возврата. На iPad в этом же месте можно показать боковую панель.'],
 ['Что будет, если я открою карточку и начну читать историю?', 'В карточке шапка тоже уедет вверх. Если агент ждёт решения, кнопка отправки останется внизу. Так можно дочитать контекст и сразу ответить.'],
 ['А на раскрытом Duo?', 'В режиме книги список и переписка прокручиваются отдельно. В режиме ноутбука сверху виден разговор, снизу можно набрать ответ. При смене положения черновик сохраняется.'],
 ['Когда я смотрю ночные отчёты, приходится возвращаться к закрытым сессиям.', 'Открой «По расписанию» в списке сессий. Внутри найдёшь проверку за 02:00. Сам отчёт останется в истории, а продолжить обсуждение можно в новой сессии.'],
 ['И что происходит с ответами в документе?', 'Варианты можно менять до отправки. Даже если вернуться в чат, выбранные ответы сохранятся. После отправки решение доступно в материалах сессии.']
]
function transcript(id){
 const content={
  search:['Можно найти старые обсуждения прямо из Wiki?','Готово. Поиск теперь учитывает прошлые версии страниц. Проверила совпадения в заголовках и тексте.'],
  build:['Можно уже отдавать сборку на проверку?','Быстрая проверка прошла. Изменились экран подключений и восстановление сессии после потери сети.','<b>Проверено</b><p>Запуск приложения и вход в проект работают. Осталось проверить повторное подключение на устройстве.</p>'],
  policy:['Утром пришло много одинаковых сообщений. Давай уберём повторы.','Нашла 18 уведомлений об одной ошибке. Собрала два решения в документе.'],
  talk:['Как на iPad оставить больше места для диалога?','Список сессий можно свернуть. Тогда переписка займёт всю ширину, а кнопка слева вернёт список.'],
  cron:['Проверь ночную сборку и собери отчёт.','Сборка прошла. Все 42 проверки завершились успешно.','<b>02:00 — 02:14</b><p>Один тест повторился после разрыва соединения. Сборка доступна для проверки.</p>'],
  previous:['Проверь ночную сборку.','Сборка прошла. Проверки прошли без ошибок.']
 }[id]||[project.items[id][0],project.items[id][1]]
 const sent=project.sent[id]
 return `<div class="bubble">${safe(content[0])}</div><div class="byline">${icon('spark',16)} Астра</div>
 <p>${safe(content[1])}</p>${content[2]?`<div class="result">${content[2]}</div>`:''}
 ${id==='talk'?discussion.map(([q,a])=>'<div class="bubble">'+q+'</div><div class="byline">'+icon('spark',16)+' Астра</div><p>'+a+'</p>').join(''):''}
 ${sent?`<div class="bubble">${safe(sent)}</div><p>${id==='policy'?'Решения получены. Обновляю правила.':'Приняла ответ и продолжила работу.'}</p>${id==='policy'?btn('document',icon('doc')+'Посмотреть решения','soft lime'):''}`:''}
 ${(project.messages[id]||[]).map(t=>'<div class="bubble">'+safe(t)+'</div>').join('')}`
}
function composer(v){
 const text=v.drafts[v.id]||''
 return `<div class="composer">${tool('voice','mic','Диктовка','round glass')}<div class="entry glass"><textarea rows="1" placeholder="Сообщение агенту" aria-label="Сообщение агенту">${safe(text)}</textarea>
 ${btn('send',icon('send',18),'send','Отправить',text.trim()?'':'disabled')}</div></div>`
}
const panelButton=v=>v.pad?tool('panel','panel',v.panel?'Скрыть боковую панель':'Показать боковую панель','round glass panelButton'):''
function detail(v){
 const id=v.id,[title,sub,kind]=project.items[id]
 const ask=waiting().includes(id)
 const optional=id==='search'&&project.optional
 const lead=panelButton(v)+(v.document?tool('back','back','К сессии','round glass'):v.pad?'':tool('back','back','К списку','round glass'))
 const status=ask?'Ждёт ответа':kind==='closed'?'Закрыта':project.sent[id]?'В работе':kind==='done'?'Завершена':'В работе'
 return `<section class="detail"><div class="heading">${lead}<div class="headingText"><strong>${v.document?'Решения':safe(title)}</strong><small class="${ask?'amber':''}">${status}</small></div>
 ${tool('sheet:files','layers','Материалы сессии','round glass')}</div>
 ${v.document?documentView(v):`<div class="scroll chat" data-scroll="chat-${id}"><article>${transcript(id)}
 ${optional?`<div class="result"><p>Сохранить найденные страницы отдельной подборкой?</p>${btn('later','Пропустить','soft')}${btn('accept','Сохранить','soft lime')}</div>`:''}</article></div>
 <div class="actionArea">${decision(v)}${kind==='closed'?btn('resume','Продолжить в новой сессии'+icon('arrow',16),'primary'):ask?'':composer(v)}</div>`}</section>`
}
Object.assign(shapes,{minus:'M5 12h14'})
function modal(v){
 const name=v.sheet
 const draft=v.drafts.new||''
 const saved=project.sent[v.id]
 const files=(saved?group('Решения','<p>'+safe(saved)+'</p>'):'')+
   (v.id==='policy'?group('Документы',btn('openDoc',icon('doc',18)+'Правила уведомлений'+flex+icon('arrow',14),'cell')):'')
 const info=boardSheet(v)||{
  space:['Рабочее пространство',group('Mac Studio',btn('dismiss',icon('folder',18)+'clubmate'+flex+icon('check',18),'cell lime'))+
   group('Компьютеры',btn('sheet:connection',icon('display',18)+'Mac Studio'+flex+'<small>Подключён</small>'+icon('arrow',14),'cell')+btn('sheet:offline',icon('display',18)+'MacBook Air'+flex+'<small>Не в сети</small>'+icon('arrow',14),'cell'))],
  connection:['Mac Studio','<p>Соединение установлено. Активный проект — clubmate.</p>'+btn('sheet:space','К списку компьютеров','primary')],
  offline:['MacBook Air','<p>Нет связи. Проверь, что на Mac открыт Clubmate. Текущее подключение сохранено.</p>'+btn('sheet:space','Вернуться','primary')],
  inbox:['Входящие',group('Ждут ответа',waiting().map(id=>sessionRow(v,id)).join(''))+group('За ночь',sessionRow(v,'cron'))],
  files:['Материалы сессии',files||'<p>В этой сессии пока нет документов и принятых решений.</p>'],
  new:['Новая сессия',`<textarea rows="4" placeholder="Что поручить агенту?" aria-label="Поручение">${safe(draft)}</textarea><div class="line">${tool('voice','mic','Диктовка','round glass')}<small>clubmate</small>${flex}${btn('create','Начать сессию','primary','',draft.trim()?'':'disabled')}</div>`],
  voice:['Диктовка','<div class="record">'+icon('wave',26)+'Пример диктовки</div><p>Спроси у команды, как прошла ночная сборка.</p>'+row(btn('cancelVoice','Отмена','soft'),btn('insert','Вставить','primary'))]
 }[name]
 return `<div class="veil"><section class="sheet" role="dialog" aria-modal="true" aria-label="${info[0]}"><div class="line"><h2>${info[0]}</h2>${flex}${tool('dismiss','close','Закрыть','round glass')}</div>${info[1]}</section></div>`
}
const frame=v=>$(v.pad?'pad':'phone').firstElementChild
// The reading mode of the board: the app had it until card #78. The board has separate
// scroll views in its columns and keeps its own navigation above all of them.
const titleEnd=44,fold=52,enterBelowHeader=120,enterRun=40,leaveRun=24
const reducedMotion=matchMedia('(prefers-reduced-motion: reduce)')
function prepareHeaders(screen){
 for(const pane of screen.querySelectorAll('aside,.detail')){
   const scroll=pane.querySelector(':scope > .scroll')
   const parts=pane.querySelectorAll(':scope > :is(.heading,.listTop,.boardTop,.segments)')
   if(!scroll||!parts.length)continue
   const head=document.createElement('div')
   head.className='paneHeader'
   head.append(...parts)
   const title=scroll.querySelector('article h1')
   const label=head.querySelector('.headingText strong')
   if(title&&label&&pane.closest('#pad')){
     const inline=document.createElement('span')
     inline.className='inlineTitle'
     inline.textContent=' · '+title.textContent
     label.append(inline)
   }
   scroll.prepend(head)
   head.onfocusin=()=>revealHeader(pane)
   scroll.addEventListener('click',e=>{
     if(e.target.closest('button,a,input,textarea,summary,select,label')||!window.getSelection().isCollapsed)return
     revealHeader(pane)
   })
 }
}
function revealHeader(pane){
 pane.classList.remove('reading','minimal')
 if(pane.closest('#phone'))document.body.classList.remove('readingPhone')
 const scroll=pane.querySelector(':scope > .scroll')
 scroll.run=0
 scroll.previous=scroll.scrollTop
}
function revealReading(){
 for(const pane of $('stage').querySelectorAll('.reading'))revealHeader(pane)
}
reducedMotion.addEventListener('change',revealReading)
document.addEventListener('keydown',e=>{
 if(e.key==='Escape'&&!$('gallery').open&&!e.defaultPrevented)revealReading()
})
function compact(el){
 const pane=el.parentElement
 if(!el.firstElementChild?.classList.contains('paneHeader'))return
 const top=Math.max(0,Math.min(el.scrollTop,el.scrollHeight-el.clientHeight))
 const delta=top-el.previous
 el.previous=top
 const list=el.classList.contains('list')
 pane.classList.toggle('scrolled',top>=(list?fold:titleEnd))
 if(!delta)return
 el.run=el.run*delta>0?el.run+delta:delta
 if(top<fold||el.run<=-leaveRun){
   revealHeader(pane)
   return
 }
 if(!reducedMotion.matches&&top>=fold+(list?0:enterBelowHeader)&&el.run>=enterRun){
   pane.classList.add('minimal')
   if(list)return
   pane.classList.add('reading')
   // The prototype toolbar can move only on a single phone screen.
   if(mobile.matches&&pane.closest('#phone')&&!pose)document.body.classList.add('readingPhone')
 }
 if(pane.classList.contains('reading')){
   // Hiding the prototype toolbar can clamp the bottom of the scroll range.
   el.previous=el.scrollTop
   pane.style.setProperty('--progress',Math.min(1,Math.max(0,el.scrollTop/Math.max(1,el.scrollHeight-el.clientHeight))))
 }
}
function draw(v){
 if(!v.pad)document.body.classList.remove('readingPhone')
 const el=frame(v)
 const focus=el.contains(document.activeElement)?document.activeElement:null
 const selection=focus?.selectionStart
 const target=focus?.getAttribute('aria-label')
 const showList=v.pad?v.panel:!v.id
 el.innerHTML=clock(v.pad)+`<div class="split" ${v.sheet?'inert':''}>${v.area==='factory'?factoryView(v):(showList?sidebar(v):'')+(v.id?detail(v):'')}</div>`+(v.sheet?modal(v):'')
 if(!v.pad&&pose)duoLayout(v,el)
 prepareHeaders(el)
 if(v.area==='factory')restoreBoard(v,el)
 for(const scroll of el.querySelectorAll('.scroll')){
   const key=scroll.dataset.scroll
   scroll.scrollTop=v.offset[key]||0
   scroll.previous=scroll.scrollTop
   compact(scroll)
   scroll.onscroll=()=>{if(scroll.isConnected){v.offset[key]=scroll.scrollTop;compact(scroll)}}
 }
 el.querySelectorAll('[data-note]').forEach(note=>note.ontoggle=()=>{
   if(!note.isConnected)return
   if(note.open)v.expanded.delete('hide'+note.dataset.note)
   else v.expanded.add('hide'+note.dataset.note)
 })
 if(target&&selection!=null){
   const next=el.querySelector('[aria-label="'+target+'"]')
   next?.focus({preventScroll:true});next?.setSelectionRange(selection,selection)
 }
}
function fit(){
 document.body.classList.remove('readingPhone')
 const native=mobile.matches
 const mode=pose?'phone':native?(innerWidth<740||innerHeight<480&&innerWidth<960?'phone':'pad'):display
 if(pose)return fitDuo(native)
 $('stage').removeAttribute('data-pose')
 const both=mode==='both'
 const gap=both?24:0
 const width=$('stage').clientWidth
 const scale=native?1:Math.min(1,(width-gap)/(both?1555:mode==='phone'?404:1151))
 for(const v of views){
   const el=frame(v),box=el.parentElement
   box.hidden=!both&&mode!==box.id
   box.style.width=((v.pad?1151:404)*scale)+'px'
   box.style.height=((v.pad?828:858)*scale)+'px'
   el.style.transform='scale('+scale+')'
 }
}
function render(){
 $('jump').value=''
 $('mobileTheme').innerHTML=icon(light?'moon':'sun',19)
 $('devices').innerHTML=tabs({both:'Рядом',phone:'iPhone',pad:'iPad'},pose?'':display,'display')
 $('poses').value=$('mobilePose').value=pose
 $('scenes').innerHTML=tabs(Object.fromEntries(Object.entries(examples).map(([k,x])=>[k,x[0]])),scene,'demo')
 const menu=$('scenes'),item=menu.querySelector('[aria-pressed=true]')
 if(menu.scrollWidth>menu.clientWidth)menu.scrollLeft=item.offsetLeft-menu.offsetLeft-(menu.clientWidth-item.offsetWidth)/2
 $('theme').innerHTML=icon(light?'moon':'sun',19)
 $('stage').classList.toggle('light',light)
 $('caption').textContent=examples[scene][0]
 $('hint').textContent=pose?poses[pose].hint:examples[scene][1]
 fit();views.forEach(draw)
}
function open(v,id){
 v.area='agents';v.id=id;v.sheet='';v.fold=false;v.document=false;v.search=''
}
function create(v,text,source){
 if(!text.trim())return
 const id='new'+Object.keys(project.items).length
 project.items[id]=[text.trim(),source?'Продолжение · '+project.items[source][0]:'Агент работает…','live']
 project.personal.unshift(id);v.drafts.new='';open(v,id)
}
function act(v,action){
 const [a,k,j]=action.split(':')
 const field=v.sheet==='new'?'new':v.id
 if(!v.pad&&pose==='book'){
   if(['open','create','resume','openDoc'].includes(a)||a==='factory'&&['card','lane','page','add'].includes(k))v.rightHalf=true
   if(a==='tab')v.rightHalf=k==='factory'
 }
 switch(a){
 case 'duoLeft':case 'duoRight':v.rightHalf=a==='duoRight';break
 case 'factory':boardAction(v,k,j);break
 case 'tab':{
   if(!v.pad&&k!==v.area){v.id='';v.document=false}
   const compactBar=frame(v).querySelector('.minimal .bar')
   if(compactBar&&k===v.area){revealHeader(compactBar.parentElement);return}
   if(k==='factory'&&v.area==='factory')v.board=factoryState(!v.pad)
   if(k===v.area){v.offset['list-'+k]=0}
   v.area=k;v.search='';if(v.pad&&!v.id)v.id='build';break
 }
 case 'expand':if(v.expanded.has(k))v.expanded.delete(k);else v.expanded.add(k);break
 case 'open':open(v,k);break
 case 'panel':v.panel=!v.panel;break
 case 'back':if(v.document)v.document=false;else v.id='';break
 case 'fold':v.fold=!v.fold;break
 case 'sheet':v.sheet=k;break
 case 'dismiss':v.sheet='';break
 case 'pick':project.answers[k]=Number(j);break
 case 'custom':project.answers.short=project.answers.short==='custom'?null:'custom';break
 case 'answer':{
   const reply=project.answers.short==='custom'?v.drafts.custom?.trim():short[2+project.answers.short]
   if(reply)project.sent.build=reply
   break
 }
 case 'openDoc':open(v,'policy');v.document=true;break
 case 'document':v.document=true;break
 case 'submitDoc':
   project.sent.policy=questions.map((q,i)=>q[2+project.answers[i]]).join(' · ')
   for(const device of views)if(device.id==='policy')device.document=false
   break
 case 'resume':create(v,'Продолжим работу по теме «'+project.items[v.id][0]+'».',v.id);break
 case 'later':case 'accept':
   project.optional=false
   if(a==='accept')(project.messages.search??=[]).push('Сохрани подборку.')
   break
 case 'create':create(v,v.drafts.new||'');break
 case 'dictate':case 'voice':
   v.voiceKey=a==='dictate'?'new':field
   v.sheet='voice';break
 case 'insert':case 'cancelVoice':
   if(a==='insert')v.drafts[v.voiceKey]=[v.drafts[v.voiceKey],'Спроси у команды, как прошла ночная сборка.'].filter(Boolean).join(' ')
   v.sheet=v.voiceKey==='new'?'new':'';break
 case 'send':
   if(!v.drafts[v.id]?.trim())return
   ;(project.messages[v.id]??=[]).push(v.drafts[v.id]);v.drafts[v.id]='';break
 }
 views.forEach(draw)
 if(a==='custom')frame(v).querySelector('.custom')?.focus()
 if(action==='factory:new')frame(v).querySelector('[data-card-draft]')?.focus({preventScroll:true})
 if(a==='send'||a==='answer'||a==='submitDoc'){
   const log=frame(v).querySelector('.chat')
   if(log){log.scrollTop=log.scrollHeight;log.previous=log.scrollTop}
 }
 if(['create','insert','resume','send'].includes(a)||v.sheet==='new')frame(v).querySelector('.sheet textarea,.split:not([inert]) textarea')?.focus({preventScroll:true})
}
const owner=el=>views[el.closest('#pad')?1:0]
document.addEventListener('click',e=>{
 const action=e.target.closest('[data-act]')?.dataset.act
 if(e.target.classList.contains('veil'))return act(owner(e.target),'dismiss')
 if(!action)return
 const [a,k]=action.split(':')
 if(a==='display'){display=k;pose='';render()}
 else if(a==='demo')start(k)
 else act(owner(e.target),action)
})
$('stage').oninput=e=>{
 const v=owner(e.target)
 if(e.target.dataset.boardSearch!=null){filterBoard(v,e.target);return}
 if(e.target.type==='search'){
   v.search=e.target.value
   frame(v).querySelector('.results').innerHTML=rows(v)
 }else if(e.target.classList.contains('custom')){
   v.drafts.custom=e.target.value
   frame(v).querySelector('[data-act=answer]').disabled=!e.target.value.trim()
 }else if(e.target.dataset.cardDraft!=null){
   v.board.draft=e.target.value
   frame(v).querySelector('[data-act="factory:add"]').disabled=!e.target.value.trim()
 }else if(e.target.tagName==='TEXTAREA'){
   const fresh=v.sheet==='new'
   v.drafts[fresh?'new':v.id]=e.target.value
   frame(v).querySelector(fresh?'[data-act=create]':'[data-act=send]').disabled=!e.target.value.trim()
 }
}
$('stage').onkeydown=e=>{
 const v=owner(e.target)
 if(e.key==='Escape'&&v.sheet)act(v,'dismiss')
 if(e.key==='Enter'&&e.metaKey&&e.target.tagName==='TEXTAREA'){e.preventDefault();act(v,e.target.dataset.cardDraft!=null?'factory:add':e.target.classList.contains('custom')?'answer':v.sheet?'create':'send')}
}
$('theme').onclick=()=>{light=!light;render()}
$('reset').onclick=()=>start()
$('original').onclick=()=>{
 const sources=Object.entries({boardPhone:'Factory №59 · iPhone',boardScroll:'Factory №59 · Прокрутка',boardPad:'Factory №59 · iPad',boardRoot:'Factory №59 · Список досок'}).filter(([id])=>window.registry?.[id])
 $('refs').innerHTML=sources.concat(Object.entries({'C-Workspace':'iPhone · Agents','P-Question-Card':'Вопрос','P-Ask-Doc-Page':'Ask Document','Pad-Agents':'iPad · сессия','Pad-Ask-Doc':'iPad · документ'})).map(([key,title])=>
   `<figure><img alt="${title}" src="${window.registry?.[key]||'../../../build/design-registry/'+key+'.png'}"><figcaption>${title}</figcaption></figure>`).join('')
 $('gallery').showModal()
}
$('closeGallery').onclick=()=>$('gallery').close()
const mobile=matchMedia('(max-width:739px), (pointer:coarse) and (max-width:1440px)')
$('jump').innerHTML='<option disabled value="">Макет</option>'+Object.entries(examples).map(([id,[label]])=>'<option value="'+id+'">'+label+'</option>').join('')
$('jump').innerHTML+='<optgroup label="Просмотр"><option value="refs">Снимки приложения</option></optgroup>'
$('jump').onchange=e=>{
 if(e.target.value==='refs'){$('original').click();e.target.value=''}
 else if(e.target.value)start(e.target.value)
}
$('mobileTheme').onclick=$('theme').onclick
$('mobileRefs').onclick=$('original').onclick
$('full').innerHTML=icon('close',18)
$('full').onclick=()=>{
 const full=document.body.classList.toggle('full')
 $('full').innerHTML=full?'Макет':icon('close',18)
 $('full').setAttribute('aria-label',full?'Показать панель макета':'Скрыть панель макета')
}
function visibleHeight(){
 if(!window.visualViewport)return
 const size=window.visualViewport
 document.querySelector('main').style.setProperty('--visible',size.scale===1?size.height+'px':'100dvh')
}
window.visualViewport?.addEventListener('resize',visibleHeight)
visibleHeight()
window.addEventListener('resize',fit)
document.addEventListener('keydown',e=>{
 if(e.ctrlKey&&e.metaKey&&e.code==='KeyS'&&!$('pad').hidden&&!views[1].sheet&&!$('gallery').open){
   e.preventDefault();act(views[1],'panel')
 }
})
let pose=''
const poses={
 outer:{label:'Внешний экран',w:466,h:678,hint:'Действия и вкладки справа. Для сравнения раскрой Duo в режиме «Книга».'},
 book:{label:'Книга',w:951,h:669,hint:'Выбери сессию или карточку слева. Ответь справа. На узком экране проведи вбок между половинами.'},
 laptop:{label:'Ноутбук',w:669,h:951,hint:'Читай сверху, отвечай снизу. Смена положения сохраняет выбор и черновик.'}
}
for(const menu of [$('poses'),$('mobilePose')]){
 menu.innerHTML='<option value="">'+(menu.id==='poses'?'iPhone Duo':'Экран · Duo')+'</option>'+Object.entries(poses).map(([id,p])=>'<option value="'+id+'">Duo · '+(menu.id==='mobilePose'&&id==='outer'?'Сложен':p.label)+'</option>').join('')
 menu.onchange=()=>{pose=menu.value;views[0].rightHalf=null;render()}
}
start()
