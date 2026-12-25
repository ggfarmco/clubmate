// node design/work/clubmate-ux/pack-companion.mjs
// Standalone review documents. Use local registry thumbnails only, with no network calls.
import {readFileSync,writeFileSync,existsSync,mkdirSync,mkdtempSync,rmSync} from 'node:fs'
import {fileURLToPath} from 'node:url'
import {tmpdir} from 'node:os'
import {join} from 'node:path'
import {execFileSync} from 'node:child_process'
import {createRequire} from 'node:module'
const path=file=>fileURLToPath(new URL(file,import.meta.url))
const read=file=>readFileSync(path(file),'utf8')
const registry='../../../build/design-registry/'
const out='../../../build/design/'
const shots=JSON.parse(read('../../registry/catalog.json')).shots
const areas=createRequire(import.meta.url)('./coverage-data.js')
const ids=areas.flatMap(a=>a[3].flatMap(x=>x[2].split(' ')))
const missing=shots.filter(s=>!ids.includes(s.id))
if(missing.length||new Set(ids).size!==ids.length||ids.length!==shots.length){
  throw Error('Review coverage-data.js for duplicate or missing shots: '+missing.map(s=>s.id).join(', '))
}
const sources=shots.filter(s=>existsSync(path(registry+s.id+'.png')))
function thumbs(rows,max){
  const dir=mkdtempSync(join(tmpdir(),'clubmate-review-'))
  try{
    const result={}
    for(const {id} of rows){
      const file=join(dir,id+'.jpg')
      execFileSync('sips',['-Z',String(max),'-s','format','jpeg','-s','formatOptions','68',path(registry+id+'.png'),'--out',file])
      result[id]='data:image/jpeg;base64,'+readFileSync(file).toString('base64')
    }
    return result
  }finally{rmSync(dir,{recursive:true,force:true})}
}
function pack(name,data){
  const html=read(name+'.html')
   .replace(/<link rel="stylesheet" href="([\w-]+\.css)">/g,(_,file)=>'<style>'+read(file)+'</style>')
   .replace(/<script src="([\w-]+\.js)"><\/script>/g,(_,file)=>'<script>'+read(file)+'</script>')
   .replace('/* registry */',()=>'window.registry='+JSON.stringify(data).replaceAll('<','\\u003c')+';')
   .replace(/\.\.\/\.\.\/system\/assets\/[\w-]+\.(png|woff2)/g,(file,ext)=>
     'data:'+(ext==='png'?'image/png':'font/woff2')+';base64,'+readFileSync(path(file)).toString('base64'))
  const bytes=Buffer.byteLength(html)
  if(bytes>4*1024*1024)throw Error(name+' exceeds 4 MiB')
  mkdirSync(path(out),{recursive:true})
  writeFileSync(path(out+'clubmate-'+name+'.html'),html)
  console.log(name,bytes,'bytes')
  // Only an explicit local export adds workspace titles to a separate, ignored preview.
  const source=requested.find(arg=>arg.startsWith('--sample='))
  if(name==='mac'&&source){
    const sample=JSON.parse(readFileSync(source.slice(9),'utf8'))
    const preview=html.replace('/* local sample */',()=>'window.macSample='+JSON.stringify(sample).replaceAll('<','\\u003c')+';')
    if(Buffer.byteLength(preview)>4*1024*1024)throw Error('Local sample exceeds 4 MiB')
    writeFileSync(path(out+'clubmate-local.html'),preview)
    writeFileSync(path(out+'clubmate-settings.html'),preview.replace('<body>','<body data-show-settings>'))
    console.log('local',Buffer.byteLength(preview),'bytes')
  }
}
const requested=process.argv.slice(2)
const needs=name=>!requested.length||requested.includes('--'+name)
if(needs('coverage')){
  const pictures=thumbs(sources,480)
  pack('coverage',Object.fromEntries(shots.map(({id,device,look,screen,state})=>[id,{device,look,screen,state,src:pictures[id]}])))
}
if(needs('companion')){
  const refs=['C-Workspace','P-Question-Card','P-Ask-Doc-Page','Pad-Agents','Pad-Ask-Doc']
  const pictures=thumbs(sources.filter(s=>refs.includes(s.id)),1150)
  // Keep the approved mobile frames next to the interactive board, when available.
  const source='../../../build/factory-design/card-59/final.html'
  if(existsSync(path(source))){
    const keys=new Map([['Макет · первая колонка','boardPhone'],['После прокрутки','boardScroll'],
      ['iPad · альбомная ориентация, только макет','boardPad'],['Список досок в Factory','boardRoot']])
    for(const [tag] of read(source).matchAll(/<img\b[^>]+>/g)){
      const key=keys.get(tag.match(/\balt="([^"]+)"/)?.[1])
      const data=tag.match(/\bsrc="(data:image\/webp;base64,[a-zA-Z0-9+/=]+)"/)?.[1]
      if(key&&data&&!pictures[key])pictures[key]=data
    }
  }
  pack('companion',pictures)
}
if(needs('connections')){
  const refs=['P-Pair','C-MacInfo','P-Connection','C-Offline','P-More','P-Report','Pad-Agents','Mac-Settings-Remote']
  pack('connections',thumbs(sources.filter(s=>refs.includes(s.id)),1100))
}
if(needs('inbox')){
  const refs=createRequire(import.meta.url)('./review-index.js')
  const ids=new Set(Object.values(refs).flatMap(group=>group.rows.flatMap(row=>row[4].split(' '))))
  for(const id of ids)if(!shots.some(s=>s.id===id))throw Error('Unknown reference '+id)
  pack('inbox',thumbs(sources.filter(s=>ids.has(s.id)),820))
}
if(needs('mac')){
  const scenes=createRequire(import.meta.url)('./mac-scenes.js')
  const ids=new Set(Object.entries(scenes).filter(([id])=>id!=='factory').flatMap(([,scene])=>scene.slice(1,3)).filter(Boolean))
  const rows=sources.filter(s=>ids.has(s.id))
  if(requested.includes('--mac')&&rows.length!==ids.size)throw Error('Missing Mac registry captures: '+[...ids].filter(id=>!rows.some(r=>r.id===id)).join(', '))
  // Use the two approved #59 frames for comparison, never the older Web shop fixture.
  const doc='../../../build/factory-design/card-59/final.html'
  const board={}
  if(existsSync(path(doc))){
    const refs=new Map([['Макет · Mac, 1568 pt','board-mac'],['1000 pt · светлая тема','board-1000']])
    for(const [tag] of read(doc).matchAll(/<img\b[^>]+>/g)){
      const title=tag.match(/\balt="([^"]+)"/)?.[1]
      const id=refs.get(title)
      const data=tag.match(/\bsrc="(data:image\/webp;base64,[A-Za-z0-9+/=]+)"/)?.[1]
      if(id&&data){board[id]=data;refs.delete(title)}
    }
  }
  if(rows.length===ids.size)pack('mac',{...thumbs(rows,1560),...board})
}
