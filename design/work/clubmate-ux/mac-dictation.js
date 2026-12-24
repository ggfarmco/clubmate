// Mac prototype only. A fixed sample stands in for recognition. No audio is requested.
;(()=>{
 let take
 const phrase=field=>{
   if(field.id==='capture')return 'Спроси у других агентов, как прошла ночная сборка.'
   if(field.id==='prefSearch')return 'Папки'
   if(field.id==='asideInput')return 'Как это повлияет на расписание?'
   if(field.id==='searchBox')return 'уведомления'
   if(field.type==='search')return 'сборка'
   if(field.id.startsWith('own'))return 'Только для критических ошибок.'
   return 'Проверь ночную сборку.'
 }
 function stop(insert=false){
   if(!take)return
   const {field,from,to,text,bubble}=take
   take=null
   bubble.remove()
   field.classList.remove('dictating')
   if(!insert||!field.isConnected||field!==document.activeElement||field.disabled||field.readOnly)return
   const left=field.value.slice(0,from),right=field.value.slice(to)
   const gap=/[\p{L}\p{N}]$/u.test(left)?' ':''
   const tail=/^[\p{L}\p{N}]/u.test(right)?' ':''
   const limit=field.maxLength<0?Infinity:Math.max(0,field.maxLength-left.length-right.length)
   const value=(gap+text+tail).slice(0,limit)
   if(!value.trim())return
   field.setRangeText(value,from,to,'end')
   field.dispatchEvent(new InputEvent('input',{bubbles:true,inputType:'insertText',data:value}))
 }
 function start(field){
   const app=$('app')
   const bubble=document.createElement('div')
   const text=phrase(field)
   bubble.id='dictationPreview'
   bubble.setAttribute('role','status')
   bubble.innerHTML='<i></i><div><b>Диктовка · пример</b><span>'+text+'</span></div><small>Esc</small>'
   app.append(bubble)
   const box=field.getBoundingClientRect(),frame=app.getBoundingClientRect(),scale=frame.width/app.offsetWidth
   const top=(box.top-frame.top)/scale-bubble.offsetHeight-9
   bubble.style.top=(top<6?(box.bottom-frame.top)/scale+9:top)+'px'
   bubble.style.left=Math.max(8,Math.min((box.left-frame.left)/scale,app.offsetWidth-bubble.offsetWidth-8))+'px'
   field.classList.add('dictating')
   take={field,bubble,text,from:field.selectionStart,to:field.selectionEnd,since:performance.now()}
 }
 document.addEventListener('keydown',e=>{
   if(e.isComposing)return
   if(take&&['Escape','Enter'].includes(e.key)){
     e.preventDefault();e.stopImmediatePropagation();stop(e.key==='Enter');return
   }
   if(!e.altKey||e.ctrlKey||e.shiftKey||e.metaKey||e.code!=='Space'){
     if(take&&!['Alt','Shift','Meta','Control'].includes(e.key))stop()
     return
   }
   const field=e.target
   if(!macSettings.dictation()||!field.closest('#app')||!field.matches('textarea,input:not([type]),input[type=text],input[type=search]')||
     field.disabled||field.readOnly||field.closest('[inert]')||field.autocomplete==='one-time-code')return
   e.preventDefault();e.stopImmediatePropagation()
   if(e.repeat)return
   if(take)stop(true)
   else start(field)
 },true)
 document.addEventListener('keyup',e=>{
   if(e.code!=='Space'||!take||take.latched)return
   if(performance.now()-take.since>=300)stop(true)
   else take.latched=true
 },true)
 document.addEventListener('focusout',e=>{if(e.target===take?.field)stop()},true)
 document.addEventListener('pointerdown',()=>stop(),true)
 window.addEventListener('blur',()=>stop())
})()
