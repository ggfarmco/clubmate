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
}
const requested=process.argv.slice(2)
const needs=name=>!requested.length||requested.includes('--'+name)
if(needs('coverage')){
  const pictures=thumbs(sources,480)
  pack('coverage',Object.fromEntries(shots.map(({id,device,look,screen,state})=>[id,{device,look,screen,state,src:pictures[id]}])))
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
