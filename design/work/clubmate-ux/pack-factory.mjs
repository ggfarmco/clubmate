// node design/work/clubmate-ux/pack-factory.mjs
// The app prototype also works without the local #59 comparison captures.
import { readFileSync, writeFileSync, mkdirSync, existsSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

const local = path => new URL(path, import.meta.url)
const read = path => readFileSync(local(path), 'utf8')
const doc = '../../../build/factory-design/card-59/final.html'
// --scale builds the team, workflow and journal companion to the original board demo.
const scale = process.argv.includes('--scale')
const name = scale ? 'factory-scale' : 'factory'
const refs = new Map(scale ? [['А · Сначала мои три дела, ниже работа команды','groups'],['Б · Три колонки с работой, остальные свёрнуты','columns'],['До · Доска','board'],['До · 1000 pt','small'],['До · iPhone','phone']] : [
  ['До · Доска','board'], ['До · 1000 pt','small'], ['До · Вопрос #55','55'],
  ['До · Слияние #57','57'], ['До · Решение о дизайне #58','58'], ['До · iPhone','phone']
])
let pics = '', examples = ''
if (existsSync(local(doc))) {
  for (const [img] of read(doc).matchAll(/<img\b[^>]+>/g)) {
    const title = img.match(/\balt=["']([^"']+)["']/)?.[1]
    const src = img.match(/\bsrc=["'](data:image\/webp;base64,[a-zA-Z0-9+/=]+)["']/)?.[1]
    if (refs.has(title) && src) pics += `<img data-ref="${refs.get(title)}" alt="${title}" src="${src}">`
  }
}
if (scale) {
  // Native Companion references. Include only the three phone screens used for the header study.
  for (const [file,label] of [['P-Wiki','Wiki'],['P-Task','Backlog'],['P-Session-Closed','Agents']]) {
    const path = local('../../../build/design-registry/'+file+'.png')
    if (existsSync(path)) examples += `<figure><figcaption>${label}</figcaption><img alt="Шапка · ${label}" src="data:image/png;base64,${readFileSync(path).toString('base64')}"></figure>`
  }
  for (const [key,label,file] of [['card','Карточка','Card'],['card-small','Карточка · узкое окно','Card-Narrow'],['agent','Агент','Agent'],['team','Команда','Team'],['flow','Процесс','Workflow'],['journal','Журнал','Journal']]) {
    const path = local('../../../build/design-registry/Factory-'+file+'.png')
    if (existsSync(path)) pics += `<img data-ref="${key}" alt="Снимок приложения · ${label}" src="data:image/png;base64,${readFileSync(path).toString('base64')}">`
  }
}
const html = read(name+'.html')
  .replace(/<link rel="stylesheet" href="(factory[-a-z]*\.css)">/g, (_,file) => '<style>'+read(file)+'</style>')
  .replace(/<script src="(factory[-a-z]*\.js)"><\/script>/g, (_,file) => '<script>'+read(file)+'</script>')
  .replace('<div id="phone-examples" hidden></div>', () => '<div id="phone-examples" hidden>'+examples+'</div>')
  .replace('<template id="references"></template>', () => '<template id="references">'+pics+'</template>')
  .replace(/\.\.\/\.\.\/system\/assets\/[\w-]+\.(png|woff2)/g, (path, ext) =>
    'data:'+(ext==='png'?'image/png':'font/woff2')+';base64,'+readFileSync(local(path)).toString('base64'))
if (Buffer.byteLength(html) > 4*1024*1024) throw Error('Document too large for Clubmate')
const out = local('../../../build/design/clubmate-'+name+'.html')
mkdirSync(new URL('.',out),{recursive:true})
writeFileSync(out,html)
console.log(fileURLToPath(out), Buffer.byteLength(html), 'bytes,', pics.split('<img').length-1, 'comparisons')
