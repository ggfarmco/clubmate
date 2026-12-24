function automation(){
 const next=s.paused?'Приостановлено':'Завтра в 09:00'
 const review=s.fixed?'Ошибка в первом запуске · исправлена':'Одна ссылка недоступна'
 const path=()=>`<div class="route13">${['Индекс','Ссылки','Проверка'].map((t,i)=>btn('open:'+['cron','trigger','graph'][i],icon(i===2&&!s.fixed?'alert':'done')+t,i===2&&!s.fixed?'amber':'good')).join('→')}</div>`
 const trace=()=>fold('Сегодня, 09:00  ·  '+review,
  snippet('09:00:02   Индекс обновлён · 46 страниц\n09:00:04   Событие wiki.indexed\n09:00:07   Запущена проверка ссылок\n09:00:31   /guide/pairing · HTTP 404')+
  jump('trigger','Что запустило проверку?','Событие wiki.indexed'),true)
 switch(key){
  case 'cron':return heading('Расписание  /  Mac Studio','Проверка Wiki','Обновить индекс и передать изменённые страницы на проверку ссылок.')+
   info('Каждый день в 09:00','По времени Варшавы',next)+
   actions(main('confirm:run','Запустить сейчас'),go('flip:paused',s.paused?'Возобновить':'На паузу'))+
   (s.confirm?note('Выполнить один раз. Расписание останется прежним.'+actions(main('runOnce','Запустить'),go('cancel','Отмена'))):'')+
   fold('Если Mac спит · пропустить запуск','Следующая попытка по расписанию. Ошибки приходят во «Входящие».')+
   block('Журнал запусков',(s.count?info('09:41 · вручную',s.freeze?'Индекс обновлён. Триггер на паузе.':'Обновление индекса началось','×'+s.count):'')+trace()+fold('Вчера, 09:00  ·  Без ошибок',snippet('45 страниц · 122 ссылки · 18 с')))
  case 'empty':return heading('Расписание  /  notes','Заданий пока нет','Опиши агенту, что повторять и когда. Перед первым запуском проверь время и проект.')+
   (s.first?info('Сводка по будням','notes · 10:00 · Варшава','Создано'):s.example?note('По будням в 10:00 собирать в notes сводку открытых задач.'+actions(main('flip:first','Создать расписание'),go('flip:example','Отмена'))):actions(main('flip:example','Показать пример')))
  case 'trigger':return heading('Триггеры  /  clubmate','Проверить ссылки',s.freeze?'Правило на паузе. Новые события не запускают проверку.':'Срабатывает после обновления индекса Wiki.')+
   info('Событие','wiki.indexed')+info('Условие','Изменилась хотя бы одна страница')+info('Действие','Запустить граф «Редактор и ревьюер»')+
   actions(go('flip:freeze',s.freeze?'Возобновить':'Приостановить триггер'))+
   block('Сегодня в 09:00',mac()?path():note(review+'. Граф доступен на Mac.'))+
   (mac()?jump('graph','Открыть шаг проверки',review):fold('Подробности',snippet('/guide/pairing · HTTP 404')))+jump('cron','К расписанию','Проверка Wiki')
  case 'graph':return heading('Граф  /  Запуск №18','Редактор и ревьюер','Проверить ссылки в обновлённых документах. До 12 ходов.')+path()+
   info('1   Редактор','Передал ревьюеру 46 страниц','12 с')+
   info('2   Ревьюер',s.fixed?'Все ссылки доступны':review,s.fixed?'Готово':'Ошибка',s.fixed?'':'amber')+
   (s.fixed?note('Повторная проверка завершилась успешно.','success'):snippet('guide/setup.md:48\n/guide/pairing → 404')+actions(main('flip:fixed','Повторить проверку')))+
   fold('Все переходы и время','После правок ревьюер возвращает задачу редактору. При одобрении граф завершается.'+info('Подготовка','2 с')+info('Редактор','12 с')+info('Ревьюер','12 с'))+jump('trigger','К триггеру')
  case 'process':return heading('Mac Studio  /  Сейчас','Процессы')+
   `<div class="usage"><strong>${s.killed?'12':'38'}% CPU</strong><span>За минуту</span></div><div class="bars">${[10,12,10,9,20,22,25,26,38,34,32,29,25,22,18,14,16,24,29,38,29,27,19,17,14,18,21,30,39,42,38,30,36,37,35,32,36,38].map((h,i)=>`<i style="height:${s.killed&&i>33?12:h}px"></i>`).join('')}</div>`+
   block('С владельцем',fold('Терминал 1 · 8% CPU',snippet('PID 63462  zsh\nPID 63467  nvim'))+fold('Индекс Wiki · 4% CPU',snippet('PID 58120  agent')))+
   block('Без владельца',s.killed?note('Процесс завершён. Терминал и агент работают.','success'):info('node · 26% CPU','PID 64802 · preview-server')+
   (s.confirm?confirmBox('Завершить node?','Остановится локальный предпросмотр. Несохранённые данные могут пропасть.','kill','Завершить процесс'):actions(go('confirm:kill','Завершить 1 процесс…','secondary red'))))
  case 'hooks':return heading('Обработчики  /  PreToolUse','Перед вызовом инструмента','Правило может остановить действие до запуска. Здесь видно, где его можно изменить.')+
   block('В проекте',fold('Bash и Edit · проверка проекта',snippet('.clubmate/scripts/check.sh')+'Проверяет рабочую папку перед изменением файлов.',true))+
   block('Управляет Clubmate',info('Все инструменты','Запрашивает решение, когда действует правило проверки.','10 с')+info('Bash','Ждёт свободный ресурс перед запуском.','540 с'))
 }
}
function tasks(){
 switch(key){
  case 'ways':return heading('Backlog  /  #2118','Время обновления Wiki','На телефоне трудно понять, свежая ли копия страницы.')+
   (s.wayDone?note(['Агент начал работу.','Задача осталась в Backlog.','Обсуждение продолжается.'][s.way],'success'):fold('Итог обсуждения','Показывать время в заголовке при чтении сохранённой копии.',true)+
   block('Что дальше?',choice('way',['Завершить обсуждение и начать работу','Завершить обсуждение и оставить задачу на потом','Продолжить разговор с агентом']))+actions(main('flip:wayDone','Продолжить',s.way!=null)))
  case 'boards':return heading('Factory  /  Mac Studio','Все доски')+block('Ждут тебя',s.verdict?note('Все решения приняты.'):jump('approval','Согласовать изменения','Clubmate · #59 · согласование заказчика'))+
   block('Доски',['Clubmate','Документация'].map((v,i)=>fold(v+' · '+((i?8:24)+(s.created&&s.board===v?1:0))+' в работе',info(i?'Стиль статей':'Синхронизация Wiki','Проверка')+(s.created&&s.board===v?info(safe(s.idea),'Новая'):'')+go('new:'+i,'Создать карточку'))).join(''))
  case 'approval':return heading('Clubmate  /  #59  /  Заказчик','Согласовать изменения','Упростили журнал доски. Теперь одно событие на карточку, детали раскрываются по нажатию.')+
   fold('Что проверили','Переход из журнала к карточке, длинные имена и 12 колонок.',true)+fold('Обсуждение','Ревьюер проверил возврат на исходную позицию после закрытия карточки.')+
   (s.verdict?note(s.verdict,'success')+jump('boards','К доскам'):s.confirm?field('reason',s.confirm==='ask'?'Вопрос команде':'Что исправить')+actions(required('verdict:'+s.confirm,'Отправить','reason'),go('cancel','Отмена')):
   note('После одобрения изменения попадут в main.','warning')+actions(main('verdict:ok','Одобрить и влить'),go('confirm:ask','Спросить'),go('confirm:back','На доработку')))
  case 'idea':return heading('Factory','Новая карточка')+(s.created?note(`«${safe(s.idea)}» · ${s.board} · ${s.analyst?'Передано аналитику':'Создана'}`,'success')+jump('boards','К доскам'):info('Доска','',select('board','Доска',['Clubmate','Документация']))+
   field('idea','Что нужно сделать?','Например, показать дату последней синхронизации')+toggle('analyst','Сначала обсудить с аналитиком')+actions(required('create',s.analyst?'Начать обсуждение':'Создать карточку','idea')))
 }
}
function handleOperations(a,v){
 if(a==='runOnce')s.count++
 else if(a==='kill')s.killed=true
 else if(a==='create'){s.created=true;s.board||='Clubmate'}
 else if(a==='new'){s.board=+v?'Документация':'Clubmate';s.created=false;s.idea='';return openRow('idea')||true}
 else if(a==='verdict')s.verdict={ok:'Одобрено',back:'Возвращено на доработку',ask:'Вопрос отправлен команде'}[v]
 else return false
 s.confirm='';draw(true);return true
}
