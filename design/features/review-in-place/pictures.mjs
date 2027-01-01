// Drawings of the same session switch as seen in the plan. No external images.
import { icon, row } from './reader.mjs'

const sizes = {
  trace: [720,360,'Timing of a session switch','timing.png'],
  list: [300,600,'Session list with one selected row','sessions.png'],
  view: [480,300,'Spinner in the empty session','opening.png']
}
const box = (x,y,w,h,fill='s2',r=6)=>
  `<rect x="${x}" y="${y}" width="${w}" height="${h}" rx="${r}" fill="var(--${fill})"/>`
const label = (x,y,s,ink='fg',size=18)=>
  `<text x="${x}" y="${y}" font-family="Inter,sans-serif" font-weight="600" font-size="${size}" fill="var(--${ink})">${s}</text>`

function art(type){
  const [w,h,description]=sizes[type]
  let body=box(0,0,w,h,'s1',0)
  if(type==='trace'){
    body+=label(24,40,'First session switch','fg',24)+label(572,40,'500 ms','ac-i',24)
    body+='<g transform="translate(0 28)">'
    for(let i=0;i<6;i++)body+=box(165+i*102,74,1,170,'bd2',0)+label(156+i*102,272,i*100,'sub',16)
    for(const [i,title,x,width,fill] of [
      [0,'First frame',165,15,'fg'],[1,'Live view',165,214,'sub'],[2,'Spinner',369,306,'ac']
    ])body+=label(24,110+i*54,title)+box(x,90+i*54,width,24,fill)
    body+=box(378,75,2,168,'fg')+label(392,103,'Ready at 210 ms','fg',16)+'</g>'
  }else if(type==='list'){
    body+=label(18,39,'Sessions','fg',23)
    for(const [i,title] of ['Session switch','Measure latency','Saved view','Read the plan','Review updates','Keyboard focus','Loading state','Window size'].entries()){
      const y=65+i*64
      if(i===1)body+=box(8,y,284,58,'sel')+box(8,y,3,58,'ac')
      body+=box(22,y+15,12,12,i===1?'ac':'sub')+label(46,y+24,title)+box(46,y+36,92+i%3*35,6,'bd2')
    }
  }else{
    body+=box(0,0,480,50,'s3',0)+label(17,32,'Measure latency')+box(0,51,480,249,'bg',0)+
      '<circle cx="240" cy="157" r="26" fill="none" stroke="var(--bd2)" stroke-width="6"/>'+
      '<path d="M240 131a26 26 0 0 1 26 26" fill="none" stroke="var(--ac)" stroke-width="6" stroke-linecap="round"/>'+
      label(189,220,'Opening…','sub')
  }
  return `<svg aria-label="${description}" role="img" viewBox="0 0 ${w} ${h}" preserveAspectRatio="xMidYMin slice">${body}</svg>`
}

export function images(types,{draft=false,named=false}={}){
  if(!types.length)return ''
  return row(types.map(type=>{
    if(type==='loading')return '<span class="tile loading" aria-label="Loading image"></span>'
    const [w,h,description,file]=sizes[type]
    const open='<button type="button" class="tile" data-file="'+(named?file:'Pasted image.png')+
      '" aria-label="Open '+description+'" style="--aspect:'+Math.min(2,Math.max(1,w/h))+'">'+art(type)+'</button>'
    const remove='<button type="button" class="remove" aria-label="Remove '+description+'">'+icon('close')+'</button>'
    return '<span class="picture">'+open+(draft?remove:named?'<span>'+file+'</span>':'')+'</span>'
  }).join(''),'pictures'+(draft?' drafts':''))
}

export const clip='<svg class="symbol" role="img" aria-label="Attach" viewBox="0 0 24 24"><title>Attach</title><path stroke-width="1.8" d="M19.6 10 10 19.6a5.4 5.4 0 0 1-7.6-7.5L12 2.5a3.7 3.7 0 0 1 5.3 5.2l-9.6 9.6a2 2 0 0 1-2.8-2.8l8.4-8.4"/></svg>'
export const viewer='<dialog class="cm th-mate"><header><b></b><button aria-label="Zoom out">−</button><button>Fit</button><button aria-label="Zoom in">+</button><button>Close</button></header><div></div></dialog>'

// Only the board runs this code. It reads no clipboard and sends no messages.
export function preview(){
  const dialog=document.querySelector('dialog')
  const pane=dialog.querySelector('div')
  let scale=1
  function zoom(factor){
    scale=factor?Math.max(.25,Math.min(4,scale*factor)):1
    pane.firstChild.style.width=scale*100+'%'
    pane.firstChild.style.height=scale*100+'%'
  }
  dialog.querySelectorAll('button').forEach((b,i)=>b.onclick=()=>i===3?dialog.close():zoom([.8,0,1.25][i]))
  for(const button of document.querySelectorAll('button.tile')){
    button.onclick=()=>{
      dialog.className=document.querySelector('#light:checked')?'cm th-matelight':'cm th-mate'
      dialog.querySelector('b').textContent=button.dataset.file
      const svg=button.firstElementChild.cloneNode(true)
      svg.setAttribute('preserveAspectRatio','xMidYMid meet')
      pane.replaceChildren(svg)
      dialog.showModal()
      zoom(0)
    }
  }
  for(const button of document.querySelectorAll('.remove')){
    button.onclick=()=>{
      const field=button.closest('.editor')
      button.parentElement.remove()
      if(!field.querySelector('.tile')&&!field.querySelector('.typing').textContent.trim()){
        field.querySelectorAll('.btn').forEach(action=>action.className='btn dim')
      }
    }
  }
}
