const requests=['permit','repo','script','run','remoteRun']
const localRequest=id=>!mac()||id!=='remoteRun'
const needsAnswer=id=>localRequest(id)&&requests.includes(id)&&!s.history[id]
const pending=()=>requests.filter(needsAnswer).length
const host=id=>id==='remoteRun'?'MacBook Pro':'Mac Studio'
function inboxGroups(rows){
 rows=rows.filter(([id])=>localRequest(id))
 const history=id=>id==='done'||s.history[id]
 return [
 ['Ждут ответа · '+pending(),rows.filter(([id])=>needsAnswer(id))],
 ['Можно позже',rows.filter(([id])=>id==='suggest'&&!history(id))],
 ['Идёт проверка',rows.filter(([id])=>id==='gate')],
 ['Результаты',rows.filter(([id])=>id==='land'||history(id))]
 ]
}
function rowCaption(id,sub){
 if(area==='inbox')return (!mac()?host(id)+' · ':'')+(s.history[id]||sub)
 return ({questions:s.answers&&'Ответы отправлены',failed:s.retry&&'Работа продолжается',closed:s.reopen&&'Открыта',quota:s.resumed&&'Работа продолжается',cron:s.paused&&'На паузе',trigger:s.freeze&&'На паузе',approval:s.verdict,idea:s.created&&'Карточка создана'})[id]||sub
}
const delayed=(a,t,c='primary')=>btn(a,t,c,'','disabled data-arm')
const required=(a,t,id)=>btn(a,t,'primary','',`data-required="${id}" ${s[id]?.trim()?'':'disabled'}`)
function examples(){
 if(showList)return ''
 if(area==='inbox'&&needsAnswer(key))return btn('finish:remote','Ответили с другого устройства')
 if(key==='questions'&&!s.answers)return btn('flip:offline',s.offline?'Вернуть связь':'Отключить связь')
 if(key==='quota'&&!s.resumed&&!s.reset)return btn('flip:reset','Наступило 11:20')
 return ''
}
function decision(){
 const head=heading(`${host(key)}  /  ${['repo','remoteRun'].includes(key)?'docs':'clubmate'}  /  ${item()[2]}`,item()[1])
 const result=s.history[key]
 if(result)return head+note(icon('done')+' '+result,'success')+`<p>${receipts[result]||'Запрос закрыт. Повторный ответ не нужен.'}</p>`+(result==='Отложено'?go('restore','Вернуть в очередь'):'')+jump('done','История ответов')
 const no=go('finish:no','Отклонить')
 switch(key){
  case 'permit':return head+`<p>Claude исправил порядок обновления страниц. Перед продолжением он хочет проверить пакет Wiki.</p>`+
   snippet('go test ./plugins/wiki/...')+info('Рабочая папка','~/Projects/clubmate','main')+
   info('Что произойдёт','Запустится код тестов из проекта. Он может создавать файлы и обращаться к сети.')+
   (s.confirm==='rule'?note(`<strong>Разрешить все команды по шаблону?</strong>`+snippet('Bash(go test:*)')+`<p>Для Claude в этом проекте на Mac Studio. Правило охватывает и другие пакеты. Действует до удаления.</p>`+actions(delayed('finish:rule','Добавить правило'),go('cancel','Отмена')),'warning'):
   actions(delayed('finish:once','Разрешить один раз'),no,go('confirm:rule','Всегда разрешать…','quiet')))+
   fold('Контекст запроса',`<p>Вы попросили проверить, что две открытые вкладки показывают одинаковое время обновления.</p>`+snippet('WikiIndex.swift     +14  −6\nWikiIndexTests.swift +21  −0'))
  case 'repo':return head+`<p>Для задачи нужны исходники документации.</p>`+snippet('~/Projects/docs-site')+info('Доступ останется в проекте docs','Агенты в этом проекте смогут работать с папкой и после завершения задачи.')+actions(main('finish:repo','Подключить папку'),no)
  case 'script':return head+`<p>Проверь оба файла. Доверие распространяется на настройки проекта в .clubmate.</p>`+
   fold('setup.sh · подготовка',snippet('mkdir -p build/previews'),true)+fold('check.sh · проверка',snippet('go test ./plugins/wiki/...'),true)+
   (s.confirm?confirmBox('Разрешить скрипты clubmate?','Они смогут выполнять команды от твоего имени на Mac Studio.','finish:script','Доверять проекту'):actions(go('confirm:script','Проверить и разрешить…'),no))
  case 'remoteRun':return head+info('MacBook Pro · шаг 2 из 3','Собрать локальный предпросмотр документации. Сайт останется без изменений.')+actions(main('finish:build','Разрешить сборку'),no)
  case 'run':return head+info('Шаг 3 из 4 · выпуск 0.0.183','После согласования сборка станет доступна всем пользователям.')+note('При отказе граф остановится с ошибкой на этом шаге.','warning')+actions(main('finish:run','Разрешить выпуск'),no)
  case 'suggest':return head+`<p>Синхронизация уже работает. Можно добавить время последнего обновления в заголовок Wiki. Работа продолжится при любом выборе.</p>`+
   choice('suggestion',['Показывать рядом с названием','Оставить только в истории'])+actions(main('finish:send','Ответить',s.suggestion!=null),go('finish:later','Позже'),go('finish:backlog','В Backlog'))
  case 'gate':return head+snippet('git push origin docs-sync')+note('Проверяющий сверяет изменения с правилами проекта. При одобрении команда продолжится автоматически.')+info('Правило','Проверять отправку изменений в общий репозиторий')
  case 'land':return head+note('Проверяющий вернул изменения агенту. Ответ пользователя не нужен.')+info('WikiIndex.swift · строка 84','При повторной синхронизации дублируется запись. Агент исправляет замечание.')
  case 'done':return heading('Сегодня  /  История','Результаты')+Object.entries(s.history).filter(([id])=>localRequest(id)).map(([id,result])=>jump(id,group().rows.find(r=>r[0]===id)[1],result)).join('')+info('Обновили индекс Wiki','Mac Studio · 09:12','46 страниц')
 }
}
const outcomes={build:'Сборка разрешена',once:'Разрешено один раз',rule:'Правило сохранено',script:'Скрипты разрешены',no:'Отклонено',repo:'Папка подключена',run:'Выпуск разрешён',send:'Ответ отправлен',later:'Отложено',backlog:'Добавлено в Backlog',remote:'Уже ответили с другого устройства'}
const receipts={'Разрешено один раз':'Claude запускает тесты. Для следующей команды снова потребуется решение.','Правило сохранено':'Разрешены команды Bash(go test:*) для Claude в проекте clubmate на Mac Studio.','Отложено':'Предложение осталось в истории. Его можно вернуть в очередь.','Папка подключена':'Папка docs-site останется в проекте docs.'}
const plans=['Каждый раз при открытии страницы, даже если локальная копия ещё свежая','Только при появлении новой версии на сервере','При возврате из фона, если прошло больше пяти минут','Только после нажатия «Обновить»','По расписанию рабочего компьютера']
function questionBody(){
 return heading('Claude  /  Синхронизация Wiki','Когда обновлять страницы?')+
   (s.answers?note('Ответы отправлены. Claude продолжил работу.','success')+info('Обновление',plans[s.plan])+info('Без связи',s.cache?'Показать сообщение':'Открыть копию'):
   (s.offline?note('Связь прервалась. Черновик останется на устройстве. После подключения отправь ответ вручную.','warning'):'')+
   `<p>Жду два ответа, чтобы настроить синхронизацию.</p>`+actions(go('open:aside','Обсудить отдельно'),go('open:document','План обновления'))+
   block('1. Когда проверять версию?',choice('plan',plans))+block('2. Что делать без сети?',choice('cache',['Открыть последнюю копию с датой','Показать сообщение о недоступности']))+
   field('comment','Комментарий · по желанию')+actions(main('set:answers:yes','Отправить ответы',!s.offline&&s.plan!=null&&s.cache!=null)))
 }
function conversation(){
 switch(key){
  case 'questions':return questionBody()
  case 'aside':return (!phone()&&device!=='small'?actions(go('flip:full',s.full?'Рядом с вопросом':'На весь экран')):jump('questions','Когда обновлять страницы?'))+heading('Отдельное обсуждение  /  Только чтение','Что будет с черновиками?','Агент видит контекст основного вопроса. Файлы и ответы останутся без изменений.')+
   note('При смене версии можно сохранить локальный текст и предложить сравнить его с новой страницей.')+
   field('asideText','Что вернуть в основной разговор','Сохранять локальный черновик')+
   actions(s.answers?'':required('quote','Добавить в комментарий','asideText'),go('open:questions','Вернуться без вставки'))
  case 'document':return heading('Документ  /  Wiki  /  Версия 3','План синхронизации','При открытии показываем сохранённую страницу. Проверку версии запускаем в фоне.')+
   jump('questions','К вопросу об обновлении')+['Локальная копия','Проверка версии','Конфликт изменений'].map((t,i)=>block(`${i+1}. ${t}`,`<p>${['У каждой страницы есть дата и номер версии. При потере связи они остаются видны. Пользователь может читать текст и сохранять заметки.','После восстановления соединения сравниваем номер версии. Если документ не менялся, сохраняем положение чтения.','Если на двух устройствах изменили один абзац, показываем обе версии рядом. Пользователь выбирает текст перед публикацией.'][i]}</p>`+info('Проверка', ['Открыть статью без сети','Вернуться после правки с Mac','Сравнить два черновика'][i])+fold('Условия готовности',`<p>После повторного открытия видны источник, версия и сохранённая позиция. Неподтверждённые правки остаются локально.</p>`))).join('')+jump('aside','Обсудить сохранение черновиков')
  case 'failed':return heading('Индекс для поиска  /  09:36','Связь с агентом прервалась')+info('Успели проверить 38 из 46 страниц','Последний сохранённый результат · 09:35')+fold('Подробности',snippet('connection closed · index/39'))+(s.retry?note('Продолжаем с проверки страницы 39.','success'):actions(main('flip:retry','Повторить с места сбоя')))
  case 'closed':return heading('Импорт заметок  /  Вчера',s.reopen?'Сессия открыта':'Сессия закрыта','В Wiki добавлены 24 заметки. Документ с результатом сохранён.')+(s.reopen?field('follow','Новое сообщение'):actions(main('flip:reopen','Открыть снова')))
  case 'handoff':return s.next?heading('Новая сессия  /  История версий','Проверяю сравнение версий','Получил описание задачи, список изменённых файлов и последний результат.')+go('flip:next','К предыдущей сессии'):heading('Предыдущая сессия  /  История версий','Работа передана','Контекст заполнен. Новая сессия продолжает проверку. Переписка остаётся здесь.')+actions(main('flip:next','Открыть новую сессию'))
  case 'quota':return heading('Claude  /  Обновление каталога',s.resumed?'Работа продолжается':s.reset?'Лимит обновлён':'Пауза до 11:20')+info('Лимит за 5 часов','Время Mac Studio · Варшава',s.reset?'0%':'100%')+info('За неделю','До понедельника','65%')+(s.resumed?'':s.reset?actions(main('flip:resumed','Продолжить сейчас')):note('До обновления лимита задача остаётся на паузе. Черновик доступен.'))
 }
}
function handleDecisions(a,v){
 if(a==='finish'){s.history[key]=outcomes[v];s.confirm='';draw();return true}
 if(a==='restore'){delete s.history[key];draw();return true}
 if(a==='quote'){s.comment=[s.comment,s.asideText].filter(Boolean).join('\n');openRow('questions');return true}
}
