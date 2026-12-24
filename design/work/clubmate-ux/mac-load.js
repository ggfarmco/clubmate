// The local review build supplies only display fields. The shared demo has no workspace data.
if(window.macSample)window.macLoad=(()=>{
 const data=window.macSample
 const counts=new Map()
 const collapsed=new Map()
 const date=t=>t.slice(0,10).split('-').reverse().join('.')
 function seed(w,makeTask,makePage){
   w.tasks=data.tasks.map(([id,title,status])=>makeTask(id,title,status==='in_progress'?'active':status,'В этом макете доступен только заголовок задачи.'))
   const featured=w.tasks.find(t=>t.id===data.featured?.id)
   if(featured){
     const {description,tags,updatedAt,priority}=data.featured
     Object.assign(featured,{body:description,tag:tags.join(' · '),updated:date(updatedAt),priority})
     w.tasks.splice(w.tasks.indexOf(featured),1)
     w.tasks.unshift(featured)
   }
   w.task=(featured||w.tasks.find(t=>t.status==='todo')||w.tasks[0]).id
   w.nextTask=Math.max(...w.tasks.map(t=>t.id))+1
   w.articles=data.wiki.map(([title,folder,updated],i)=>{
     const p=makePage(i+1,title,folder,'В локальном снимке сохранены название страницы и её место в дереве Wiki.')
     Object.assign(p.versions[0],{author:'Wiki',date:date(updated)})
     return p
   })
 }
 function group(id,title,items,query,fold=false,total=items.length){
   if(!items.length)return ''
   const key=id+'|'+query
   const limit=counts.get(key)||40
   const open=query||!(collapsed.get(id)??fold)
   const content=items.slice(0,limit).map(make=>make()).join('')
   const more=limit<items.length?btn('loadMore:'+id,'Ещё '+Math.min(items.length-limit,40)+icon('down',12),'bare load-more'):''
   return `<details data-group="${safe(id)}" class="ws-group" ${open?'open':''}><summary>${icon('arrow',12)}${safe(title)}${flex}${total}</summary>${content}${more}</details>`
 }
 const copy={
  agents:['Мои сессии и ночные запуски','«Недавно закрытые» и «По расписанию» изначально свёрнуты. Поиск временно раскрывает группы с совпадениями.','Удерживай ⌥Пробел в поле сообщения и отпусти для вставки примера. Esc отменяет диктовку. В «Материалах» собраны документы и решения. Ask aside открывает ветку рядом.'],
  gates:['Правила слияния Clubmate','Условия для основной, родительской и любой ветки взяты из трёх действующих правил. Очередь приведена для примера.','Выбери правило и нажми «Настроить с агентом». В запросе уже указаны репозиторий, ветка, граф и число раундов.'],
  tasks:['Открытые задачи','У задачи №2259 есть полное описание из Clubmate. В списке она стоит первой для просмотра. Остальные задачи показаны по заголовкам.','Нажми «На борду». Задача сразу попадёт в очередь макета Factory. Кнопка в задаче станет ссылкой на карточку.'],
  wiki:['Дерево Wiki','Сохранены названия страниц, папки и даты. Тексты страниц не загружаются.','Сверни папку и найди страницу по части названия.'],
  cron:['Расписание Clubmate','Здесь только названия, расписания и даты следующего запуска на момент снимка.','Нажми «Изменить расписание с агентом». В черновике уже есть задание и его расписание.'],
  hooks:['Обработчики Clubmate','События сгруппированы по названию. Команды скрыты.','Выбери PostToolUse и раскрой одну из строк.'],
  processes:['Процессы Clubmate','Загрузка и память показаны на момент снимка. Аргументы команд скрыты.','Найди процесс по имени или номеру.']
 }
 function describe(a){
   $('source').textContent=copy[a]||a==='term'?'Clubmate · снимок 24.12.2026':'Демонстрационные данные'
   if(copy[a])[$('point').textContent,$('note').textContent,$('try').textContent]=copy[a]
 }
 document.querySelector('h1').textContent='Clubmate · рабочее пространство'
 document.querySelector('.brand span').textContent='Финальный макет · Mac'
 const intro=document.createElement('p')
 intro.className='sample-note'
 intro.textContent='Списки из Clubmate на 24 декабря. Вопросы в «Ждут вас», переписка, вывод терминала, лимиты, Factory и Graphs показаны на примерах.'
 document.querySelector('.intro').after(intro)
 document.title='Clubmate · Финальный макет Mac · локальный снимок'
 document.getElementById('bounds').classList.add('loaded')
 document.addEventListener('toggle',e=>{
   const el=e.target
   if(el.isConnected&&el.dataset.group&&!$('searchBox')?.value)collapsed.set(el.dataset.group,!el.open)
 },true)
 return {seed,describe,group,more(id,query){const k=id+'|'+query;counts.set(k,(counts.get(k)||40)+40);collapsed.set(id,false)}}
})()
