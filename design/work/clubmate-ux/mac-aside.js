// Local prototype. Conversations stay attached to their passage, question or option.
window.macAside=(()=>{
const place=w=>w.overlay==='doc'?'document':'session'
 const active=(w,c)=>c.threads?.[c.openAside?.[place(w)]]
 const threadIcon=icon('thread',15)
 const action=(id,label,style='bare',title='')=>btn('aside:'+id,label,style,title)
 const open=(id,compact=false)=>action(id,threadIcon+(compact?'':'Ask aside'),'bare ask-aside','Ask aside · обсудить отдельно')
 function question(i){return open('question:'+i)}
 function option(i,j,choice){return `<div class="aside-option">${choice}${open('option:'+i+'-'+j,true)}</div>`}
 const prompts=[
   ['Что произойдёт при двух сборках сразу?','При отдельных лимитах активная сборка не заглушит второй проект. Две сводки могут прийти в одну минуту.'],
   ['Что будет при непрерывной сборке?','Если ждать паузу, сводка может задержаться до конца сборки. Таймер даст один отчёт в минуту, даже если события идут непрерывно.'],
   ['Как не пропустить сбой ночью?','Отправить первую ошибку сразу. Повторы с тем же текстом и ссылку на журнал можно собрать в ближайшей сводке.']
 ]
 function panel(t,c){
   const last=t.messages.at(-1)
   const returns=t.where==='document'||c.phase==='doc'?'В комментарий':c.phase==='question'?'В свой ответ':'В черновик'
   const finish=last?`<div class="aside-return">${action('return',icon('back',14)+returns,'secondary')}${t.where==='document'&&t.option!=null?action('select','Выбрать и добавить заметку'):''}</div>`:''
   return `<section id="asideThread" aria-label="Ask aside">
    ${row(threadIcon+'<b>Ask aside</b>',`<small>Только чтение</small>`+action('hide',icon('down',16),'bare','Свернуть ветку'),'aside-top')}
    <div class="aside-scroll"><div class="aside-anchor"><small>${safe(t.from)}</small><p>${safe(t.quote)}</p></div>
    ${t.messages.map(m=>`<div class="aside-mine">${safe(m)}</div><p>${safe(t.reply)}</p>`).join('')}
    ${last?finish:`<p class="aside-help">Ветка видит контекст сессии. Переписка останется здесь.</p>${action('hint',t.hint,'aside-hint')}`}
    </div>
    <div class="ws-write"><textarea id="asideInput" rows="2" placeholder="Спросить отдельно…" aria-label="Спросить отдельно">${safe(t.draft)}</textarea>
    ${row('<small>Пример ответа</small>',btn('aside:send',icon('up',16),'primary','Отправить в ветку',t.draft.trim()?'':'disabled'))}</div></section>`
 }
 function mount(w,c){
   const doc=w.overlay==='doc'
   if(w.area!=='agents'||w.times||w.overlay&&!doc)return
   const root=doc?document.querySelector('.doc-panel'):document.querySelector('#app .pane')
   const passage=root.querySelector('.log>p')
   if(passage&&(!c.snapshot||c.main)&&!c.permission){
     passage.classList.add('aside-passage')
     passage.insertAdjacentHTML('afterend',open('passage'))
   }
   const t=active(w,c)
   if(!t||!doc&&t.field!=null&&c.phase!=='question')return
   if(t.hidden){
     const target=doc?root.querySelector('.ws-docbar'):root.querySelector('.titlebar')
     target.insertAdjacentHTML('beforeend',action('show',threadIcon+'Ветка','secondary'))
     return
   }
   const parent=doc?root:root.parentNode
   if(!doc){
     const split=document.createElement('div')
     split.className='aside-split'
     parent.insertBefore(split,root)
     split.append(root)
     split.insertAdjacentHTML('beforeend',panel(t,c))
   }else root.insertAdjacentHTML('beforeend',panel(t,c))
   const field=$('asideInput'),history=$('asideThread').querySelector('.aside-scroll')
   history.scrollTop=history.scrollHeight
   field.oninput=()=>{
     t.draft=field.value
     $('asideThread').querySelector('[data-act="aside:send"]').disabled=!t.draft.trim()
   }
 }
 function act(w,c,op,key,questions){
   c.threads??={}
   c.openAside??={}
   const where=place(w)
   if(['passage','option','question'].includes(op)){
     const passage=document.querySelector('#app .aside-passage')
     const selection=getSelection()
     const selected=passage?.contains(selection.anchorNode)&&passage.contains(selection.focusNode)&&selection.toString().trim()
     const [field,option]=key?key.split('-').map(Number):[]
     const quote=key?questions[field][2][option]||questions[field][0]:selected||passage.textContent
     const id=where+'-'+op+'-'+(key||quote)
     const [hint,reply]=prompts[field]||(c.main?
       ['Где найти предыдущие запуски?','Раскрой «По расписанию», выбери задание и открой «Запуски этого задания». Закрытые запуски остаются в истории.']:
       c.example?prompts[1]:['Что стоит уточнить?','Сначала уточнить ожидаемый результат и способ проверки. Это можно обсудить до запуска работы.'])
     c.openAside[where]=id
     c.threads[id]??={quote,field,option,where,hint,reply,draft:'',messages:[],from:option!=null?questions[field][0]:where==='document'?'Ask Document':c.title}
   }
   const t=active(w,c)
   t.hidden=op==='hide'
   if(op==='hint')t.draft=t.hint
   if(op==='send'&&t.draft.trim()){t.messages.push(t.draft.trim());t.draft=''}
   if(op==='return'||op==='select'){
     const append=value=>[value,t.reply].filter(Boolean).join('\n\n')
     if(where==='session'&&t.field==null&&c.phase==='doc'){
       c.comment=append(c.comment);t.hidden=true;w.overlay='doc';return 'comment'
     }
     if(where==='document'){
       if(op==='select')c.answers[t.field]=t.quote
       c.comment=append(c.comment)
     }else if(c.phase==='question'){
       const i=t.field??0,prev=c.answers[i]
       c.fold=false
       c.answers[i]=append(questions[i][2].includes(prev)?'':prev)
     }else c.draft=append(c.draft)
     t.hidden=true
     return where==='document'?'comment':c.phase==='question'?'own0':'say'
   }
   return t.hidden?'':'asideInput'
 }
 document.addEventListener('mousedown',e=>{
   if(e.target.closest('[data-act="aside:passage"]'))e.preventDefault()
 })
 return {mount,act,question,option}
})()
