// The portable demo has example events and documents. The local preview never reads transcripts.
window.macLibrary=(()=>{
const bellIcon='<svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"><path d="M5 10a7 7 0 1 1 14 0c0 5 2 5 2 7H3c0-2 2-2 2-7M10 20q2 3 4 0"/></svg>'
 const bell=()=>btn('inbox',bellIcon,'bare mac-bell','Уведомления')
 const trigger=()=>btn('materials',icon('doc',15)+'<span>Материалы</span>','bare materials','Решения и документы сессии')
 const group=(title,body)=>`<section class="library-group"><small>${title}</small>${body}</section>`
 const documents=[
  ['Как устроен список сессий','Мои сессии остаются в начале списка. Запуски борды сгруппированы по карточке. Задания по расписанию показывают последний запуск и сохраняют историю предыдущих.','Открой «По расписанию» и выбери задание. Закрытый запуск можно прочитать, а доступную для продолжения сессию — открыть повторно.'],
  ['Навигация на Mac','Внизу остаются Agents, Factory, Wiki, Backlog и терминал. Подпись видна только у активного раздела.','Нажми на имя рабочего пространства для перехода в Home, на стартовую страницу или в настройки. Значок папки открывает список директорий.']
 ]
 const decisions=['Свернуть недавно закрытые сессии и расписание при первом открытии','Подписать только выбранный раздел в футере']
 function history(c){
   if(!c.main)return ''
   return `<details class="action-log session-source"><summary>${icon('arrow',14)}Ранее в беседе · пример</summary>
   ${decisions.map((d,i)=>`<div id="origin${i}"><p>${safe(d)}</p>${btn('reader:'+i,icon('doc')+documents[i][0],'bare')}</div>`).join('')}</details>`
 }
 function materials(c,questions,link){
   const choices=[],docs=[]
   if(c.main){
     decisions.forEach((text,i)=>choices.push(link('origin:'+i,'check',text,documents[i][0])))
     documents.forEach(([title],i)=>docs.push(link('reader:'+i,'doc',title,'Заметка · пример')))
   }
   if(c.example){
     const sent=c.phase==='later'
     if(sent||c.phase==='doc'&&!c.requestedDoc)questions.forEach(([q],i)=>{
       if(c.answers[i]&&(sent||i===0))choices.push(link('origin:'+i,'check',c.answers[i],q))
     })
     if(c.phase==='doc')docs.push(link('doc','doc','Как доставлять уведомления','Ask Document · ждёт ответа'))
     if(sent)docs.push(link('reader:answers','doc','Как доставлять уведомления','Ask Document · ответы отправлены'))
     if(c.published)docs.push(link('article:'+c.published,'doc','Правила доставки уведомлений','Wiki'))
   }
   if(c.task)docs.push(link('task:'+c.task,'plan','Задача №'+c.task,'Backlog'))
   return group('Решения · '+choices.length,choices.join('')||'<p>Принятых решений пока нет.</p>')+
     group('Документы · '+docs.length,docs.join('')||'<p>Здесь появятся документы этой сессии.</p>')
 }
 function reader(id,c,brief){
   const [title,first,second]=documents[id]||['Как доставлять уведомления']
   const body=id==='answers'?brief(c):`<p>${first}</p><p>${second}</p>`
   return [title,body+row(btn('materials',icon('back')+'Все материалы','bare'),btn('origin:'+(id==='answers'?0:id),'К сообщению','secondary'))]
 }
 function origin(c,id){
   const log=document.querySelector('#body .log')
   const source=log.querySelector('.session-source')
   if(source)source.open=true
   const target=source?$('origin'+id):log.querySelectorAll('.decision-receipt p')[id]||log.querySelector('.receipt')
   if(!target)return
   target.scrollIntoView({block:'center'})
   target.classList.add('origin-flash')
 }
 function notifications(w,waiting,link){
   const filter=w.noteFilter||'all'
   const matches=id=>filter==='all'||filter===id
   const opts={all:'Все',ask:'Вопросы',error:'Ошибки',done:'Завершённые'}
   const menu=`<select id="noteFilter" aria-label="Тип уведомлений">${Object.entries(opts).map(([k,v])=>`<option value="${k}" ${filter===k?'selected':''}>${v}</option>`).join('')}</select>`
   const needs=w.chats.filter(waiting).map(c=>link('chat:'+c.id,c.phase==='doc'?'doc':'question',c.title,c.phase==='doc'?'Ask Document · согласовать доставку':c.permission?'Разрешить запуск тестов?':'Где считать лимит?'))
   needs.push(link('boardCard','grid','Дизайн борды','Factory · №59 · требуется решение'))
   const fold=(key,name,n,body)=>`<details class="note-fold"><summary>${icon(key,15)}${name}${flex}<b>${n}</b>${icon('arrow',13)}</summary>${body}</details>`
   const past=(matches('done')?fold('check','Завершено',47,'<p>Примеры завершённых сессий</p>'+link('chat:4','check','Причина остановки','Сегодня · 16:40')+link('chat:3','check','Возврат из документа','Сегодня · 15:23')):'')+
     (matches('ask')?fold('question','Закрытые запросы',29,'<p>Примеры ответов</p><p>Запуск тестов · разрешено один раз</p><p>Обновление Wiki · отклонено</p>'):'')+
     (matches('error')?fold('alert','Land review · ошибка',5,[0,1,2,3,4].map((i)=>`<p>Проверка изменений · попытка ${5-i} · ${55+i} мин назад</p>`).join('')+btn('view:gates','Открыть Land gates'+icon('arrow',13),'bare'))+
     `<div class="note-error">${icon('alert',15)}Child outcomes · collect${flex}<small>58 мин</small></div><p>Завершилось с ошибкой</p>`:'')
   return ['Уведомления',(matches('ask')?group('Ждут вас · '+needs.length,needs.join('')):'')+group('Ранее сегодня · примеры',past),menu]
 }
 return {bell,trigger,history,materials,reader,origin,notifications}
})()
