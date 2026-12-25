// The Duo studies share the phone's navigation and draft state. Only the layout changes.
function fitDuo(native){
 const stage=$('stage'),box=$('phone'),el=box.firstElementChild
 const {w,h}=poses[pose]
 stage.dataset.pose=pose
 $('pad').hidden=true
 box.hidden=false
 const scale=native?1:Math.min(1,stage.clientWidth/(w+14))
 box.style.width=(w+14)*scale+'px'
 box.style.height=(h+14)*scale+'px'
 el.style.transform='scale('+scale+')'
}
function duoLayout(v,el){
 const split=el.querySelector('.split')
 const half=html=>{
   const node=document.createElement('div')
   node.className='duoHalf'
   node.innerHTML=html
   return node
 }
 const fold=pose!=='outer',factory=v.area==='factory',card=factory&&v.board.card
 const laptop=pose==='laptop'
 const single=split.firstElementChild
 if(fold){
   const first=half(''),second=half('')
   if(factory){
     if(card){
       const board={...v,board:{...v.board,card:0,root:false}}
       first.innerHTML=factoryView(board)
       first.querySelector('[data-act="factory:root"]')?.remove()
       second.append(single)
     }else{
       first.innerHTML=boardRoot(v)
       const body=half(factoryView({...v,board:{...v.board,root:false}})).firstElementChild
       body.querySelector('[data-act="factory:root"]')?.remove()
       body.querySelector('[data-act="factory:new"]')?.remove()
       second.append(body)
     }
   }else if(!v.id){
     first.append(single)
     second.innerHTML='<section class="detail duoInbox"><div class="scroll" data-scroll="duoInbox">'+group('Ждут ответа',waiting().map(id=>sessionRow(v,id)).join(''))+group('За ночь',sessionRow(v,'cron'))+'</div></section>'
   }else if(!laptop){
     first.innerHTML=sidebar(v)
     second.append(single)
     if(!v.document)single.querySelector('[data-act=back]')?.remove()
   }else{
     first.append(single)
     const lower=document.createElement('section')
     lower.className='detail lower'
     second.append(lower)
     if(v.document){
       const article=single.querySelector('.reader article')
       lower.innerHTML='<div class="scroll reader" data-scroll="duoDecisions"><article></article></div>'
       lower.querySelector('article').append(...article.querySelectorAll('section'))
       lower.append(single.querySelector('.docFoot'))
       for(const q of questions)article.insertAdjacentHTML('beforeend','<p>'+q[1]+'</p>')
       lower.querySelectorAll('details').forEach(info=>info.remove())
     }else{
       lower.append(single.querySelector('.actionArea'))
     }
   }
   split.replaceChildren(first,second)
   for(const node of first.querySelectorAll('.bar'))node.remove()
   if(laptop&&!second.querySelector('.bar')&&(!v.id&&!card||factory&&!card)){
     second.firstElementChild.insertAdjacentHTML('beforeend',bar(v))
   }
 }
 if(!laptop){
   const rail=document.createElement('div')
   rail.className='duoRail'
   const host=fold?split.lastElementChild:split
   const tools=host.querySelectorAll('.heading>button,.boardTop>button,.boardTop .tools button,.listTop .tools button')
   rail.append(...tools)
   split.querySelectorAll('.bar').forEach(node=>node.remove())
   if(fold||(!card&&(factory||!v.id)))rail.insertAdjacentHTML('beforeend',bar(v))
   host.append(rail)
   if(fold){
     rail.insertAdjacentHTML('afterbegin',tool('duoLeft','panel','Показать левую половину','duoSwitch'))
     const left=split.firstElementChild
     left.querySelector('.tools')?.insertAdjacentHTML('beforeend',tool('duoRight','arrow','Показать правую половину','duoSwitch'))
     const right=v.rightHalf??(factory?!v.board.root:!!v.id)
     if(right)split.scrollLeft=split.scrollWidth
     split.onscroll=()=>{
       if(split.isConnected&&split.scrollWidth>split.clientWidth)v.rightHalf=split.scrollLeft>split.clientWidth/2
     }
   }
 }
 if(v.sheet&&fold){
   const veil=el.querySelector('.veil')
   veil.classList.add('duoDialog')
 }
}
