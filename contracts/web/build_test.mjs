import test from 'node:test'
import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { gzipSync } from 'node:zlib'
import { resolve } from 'node:path'

const dist = new URL('./dist/', import.meta.url)
const index = new URL('./dist/index.html', import.meta.url)

test('built index.html has no inline script, inline style or style attribute', () => {
  assert.ok(existsSync(index), 'run pnpm run build before pnpm test')
  const html = readFileSync(index, 'utf8')
  assert.doesNotMatch(html, /<script(?![^>]*\bsrc=)[^>]*>/i)
  assert.doesNotMatch(html, /<style\b/i)
  assert.doesNotMatch(html, /\bstyle\s*=/i)
  assert.match(html, /<script[^>]+src="\/assets\/[^"]+\.js"[^>]*><\/script>/)
})

test('initial code is at most 150 KB compressed with gzip -9', () => {
  assert.ok(existsSync(index), 'run pnpm run build before pnpm test')
  const html = readFileSync(index, 'utf8')
  const refs = [...html.matchAll(/(?:src|href)="(\/assets\/[^"]+)"/g)].map(m => m[1])
  assert.ok(refs.some(r => r.endsWith('.js')), 'no entry script in index.html')
  assert.ok(refs.some(r => r.endsWith('.css')), 'no stylesheet in index.html')
  const files = [new URL('./dist/index.html', import.meta.url), ...refs.map(r => new URL(`./dist${r}`, import.meta.url))]
  let total = 0
  for (const file of files) {
    const path = resolve(file.pathname)
    assert.ok(existsSync(path), `missing built file ${path}`)
    total += gzipSync(readFileSync(path), { level: 9 }).length
  }
  assert.ok(total <= 150 * 1024, `compressed initial code ${total} bytes exceeds 150 KB (gzip -9)`)
})

test('built stylesheet serves the self-hosted Inter and IBM Plex Sans Arabic subsets', () => {
  assert.ok(existsSync(index), 'run pnpm run build before pnpm test')
  const html = readFileSync(index, 'utf8')
  const cssRefs = [...html.matchAll(/(?:src|href)="(\/assets\/[^"]+\.css)"/g)].map(m => m[1])
  assert.equal(cssRefs.length, 1, 'expected one entry stylesheet')
  const css = readFileSync(resolve(new URL(`./dist${cssRefs[0]}`, import.meta.url).pathname), 'utf8')
  const faces = [...css.matchAll(/@font-face\{([^}]*)\}/g)].map(m => m[1])
  const families = faces.map(face => face.match(/font-family:([^;]+)/)?.[1].replace(/["']/g, '').trim())
  assert.equal(families.filter(f => f === 'Inter').length, 1, 'missing Inter @font-face')
  assert.equal(families.filter(f => f === 'IBM Plex Sans Arabic').length, 2, 'expected Plex 400 and 600 @font-face')
  for (const face of faces) {
    assert.match(face, /font-display:swap/, 'font face without font-display: swap')
    assert.match(face, /unicode-range:U\+/, 'font face without unicode-range')
  }
  const urls = [...css.matchAll(/url\(([^)]+)\)/g)].map(m => m[1].replace(/^["']|["']$/g, ''))
  assert.equal(urls.length, 3, 'expected the three vendored font files')
  for (const url of urls) {
    assert.doesNotMatch(url, /^(?:https?:)?\/\//, `external font URL in stylesheet: ${url}`)
    assert.match(url, /^\/assets\/[^/]+\.woff2$/, `font URL is not a local built asset: ${url}`)
    assert.ok(existsSync(resolve(new URL(`./dist${url}`, import.meta.url).pathname)), `missing built font ${url}`)
  }
  assert.match(css, /font:15px\/1\.45 Inter,\s*"?IBM Plex Sans Arabic"?,\s*system-ui,\s*sans-serif/, 'body does not use the self-hosted stack')
})
