// Local, deterministic state for the design review. No request leaves this page.
const $=id=>document.getElementById(id)
const shapes={
  arrow:'m9 6 6 6-6 6',back:'m15 6-6 6 6 6',down:'m6 9 6 6 6-6',
  plus:'M4 12h16M12 4v16',close:'m6 6 12 12M18 6 6 18',search:'M18 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0Zm-2 5 5 6',
  panel:'M3 4h18v16H3z M9 4v16',grid:'M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z',
  tray:'M3 13 7 5h10l4 8v6H3zM3 13h5l2 3h4l2-3h5',
  plan:'M9 5h12M9 12h12M9 19h12M3 5h1M3 12h1M3 19h1',
  clock:'M12 3a9 9 0 1 1-.01 0M12 7v5l3 2',

  question:'M21 11a9 8 0 0 1-9 8H8l-5 3 1-6a9 8 0 1 1 17-5ZM9.7 8.5a2.4 2.4 0 1 1 3.8 2c-1 .65-1.5 1-1.5 2M12 15.5h.01',
  approve:'M4 4h16v16H4z M8 12l3 3 5-6',merge:'M8 6a2 2 0 1 1-4 0 2 2 0 1 1 4 0ZM6 8v8m2 2a2 2 0 1 1-4 0 2 2 0 1 1 4 0ZM6 9q0 6 11 6h4m-4-4 4 4-4 4',
  alert:'M12 3 2 20h20ZM12 9v4m0 3h.01',play:'M12 3a9 9 0 1 1-.01 0M10 8l6 4-6 4z',
  check:'m4 12 5 5L20 6',done:'M21 12a9 9 0 1 1-9-9q3 0 5 1M8 12l3 3 10-10',
  doc:'M5 2h9l5 5v15H5zM14 2v6h5M9 12h6M9 16h6',
  sun:'M17 12a5 5 0 1 1-10 0 5 5 0 0 1 10 0M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1 1m12 12 1 1M5 19l1-1M18 6l1-1',
  moon:'M20 15A9 9 0 0 1 9 3a9 9 0 1 0 11 12Z',mic:'M9 5a3 3 0 0 1 6 0v6a3 3 0 0 1-6 0ZM5 10v1a7 7 0 0 0 14 0v-1m-7 8v4M9 22h6',
  thread:'M3 4h18v13H9l-5 4v-4H3ZM7 9h10M7 13h6',people:'M12 8a4 4 0 1 1-8 0 4 4 0 1 1 8 0ZM2 20a6 6 0 0 1 12 0M16 5q6 3 0 7m1 3q5 0 5 5',
  code:'m8 7-5 5 5 5m8-10 5 5-5 5M14 4l-4 16',term:'M3 4h18v16H3zM7 9l3 3-3 3m6 0h4',
  folder:'M2 6h8l2 2h10v12H2z',spark:'M11 3q0 9 9 9-9 0-9 9 0-9-9-9 9 0 9-9ZM19 2v6m-3-3h6',
  flag:'M5 21V4q4-3 8 0t7 0v10q-3 3-7 0t-8 0',more:'M5 12h.2M12 12h.2M19 12h.2'
}
const icon=(k,n=16)=>`<svg width="${n}" height="${n}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="${k==='more'?3:1.75}" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${shapes[k]}"/></svg>`
const safe=t=>String(t).replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;')
const btn=(a,t,c='',title='',attrs='')=>`<button data-act="${a}" class="${c}" ${title?`title="${title}" aria-label="${title}"`:''} ${attrs}>${t}</button>`
const flex='<span class="space"></span>'
const row=(a,b,c='')=>`<div class="row ${c}">${a}${flex}${b}</div>`
const link=(a,k,t)=>btn(a,icon(k)+t+flex+icon('arrow',14),'line')
const tabs=(list,value,action)=>Object.entries(list).map(([v,t])=>btn(action+':'+v,t,'','',`aria-pressed="${v===value}"`)).join('')
const devices={mac:'Mac',small:'800 pt',pad:'iPad',phone:'iPhone'}
const screens={board:'Борда',ask:'Вопрос',doc:'Ask Document',plan:'Переход',merge:'Слияние',block:'Остановка'}
const labels={board:'Карточки',team:'Команда',steps:'Процесс',journal:'Журнал'}
const ids={ask:55,doc:55,plan:58,merge:57,block:31,design:59,build:56}
const cards={
  55:['Объединить код трёх плагинов?','Ссылки на карточки','question','Ответить','ask'],
  58:['Передать задачу на планирование?','Ежедневное ретро команды','approve','Рассмотреть','plan'],
  57:['Объединить изменения с main?','Ревью большой карточки по частям','merge','Рассмотреть','merge'],
  31:['Слияние не удалось дважды','Разные ветки на одной доске','alert','Выбрать шаг','block'],
  59:['Упростить интерфейс борды','Дизайнер','play','Сравнивает макеты','design'],
  56:['Подключить другие редакторы','Разработчик','play','Собирает 8 частей','build']
}
const initial=()=>({sent:{},draft:{},pick:{},column:0,log:[],focus:55,expanded:false})
let state=initial(),view='board',mode=innerWidth<600?'phone':innerWidth<1000?'small':'mac'
let overlay='',side=mode==='mac',light=false,original=false,natural=false,receipt='',timer
const phone=()=>mode==='phone'
const pending=()=>[55,58,57].filter(id=>!state.sent[id])
const lanes=()=>[pending(),[59,56,...[55,58,31,57].filter(id=>state.sent[id])],state.sent[31]?[]:[31]]
const heads=['Ждут вас','В работе','Остановлено']
const sampleText={
 board:['Вопросы слева, работа в центре, остановки справа','Открой любую карточку. Тонкая линия показывает фокус. Внутри вопроса выбор можно изменить до отправки.','Открыть вопрос','ask'],
 ask:['Один вопрос и одно место для ответа','Выбери вариант или продиктуй свой. Переписка доступна отдельно. Если не хватает данных, открой сравнение в Ask Document.','К сравнению','doc'],
 doc:['Варианты рядом с последствиями','Выбор и комментарий сохраняются при возврате к вопросу. Кнопка внизу отправляет их вместе.','К переходу','plan'],
 plan:['До утверждения видна цена решения','Условия первого запуска стоят над отчётом. На кнопке написано, на какой этап перейдёт задача.','К слиянию','merge'],
 merge:['Кто решит и когда','Срок, ветка, объём изменений и ограничения видны до утверждения. В макете слияние только имитируется.','К остановке','block'],
 block:['У остановки есть следующий шаг','Показана причина и последнее решение. Можно выбрать этап, на который вернётся карточка.','На борду','board']
}
function caption(){
 const ref=reference()
 const [title,note,next,to]=sampleText[view]||['Работа команды','Подробности открываются на месте. Вернись к доске, чтобы увидеть остальные задачи.','На борду','board']
 $('why').textContent=original?ref.alt:phone()&&view==='board'?'Три колонки под рукой':title
 $('hint').textContent=original?'Снимок приложения из материалов №59. Вернись к предложению, чтобы попробовать действия.':
   view==='board'&&phone()?'Нажми заголовок или смахни в сторону. Счётчики остаются на виду. Вопрос, переход и слияние открываются из первой колонки.':note
 $('try').innerHTML=original?btn('after','К макету '+icon('arrow',13)):btn('go:'+to,next+' '+icon('arrow',13))
}
function sidebar(){
 return `<aside>${row('<i class="lights"></i>'+btn('side',icon('panel'),'bare','Скрыть список · ⌃⌘S')+'<b>Factory</b>',btn('search',icon('search'),'bare','Поиск'))}
 ${btn('new',icon('plus')+'Новая карточка','navitem')}
 <div class="group">Все доски</div>
 ${btn('lane:0',icon('tray')+'Ждут вас'+flex+'<b class="amber">'+pending().length+'</b>','navitem')}
 ${btn('lane:2',icon('alert')+'Остановлено'+flex+'<b class="red">'+lanes()[2].length+'</b>','navitem')}
 <div class="group">Доски</div>
 ${btn('boardHome',icon('grid')+'Борда'+flex+icon(state.expanded?'down':'arrow',12),'navitem current','','aria-expanded="'+state.expanded+'"')}
 ${state.expanded?lanes().flat().map(id=>btn('card:'+id,'<span>№'+id+'</span>'+(id===59||id===56?cards[id][0]:cards[id][1]),'navitem sub '+(ids[view]===id?'here':''))).join(''):''}

 </aside>`
}
function dock(){
 if(phone())return `<div class="tabs">${[['spark','Агенты'],['grid','Factory'],['plan','Бэклог'],['doc','Вики'],['more','Ещё']].map(([k,t])=>`<span>${icon(k,19)}${t}</span>`).join('')}</div>`
 if(mode==='pad')return ''
 return `<div class="dock"><b>clubmate</b>${icon('down',12)}${icon('folder')}${btn('new',icon('plus',17),'bare','Быстрый ввод')}${icon('spark')}<span>${icon('grid')}</span>${icon('code')}${icon('term')}${icon('more')}${flex}
 ${btn('lane:0',icon('tray',14)+'Ждут вас · '+pending().length,'bare amber')}${btn('keys','⌘/','bare','Клавиши')}</div>`
}
function titlebar(){
 const n=ids[view]
 const panel=side||phone()?'':btn('side',icon('panel',17),'bare','Открыть список · ⌃⌘S')
 const left=(!side&&['small','mac'].includes(mode)?'<i class="lights"></i>':'')+panel
 if(n){
   const parent=view==='doc'?'ask':'board'
   return row(left+btn('go:'+parent,icon('back',15)+(parent==='ask'?'Вопрос':'Борда'),'bare crumb')+
    `<span class="number">№${n}</span><b class="short-title">${cards[n][1]}</b>`,btn('details',icon('more',18),'bare','Сведения о карточке'),'titlebar')
 }
 return row(left+(phone()?btn('side',icon('panel',17),'bare','Доски'):'')+'<b class="board-title">Борда</b>'+
   `<div class="inner-tabs">${tabs(labels,view,'go')}</div>`,(side?'':btn('search',icon('search'),'bare','Найти карточку')+btn('new',icon('plus',19),'bare','Новая карточка'))+btn('menu',icon('more',18),'bare','Разделы'),'titlebar')
}
function tile(id,col){
 const [title,subject,,call]=cards[id], focus=id===state.focus
 const busy=col===1
 const detail=id===57?icon('clock',13)+'В 13:26 решит ИИ':id===58?'Только вы':''
 const live=state.sent[id]||call
 const text=busy?`<span class="task-title">${state.sent[id]?subject:title}</span>
   <span class="meta">№${id}${state.sent[id]?'':' · '+subject}</span>
   <span class="activity"><i></i>${safe(live)}</span>`:
   `<span class="task-title">${title}</span><span class="meta">№${id} · ${subject}</span>
   <span class="call">${id===57||id===58?'<small>'+detail+'</small>':''}${flex}<span class="cta">${call}${icon('arrow',13)}</span></span>`
 return btn('card:'+id,text,'tile '+(focus?'chosen':''),'',`data-card="${id}"`)
}
function board(){
 const lists=lanes()
 const selector=lists.map((items,i)=>btn('lane:'+i,heads[i]+' <b>'+items.length+'</b>','tone'+i,'',`aria-pressed="${state.column===i}"`)).join('')
 return `<div class="lane-tabs">${selector}</div>
 <div id="lanes">${lists.map((items,i)=>`<section class="lane tone${i}">
   <div class="lane-head">${icon(['tray','play','alert'][i],17)}${heads[i]}<span>${items.length}</span></div>
   ${items.map(id=>tile(id,i)).join('')||'<div class="empty">'+icon('done',19)+(i?'Остановок нет':'Все ответы отправлены')+'</div>'}
 </section>`).join('')}</div>
 ${btn('archive',icon('arrow',13)+icon('done',16)+'Завершено <span>52</span>','archive')}`
}
const radio=(index,t,sub='')=>btn('pick:'+index,`<i></i><span><b>${t}</b>${sub?'<small>'+sub+'</small>':''}</span>`,'choice','',`aria-pressed="${state.pick[ids[view]]===index}"`)
const field=(key,ph)=>`<div class="field"><textarea rows="2" data-draft="${key}" aria-label="${ph}" placeholder="${ph}">${safe(state.draft[key]||'')}</textarea>${btn('mic',icon('mic',18),'bare','Пример диктовки')}</div>`
const fold=(title,text,extra='')=>`<details class="fold"><summary>${icon('arrow',14)}${title}${flex}<span>${extra}</span></summary><div>${text}</div></details>`
const lead=(kind,title,desc,tone='amber')=>`<div class="eyebrow ${tone}">${kind}</div><h2>${title}</h2><p>${desc}</p>`
const submit=(t,off=false)=>btn('commit',t,'primary','',off?'disabled':'')
const bar=(left,right)=>row(left,right,'actionbar')
const answerLabels=['Один общий пакет','Общий список','Свой ответ']
function answerReady(){
 const i=state.pick[55]
 return i!==undefined&&(i!==2||!!state.draft.custom?.trim())
}
function question(doc){
 const top=doc?lead('Ask Document · 1 вопрос','Что изменится для трёх плагинов?','Пример одной правки. Сравним, в скольких местах придётся менять правило открытия карточки.'):
   lead('Вопрос от команды',cards[55][0],'Три плагина открывают одну карточку по-разному. Список уже общий. Осталось решить, где хранить правила обновления и открытия.')
 const chart=`<div class="compare-chart">${row('Общий пакет','<i></i><strong>1 место</strong>')}${row('Только список','<i></i><strong>3 места</strong>')}</div>
 <p>В первом случае потребуется новый пакет. Во втором сейчас меньше работы, зато следующую правку придётся повторить трижды.</p>`
 const picks=radio(0,'Один общий пакет <em>Рекомендую</em>',doc?'':'Список, обновление и открытие меняются в одном месте.')+
   radio(1,'Общим оставить только список',doc?'':'Правок сейчас меньше. Остальной код останется в трёх плагинах.')+
   radio(2,'Свой ответ')+(state.pick[55]===2?field('custom','Что передать агенту?'):'')
 const memo='<label>Комментарий к решению</label>'+field('memo','Что ещё учесть?')
 const extra=doc?memo:(state.draft.memo?.trim()?memo:'')+
   link('go:doc','doc','Запросить сравнение в документе')+
   fold('Материалы','План реализации · Ссылки на карточки<br>Последнее решение · Дизайн согласован в 08:33','2 документа')
 return [top+(doc?chart:'')+'<div class="choices">'+picks+'</div>'+extra,
   bar(doc?btn('go:ask','К вопросу','secondary'):btn('thread',icon('thread')+'В переписку','ghost'),submit('Отправить ответ',!answerReady()))]
}
function gate(merge){
 const top=merge?lead('Слияние · решение',cards[57][0],'Если не ответить до <strong>13:26</strong>, решение перейдёт к ИИ-агенту Opus. Он сможет одобрить слияние или вернуть задачу.'):
   lead('Следующий этап · решаете только вы',cards[58][0],'Дизайн ежедневного ретро готов. После утверждения разработчик составит план реализации.')
 const body=merge?`
   ${link('diff','code','67 файлов　+2710　−528')}
   <h3>Что изменится</h3><p>Большую карточку можно проверять по частям. Общий обзор всех изменений сохранится.</p>
   <h3>До слияния</h3><p>Сначала нужно обновить diffview.nvim. Для карточек №47 и №54 возможны конфликты.</p>
   <h3>После обновления</h3><p>Потребуется перезапустить Neovim.</p>
   ${fold('Проверки и ограничения','QA проверила основные сценарии. VoiceOver и повторную отправку открытого заново комментария не проверяли. Счётчик комментариев иногда обновляется при смене вкладки.')}
   ${fold('Порядок слияния','Обновить diffview.nvim, затем Clubmate. После этого закрыть задачу №2466.')} `:`
   ${link('preview','doc','Макет ежедневного ретро')}
   <h3>Что увидит команда</h3><p>На доске появится одна строка с итогами дня. Каждый итог можно раскрыть и посмотреть, что решили агенты.</p>
   <h3>Важно до утверждения</h3><p>В первую ночь у каждого из двух разработчиков может остаться около 23 из 64 уроков. Очистку можно отменить целиком.</p>
   <div class="cost">${row('День как 23 декабря','<b>$96,80 → $34</b>')}${row('Тихий день · 3 карточки','<b>$7–9 → $18</b>')}<small>Оценка расходов на API до и после изменения.</small></div>
   ${fold('Подробности реализации','Понадобятся два внутренних модуля для обсуждения итогов и очистки уроков. В первую ночь учитываются только карточки, завершённые после обновления.')}`
 return [top+body,bar(btn('discuss','Обсудить','ghost')+btn('return','Вернуть','secondary'),submit(merge?'Запустить слияние':'На планирование'))]
}
function stuck(){
 return [lead('Остановлено · слияние','Слияние не удалось дважды','Вы одобрили слияние в 12:29. Сессия завершилась без слияния. Карточка остановлена до выбора следующего шага.','red')+
   '<h3>Куда вернуть карточку?</h3>'+radio(0,'Разработчику','Проверить причину отказа и подготовить исправление.')+
   radio(1,'На проверку','Повторно проверить результат перед слиянием.')+
   fold('Последнее решение','Слияние одобрено. Повторный запуск автоматически не выполняется.','12:29'),
   bar(btn('thread','Обсудить','ghost'),submit('Переместить',state.pick[31]===undefined))]
}
function detail(){
 const id=ids[view],c=cards[id]
 let contents
 if(state.sent[id]){
   const next=pending()[0]
   contents=[lead('Решение принято',c[1],safe(state.sent[id]),'good')+
     (state.draft.memo&&id===55?'<p>'+safe(state.draft.memo)+'</p>':'')+
     '<div class="notice">Демо · реальные карточки и сообщения не изменились.</div>',
     bar(btn('go:board','На борду','secondary'),next?btn('card:'+next,'Следующий вопрос','primary'):'')]
 }else if(id===55)contents=question(view==='doc')
 else if(id===57||id===58)contents=gate(id===57)
 else if(id===31)contents=stuck()
 else contents=[lead('В работе · '+c[1],c[0],c[3]+'. Ответ не нужен.','')+
   fold('Последнее действие',id===59?'Сравнивает колонки на узком экране и телефоне.':'Проверяет совместимость частей редактора.')+
   fold('Ход работы',id===59?'Шаг 4 из 16 · Дизайн':'Шаг 10 из 16 · Разработка'),
   bar(btn('thread','В переписку','secondary'),btn('go:board','На борду','ghost'))]
 return `<div class="read"><article>${contents[0]}</article></div>${contents[1]}`
}
function section(){
 const rows=view==='journal'?[...state.log,'12:29 · №31 · Слияние одобрено','08:33 · №55 · Дизайн согласован']:
   view==='team'?['Дизайнер · Упрощает борду','Разработчик · Подключает редакторы','Аналитик · Подготовил итог проверки','Opus · Резервный ИИ-агент для решения по №57']:
   ['01　Анализ задачи','02　Архитектура и дизайн','03　Утверждение и планирование','04　Разработка и проверка','05　Слияние и завершение']
 return '<div class="read"><article><h2>'+labels[view]+'</h2>'+rows.map(t=>'<div class="section-row">'+safe(t)+'</div>').join('')+btn('go:board','На борду','secondary')+'</article></div>'
}
function overlayBody(){
 const id=ids[view]
 const dialog=(title,body)=>`<div class="veil" data-dismiss><div role="dialog" aria-modal="true" aria-label="${title}" class="sheet">
   ${row('<h3>'+title+'</h3>',btn('close',icon('close'),'bare','Закрыть'))}${body}</div></div>`
 if(overlay==='search')return dialog('Найти карточку','<input id="query" placeholder="Название или номер…" aria-label="Поиск"><div class="results">'+
   Object.entries(cards).map(([v,c])=>link('card:'+v,c[2],'№'+v+' · '+c[1])).join('')+'<p id="none" hidden>Ничего не найдено</p></div>')
 if(overlay==='archive')return dialog('Завершено · 52','<p>Последние три карточки в примере</p>'+['Документы карточки','Кнопка обсуждения','Проверка правок по частям'].map(t=>fold(t,'Работа завершена. Итог доступен в журнале.')).join(''))
 if(overlay==='keys')return dialog('Клавиши','<p>← →　Сменить колонку<br>↑ ↓　Выбрать карточку<br>Enter　Открыть карточку<br>Esc　Назад<br>⌃⌘S　Список досок</p>')
 if(overlay==='menu')return dialog('Борда',Object.keys(labels).map((v,i)=>link('go:'+v,['grid','people','plan','clock'][i],labels[v])).join('')+link('keys','term','Все клавиши'))
 if(overlay==='details')return dialog('№'+id+' · Карточка','<p>'+cards[id][1]+'</p>'+link('thread','thread','Переписка')+link('go:journal','clock','Журнал')+link('go:steps','plan','Этапы работы'))
 if(overlay==='diff')return dialog('Изменения · №57','<p>67 файлов · +2710 −528 строк</p><div class="section-row">Проверка каждой части отдельно</div><div class="section-row">Общий обзор всех частей</div><p>В примере показана сводка. В приложении здесь открывается сравнение кода.</p>')
 if(overlay==='preview')return dialog('Ежедневное ретро','<p>Пример сводки · 23 декабря</p>'+fold('Решения команды','Команда обсудила повторяющиеся проблемы. Согласованные решения сохранены.','3')+fold('Открытые темы','Вернуться к обсуждению завтра.','2')+fold('Уроки после очистки','Оценка для всей команды. Очистку можно отменить.','239 из 410'))
 const [t,p,action]={
   new:['Новая карточка','Опиши идею текстом или голосом.','Создать'],
   thread:['В переписку','Комментарий к карточке не заменяет ответ на вопрос.','Отправить'],
   discuss:['Обсудить с агентом','Отдельный разговор. Решение останется за тобой до истечения срока, если он задан.','Начать'],
   return:['Вернуть на доработку','Что нужно изменить перед повторной проверкой?','Вернуть']
 }[overlay]
 const key=overlay==='new'?'new':overlay+(id||'')
 return dialog(t,'<p>'+p+'</p>'+field(key,'Напиши или продиктуй…')+
   row(btn('close','Отмена','ghost'),btn('confirm',action,'primary','',state.draft[key]?.trim()?'':'disabled')))
}
function reference(){
 if(mode==='pad'||phone()&&view!=='board')return null
 const key=view==='board'?(phone()?'phone':mode==='small'?'small':'board'):({ask:'55',merge:'57',plan:'58'})[view]
 if(!key)return null
 return $('references').content.querySelector('[data-ref="'+key+'"]')
}
function fit(){
 const dims={mac:[1120,686],small:[800,668],phone:[375,812],pad:[810,940]}
 const [w,h]=dims[mode],available=$('stage').clientWidth
 const extra=phone()&&available>760&&!natural
 $('stage').classList.toggle('beside',extra)
 const f=natural?1:Math.min(1,(available-(extra?364:0))/w)
 const ref=original?$('app').querySelector('img'):null
 const actualH=ref?.naturalWidth?w*ref.naturalHeight/ref.naturalWidth:h
 $('app').style.cssText=`width:${w}px;height:${actualH}px;transform:scale(${f})`
 $('frame').style.cssText=`width:${w*f}px;height:${actualH*f}px`
 $('zoom').textContent=natural?'Вписать':'1:1'
}
function draw(){
 const app=$('app'),ref=reference()
 original=original&&!!ref
 $('devices').innerHTML=tabs(devices,mode,'mode')
 $('views').innerHTML=tabs(screens,view,'go')
 $('compare').hidden=!ref
 document.querySelectorAll('[data-original]').forEach(b=>b.setAttribute('aria-pressed',(b.dataset.original==='yes')===original))
 $('theme').innerHTML=icon(light?'moon':'sun',18)
 $('theme').disabled=original
 $('theme').setAttribute('aria-label',light?'Тёмная тема':'Светлая тема')
 caption()
 app.className=[mode,light?'light':'',side?'has-side':'',original?'original':''].join(' ')
 if(original){
   const img=ref.cloneNode()
   img.onload=fit
   app.replaceChildren(img)
   fit()
   return
 }
 const drawer=side&&mode!=='mac'
 const status=phone()?'<div class="status">12:20'+flex+'<i></i> Wi-Fi　▰</div>':''
 const content=view==='board'?board():ids[view]?detail():section()
 const showDock=!phone()||view==='board'||!ids[view]
 app.innerHTML=status+`<div class="shell">${drawer?btn('side','','scrim','Закрыть список'):''}${side?sidebar():''}
   <div class="pane">${titlebar()}${content}</div></div>${showDock?dock():''}
   ${overlay?overlayBody():''}${receipt?'<div role="status" class="toast">'+safe(receipt)+'</div>':''}`
 fit()
 if(drawer)app.querySelector('.pane').inert=true
 if(phone()&&$('lanes')){
   const el=$('lanes')
   el.scrollLeft=el.clientWidth*state.column
   el.onscroll=()=>{
     if(!el.isConnected)return
     const column=Math.max(0,Math.min(2,Math.round(el.scrollLeft/el.clientWidth)))
     if(column!==state.column){
       state.column=column
       state.focus=lanes()[column][0]
       el.querySelectorAll('.tile').forEach(t=>t.classList.toggle('chosen',Number(t.dataset.card)===state.focus))
     }
     document.querySelectorAll('.lane-tabs button').forEach((b,i)=>b.setAttribute('aria-pressed',i===state.column))
   }
 }
 if(overlay){
   app.querySelector('.shell').inert=true
   app.querySelector('.dock')?.setAttribute('inert','')
   const sheet=app.querySelector('.sheet')
   const first=sheet.querySelector('input,textarea')||sheet.querySelector('button')
   first.focus({preventScroll:true})
 }
}
function notify(text){
 receipt=text
 timer=setTimeout(()=>{receipt='';document.querySelector('.toast')?.remove()},2600)
}
function go(next){
 view=next
 overlay=''
 if(mode!=='mac')side=false
 if(ids[next]){
   state.focus=ids[next]
   state.column=lanes().findIndex(l=>l.includes(state.focus))
 }
}
function commit(){
 const id=ids[view]
 if(!id||state.sent[id]||id===55&&!answerReady()||id===31&&state.pick[id]===undefined)return
 state.sent[id]={
   55:'Отправлено · '+(state.pick[55]===2?state.draft.custom:answerLabels[state.pick[55]]),
   58:'Передано на планирование',57:'Слияние запущено',31:state.pick[31]===0?'Возвращено разработчику':'Передано на проверку'
 }[id]
 state.log.unshift('№'+id+' · '+state.sent[id])
 state.focus=pending()[0]||59
 state.column=pending().length?0:1
}
function act(value,dictationField){
 const [a,v]=value.split(':')
 clearTimeout(timer)
 receipt=''
 if(a==='mode'){mode=v;side=mode==='mac';overlay='';natural=false}
 else if(a==='go'){original=false;go(v)}
 else if(a==='side'){side=!side}
 else if(a==='boardHome'){
   if(view==='board')state.expanded=!state.expanded
   else go('board')
 }
 else if(a==='lane'){
   state.column=Number(v)
   state.focus=lanes()[state.column][0]
   go('board')
 }
 else if(a==='card')go(cards[v][4])
 else if(a==='pick'){
   state.pick[ids[view]]=Number(v)
   const scroll=document.querySelector('.read').scrollTop
   draw()
   document.querySelector('.read').scrollTop=scroll
   const pick=document.querySelector('.choice[aria-pressed=true]')
   const focus=Number(v)===2?document.querySelector('textarea'):pick
   focus?.focus({preventScroll:true})
   if(focus&&focus.getBoundingClientRect().bottom>document.querySelector('.read').getBoundingClientRect().bottom)focus.scrollIntoView({block:'nearest'})
   return
 }
 else if(a==='commit')commit()
 else if(a==='close')overlay=''
 else if(a==='after')original=false
 else if(a==='mic'){
   const el=dictationField
   if(!el)return
   const example=overlay==='new'?'Добавить поиск по открытым вопросам.':overlay?'Покажите пример для узкого окна.':'Проверьте открытие карточки на телефоне.'
   el.setRangeText(example,el.selectionStart,el.selectionEnd,'end')
   el.dispatchEvent(new Event('input',{bubbles:true}))
   el.focus({preventScroll:true})
   return
 }
 else if(a==='confirm'){
   const id=overlay==='new'?null:ids[view],key=overlay+(id||'')
   if(!state.draft[key]?.trim())return
   if(overlay==='return'){
     state.sent[id]='Возвращено на доработку'
     state.column=1
   }
   state.log.unshift((id?'№'+id+' · ':'')+state.draft[key].trim())
   notify(({new:'Пример карточки добавлен в журнал',thread:'Комментарий в журнале',discuss:'Обсуждение начато',return:'Карточка возвращена'})[overlay])
   delete state.draft[key]
   overlay=''
 }
 else overlay=a
 draw()
}
document.addEventListener('click',e=>{
 const b=e.target.closest('button')
 if(e.target.hasAttribute('data-dismiss'))return act('close')
 if(!b)return
 if(b.dataset.act)return act(b.dataset.act,b.closest('.field')?.querySelector('textarea'))
 if(b.dataset.original){original=b.dataset.original==='yes';overlay=''}
 if(b.id==='theme')light=!light
 if(b.id==='zoom'){natural=!natural;fit();return}
 if(b.id==='reset'){state=initial();go('board');side=mode==='mac';original=false;receipt='';natural=false}
 draw()
})
$('app').addEventListener('input',e=>{
 const el=e.target
 if(el.id==='query'){
   const q=el.value.trim().toLowerCase()
   let any=false
   document.querySelectorAll('.results button').forEach(b=>{
     const id=b.dataset.act.split(':')[1]
     b.hidden=!(b.textContent+' '+cards[id][0]).toLowerCase().includes(q)
     any||=!b.hidden
   })
   $('none').hidden=any
 }else if(el.dataset.draft){
   state.draft[el.dataset.draft]=el.value
   const target=overlay?'.sheet .primary':'.actionbar .primary'
   document.querySelector(target).disabled=overlay?!el.value.trim():!answerReady()
 }
})
document.addEventListener('keydown',e=>{
 if(e.isComposing||original)return
 if(e.key==='Escape'){
   if(overlay)return act('close')
   if(side&&mode!=='mac')return act('side')
   if(view!=='board')return act(view==='doc'?'go:ask':'go:board')
 }
 if(overlay||e.target.matches('textarea,input'))return
 if(e.ctrlKey&&e.metaKey&&e.code==='KeyS'){e.preventDefault();return act('side')}
 if(view!=='board'||(side&&mode!=='mac'))return
 if(e.key==='Enter'&&state.focus&&(e.target===document.body||e.target.matches('.tile'))){e.preventDefault();return act('card:'+state.focus)}
 if(!e.key.startsWith('Arrow'))return
 e.preventDefault()
 const delta=['ArrowLeft','ArrowUp'].includes(e.key)?-1:1
 if(['ArrowRight','ArrowLeft'].includes(e.key))return act('lane:'+Math.max(0,Math.min(2,state.column+delta)))
 const lane=lanes()[state.column]
 if(!lane.length)return
 state.focus=lane[Math.max(0,Math.min(lane.length-1,lane.indexOf(state.focus)+delta))]
 draw()
 document.querySelector('.chosen')?.scrollIntoView({block:'nearest'})
})
window.addEventListener('resize',fit)
draw()
