// Switching and closing workspaces only affects this preview.
window.macSpaces=(()=>{
const house='<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"><path d="M3 10 12 3l9 7v11h-7v-7h-4v7H3z"/></svg>'
const host=()=>$('app').hidden?$('window'):$('app')
const button=(id,label,cls='')=>`<button data-space="${id}" class="${cls}">${label}</button>`
let focus,project=true,opened=false,draft='',message=''
function close(){
 $('spacePicker')?.remove()
 if(focus?.isConnected)focus.focus({preventScroll:true})
}
function tile(key,title,content,current){
 return `<div class="space-tile"><button data-space="${key}" class="space-select" aria-label="${title}" aria-pressed="${current}">
 <span class="space-shot">${content}</span><span class="space-caption">${current?'<i></i>':''}${key==='personal'?house:''}${title}</span></button>
 ${key==='open'?'':button('close-'+key,icon('close',13)+`<span>Закрыть ${title}</span>`,'space-x')}</div>`
}
function picker(anchor,picking=false){
 if(anchor)focus=anchor
 $('spacePicker')?.remove()
 const frame=host(),personal=!!$('personalSpace')
 const layer=document.createElement('div')
 layer.id='spacePicker'
 layer.className='space-veil'
 const compact=frame.offsetWidth<900
 const tiles=(opened?tile('personal','Home',`<span class="space-house">${house}</span>`,personal):'')+
  (project?tile('project','clubmate','',!personal):'')+tile('open','Открыть…',icon('plus',30),false)
 const links=(opened?'':button('personal',house+'Home'))+(personal?'':button('settings','Настройки…'))+flex+button('start',icon('spark')+'Старт в '+(personal?'Home':'clubmate'))
 const grid=`<div class="space-grid">${tiles}</div><div class="space-links">${links}</div>`
 const pick=`<div class="space-recent">${button('back',icon('back')+'Рабочие пространства')}<small>Недавние</small>${button('project',icon('folder')+'clubmate')}${button('personal',house+'Home')}</div>`
 layer.innerHTML=`<section role="dialog" aria-modal="true" aria-label="Рабочие пространства" class="space-dialog ${compact?'compact':''}">${picking?pick:grid}</section>`
 const shot=layer.querySelector('[data-space="project"] .space-shot')
 if(shot){
   // A miniature of the visible panes, with all controls removed from tab order.
   const copy=frame.cloneNode(true)
   copy.querySelector('#personalSpace')?.remove()
   copy.querySelectorAll('[id]').forEach(x=>x.removeAttribute('id'))
   copy.removeAttribute('id')
   copy.inert=true
   copy.classList.add('space-copy')
   const scale=(compact?208:240)/frame.offsetWidth
   copy.style.cssText=`width:${frame.offsetWidth}px;height:800px;transform:scale(${scale});transform-origin:top left`
   shot.append(copy)
 }
 frame.append(layer)
 const selected=layer.querySelector('[aria-pressed=true]')||layer.querySelector('button')
 selected.focus({preventScroll:true})
}
function personal(){
 opened=true
 $('personalSpace')?.remove()
 const layer=document.createElement('div')
 layer.id='personalSpace'
 layer.innerHTML=`<div class="personal-body"><div class="row"><i class="lights"></i>${house} Home</div>
 <div class="personal-start">${house}<h2>Home</h2><p>Для задач вне проектов</p>
 ${message?`<div class="bubble">${safe(message)}</div>`:''}
 <div class="personal-input"><textarea rows="2" placeholder="Напиши задачу…" aria-label="Задача в Home">${safe(draft)}</textarea>
 <div class="row">${icon('spark')} Agents · Home ${flex}${button('submit',icon('up')+'Начать','primary')}</div></div></div></div>
 <div class="macDock">${button('spaces','Home '+icon('down',12))}${flex}Пример · Home</div>`
 host().append(layer)
 const field=layer.querySelector('textarea')
 field.oninput=()=>{draft=field.value;layer.querySelector('[data-space=submit]').disabled=!draft.trim()}
 field.oninput()
 field.focus({preventScroll:true})
}
function choose(id){
 if(id==='open'||id==='back')return picker(null,id==='open')
 close()
 if(id==='spaces')return picker(document.querySelector('#personalSpace [data-space=spaces]'))
 if(id==='settings')return document.querySelector('#views [data-act="view:settings"]').click()
 if(id==='personal')return personal()
 if(id==='submit'){message=draft;draft='';return personal()}
 if(id==='project'){project=true;$('personalSpace')?.remove();return}
 if(id==='start'){
   if($('personalSpace')){message='';return personal()}
   project=true
   return document.querySelector('#views [data-act="view:home"]').click()
 }
 if(id==='close-project'){project=false;if(!$('personalSpace'))personal()}
 if(id==='close-personal'){opened=false;project=true;$('personalSpace')?.remove()}
 picker()
}
document.addEventListener('click',e=>{
 const b=e.target.closest('[data-space]')
 if(!b&&!e.target.closest('#spacePicker,#personalSpace'))return
 e.stopImmediatePropagation()
 if(b)choose(b.dataset.space)
 else if(e.target.id==='spacePicker')close()
},true)
document.addEventListener('keydown',e=>{
 const layer=$('spacePicker')
 if(e.ctrlKey&&e.metaKey&&e.code==='KeyW'){
   e.preventDefault();e.stopImmediatePropagation()
   return layer?close():picker(document.activeElement)
 }
 if(!layer){
   if(e.target.closest('#personalSpace'))e.stopImmediatePropagation()
   return
 }
 e.stopImmediatePropagation()
 if(e.key==='Escape'){e.preventDefault();close();return}
 const options=[...layer.querySelectorAll('button[data-space]:not(.space-x)')].filter(el=>!el.closest('[inert]'))
 const idx=options.indexOf(document.activeElement)
 const step=({h:-1,k:-1,l:1,j:1,ArrowRight:1,ArrowDown:1,ArrowLeft:-1,ArrowUp:-1,Tab:e.shiftKey?-1:1})[e.key]
 if(step){e.preventDefault();options[(idx+step+options.length)%options.length].focus({preventScroll:true})}
 if(e.key==='Backspace'&&['personal','project'].includes(options[idx]?.dataset.space)){
   e.preventDefault();choose('close-'+options[idx].dataset.space)
 }
},true)
return {picker}
})()
