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
