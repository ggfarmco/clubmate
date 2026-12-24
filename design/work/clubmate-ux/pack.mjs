// Run with node design/work/clubmate-ux/pack.mjs in the checkout with the design registry.
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

const template = new URL('./steps.html', import.meta.url)
const source = readFileSync(template, 'utf8')
  .replace('<link rel="stylesheet" href="session.css">', () => '<style>' + readFileSync(new URL('./session.css', template), 'utf8') + '</style>')
  .replace('<script src="session.js"></script>', () => '<script>' + readFileSync(new URL('./session.js', template), 'utf8') + '</script>')
const html = source.replace(
  /\.\.\/(?:\.\.\/)*(?:build|system)\/[\w./-]+\.(?:png|woff2)/g,
  path => {
    const type = path.endsWith('.png') ? 'image/png' : 'font/woff2'
    return 'data:' + type + ';base64,' + readFileSync(new URL(path, template)).toString('base64')
  }
)
if (Buffer.byteLength(html) > 4 * 1024 * 1024) throw Error('The document exceeds the Clubmate viewer limit')
const dir = new URL('../../../build/design/', template)
mkdirSync(dir, {recursive:true})
const output = new URL('clubmate-steps.html', dir)
writeFileSync(output, html)
console.log(fileURLToPath(output))
