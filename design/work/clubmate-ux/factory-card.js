// Reading view for the six cards with a recorded history. Captions are editorial summaries.
// No document paths, message bodies or live actions are needed by the prototype.
const briefs={
 59:'Человек, впервые открывший Factory, должен сразу понять, что происходит, где нужен его ответ и что нажать.',
 56:'Открывать файлы в выбранном редакторе и сохранять результаты ревью в Clubmate, чтобы смена редактора не прерывала работу.',
 55:'Дать прямую ссылку на карточку из вики, документа, задачи и другой карточки.',
 58:'Разбирать общие проблемы команды раз в день и ночью приводить в порядок накопленные уроки.',
 57:'Проверять большую работу по частям. В каждой части видеть изменения относительно предыдущей, затем проверить сборку целиком.',
 31:'Работать с несколькими ветками на одной борде. Базовую ветку задавать для каждой карточки отдельно.'
}
const records={
 59:[
   [3,'Показывать статус документа и время решения','Так видно, какую версию проверили. Автор и шаг доступны в подробностях.'],
   [3,'Считать 15 рабочих шагов','«Готово» — итог. Число шагов на карточке и в процессе должно совпадать.'],
   [3,'Скрыть строку клавиш только в Factory','Остальные разделы Clubmate сохраняют прежнее поведение.'],
   [3,'Сохранить связи между рядами схемы','Линии показывают, как перейти от последнего шага ряда к первому шагу следующего.'],
   [3,'Использовать одинаковые названия действий','Просмотр изменений, описание и слияние должны называться одинаково на всех экранах.'],
   [2,'Проверить два варианта до начала разработки','Список оставляет место для длинных названий. В колонках проще сравнить этапы. Выбор ждёт согласования.'],
   [2,'Оставить действие агента, причину остановки и срок','Пользователю важно отличить работу от простоя и знать, когда решение перейдёт агенту.'],
   [2,'Поставить вопрос перед материалами','Документы и последнее решение дают контекст ответа. На широком экране рядом помещается маршрут.'],
   [2,'Разделить просмотр кода и согласование','Открытие изменений не означает одобрения. Перед ответом нужно показать его последствия.'],
   [2,'Перенести подсказки в меню и ⌘/','Горячие клавиши сохраняются. Те же действия должны быть доступны мышью.'],
   [2,'Определять доступ и ожидания в плагине','Старые клиенты должны сохранить возможность открыть доску даже без нового вида.'],
   [1,'Проверить макеты на реальных названиях','Для снимков восстановили момент, когда сразу несколько карточек ждали ответа.']
 ],
 56:[['Ревью кода · 24 дек, 13:23','Показывать изменения всей ветки','При слиянии нужно видеть весь объём работы с начала ветки, включая уже проверенные части.']],
 58:[['Слияние · 24 дек, 13:39','Запустить ежедневное ретро без порога','Минимальное число карточек для тихих дней рассмотрят в отдельной задаче.']]
}
const sources={
 1:'Designer · Макеты · 13:34',
 2:'Designer-2 · Проверка удобства · 14:02',
 3:'Designer-3 · Согласование дизайна · 14:07'
}
const attachments={
 55:['Архитектура ссылок на карточки','Первый вариант интерфейса','Где найти историю решения','План реализации','Уточнение архитектуры'],
 56:['Протокол редактора','Архитектура ревью','Макеты · третий круг','Итоговые макеты','План реализации'],
 58:['Архитектура ретро','Первый вариант интерфейса','Итоговые макеты','План реализации','Пробный разбор за 23 декабря'],
 57:['Архитектура проверки по частям','Первый вариант интерфейса','Итоговые макеты','План реализации'],
 31:['Первый вариант интерфейса','Итоговые макеты']
}
const cardFrame=()=>s.stack.findLast(item=>item.kind==='card'&&briefs[item.value])
const capture=key=>$('references').content.querySelector('[data-ref="'+key+'"]')
function preview(key){
 const img=capture(key)
 return img?`<img alt="${safe(img.alt)}" src="${img.src}">`:icon('doc',24)
}
const designPaperTitle=()=>capture('many')?'Борда · обычная и загруженная':'Борда проще · два варианта'
function papers(n){
 if(n!==59)return `<details class="fold"><summary>${icon('arrow',14)}Материалы${flex}<span>${attachments[n].length}</span></summary>
   <div>${attachments[n].map(name=>`<div class="paper-name">${icon('doc',15)}${name}</div>`).join('')}<small>В этом примере доступны только названия.</small></div></details>`
 const doc=(id,thumb,title,meta)=>btn('paper:'+id,`<span class="thumb">${preview(thumb)}</span>
   <span><b>${title}</b><small>${meta}</small></span>${flex}${icon('arrow',14)}`,'paper')
 return `<h4>Материалы · 2</h4>
   ${doc('design','columns',designPaperTitle(),'На согласовании · версия 2 · 14:07')}
   ${doc('base','board','Экраны Factory как есть','Проверено · 14:02')}`
}
function decisions(n){
 const data=records[n]
 if(!data)return ''
 const item=([source,what,why])=>`<article><b>${what}</b><p>${why}</p><small>${sources[source]||source}</small></article>`
 return `<h4>Решения команды · ${data.length}</h4>${item(data[0])}
   ${data.length>1?`<details class="fold"><summary>${icon('arrow',14)}Ещё ${data.length-1} решений</summary><div>${data.slice(1).map(item).join('')}</div></details>`:''}`
}
function progress(n){
 const step=atStep[n]
 const moves=events.filter(e=>e[0]===n&&['move','back'].includes(e[4]))
 const prior=moves[0]
 const last=prior?`<small>${prior[1]} дек · ${prior[2]} · ${prior[3]}</small>`:''
 const line=(label,content)=>`<div class="route-node"><small>${label}</small>${content}</div>`
 return `<div class="route-summary">
   ${prior?line(prior[4]==='back'?'Вернули с этапа':'Пройдено',`<b>${stages[prior[5]]}</b>${last}`):''}
   ${step?line('Сейчас · '+step+' из 15',btn('step:'+step,stages[step]+icon('arrow',13),'step-link')+
     btn('person:'+assigned[n],avatar(assigned[n])+assigned[n],'person'))+
     line(step===6?'После согласования':'Дальше по плану',btn('step:'+(step+1),stages[step+1]+icon('arrow',13),'step-link')):line('Итог','<b>Готово</b>')}
   ${!narrowPane()?link('path:'+n,'clock','История · '+events.filter(e=>e[0]===n).length):''}
   ${link('locate:'+n,'grid','На доске')}
   </div>`
}
// Keep the navigation row fixed. Only the title follows the scroll position.
function phoneHeader(n,state){
 const speech=panel('voice',icon('mic',20),'Голосовой ввод')
 const menu=panel(n?'cardMenu:'+n:'about',icon('more',21),'Ещё')
 if(n){
   const back=panel('close',icon('back',26),'Назад')
   const shortTitle={59:'Интерфейс борды',56:'Редакторы',58:'Ретро команды',31:'Ветки на доске'}[n]||titles[n]
   return `<div class="mobile-header detail-header">
    ${back}<div class="mobile-identity"><b title="${safe(titles[n])}">№${n}<span class="short-name"> · ${shortTitle}</span></b>
    <small><span class="${n===59?'amber':''}">${state}</span> · Clubmate</small></div>
    <div class="header-actions">${speech}${menu}</div></div>`
 }
 const workspace=btn('side','<i></i><span>clubmate</span>'+icon('down',14),'workspace-name','Clubmate · разделы борды')
 const inbox=panel('card:59',icon('tray',20),'Один вопрос ждёт ответа')
 return `<div class="mobile-header section-header">${workspace}
   <b class="short-name">${pages[s.page]}</b>
   <div class="header-actions">${inbox}${speech}${menu}</div></div>`
}
function cardMenu(n){
 return [numberLabel(n),link('path:'+n,'clock','История карточки')+
   link('locate:'+n,'grid','На доске')+(assigned[n]?link('person:'+assigned[n],'people',assigned[n]):'')]
}
function numberLabel(n){
 return '№'+n+' · '+titles[n]
}
function voicePreview(){
 const frame=cardFrame()
 const subject=frame?numberLabel(frame.value):'Борда · Clubmate'
 return ['Голосовой ввод',`<small>${subject}</small><p>Пример диктовки. В макете микрофон не включается.</p>
   <div class="notice">${frame?'Что изменилось на последнем шаге?':'Какие карточки ждут моего ответа?'}</div>
   ${row('',btn('close','Назад','secondary'))}`]
}
function readingView(n){
 const narrow=narrowPane()
 const state=n===59?'Ждёт вас':atStep[n]?stages[atStep[n]]:'Готово'
 const back=s.stack.length>1?'Назад':pages[s.page]
 const status=n===59?`<div class="review-request"><div><b>Как показывать задачи на борде?</b><p>Команда подготовила два варианта. Разработка ждёт вашего решения.</p></div>
   ${btn('paper:design','Сравнить макеты','primary')}</div>`:
   `<div class="outcome ${tint(n)}">${summaries[n]}</div>`
 const header=phone()?phoneHeader(n,state):`<div class="reading-head row">${mode==='pad'?panel('side',icon('panel'),'Боковая панель'):''}${btn('close',icon('back',15)+back,'bare')}${window.macStudy?(macStudy.boardTitle()?'<span class="card-origin">'+macStudy.boardTitle()+'</span>':''):'<span class="card-origin">Clubmate</span>'}${number(n)}${flex}<span class="${n===59?'amber':'muted'}">${state}</span></div>`
 return `${header}<div class="reading" id="reading"><div class="card-copy"><h2>${titles[n]}</h2><p class="brief">${briefs[n]}</p>
    ${status}${narrow?`<div class="route-short">${btn('path:'+n,icon('clock',14)+'История','bare')}<details class="fold route-fold"><summary>${icon('arrow',14)}${atStep[n]?'Шаг '+atStep[n]+' из 15 · '+assigned[n]:'Путь карточки'}</summary><div>${progress(n)}</div></details></div>`:''}
    ${papers(n)}${decisions(n)}
   </div>${narrow?'':progress(n)}</div>`
}
function paperInfo(v){
 const design=v==='design'
 const density=capture('many')
 const frame=(key,title,desc)=>`<section class="frame-preview"><b>${title}</b><p>${desc}</p>
   ${capture(key)?btn('enlarge:'+key,preview(key),'enlarge','Увеличить · '+title):''}</section>`
 return `<small>№59 · ${design?'Designer-3 · версия 2 · 14:07':'Designer · 13:34'}</small>
   <p>${density?(design?'В обоих примерах колонки остаются на доске. Сравните, как меняется обзор при увеличении числа колонок.':'Снимки доски на Mac и iPhone.'):design?'В исходном документе команда предложила список. В обсуждении вы выбрали направление с колонками. На момент снимка согласование в Factory ещё открыто.':'Снимки до изменений. Команда восстановила несколько одновременных запросов, чтобы проверить, заметны ли вопросы на загруженной доске.'}</p>
   <div class="paper-grid">
   ${density?(design?frame('columns','Обычная доска','Решение и работа команды.')+frame('many','11 колонок','В последней колонке 55 карточек.'):
    frame('board','Mac','Общий вид доски.')+frame('phone','iPhone','Доска на телефоне.')):design?frame('columns','Б · Колонки','Видно, на каком этапе каждая задача.')+frame('groups','А · Список','Больше места для длинных названий.'):
    frame('board','Борда','Вопросы, работа и свёрнутые колонки.')+frame('small','Узкое окно','Тот же экран при ширине 1000 pt.')}
   </div>
   ${design?'<details class="fold"><summary>'+icon('arrow')+'История версий · 2</summary><div>14:07 · Designer-3 сверил названия действий, статусы документов и счётчик шагов.<br>14:02 · Designer-2 подготовила два варианта.</div></details>':'<small>Designer-2 проверил материал в 14:02.</small>'}
   <small>Здесь показана выдержка из документа. Открытие макета не меняет статус карточки.</small>`
}
const narrowPane=()=>phone()||mode==='pad'&&side&&!window.studio?.landscape()
const touchMode=()=>phone()||mode==='pad'
const companionTabs=['Agents','Factory','Backlog','Wiki','More']
function companionBar(){
 if(window.studio)return studio.bar()
 return `<nav class="glass-bar" aria-label="Clubmate">${companionTabs.map((name,i)=>
   btn('root:'+name,icon(['spark','grid','plan','doc','more'][i],19)+name,'root-item',name,`aria-current="${i===1?'page':'false'}"`)).join('')}</nav>`
}
function followReading(){
 if(!touchMode())return
 const app=$('app')
 for(const scroll of app.querySelectorAll('#reading,#scroll,.stack,.sheet')){
   const target=scroll.matches('.sheet')?scroll:app
   const title=phone()?scroll.querySelector('.card-copy>h2,.pagehead h2'):null
   // The title can wrap. Hand it off only after the last line has passed the controls.
   const syncTitle=()=>{
     if(title)app.classList.toggle('titled',scroll.scrollTop>=title.offsetTop+title.offsetHeight-52)
     if(phone()&&scroll.matches('.stack')&&scroll.clientHeight){
       if(scroll.scrollTop>=36)app.classList.add('titled')
       else if(scroll.scrollTop<=4)app.classList.remove('titled')
     }
   }
   syncTitle()
   let prev=scroll.scrollTop
   scroll.onscroll=()=>{
     syncTitle()
     const y=scroll.scrollTop
     if(y<=6||y<prev-3)target.classList.remove('compact')
     else if(y>=30&&y>prev)target.classList.add('compact')
     prev=y
   }
 }
}
