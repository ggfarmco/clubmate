// Mac-only prototype. Use sample folders in the shared design.
window.macFolders=(()=>{
const folders=['clubmate','design-notes','ui-kit','shop','shop-inventory']
const choices=[...folders,'clubmate-demo','docs-preview']
const available=()=>choices.filter(name=>!folders.includes(name))
const quantity=(n,one,few,many)=>n+' '+(n%100>=11&&n%100<=14?many:n%10===1?one:n%10>=2&&n%10<=4?few:many)
const count=()=>quantity(folders.length,'папка','папки','папок')
const active=name=>(name==='clubmate'?14:0)+studio.folderSessions(name)
let index=0,mode='',anchor
function rows(){
 return folders.map((name,i)=>{
   const n=active(name)
   const suffix=n?'<small>'+n+'</small>':''
   return button(i,icon('folder')+safe(name)+flex+suffix)
 }).join('')
}
const button=(id,label,title='')=>`<button data-folder="${id}" ${title?`aria-label="${title}" title="${title}"`:''}>${label}</button>`
const toggle=()=>button('spaces','clubmate '+icon('down',12),'Рабочие пространства')+button('folders',icon('folder',17),'Папки clubmate')
function close(focus=false){
 $('folderMenu')?.remove()
 if(focus)anchor?.focus({preventScroll:true})
 mode=''
}
function show(next,selected=0){
 close()
 mode=next
 const menu=document.createElement('section')
 menu.id='folderMenu'
 menu.setAttribute('aria-label','Папки и рабочие пространства')
 const name=safe(folders[index])
 const head=t=>`<div class="folder-head">${t}</div>`
 const back=button('back',icon('back')+'К папкам')
 let html=''
 if(mode==='folders'){
   html=head('clubmate · '+count())+rows()+
   button('add',icon('plus')+'Добавить папку…')+button('manage',icon('sliders')+'Настроить папки…')
 }else if(mode==='add'){
   html=back+head('Добавить папку в clubmate')+available().map(name=>button('add-'+name,icon('folder')+name)).join('')+
    '<p>'+(available().length?'Выбор папки в макете.':'Все папки из примера уже подключены.')+'</p>'
 }else{
   html=back+head(name)+(!active(folders[index])?'<p>Нет открытых сессий</p>':button('show',icon('panel')+'Показать в Agents'))+
    button('new',icon('plus')+'Начать сессию здесь')+button('path',icon('folder')+'Показать путь')+
    (mode==='path'?`<p>${path(name)}</p>`:'')
 }
 menu.innerHTML=html
 const host=$('app').hidden?$('window'):$('app')
 host.append(menu)
 const offset=anchor.getBoundingClientRect().left-host.getBoundingClientRect().left
 menu.style.setProperty('--pin',Math.max(20,offset*host.offsetWidth/host.getBoundingClientRect().width+4)+'px')
 menu.querySelectorAll('button')[selected]?.focus({preventScroll:true})
}
function choose(id){
 if(id==='close')return close(true)
 if(id==='back')return show('folders',index)
 if(id==='manage'){
   close()
   return studio.handle('prefs:folders')
 }
 if(id.startsWith('add-')){
   const name=id.slice(4)
   if(available().includes(name))folders.push(name)
   index=folders.length-1
   return show('folders',index)
 }
 if(/^\d+$/.test(id)){
   index=Number(id)
   if(!active(folders[index]))return show('actions',1)
   id='show'
 }
 if(['show','new'].includes(id)){
   close()
   window.studio.folder(folders[index],id==='new')
   return
 }
 if(id==='spaces'){close();macSpaces.picker(anchor);return}
 show(id)
}
document.addEventListener('click',e=>{
 const b=e.target.closest('[data-folder]')
 if(!b){if(!e.target.closest('#folderMenu'))close();return}
 e.stopImmediatePropagation()
 if(!b.closest('#folderMenu')){
   anchor=b
   if(mode===b.dataset.folder)return close(true)
   index=0
 }
 choose(b.dataset.folder)
},true)
document.addEventListener('contextmenu',e=>{
 const b=e.target.closest('#folderMenu [data-folder]')
 if(b&&/^\d+$/.test(b.dataset.folder)){e.preventDefault();index=+b.dataset.folder;show('actions',1)}
})
document.addEventListener('keydown',e=>{
 const menu=$('folderMenu')
 if(!menu)return
 const buttons=[...menu.querySelectorAll('button')],at=buttons.indexOf(document.activeElement)
 const step=({j:1,k:-1,ArrowDown:1,ArrowUp:-1,Tab:e.shiftKey?-1:1})[e.key]
 e.stopImmediatePropagation()
 if(step){e.preventDefault();buttons[(at+step+buttons.length)%buttons.length].focus({preventScroll:true})}
 if(e.key==='Escape'){e.preventDefault();close(true)}
 if(e.key==='m'&&mode==='folders'&&at>=0&&at<folders.length){index=at;show('actions',1)}
},true)
// A single set of folders backs both entry points. All changes stay in this document.
Object.assign(shapes,{sliders:'M3 7h3m4 0h11M3 17h11m4 0h3M10 7a2 2 0 1 1-4 0 2 2 0 0 1 4 0M18 17a2 2 0 1 1-4 0 2 2 0 0 1 4 0',minus:'M5 12h14'})
const control=(key,label,title='')=>`<button data-dir="${key}" ${title?`title="${title}" aria-label="${title}"`:''}>${label}</button>`
const base='~/src/'
const path=name=>base+name
function settings(action='',selected=''){
 const cancel=control('cancel','Отмена')
 const items=folders.map(name=>{
   const n=active(name)
   const use=n?`<small>${quantity(n,'сессия','сессии','сессий')}</small>`:''
   const detail=action==='remove'&&selected===name
   const blocked=n||folders.length===1
   const why=folders.length===1?'В рабочем пространстве должна остаться хотя бы одна папка.':
    n?'Сначала закрой открытые сессии в этой папке.':'Файлы останутся на диске. Связанные задания Cron встанут на паузу.'
   const ask=detail?`<div class="dir-confirm"><b>${blocked?'Папка нужна проекту':'Убрать '+name+' из clubmate?'}</b>
    <small>${why}</small><div>${blocked?control('cancel','Понятно'):cancel+control('confirm:'+name,'Убрать из проекта')}</div></div>`:''
   return `<div class="dir-item"><div class="dir-row">${icon('folder',18)}<div>${name}<small>${path(name)}</small></div>
     ${use}${control('remove:'+name,icon('minus',15),'Убрать '+name+' из clubmate')}</div>${ask}</div>`
 }).join('')
 const add=action==='pick'?`<div class="dir-pick"><div class="row"><b>Добавить папку в clubmate</b>${flex}${cancel}</div>
   <small>Пример выбора из ${base}</small>
   ${available().map(name=>control('attach:'+name,icon('folder')+name+flex+icon('plus',14))).join('')}</div>`:
   available().length?control('pick',icon('plus',15)+'Добавить папку…'):'<small>Все папки из примера подключены.</small>'
 return `<div id="dirSettings"><div class="row"><h2>Папки</h2>${flex}<small>${count()}</small></div><div class="dir-list">${items}</div>${add}
    <small class="dir-hint">Значок папки внизу окна открывает этот же список для быстрого перехода к сессиям.</small></div>`
}
function update(button){
 const [action,name]=button.dataset.dir.split(':')
 if(action==='attach'&&available().includes(name))folders.push(name)
 if(action==='confirm'&&folders.includes(name)&&!active(name)&&folders.length>1)folders.splice(folders.indexOf(name),1)
 $('dirSettings').outerHTML=settings(action,name)
 const target=$('dirSettings').querySelector('.dir-confirm button,.dir-pick button,[data-dir="pick"]')||$('dirSettings').querySelector('button')
 target?.focus({preventScroll:true})
 if(action==='pick'||action==='remove')target?.closest('.dir-confirm,.dir-pick')?.scrollIntoView({block:'nearest'})
}
return {toggle,count,settings,update,match:q=>folders.some(name=>q(name))}
})()
