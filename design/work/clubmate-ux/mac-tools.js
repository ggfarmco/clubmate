// Local examples only. Agents and the running graph share one decision.
window.macTools=(()=>{
const jobs=[
 ['Проверка зависимостей','Ежедневно','03:00','0 3 * * *','Проверь go.mod и Package.resolved. Создай задачу в Backlog для каждой устаревшей зависимости.'],
 ['Сборка main','Ежедневно','07:02','2 7 * * *','Проверь последнюю сборку main. Если она упала, пришли ссылку на журнал.'],
 ['Заметки к выпуску','По пятницам','16:00','0 16 * * 5','Подготовь черновик заметок к выпуску за неделю.']
]
const hooks=[
 ['PreToolUse','Перед вызовом инструмента. Правило может остановить вызов.',[
 ['Bash|Agent|Task','Проверка команды проекта','"$CLAUDE_PROJECT_DIR"/scripts/hooks/pretooluse.py','—'],
 ['.*','Проверка разрешения','Clubmate запрашивает разрешение или блокирует вызов, если он подпадает под правило.','10 с'],
 ['Bash','Ожидание свободного ресурса','Clubmate ждёт свободное место для запуска команды.','540 с']]],
 ['PostToolUse','После успешного вызова инструмента.',[['Edit|Write','Форматирование','scripts/hooks/format.sh','15 с']]],
 ['PostToolUseFailure','После ошибки инструмента.',[['Bash','Запись ошибки','scripts/hooks/log-error.sh','10 с']]],
 ['PostToolBatch','После группы вызовов.',[['.*','Сводка вызовов','scripts/hooks/summary.sh','10 с']]]
]
const owners=['Все процессы','Clubmate core','Terminal 1','Terminal 2','Claude · tree']
const procs=[
 [1,62897,1.1,388,'00:58','~/bin/clubmate-core'],
 [2,63427,0,5,'00:55','/bin/zsh -l'],
 [3,63462,0,5,'00:55','/bin/zsh -l'],
 [4,63587,.2,8,'00:52','claude --resume tree']
]
const terminals=[['Terminal 1','main','git status --short',' M design/work/clubmate-ux/mac.html\n M design/work/clubmate-ux/mac.css']]
const extra=[
 ['Сборка Mac','main','make build','Building Clubmate…'],
 ['Проверка уведомлений','notify','go test ./internal/notify/...','ok   internal/notify   0.41s'],
 ['Логи сервера','main','tail -f clubmate.log','16:42:01  connected\n16:42:08  synced'],
 ['Интерфейс карточки и решения по дизайну','factory/59','git diff --stat','2 files changed'],
 ['Тесты iPhone','ui-phone','make test','Running…'],
 ['Документация','wiki','ls docs','design   plugins   testing.md'],
 ['Сборка iPad','ui-pad','make build','Building…'],
 ['Backlog','backlog','git status -sb','## backlog'],
 ['Дизайн','main','ls design','features   registry   system   work'],
 ['Снимки интерфейса','gallery','ls build','design   design-registry'],
 ['Проверка очереди','factory/59','go test ./...','ok'],
 ['Терминал для проверки длинного имени проекта','feature/long-workspace-name','pwd','~/clubmate']
]
let populated=false,term=0,terminalScroll=0
function populate(){
 if(populated){term=0;terminals.splice(terminals.indexOf(extra[0]),extra.length)}
 else terminals.push(...extra)
 populated=!populated
 terminalScroll=0
}
function terminalRows(){
 return terminals.map(([name,branch],i)=>
 op('term:'+i,icon('term',16)+`<span><b class="ws-title" title="${name}">${name}</b>${small(branch)}</span>`,'ws-item '+(i===term?'here':''))).join('')
}
function terminalList(){
 return row('<i class="lights"></i>',btn('toggleList',icon('panel'),'bare','Свернуть список')+'<b>Terminals</b>'+flex+btn('op:newTerm',icon('plus',18),'bare','Новый терминал'))+
 `<div id="termRows">${terminalRows()}</div>`
}
function terminalPage(side){
 const [name,branch,cmd,output]=terminals[term]
 const prompt=`<b>clubmate</b> <em>git:(${branch})</em> <strong>❯</strong> `
 const header=side?'':row('<i class="lights"></i>'+btn('toggleList',icon('panel'),'bare','Показать терминалы')+`<b class="ws-title">${name}</b>`,btn('op:newTerm',icon('plus',17),'bare','Новый терминал'),'titlebar')
 return header+`<div class="ws-body op-terminal" id="body"><pre>${cmd?prompt+cmd+'\n'+output+'\n\n':''}${prompt}<i></i></pre></div>`
}
const selected={gates:0,term:0,cron:0,graph:0,hooks:0,processes:0}
const owns=a=>a==='term'
let area,rule=false,decision='',node=0,expanded=false,hook=-1,pid=0,reason=false
const paused=new Set(['cron2']),runs=new Map()
const key=()=>area+selected[area]
const small=t=>`<small>${t}</small>`
const op=(id,text,cls='secondary',attr='')=>btn('op:'+id,text,cls,'',attr)
const section=t=>`<div class="op-group">${t}</div>`
const facts=items=>`<dl class="op-facts">${items.map(([a,b])=>`<dt>${a}</dt><dd>${b}</dd>`).join('')}</dl>`
const fold=(title,body)=>`<details class="op-fold"><summary>${icon('arrow',13)}${title}</summary>${body}</details>`
const json=obj=>fold('Показать JSON',`<pre>${safe(JSON.stringify(obj,null,2))}</pre>`)
let phase='permission'
const pending=()=>phase==='permission'?'Ждёт ответа':phase==='stopped'?'Остановлено':'В работе'
const sync=c=>{phase=c.phase}
function transcript(c){
 return `<div class="log"><div class="bubble">Проверь, что ошибки сборки приходят сразу, даже когда включена сводка.</div>
 <p>Нашла задержку в обработчике уведомлений. Вынесла ошибки из общей очереди и добавила тест.</p>
 <details class="action-log" ${c.expanded?'open':''}><summary>${icon('arrow',14)}Изменения · 2 файла ${icon('check',14)}</summary><pre>internal/notify/queue.go\n<span>+ if event.Failed { return send(event) }</span>\ninternal/notify/queue_test.go\n<span>+ TestFailureSkipsDigest</span></pre></details>
 ${fold('План · 2 из 3','<p>✓ Найти причину задержки<br>✓ Добавить тест<br>○ Проверить пакет notify</p>')}
 <p>Для проверки нужно запустить тесты пакета notify.</p>
 ${btn('view:graph',icon('merge')+'Review loop · Coder'+icon('arrow',13),'bare')}
 ${decision?row(icon('check')+decision,op('reset','Повторить пример','bare'),'receipt'):''}
 ${c.messages.map(m=>`<div class="bubble">${safe(m)}</div>`).join('')}</div>`
}
function permission(c){
 const head=row(icon('approve')+(rule?'Постоянное разрешение':'Нужно разрешение'),btn('fold',c.fold?'Развернуть':'Свернуть','bare'))
 const command=rule?'go test …':'go test ./internal/notify/...'
 return `<div class="ws-pending op-request">${head}${c.fold?'':`
 <h3>${rule?'Разрешить все команды go test в этом проекте?':'Запустить тесты уведомлений?'}</h3>
 <code>${command}</code>${small('Astra · Mac Studio · ~/clubmate')}
 <p>${rule?'Astra сможет запускать go test с любыми аргументами в этом проекте без нового запроса, пока ты не удалишь правило.':'Команда выполнит тестовый код проекта. Разрешение действует один раз.'}</p>
 ${rule?row(op('rule','Назад','bare'),op('allow:always','Создать правило','primary','data-arm disabled')):
 row(op('rule','Всегда разрешать…','bare'),op('allow:no','Отклонить')+op('allow:once','Разрешить один раз','primary','data-arm disabled'))}`}</div>`
}
const sample=window.macSample
const sampled=a=>sample&&['cron','hooks','processes'].includes(a)
const timeZone=sample?.timeZone||'Europe/Berlin'
const localTime=stamp=>stamp?new Date(stamp).toLocaleString('ru-RU',{timeZone,day:'numeric',month:'short',hour:'2-digit',minute:'2-digit'}):'—'
function snapshotList(a,item){
 if(a==='processes')return section('Процессы · '+sample.processes.length)+item(0,'Все процессы')+
   sample.processes.map(([name,pid],i)=>item(i+1,name,'',pid)).join('')
 return section((a==='cron'?'Задания':'События')+' · '+sample[a].length)+sample[a].map(([title,value,state,next],i)=>item(i,title,a==='cron'?(next?'Далее · '+localTime(next):state):'',a==='hooks'?value.length:'')).join('')
}
function snapshotBody(a,i){
 if(a==='cron'){
   const [,schedule,state,next]=sample.cron[i]
   const time=localTime(next)
   return `<div class="op-next">${icon('clock',20)}<div>${small('Следующий запуск')}<h3>${safe(time)}</h3></div>${flex}${small(safe(timeZone))}</div>`+
    facts([['Расписание',`<code>${safe(schedule)}</code>`],['Состояние',safe(state)]])
 }
 if(a==='hooks'){
   const [event,entries]=sample.hooks[i]
   return row(`<h3>${safe(event)} · ${entries.length}</h3>`,search('Найти правило'),'op-lead')+
   '<div class="op-table"><div class="op-cols"><span></span><span>Источник</span><span>Тип</span><span>Номер</span><span>Тайм-аут</span></div>'+
   entries.map(([source,type,timeout],j)=>`<div data-filter="">${op('hook:'+j,`${['clubmate','plugin'].includes(source)?lock:icon('check',15)}<span>${safe(source)}</span><code>${safe(type)}</code>${small(j+1)}${small(timeout?timeout+' с':'—')}`,'op-cols '+(j===hook?'picked':''))}
   ${j===hook?`<div class="op-detail">${safe(event)} · ${safe(source)} · №${j+1}<p>Содержимое команды скрыто в локальной копии.</p></div>`:''}</div>`).join('')+'</div>'
 }
 const processes=i?[sample.processes[i-1]]:sample.processes
 const sum=index=>processes.reduce((n,p)=>n+Number(p[index]),0)
 return row(`<h3>Активные процессы · ${processes.length}</h3>`,search('PID или имя'),'op-lead')+
 `<div class="op-metrics"><div>CPU <b>${sum(3).toFixed(1)}%</b></div><div>Память <b>${sum(2)} МБ</b></div></div>
 <div class="op-table"><div class="op-cols"><span>PID</span><span>CPU</span><span>Память</span><span>Процесс</span></div>`+
 processes.map(([name,id,mem,cpu])=>`<div data-filter="">${op('pid:'+id,`<span>${id}</span><span>${cpu}%</span><span>${mem} МБ</span><code>${safe(name)}</code>`,'op-cols '+(id===pid?'picked':''))}
 ${pid===id?`<div class="op-detail">PID ${id} · ${safe(name)} · Аргументы команды скрыты</div>`:''}</div>`).join('')+'</div>'
}
const gates=[
 ['clubmate','main','opus-review','Основная ветка'],
 ['clubmate','Ветка родительской сессии','opus-review','Ветка, от которой начата работа'],
 ['ui-kit','Любая ветка','fable-review','Все целевые ветки']
]
function gate(){
 const [,,graph,scope]=gates[selected.gates]
 return `<div class="op-next">${icon('check',19)}Правило действует</div>
 ${facts([['Область действия',scope],['Проверка',`<code>${graph}</code>`],['Для слияния','Получить одобрение ревьюера'],['Раунды проверки','До двух раундов']])}
 ${assist('gates','Настроить с агентом')}
 ${section('Очередь · пример')}
 ${selected.gates?small('Сейчас очередь пуста.'):btn('gateChat',icon('clock')+(sample?'Беседа с Астрой':'Лимит уведомлений')+flex+small('Первая в очереди')+icon('arrow',14),'session-link')}
 <p>${small('Изменение правила и запуск проверки требуют отдельных действий. Открытие чата ничего не меняет.')}</p>`
}
function setup(key){
 if(key==='gates'){
   const [repo,target,graph]=gates[selected.gates]
   return {title:'Land gates · '+repo+' → '+target,context:graph+' · до двух раундов',example:'Предложи, как добавить проверку сборки перед слиянием. Сначала покажи новые условия.'}
 }
 if(key==='newGate')return {title:'Новое правило слияния',context:'clubmate',example:'Предложи условия ревью для веток выпуска.'}
 if(key==='newCron')return {title:'Новое задание Cron',context:'clubmate · '+timeZone,example:'Каждое утро в 8:00 проверяй ночные сборки. Сообщай только об ошибках.'}
 if(key==='newGraph')return {title:'Новый граф',context:'clubmate · Agents',example:'Создай граф проверки кода с возвратом автору после замечаний.'}
 if(key==='graph')return {title:'Граф · Review loop',context:'Coder → Reviewer · до 12 ходов',example:'Перед ревью добавь шаг проверки тестов.'}
 const i=selected.cron
 const [title,schedule]=sampled('cron')?sample.cron[i]:[jobs[i][0],jobs[i][1]+' в '+jobs[i][2]]
 return {title:'Cron · '+title,context:schedule+' · '+timeZone,example:'Перенеси запуск на 02:00 по будням. Оставь остальные условия без изменений.'}
}
const assist=(key,label)=>btn('configure:'+key,icon('spark',15)+label,'bare configure')
function list(a){
 if(a==='term')return terminalList()
 const item=(i,t,sub='',info='')=>op('select:'+i,`<span><b class="ws-title">${safe(t)}</b>${sub?small(safe(sub)):''}</span>`+(info?flex+small(info):''),'ws-item')
 area=a
 editing='';filter=''
 const create=a==='cron'?assist('newCron','Создать с агентом'):''
 if(sampled(a))return create+`<div class="op-list">${snapshotList(a,item)}</div>`
 let content=''
 if(a==='gates')content=assist('newGate','Создать с агентом')+section('Целевая ветка')+gates.map(([repo,target],i)=>item(i,target,repo)).join('')
 if(a==='graph')content=assist('newGraph','Создать с агентом')+section('Графы')+item(0,'Review loop',pending())
 if(a==='cron')content=section('Задания · 3')+jobs.map(([name,when,time],i)=>item(i,name,paused.has(a+i)?'На паузе':when+' · '+time)).join('')
 if(a==='processes')content=section('Владелец')+owners.map((name,i)=>item(i,name,'',stats(i)[0]+'%')).join('')
 if(a==='hooks')content=section('Claude Code · clubmate')+hooks.map(([name,,rows],i)=>item(i,name,'',rows.length)).join('')+
 fold('Без правил',`<div class="op-empty">SessionStart<br>Setup<br>UserPromptSubmit<br>PermissionRequest<br>Notification<br>SubagentStart<br>SubagentStop<br>Stop<br>TaskCompleted<br>SessionEnd</div>`)
 return create+`<div class="op-list">${content}</div>`
}
function page(a,side){
 if(a==='term')return terminalPage(side)
 if(a!==area){editing='';filter=''}
 area=a
 const i=selected[a],off=paused.has(key())
 const name=sampled(a)?a==='processes'?i?sample.processes[i-1][0]:'Все процессы':sample[a][i][0]:{gates:gates[selected.gates].slice(0,2).join(' → '),cron:jobs[i]?.[0],graph:'Review loop',hooks:hooks[i]?.[0],processes:owners[i]}[a]
 const title=`<b class="ws-title">${safe(name)}</b>`
 const config=a==='cron'?assist('cron','Изменить расписание с агентом'):''
 if(sampled(a))return row(title,small('Снимок · 24 дек.'),'pref-title')+`<div><div class="ops op-${a}">${snapshotBody(a,i)}${config}</div></div>`
 let actions=''
 if(a==='cron')actions=op('pause',off?'Возобновить':'Пауза')+op('run',icon('play')+'Запустить','primary')
 if(a==='graph')actions=op('edit',icon('plus')+'Новый запуск','bare')+btn('view:permit',pending()+icon('arrow',14),decision?'secondary':'secondary amber')
 if(a==='hooks')actions=op('edit',icon('plus')+'Новое правило')
 if(a==='processes')actions=op('reason','Без владельца · 0 '+icon('question',14),'bare')
 return row(title,actions,'pref-title')+`<div><div class="ops op-${a}">${editor()}${({cron,graph,gates:gate,processes,hooks:hookTable})[a](i,off)}</div></div>`
}
function history(){
 return section('Запуски')+(runs.has(key())?fold('Только что · Вручную · Выполнено · №'+runs.get(key()),'<p>Демонстрационный запуск завершён. Расписание и правила сохранены.</p>'):small('Запусков пока нет.'))
}
function cron(i,off){
 const [name,when,time,expr,prompt]=jobs[i]
 const next=off?'На паузе':(i===2?'Пт, 25 дек.':time>'14:29'?'Сегодня, 24 дек.':'Завтра, 25 дек.')+' · '+time+' CET'
 return `<div class="op-next">${icon('clock',20)}<div>${small('Следующий запуск')}<h3>${next}</h3></div>${flex}${small('Mac Studio · Берлин')}</div>
 ${facts([['Расписание',when+' в '+time+` <code>${expr}</code>`],['Если пропущено','Запустить один раз при включении Clubmate'],['Агент','Claude · Default'],['Рабочая папка','~/clubmate · main']])}
 ${assist('cron','Изменить расписание с агентом')}${section('Как работает задание')}
 <div class="op-path"><span>${icon('clock')}${when} · ${time}</span>${icon('arrow')}<span>${icon('spark')}Claude</span>${icon('arrow')}<div><div>Итог → Запуски</div>${small('Ошибка → Входящие')}</div></div>
 <p class="op-prompt">${prompt}</p>${json({name,schedule:expr,timezone:timeZone,prompt})}${history()}`
}
function diagram(){
 const box=(i,title,sub,outputs)=>op('node:'+i,`<b>${icon('spark')}${title}</b>${small(sub)}<span>${outputs}</span>`,'op-node '+(node===i?'chosen':''))
 const path=(i,d)=>`<path class="${(i===2)===(node===1)?'lit':''}" d="${d}"/>`
 return `<div class="op-net">
 <svg viewBox="0 0 640 174" preserveAspectRatio="none" fill="none" aria-hidden="true">
 ${path(0,'M223 115 C318 115 308 85 417 85 m-8 -5 8 5 -8 5')}
 ${path(1,'M223 137 C311 137 328 101 417 101 m-8 -5 8 5 -8 5')}
 ${path(2,'M606 137 Q632 137 632 111 V38 Q632 10 604 10 H36 Q8 10 8 38 V75 Q8 85 34 85 m-8 -5 8 5 -8 5')}
 </svg>
 ${box(0,'Coder',pending(),'Готово<br>Ошибка')}
 ${box(1,'Reviewer','В очереди','Принято → Конец<br>Нужны правки')}
 </div>`
}
function graph(){
 return `<h3>Проверка кода</h3><p>Coder вносит изменения. Reviewer проверяет их и возвращает замечания до одобрения.</p>
 ${facts([['Задача','Проверить отправку уведомлений об ошибках'],['Описание графа','<code>.clubmate/graphs/review-loop.json</code>'],['Ограничение','До 12 ходов']])}
 ${assist('graph','Настроить с агентом')}
 ${diagram()}
 ${row(icon('spark')+(node?'Reviewer · Проверит результат или ошибку Coder. Если нужны правки, вернёт задачу.':'Coder · '+(decision||'Нужно разрешение на запуск тестов')),node?'':btn('view:permit',decision?'Открыть чат':'К запросу','secondary'),'op-focus')}
 ${section('Запуски')}${extraRuns.map((t,i)=>fold('Review loop · №'+(extraRuns.length+1-i)+' · В очереди',`<p>${safe(t)}</p>`)).join('')}${op('steps',icon(expanded?'down':'arrow',14)+'Review loop · №1'+flex+small('14:26 · '+pending()),'op-run')}
 ${expanded?facts([['14:26','Coder начал работу'],['14:28','Запрос на запуск тестов'],...(decision?[['14:29',decision]]:[])]):''}`
}
const lock='<svg width="15" height="15" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5"><rect x="4" y="9" width="12" height="9" rx="2"/><path d="M6 9V6a4 4 0 0 1 8 0v3"/></svg>'
const search=label=>`<label class="ws-search">${icon('search',15)}<input type="search" id="op-search" aria-label="${label}" placeholder="${label}"></label>`
function hookTable(i){
 const [,intro,entries]=hooks[i]
 return row(`<h3>${intro}</h3>`,search('Найти правило'),'op-lead')+
 `<div class="op-table"><div class="op-cols"><span></span><span>Инструмент</span><span>Правило</span><span>Источник</span><span>Тайм-аут</span></div>`+
 entries.map(([match,name,desc,time],j)=>{const locked=i===0&&(j===1||j===2);return `<div data-filter="${safe(desc)}">
 ${op('hook:'+j,`${locked?lock:icon('check',15)}<code>${safe(match)}</code><span>${safe(name)}</span>${small(locked?'Clubmate':'Проект')}${small(time)}`,'op-cols '+(j===hook?'picked':''))}
 ${hook===j?`<div class="op-detail">${small(locked?'Управляет Clubmate · Только чтение':'В проекте · Можно изменить в файле')}<p>${safe(desc)}</p></div>`:''}</div>`}).join('')+
 `</div><p class="op-tip">${lock} Правила Clubmate доступны только для чтения.</p>`
}
const subset=i=>procs.filter(p=>!i||p[0]===i)
const stats=i=>[subset(i).reduce((n,p)=>n+p[2],0).toFixed(1),subset(i).reduce((n,p)=>n+p[3],0)]
function spark(type){
 const points=['0,20 100,20','0,19 14,18 18,9 21,18 32,18 35,16 42,17 45,3 48,16 60,17 66,13 68,16 80,17 84,14 89,17 100,17','0,18 12,17 15,14 34,14 37,12 48,12 51,8 62,8 68,10 74,7 85,7 90,5 100,5'][type]
 return `<svg class="op-spark" viewBox="0 0 100 24" preserveAspectRatio="none" aria-hidden="true"><polyline points="${points}" fill="none" stroke="currentColor" stroke-width="1.4" vector-effect="non-scaling-stroke"/></svg>`
}
function processes(i){
 const [cpu,mem]=stats(i)
 return row(`<h3>Активные процессы · ${subset(i).length}</h3>`,search('PID, имя или команда'),'op-lead')+
 (reason?'<p class="op-prompt">У каждого процесса есть владелец. Завершать процессы без владельца сейчас не требуется.</p>':'')+
 `<div class="op-metrics"><div>CPU <b>${cpu}%</b>${spark(+cpu?1:0)}</div><div>Память <b>${mem} МБ</b>${spark(i===2||i===3?0:2)}</div></div>
 <div class="op-table"><div class="op-cols"><span>PID</span><span>CPU</span><span>Память</span><span>Время</span><span>За минуту</span><span>Команда</span></div>`+
 subset(i).map(([owner,id,load,memory,time,cmd])=>`<div data-filter="">
 ${section(owners[owner])}${op('pid:'+id,`<span>${id}</span><span>${load.toFixed(1)}%</span><span>${memory} МБ</span><span>${time}</span>${spark(load?1:0)}<code>${cmd}</code>`,'op-cols '+(id===pid?'picked':''))}
 ${pid===id?`<div class="op-detail">${facts([['Владелец',owners[owner]],['Команда',`<code>${cmd}</code>`],['Рабочая папка','~/clubmate']])}</div>`:''}</div>`).join('')+'</div>'
}
let editing=''
const extraRuns=[]
function editor(){
 if(editing!==key())return ''
 const input=(label,type='text',value='')=>`<label>${label}<input type="${type}" value="${value}" required maxlength="100"></label>`
 const fields=area==='graph'?input('Задача для Coder'):input('Инструмент','text','Bash')+input('Команда проекта')
 return `<div id="op-form">${fields}${op('edit','Отмена','bare')}${op('save',area==='graph'?'В очередь':'Сохранить','primary')}</div>`
}
function save(){
 const [first,second]=[...$('op-form').querySelectorAll('input')].map(x=>x.value.trim())
 const i=selected[area]
 if(area==='graph')extraRuns.unshift(first)
 else{
   const group=hooks[i][2]
   hook=group.length
   group.push([first,'Команда проекта',second,'—'])
   filter=''
 }
 editing=''
}
let filter=''
function ready(app){
 const rows=$('termRows')
 if(rows){
   const current=rows.querySelector('.here')
   rows.scrollTop=terminalScroll
   if(current&&(current.offsetTop<rows.scrollTop||current.offsetTop+current.offsetHeight>rows.scrollTop+rows.clientHeight))
     rows.scrollTop=Math.max(0,current.offsetTop+current.offsetHeight-rows.clientHeight)
   rows.onscroll=()=>{terminalScroll=rows.scrollTop}
 }
 $('terminalLoad').textContent=populated?'Убрать 12 примеров':'Добавить 12 примеров'
 const form=$('op-form')
 if(form){
   form.oninput=()=>{form.querySelector('button.primary').disabled=[...form.querySelectorAll('input')].some(x=>!x.value.trim()||!x.validity.valid)}
   form.oninput()
 }
 const arm=app.querySelector('[data-arm]')
 if(arm)setTimeout(()=>{arm.disabled=false},600)
 const field=$('op-search')
 if(!field){filter='';return}
 const body=app.querySelector('.op-table')
 body.insertAdjacentHTML('beforeend','<p hidden>Совпадений нет</p>')
 field.value=filter
 field.oninput=()=>{
   filter=field.value
   for(const el of body.querySelectorAll('[data-filter]'))el.hidden=!(el.textContent+' '+el.dataset.filter).toLowerCase().includes(filter.trim().toLowerCase())
   body.lastElementChild.hidden=!!body.querySelector('[data-filter]:not([hidden])')
 }
 field.oninput()
}
function act(action,value,c){
 switch(action){
 case 'term':term=+value;return false
 case 'newTerm':term=terminals.length;terminals.push(['Terminal '+(term+1),'main']);return false
 case 'select':editing='';selected[area]=+value;filter='';hook=-1;pid=0;reason=false;return false
 case 'rule':rule=!rule;break
 case 'allow':
   decision={once:'Разрешено один раз',always:'Правило создано',no:'Нет разрешения'}[value]
   c.phase=value==='no'?'stopped':'work';rule=false;break
 case 'reset':decision='';c.phase='permission';c.fold=false;break
 case 'pause':if(paused.has(key()))paused.delete(key());else paused.add(key());break
 case 'run':runs.set(key(),(runs.get(key())||0)+1);break
 case 'edit':editing=editing===key()?'':key();break
 case 'save':save();break
 case 'node':node=+value;break
 case 'steps':expanded=!expanded;break
 case 'hook':hook=hook===+value?-1:+value;break
 case 'pid':pid=pid===+value?0:+value;break
 case 'reason':reason=!reason;break
 }
 return true
}
return {owns,setup,populate,sync,transcript,permission,page,list,ready,act}
})()
