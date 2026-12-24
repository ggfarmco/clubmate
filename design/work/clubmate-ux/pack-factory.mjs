// node design/work/clubmate-ux/pack-factory.mjs
// The app prototype also works without the local #59 comparison captures.
import { readFileSync, writeFileSync, mkdirSync, existsSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

const local = path => new URL(path, import.meta.url)
const read = path => readFileSync(local(path), 'utf8')
const doc = '../../../build/factory-design/card-59/final.html'
const refs = new Map([
  ['До · Доска','board'], ['До · 1000 pt','small'], ['До · Вопрос #55','55'],
  ['До · Слияние #57','57'], ['До · Решение о дизайне #58','58'], ['До · iPhone','phone']
])
let pics = ''
if (existsSync(local(doc))) {
  for (const [img] of read(doc).matchAll(/<img\b[^>]+>/g)) {
    const title = img.match(/\balt=["']([^"']+)["']/)?.[1]
    const src = img.match(/\bsrc=["'](data:image\/webp;base64,[a-zA-Z0-9+/=]+)["']/)?.[1]
    if (refs.has(title) && src) pics += `<img data-ref="${refs.get(title)}" alt="${title}" src="${src}">`
  }
}
const html = read('factory.html')
  .replace('<link rel="stylesheet" href="factory.css">', () => '<style>'+read('factory.css')+'</style>')
  .replace('<script src="factory.js"></script>', () => '<script>'+read('factory.js')+'</script>')
  .replace('<template id="references"></template>', () => '<template id="references">'+pics+'</template>')
  .replace(/\.\.\/\.\.\/system\/assets\/[\w-]+\.(png|woff2)/g, (path, ext) =>
    'data:'+(ext==='png'?'image/png':'font/woff2')+';base64,'+readFileSync(local(path)).toString('base64'))
if (Buffer.byteLength(html) > 4*1024*1024) throw Error('Document too large for Clubmate')
const out = local('../../../build/design/clubmate-factory.html')
mkdirSync(new URL('.',out),{recursive:true})
writeFileSync(out,html)
console.log(fileURLToPath(out), Buffer.byteLength(html), 'bytes,', pics.split('<img').length-1, 'comparisons')
