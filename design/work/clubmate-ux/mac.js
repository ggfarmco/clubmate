window.macStudy=(()=>{
const preview=$('window')
let section='agents',compact=false,before=false
let zoom=false
const narrow=()=>compact
const width=()=>narrow()?800:1280
function fit(){
 const scale=zoom?1:Math.min(1,$('canvas').clientWidth/width())
 $('bounds').style.cssText=`width:${width()*scale}px;height:${800*scale}px`
 preview.style.cssText=$('app').style.cssText=`width:${width()}px;height:800px;transform:scale(${scale})`
 $('zoom').textContent=zoom?'Вписать':'1:1'
}
function render(){
 if(!before){
  window.studio.present(section,narrow()?'small':'mac')
  return
 }
 sync()
}
function sync(area){
 if(area){section=area;before=false}
 preview.hidden=!!area
 $('app').hidden=!area
 if(area)preview.replaceChildren()
 const inSettings=macSettings.visible()
 const [name,large,small,point,note,hint]=scenes[inSettings?'settings':section]
 const src=narrow()?small:large
 const settings=['cron','hooks','processes','graph','gates']
 const overview=Object.entries(scenes).filter(([id])=>!settings.includes(id)).map(([id,e])=>[id,e[0]])
 $('views').innerHTML=tabs(Object.fromEntries(overview),inSettings?'settings':section,'view')
 $('size').innerHTML=tabs({wide:'1280 pt',small:'800 pt'},narrow()?'small':'wide','size')
 const board=!inSettings&&section==='factory'
 const hasFrame=board&&!!window.registry?.[src]
 $('compare').hidden=!src||(board&&!hasFrame)
 if($('compare').hidden)before=false
 $('compare').innerHTML=tabs({original:board?'Утверждено':'Снимок',review:'С правками'},before?'original':'review','compare')
 $('caption').disabled=$('marks').disabled=before
 $('quickDemo').disabled=before||inSettings
 $('boardExample').hidden=!board||before||!!releaseBoard
 $('terminalLoad').hidden=inSettings||section!=='term'||before
 $('point').textContent=point
 $('note').textContent=note
 $('try').textContent=before?'Исходный снимок из реестра. Выбери «С правками» для проверки изменений.':hint
 if(board&&before)$('try').textContent='Утверждённый макет №59. Выбери «С правками», чтобы открыть интерактивную доску.'
 $('source').textContent=board?(before?'Factory  ·  №59  ·  v5  ·  24.12.2026':'Factory  ·  данные макета 09'):area?(macTools.owns(section)||section==='permit'?'Макет 14':'Макет 11  ·  24.12.2026'):`${src}  ·  23.12.2026`
 $('bounds').classList.toggle('marked',$('marks').checked)
 if(inSettings)$('source').textContent=before?'Настройки · реестр 23 декабря':'Макет 14 · настройки Mac и проекта'
 if(area){if(!inSettings)window.macLoad?.describe(section);fit();return}
 preview.className=narrow()?'light':''
 if(inSettings)preview.innerHTML=`<img class="pref-reference" alt="Окно настроек Agents из реестра" src="${window.registry?.[src]||'../../../build/design-registry/'+src+'.png'}">`
 else if(board&&hasFrame)preview.innerHTML=`<img class="approved" alt="Борда проще · версия 5" src="${window.registry[src]}">`
 else preview.innerHTML=`<img alt="Clubmate · ${name}" draggable="false" src="${window.registry?.[src]||'../../../build/design-registry/'+src+'.png'}">`
 fit()
}
function act(action){
 const [a,v]=action.split(':')
 if(a==='view'){
   before=false
   if(macSettings.owns(v))return studio.handle('prefs:'+v+(v==='graph'?':detail':''))
   macSettings.close()
   section=v
 }
 else if(a==='compare')before=v==='original'
 else if(a==='size'){compact=v==='small';if(narrow()&&!scenes[section][2])before=false}
 render()
}
document.addEventListener('click',e=>{
 const action=e.target.closest('[data-act]')?.dataset.act
 if(action==='enterBlocked'){e.stopImmediatePropagation();locate(columns[3]);return}
 if(e.target.closest('#app')&&!action?.startsWith('view:'))return
 e.stopImmediatePropagation()
 if(action)act(action)
})
document.addEventListener('keydown',e=>{
 if(e.metaKey&&e.code==='Comma'&&!e.repeat){
   e.preventDefault()
   if(!$('personalSpace')&&!$('spacePicker'))act('view:lastSettings')
 }
})
$('quickDemo').onclick=()=>{
 if(!$('app').querySelector('.ws-veil,#spacePicker,#personalSpace'))studio.handle('quick')
}
let releaseBoard,mainBoard,chosen=0
const boardNames=['Борда','Релизы']
$('boardExample').onclick=()=>{
 if(releaseBoard)return
 mainBoard=columns.slice()
 releaseBoard=columns.map(c=>({...c,items:[]}))
 render()
}
function chooseBoard(id){
 if(chosen===id)return
 chosen=id
 columns.splice(0,columns.length,...(id?releaseBoard:mainBoard))
 s.lane=1;s.left=0;s.returnTo=null
}
function target(){
 if(!releaseBoard)return ''
 return '<label class="board-target">Доска<select id="boardTarget">'+boardNames.map((name,i)=>
   `<option value="${i}" ${chosen===i?'selected':''}>${name}</option>`).join('')+'</select></label>'
}
function options(){
 const rows=releaseBoard?boardNames:[boardNames[0]]
 return rows.map((name,i)=>btn('pickBoard:'+i,icon('grid')+name,'navitem'+(chosen===i?' current':''))).join('')
}
function boardTitle(){
 return releaseBoard?boardNames[chosen]:''
}
$('terminalLoad').onclick=()=>{macTools.populate();render()}
$('zoom').onclick=()=>{zoom=!zoom;fit()}
$('caption').onchange=$('marks').onchange=render
window.addEventListener('resize',fit)
function footer(area,limit,showBell){
 const entries=[['agents','spark'],['factory','grid'],['wiki','doc'],['tasks','plan'],['term','term']]
 const buttons=entries.map(([id,symbol])=>btn('view:'+id,icon(symbol,16),area===id?'on':'',scenes[id][0])).join('')
 const label=$('caption').checked&&entries.some(([id])=>id===area)?'<b>'+scenes[area][0]+'</b>':''
 return `<div class="macDock">${macFolders.toggle()}${buttons}${label}${flex}${limit}${showBell?macLibrary.bell():''}</div>`
}
function boards(){
 return `<aside>${row('<i class="lights"></i>'+panel('side',icon('panel'),'Скрыть список')+'<b>Factory</b>',panel('newBoardCard',icon('plus',18),'Новая карточка'))}
 ${btn('find',icon('search')+'Найти карточку','navitem boardSearch')}
 ${chosen?'':btn('card:59',icon('tray')+'Ждут вас'+flex+'<b class="amber">1</b>','navitem')}
 ${btn('enterBlocked',icon('alert')+'Заблокировано'+flex+'<small>0</small>','navitem')}
 <div class="group">Доски</div>
 ${options()}
 ${btn('configure:board',icon('spark')+'Настроить с агентом','navitem')}
 ${btn('configure:newBoard',icon('spark')+'Создать с агентом','navitem')}
 </aside>`
}
return {sync,fit,footer,boards,chooseBoard,boardTitle,target,secondary:()=>chosen===1,boardOf:id=>releaseBoard?.some(col=>col.items.includes(id))?1:0,start(){render();if(document.body.hasAttribute('data-show-settings'))act('view:settings')}}
})()
