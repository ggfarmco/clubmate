const $=id=>document.getElementById(id)
const labels={none:'Без макета',part:'Частично',yes:'Есть макет'}
const devices={mac:'Mac',iphone:'iPhone',ipad:'iPad'}
const meta=id=>window.registry?.[id]||{device:id.startsWith('Pad-')?'ipad':/^(P-|PE-|C-)/.test(id)?'iphone':'mac'}
const counts={none:0,part:0,yes:0}
const info=new Map()
areas.forEach(([name,stage,summary,rows],group)=>{
 for(const [status,title,ids,note] of rows){
   for(const id of ids.split(' ')){
     info.set(id,{title,note,status})
     if(group<areas.length-1)counts[status]++
   }
 }
})
$('stats').innerHTML=Object.entries(counts).map(([k,n])=>`<div><b>${n}</b>${labels[k]}</div>`).join('')+
 `<div class="strip">${Object.values(counts).map(n=>`<i style="flex:${n}"></i>`).join('')}</div>`
$('outline').innerHTML=areas.slice(0,-1).map(([name,,,rows],i)=>{
 const left=rows.filter(r=>r[0]!=='yes').reduce((n,r)=>n+r[2].split(' ').length,0)
 return `<button data-index="${i}">${name}<small>${left}</small></button>`
}).join('')
$('outline').onclick=e=>{
 const b=e.target.closest('button')
 if(!b)return
 $('clear').click()
 const section=$('groups').children[+b.dataset.index]
 section.open=true
 section.scrollIntoView({block:'start'})
}
function thumb(id){
 const m=meta(id)
 const src=m.src||'../../../build/design-registry/'+id+'.png'
 return `<button data-shot="${id}" title="${id}" aria-label="Снимок ${id}"><img loading="lazy" src="${src}" alt="${id}">${devices[m.device]}${m.look==='light'?' ☼':''}</button>`
}
function draw(){
 const query=$('query').value.toLowerCase().trim(),device=$('device').value,filter=$('state').value
 let total=0
 $('groups').innerHTML=areas.map(([name,stage,summary,rows],i)=>{
   let count=0
   const body=rows.map(([status,title,ids,note])=>{
     if(filter&&filter!==status)return ''
     const found=ids.split(' ').filter(id=>{
       const m=meta(id)
       return (!device||m.device===device)&&[name,title,note,id,m.screen,m.state].join(' ').toLowerCase().replaceAll('ё','е').includes(query.replaceAll('ё','е'))
     })
     count+=found.length
     return found.length?`<div class="line"><b>${title}<span class="tag ${status}">${labels[status]}</span></b><p>${note}</p><div class="images">${found.map(thumb).join('')}</div></div>`:''
   }).join('')
   total+=count
   return count?`<details ${!i||query||filter||device?'open':''}><summary><b>${name}</b><em>${stage}</em><small>${count} ${count%10===1&&count!==11?'снимок':[2,3,4].includes(count%10)&&![12,13,14].includes(count)?'снимка':'снимков'}</small></summary><p class="group-desc">${summary}</p>${body}</details>`:''
 }).join('')||'<p id="empty">Снимков по этому запросу нет. Измени запрос или сбрось фильтры.</p>'
 $('count').textContent=total+' из '+info.size
}
for(const id of ['query','device','state'])$(id).oninput=draw
$('clear').onclick=()=>{$('query').value=$('device').value=$('state').value='';draw()}
$('up').onclick=()=>window.scrollTo(0,0)
$('groups').onclick=e=>{
 const b=e.target.closest('[data-shot]')
 if(!b)return
 const id=b.dataset.shot,entry=info.get(id)
 $('image').src=b.querySelector('img').src
 $('image').alt=entry.title
 $('name').textContent=entry.title
 $('subtitle').textContent=entry.note
 $('source').textContent=[devices[meta(id).device],id,labels[entry.status]].join(' · ')
 $('photo').showModal()
}
$('close').onclick=()=>$('photo').close()
draw()
