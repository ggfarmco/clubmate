const topics={
 local:[['Имя','Так этот Mac виден на телефоне и iPad.','Mac Studio'],['Цвет','Для названия проекта и уведомлений.','Синий|Индиго|Графит'],['Цвет в заголовке','','on']],
 agents:[['Новые сессии','Какой агент откроется по ⌘N.','Claude|Codex'],['После завершения','Что делать с изменениями в новых сессиях.','Спросить|Влить в main'],['Закрывать дочерние сессии','После слияния ветки.','Через час|Через сутки'],['Простой язык','Для новых разговоров.','on'],['Передача контекста','Когда объём достигнет 250 тысяч токенов.','fold'],['Ресурсы','До двух симуляторов одновременно.','fold']],
 voice:[['Голосовой ввод','Нажми микрофон или удерживай ⌃Пробел.','off'],['Микрофон','Устройство для диктовки.','Системный|Mac Studio'],['Голос агента','Озвучивание на этом Mac.','Локальный'],['Скорость речи','','1,25×|1×|1,5×'],['Когда отправлять','Диктовка сразу, в разговоре через секунду.','fold'],['Распознавание и приватность','Записи не сохраняются.','fold']],
 code:[['Редактор','В чём открывать файлы проекта.','Neovim|Внешний редактор'],['Встроенный Neovim','Просмотр файлов и изменений внутри Clubmate.','on'],['Конфигурация терминала','У Clubmate отдельный файл настроек.','fold'],['Импорт из Ghostty','Настройки без темы и цветов.','fold']],
 font:[['Боковая панель','','Слева|Справа'],['Шрифт интерфейса','','Системный|JetBrains Mono'],['Шрифт терминала','Терминал, Neovim и сравнение файлов.','JetBrains Mono|Menlo'],['Шрифты плагинов','По умолчанию используется шрифт интерфейса.','fold']],
 awake:[['Не давать Mac уснуть','Текущий режим виден и в Companion.','Отключено|На час|Пока работают агенты|До отключения'],['Не выключать экран','При выключенном экране Mac может продолжать работу.','off'],['При закрытой крышке','Учитывать питание и внешний дисплей.','fold']],
 remote:[['Разрешить подключения','Mac Studio · Tailscale','on']],
 secret:[['Секреты','В разговоре используется имя. Изоляция агента требует отдельной настройки.','Нет записей'],['Журнал использования','Здесь видны время, имя и действие без значения секрета.','fold']],
 privacy:[['Данные о скорости','В этой сборке измерения остаются на Mac.','Для разработки'],['Состав данных','Действия, сведения об устройстве и случайный идентификатор.','fold'],['Данные за день','Пока нет данных за полные сутки.','fold']],
 keys:[['Новая сессия','В любом разделе','⌘N'],['Палитра команд','В любом разделе','⌘K'],['Закрыть окно','В любом разделе','⌘W'],['Показать чат','В сессии','⌘B']],
 plugins:[]
}
const plugins=['Agents','Neovim','Backlog','Processes','Capture','Remote','Cron','Search','Docs','Secrets','Factory','Speed','Git','Terminals','Hooks','Triggers','Keep Awake','Voice','Memory','Wiki']
const settingId=(id,i)=>'pref'+id+i
const toggle=(id,t,sub='',enabled=false)=>btn('flip:'+id,`<div>${t}<small>${sub}</small></div>`+flex+'<i></i>','toggle','','role="switch" aria-checked="'+(s[id]??enabled)+'"')
function matchesSettings([id,t]){
 const words=topics[id].map(([label,sub,value],i)=>[label,sub,s[settingId(id,i)]||value.split('|')[0]])
 return [t,...words,id==='plugins'?plugins:[]].join(' ').toLowerCase().includes((s.search||'').trim().toLowerCase())
}
function settings(){
 const prefix=heading('Настройки   /   Mac Studio',item()[1])
 const body=topics[key].map(([t,sub,value],i)=>{
  const id=settingId(key,i)
  if(value==='fold')return fold(t,sub)
  if(['on','off'].includes(value)){
   s[id]??=value==='on'
   return toggle(id,t,sub)
  }
  return info(t,sub,value.includes('|')?select(id,t,value.split('|')):value)
 }).join('')
 let extra=''
 if(key==='plugins')extra=`<div class="plugins">${plugins.map((v,i)=>{s['plugin'+i]??=true;return toggle('plugin'+i,v)}).join('')}</div>`+note('Если отключить плагин, его раздел, команды и инструменты агента станут недоступны.')
 if(key==='remote')extra=actions(go('flip:codeOpen',s.codeOpen?'Скрыть код':'Подключить устройство', 'secondary',s.prefremote0))+
  (s.codeOpen&&s.prefremote0?note('Добавить Mac → Сканировать код. На устройстве открой «Ещё». Здесь появится одноразовый QR-код.'): '')+
  block('Связанные устройства',['iPhone','iPad Pro для работы с макетами приложения и документацией','Старый iPhone'].map((name,i)=>s['revoked'+i]?info(name,'Доступ отозван'):info(name,[s.prefremote0?'Подключён':'Подключения отключены','Был на связи 2 часа назад','Ещё не подключался'][i],go('confirm:revoke'+i,'Отозвать…','quiet'))+
   (s.confirm==='revoke'+i?confirmBox('Отозвать доступ у «'+name+'»?','Устройство потеряет доступ к Mac Studio. Для нового подключения понадобится код.','revoke:'+i,'Отозвать доступ'):'')).join(''))
 const sample=key==='font'?snippet('Сборка прошла  ·  0123  →  ⌘K ✓\n$ make app'):key==='local'?note('●  Mac Studio    /    clubmate    /    main'):''
 return prefix+sample+`<div class="preferences">${body}</div>`+extra
}
const projects=['clubmate','clubmate-companion-for-distributed-development-ios','clubmate-companion-for-distributed-development-macos']
const shortProject=()=>project().length>22?project().slice(0,11)+'…'+project().slice(-7):project()
const commands=[['switch','Сменить проект'],['term','Открыть терминал'],['edit','Вернуться в редактор'],['settings','Настройки Mac'],['inbox','Показать входящие']]
function filterCommands(q){
 const found=commands.filter(([,t])=>t.toLowerCase().includes(q.toLowerCase()))
 $('results').innerHTML=found.map(([id,t])=>jumpCmd(id,t)).join('')||note('Команда не найдена')
}
const jumpCmd=(id,t)=>btn(['settings','inbox'].includes(id)?'area:'+id:'open:'+id,t+flex+'↵','jump')
function desk(){
 if(key==='switch')return heading('Mac Studio','Сменить проект')+projects.map((t,i)=>btn('workspace:'+i,icon('folder')+`<div>${t}<small>~/Projects/${t}</small></div>`+flex+(project()===t?icon('check'):''),'jump')).join('')
 if(key==='palette')return heading('Mac Studio  /  '+shortProject(),'Палитра команд')+`<input type="search" id="command" aria-label="Команда" placeholder="Найти команду"><div id="results">${commands.map(([id,t])=>jumpCmd(id,t)).join('')}</div>`
 const term=key==='term'
 const code=['import SwiftUI','','struct InboxView: View {','    let waiting: [Request]','    let history: [Result]','','    var body: some View {','        List {','            Section("Ждут ответа") {','                ForEach(waiting) { request in','                    RequestRow(request)','                }','            }','            Section("Результаты") {','                HistoryRows(history)','            }','        }','    }','}']
 return `<div class="workbar">${term?tabs({shell:'1  zsh',tests:'2  Тесты'},s['terminal'+project()]||'shell','terminal'):'InboxView.swift'}${flex}${go('open:palette','⌘K','quiet')}</div>`+
 `<div class="code13">${term?snippet(s['terminal'+project()]==='tests'?'$ go test ./plugins/wiki/...\nok     plugins/wiki    0.19s\n\n$ ▋':'~/Projects/'+project()+'  main\n$ ▋'):code.map((t,i)=>`<div><em>${i+1}</em>${safe(t).replace(/\b(let|import|struct|some|var|in)\b/g,'<b>$1</b>')}</div>`).join('')}</div>`+
 row(term?'zsh':'NORMAL  ·  Swift',shortProject()+'  /  main','modebar')
}
function deskKey(e){
 if((e.metaKey||e.ctrlKey)&&e.key.toLowerCase()==='k'){e.preventDefault();openRow('palette')}
 if(e.key==='Escape')openRow('edit')
 if(e.key==='Enter'&&e.target.id==='command')$('results').querySelector('button')?.click()
}
function more(){
 if(key==='info')return s.removed?heading('На этом устройстве','Mac удалён','Остальные устройства сохраняют доступ.')+jump('pair','Подключить снова'):
  heading('Этот Mac  /  Tailscale','Mac Studio','На связи · 3 проекта')+fold('Проверить соединение',info('Напрямую','Через Tailscale','42 мс')+info('Последняя проверка','Сегодня в 09:41','Доступен'))+
  info('Режим сна','',select('prefawake0','Режим сна',['Отключено','На час','Пока работают агенты','До отключения']))+
  info('Цвет','На всех устройствах',select('preflocal1','Цвет',['Синий','Индиго','Графит']))+
  (s.confirm?confirmBox('Удалить Mac Studio?','На этом устройстве для повторного подключения потребуется код.','remove','Удалить Mac'):actions(go('confirm:remove','Удалить с устройства…','secondary red')))
 if(key==='pair')return heading('Добавить Mac','Камера недоступна','Разреши доступ к камере в настройках устройства или открой ссылку с Mac.')+
  (s.expired?note('Ссылка устарела. В настройках Mac открой «iPhone и iPad» и запроси новый код.','warning')+go('flip:expired','К подключению'):s.camera?note('Камера доступна. Наведи её на код в настройках Mac.'):actions(main('flip:camera','Доступ восстановлен'),go('flip:expired','Проверить старую ссылку')))
 if(s.reportSent)return heading('Отчёт  /  Mac Studio','Отчёт отправлен','В макете отправку только имитируем.')
 const files=['Сведения об устройстве','События приложения','Журнал соединения','Текст из очереди отправки','Журналы Mac Studio']
 return heading('Помощь  /  Mac Studio','Сообщить о проблеме')+field('report','Что произошло?')+
 block('Вложения · '+s.attachments.filter(Boolean).length,files.map((t,i)=>row(btn('attach:'+i,`<i>${s.attachments[i]?icon('check',14):''}</i><span>${t}</span>`,'pick','',`aria-pressed="${s.attachments[i]}"`),btn('flip:peek'+i,icon(s['peek'+i]?'down':'doc'),'','Состав · '+t),'attachment')+
   (s['peek'+i]?snippet(['iOS · версия приложения','09:35 · приложение открыто','09:36 · нет связи','Может содержать введённый текст','Системные события и журналы плагинов'][i]):'')).join(''))+
 note('Выбранные данные получат разработчики Clubmate через Mac Studio.')+actions(required('flip:reportSent','Отправить отчёт','report'))
}
function handleDesk(a,v){
 if(a==='terminal')s['terminal'+project()]=v
 else if(a==='workspace'){s.project=projects[v];openRow('edit');return true}
 else if(a==='attach')s.attachments[v]=!s.attachments[v]
 else if(a==='remove')s.removed=true
 else if(a==='revoke')s['revoked'+v]=true
 else return false
 s.confirm='';draw(true);return true
}
