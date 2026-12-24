// The same window serves app preferences and the current workspace.
window.macSettings=(()=>{
const pages={
   local:['Этот Mac','desktop'],project:['Рабочее пространство','folder'],
   agents:['Agents','spark'],voice:['Голос','mic'],code:['Код и терминал','code'],
   font:['Текст и вид','type'],awake:['Режим сна','moon'],remote:['iPhone и iPad','mobile'],
   secret:['Секреты','key'],privacy:['Приватность','lock'],keys:['Сочетания клавиш','command'],plugins:['Плагины','grid']
 }
 const sections={
   folders:['Папки','Folders','Папки проекта и открытые сессии','folder'],
   cron:['Расписание','Cron','Задания и история запусков','clock'],
   graph:['Графы агентов','Graphs','Шаги, исполнители и условия переходов','merge'],
   gates:['Условия слияния','Land gates','Проверки перед слиянием в ветку','shield'],
   hooks:['Обработчики событий','Hooks','Команды до и после действий агента','code'],
   processes:['Процессы','Processes','Нагрузка, память и владельцы процессов','activity']
 }
 const symbols={
   restart:'M4 10a8 8 0 1 1 1 7M4 4v6h6',
   desktop:'M3 4h18v13H3z M9 21h6m-3 0v-4',mobile:'M7 2h10v20H7z M11 19h2',
   shield:'M12 2l8 3v6q0 7-8 11-8-4-8-11V5z M8 11l3 3 5-6',activity:'M2 12h5l3-9 4 18 3-9h5',
   key:'M14 13a6 6 0 1 0-3-3L3 18v4h4v-3h3v-3z',
   lock:'M5 10h14v11H5z M8 10V7a4 4 0 0 1 8 0v3'
 }
 function glyph(key){
   if(key==='type'||key==='command')return `<span class="pf-glyph">${key==='type'?'Aa':'⌘'}</span>`
   if(!symbols[key])return icon(key,16)
   return `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${symbols[key]}"/></svg>`
 }
 const data={...topics,
 voice:[['Голосовой ввод','В поле удерживай ⌥Пробел и отпусти для вставки. Можно нажать один раз для начала и ещё раз для вставки.','on'],
   ...topics.voice.slice(1,4),['Диктовка','Текст заменяет выделение или вставляется у курсора. Для отправки нажми Enter в чате. Esc отменяет диктовку.','fold'],...topics.voice.slice(5)],
 keys:[['Быстрая сессия','Открыть небольшое окно поверх текущего раздела.','⌥⌘N'],['Диктовка','В любом текстовом поле.','⌥Пробел'],...topics.keys],
 agents:[
   ['После завершения задачи','В новых сессиях агент спросит, можно ли сделать коммит.','Спросить|Влить в main'],
   ['Закрывать завершённые сессии','Дочерние сессии закрываются сразу после слияния ветки.','Через час|Через сутки'],
   ['Простой язык','В новых сессиях агент использует упрощённый язык.','on'],
   ['Автоматические действия','Передача контекста при 250 тыс. токенов','fold'],
   ['Лимиты ресурсов','2 симулятора, 3 теста, ожидание до 8 минут','fold'],
   ['Claude Code','Нет подключения','fold'],
   ['Передать контекст','','250 тыс. токенов|200 тыс. токенов|Отключено'],
   ['Проверять следующее слияние заранее','','off'],
   ['Самообучение','','off']
 ],code:[
   ['Открывать файлы в','Приложение для открытия файлов из Clubmate.','Neovim|Внешний редактор'],
   ['Открывать ревью в','Где смотреть изменения и оставлять комментарии.','Neovim|Внешняя команда'],
   ['Neovim','Встроенный редактор Clubmate.','on'],
   ...topics.code.slice(2)
 ]}
 let collapsed=false
 let page='agents',detail=false,shown=false,query='',y=0,listY=0
 const values={}
 const owns=k=>k==='settings'||k==='lastSettings'||Object.hasOwn(sections,k)
 const close=()=>{shown=false;query=''}
 const go=(key,open=false)=>{
   if(key==='close')return close()
   if(key==='lastSettings'){shown=true;return}
   shown=true
   y=detail&&page===key&&!query?listY:0
   query='';listY=0
   page=key==='settings'?'project':key
   detail=open||page==='processes'
 }
 function nav(){
   const selected=sections[page]?'project':page
   return Object.entries(pages).map(([id,[label,sym]])=>{
     const title=id==='local'?'Mac Studio':id==='project'?'clubmate':''
     const name=title?`<span class="pf-avatar">${glyph(sym)}</span><span>${title}<small>${label}</small></span>`:glyph(sym)+label
     return btn('prefs:'+id,name,'pf-nav '+(title?'pf-scope ':'')+(selected===id&&!query?'pf-selected':''),'',selected===id&&!query?'aria-current="page"':'')
   }).join('')
 }
 const group=(title,body)=>`<section class="pf-group">${title?`<h4>${title}</h4>`:''}<div>${body}</div></section>`
 function jump(id){
   const [label,name,sub,sym]=sections[id]
   return btn('prefs:'+id,`${glyph(sym)}<span>${label}<small>${sub}</small></span>${flex}<small>${id==='folders'?macFolders.count():name}</small>${icon('arrow',14)}`,'pf-link')
 }
 function overview(){
   return `<h2>clubmate</h2>`+
    group('',jump('folders'))+
    group('Автоматизация',jump('cron')+jump('graph')+jump('hooks'))+
    group('Работа с кодом',jump('gates'))+
    group('Диагностика',jump('processes'))
 }
 function setting(key,i){
   const [label,sub,base]=data[key][i],id=key+i
   const value=values[id]??base.split('|')[0]
   const disabled=key==='code'&&i<2&&values.code2==='off'
   const toggle=['on','off'].includes(value)
   if(base==='fold')return `<details class="pf-fold"><summary>${icon('arrow',13)}${label}</summary><small>${sub}</small></details>`
   const control=toggle?btn('prefFlip:'+key+':'+i,'<i></i>','pf-toggle',label,`role="switch" aria-checked="${value==='on'}"`):
     base.includes('|')?`<select data-pref="${id}" aria-label="${label}">${disabled?'<option>Выбрать…</option>':''}${base.split('|').filter(v=>!disabled||v!=='Neovim').map(v=>`<option ${v===value?'selected':''}>${v}</option>`).join('')}</select>`:`<span>${value}</span>`
   return `<div class="pf-setting">${row(label,control)}${sub?`<small>${sub}</small>`:''}</div>`
 }
 function finishRow(){
   const merge=values.agents0==='Влить в main'
   const finish=data.agents[0][2].split('|').map((label,i)=>btn('prefFinish:'+i,label,'','',`aria-pressed="${merge===!!i}"`)).join('')
   const hint=merge?'После успешных проверок агент вольёт изменения и удалит рабочее дерево.':data.agents[0][1]
   return `<div class="pf-setting">${row(data.agents[0][0],'<div class="pf-choice">'+finish+'</div>')}<small>${hint}</small></div>`
 }
 function agentSettings(title){
   const head=finishRow()
   const fold=(i,text,body)=>`<details class="pf-fold"><summary>${icon('arrow',13)}${data.agents[i][0]}${flex}<small>${text}</small></summary>${body}</details>`
   const threshold=values.agents6||'250 тыс. токенов'
   return title+group('',head+setting('agents',1)+setting('agents',2))+
     '<div class="pf-extras">'+fold(3,threshold==='Отключено'?'Передача отключена':'Передача при '+threshold,[6,7,8].map(i=>setting('agents',i)).join(''))+
     fold(4,data.agents[4][1],'<small>Если все места заняты, новая задача ждёт освобождения ресурсов.</small>')+
     fold(5,data.agents[5][1],'<small>Чтобы начать сессию Claude Code, войди в аккаунт на этом Mac.</small>')+'</div>'+
     btn('prefs:font','Шрифты агентов','bare')+btn('prefs:keys','Сочетания клавиш','bare')
 }
 const pluginNames=plugins.filter(name=>name!=='Triggers').sort()
 const pluginIcons={Agents:'spark',Backlog:'plan',Capture:'plus',Cron:'clock',Docs:'doc',Factory:'grid',Git:'merge',Hooks:'code','Keep Awake':'moon',Memory:'folder',Neovim:'code',Processes:'activity',Remote:'mobile',Search:'search',Secrets:'key',Speed:'activity',Terminals:'term',Voice:'mic',Wiki:'doc'}
 const off=new Set()
 function pluginList(){
   const cells=pluginNames.map(name=>{
     const on=!off.has(name)
     return `<div class="pf-plugin">${glyph(pluginIcons[name])}<span>${name}</span>
       <button data-restart="${name}" title="Перезапустить ${name}" aria-label="Перезапустить ${name}" ${on?'':'hidden'}>${glyph('restart')}</button>
       <button data-plugin="${name}" class="pf-toggle" role="switch" aria-label="${name}" aria-checked="${on}"><i></i></button></div>`
   })
   const half=Math.ceil(cells.length/2)
   return `<div class="pf-plugins"><div>${cells.slice(0,half).join('')}</div><div>${cells.slice(half).join('')}</div></div>
     <small class="pf-plugin-note" role="status">При отключении плагина его раздел, команды и инструменты агента становятся недоступны. В макете меняется только переключатель.</small>`
 }
 function pluginAction(button){
   const {plugin,restart}=button.dataset
   const note=document.querySelector('.pf-plugin-note')
   if(restart){
     button.disabled=true
     note.textContent='Перезапуск '+restart+'…'
     setTimeout(()=>{if(button.isConnected){button.disabled=false;if(!off.has(restart))note.textContent=restart+' перезапущен в макете.'}},750)
     return
   }
   if(off.has(plugin))off.delete(plugin)
   else off.add(plugin)
   button.setAttribute('aria-checked',!off.has(plugin))
   button.previousElementSibling.hidden=off.has(plugin)
   note.textContent=plugin+(off.has(plugin)?' отключён':' включён')+' в макете.'
 }
 function general(key){
   const title=`<h2>${pages[key][0]}</h2>`
   if(key==='agents')return agentSettings(title)
   if(key==='plugins')return title+pluginList()
   const rows=data[key].map((_,i)=>setting(key,i))
   if(key==='code')return title+group('',rows[0])+group('',rows[1])+group('',rows.slice(2).join(''))
   return title+group('',rows.join(''))
 }
 function results(){
   const match=words=>words.toLowerCase().includes(query.trim().toLowerCase())
   const tools=Object.keys(sections).filter(id=>match(sections[id].join(' '))||id==='folders'&&macFolders.match(match)).map(jump)
   const matches=Object.keys(pages).filter(id=>match([pages[id][0],id==='project'?'clubmate':id==='plugins'?pluginNames.join(' '):'',...(data[id]||[]).flat()].join(' '))).map(id=>
     btn('prefs:'+id,glyph(pages[id][1])+pages[id][0]+flex+icon('arrow',14),'pf-link'))
   return '<h2>Результаты поиска</h2>'+(tools.length?group('clubmate',tools.join('')):'')+(matches.length?group('Настройки',matches.join('')):'')+
     (tools.length+matches.length?'':'<p>Совпадений нет. Попробуй «Cron» или «слияние».</p>')
 }
 function body(){
   if(query.trim())return results()
   if(page==='project')return overview()
   if(!sections[page])return general(page)
   const [label,name]=sections[page]
   const up=detail&&page!=='processes'?page:'project'
   const trail=btn('prefs:'+up,icon('back',15)+(up==='project'?'clubmate':label),'bare pf-back')
   if(page==='folders')return trail+macFolders.settings()
   if(detail)return trail+macTools.page(page)
   return trail+`<h2>${label}</h2><div class="pf-list" aria-label="${name}">${macTools.list(page)}</div>`
 }
 function sidebar(hidden){
   collapsed=hidden
   $('preferences').classList.toggle('pf-collapsed',hidden)
   const button=$('pfSidebar')
   button.title=hidden?'Показать разделы':'Скрыть разделы'
   button.setAttribute('aria-label',button.title)
   button.setAttribute('aria-expanded',!hidden)
 }
 function mount(app){
   if(!shown)return
   for(const node of app.children)node.inert=true
   const layer=document.createElement('div')
   layer.className='pref-veil studio'
   layer.innerHTML=`<section id="preferences" tabindex="-1" role="dialog" aria-modal="true" aria-label="Настройки">
    <div class="pf-side"><div class="pf-lights">${btn('prefs:close','<i></i>','','Закрыть настройки')}<i></i><i></i><button id="pfSidebar" aria-controls="prefMenu">${icon('panel',16)}</button></div>
    <label class="pf-search">${icon('search',14)}<input type="search" aria-label="Поиск по настройкам" id="prefSearch" placeholder="Поиск" value="${safe(query)}"><kbd>⌘F</kbd></label>
    <div id="prefMenu">${nav()}</div></div><div id="prefMain">${body()}</div></section>`
   app.append(layer)
   sidebar(collapsed)
   $('pfSidebar').onclick=e=>{e.stopPropagation();sidebar(!collapsed)}
   $('preferences').focus({preventScroll:true})
   const main=$('prefMain')
   main.onclick=e=>{
     const plugin=e.target.closest('[data-plugin],[data-restart]')
     if(plugin){e.stopPropagation();pluginAction(plugin);return}
     const action=e.target.closest('[data-dir]')
     if(action){e.stopPropagation();macFolders.update(action)}
   }
   main.scrollTop=y
   main.onscroll=()=>{if(main.isConnected)y=main.scrollTop}
   $('prefSearch').oninput=e=>{
     query=e.target.value
     $('prefMenu').innerHTML=nav()
     main.innerHTML=body()
     main.scrollTop=0
     if(!query.trim()&&detail)macTools.ready(layer)
   }
   main.onchange=e=>{
     const id=e.target.dataset.pref
     if(!id||e.target.value==='Выбрать…')return
     values[id]=e.target.value
     if(id==='agents6')e.target.closest('details').querySelector('summary small').textContent=values[id]==='Отключено'?'Передача отключена':'Передача при '+values[id]
   }
   layer.onclick=e=>{if(e.target===layer)studio.handle('prefs:close')}
   if(detail&&!query.trim())macTools.ready(layer)
 }
 function key(e){
   if(e.metaKey&&e.code==='KeyF'){e.preventDefault();sidebar(false);$('prefSearch').select()}
   if(e.ctrlKey&&e.metaKey&&e.code==='KeyS'){e.preventDefault();sidebar(!collapsed);$('pfSidebar').focus()}
   if(e.key==='Escape'||e.metaKey&&e.code==='KeyW'){
     e.preventDefault()
     if(query){$('prefSearch').value='';$('prefSearch').oninput({target:$('prefSearch')})}
     else if($('dirSettings')?.querySelector('[data-dir="cancel"]'))$('dirSettings').querySelector('[data-dir="cancel"]').click()
     else studio.handle('prefs:close')
   }
   if(e.metaKey&&e.code==='BracketLeft'){e.preventDefault();$('prefMain').querySelector('.pf-back')?.click()}
   if(e.key==='Enter'&&e.target.id==='prefSearch')$('prefMain').querySelector('.pf-link')?.click()
 }
 function finish(i){
   values.agents0=data.agents[0][2].split('|')[i]
   const main=$('prefMain')
   main.querySelector('.pf-setting').outerHTML=finishRow()
   main.querySelector('[data-act="prefFinish:'+i+'"]').focus({preventScroll:true})
 }
 function flip(id,index){
   const k=id+index
   values[k]=(values[k]??data[id][index][2])==='on'?'off':'on'
   $('prefMain').querySelector('[data-act="prefFlip:'+id+':'+index+'"]').setAttribute('aria-checked',values[k]==='on')
   if(k==='code2')$('prefMain').querySelectorAll('select').forEach((el,i)=>el.closest('.pf-setting').outerHTML=setting('code',i))
 }
 return {mount,go,close,owns,key,flip,finish,dictation:()=>values.voice0!=='off'&&!off.has('Voice'),visible:()=>shown,select(){listY=$('prefMain').scrollTop;detail=true;y=0}}
})()
