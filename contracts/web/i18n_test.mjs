import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { text, template } from './src/i18n.ts'
import { LANGS, dirFor, htmlAttrs, setDocumentLanguage } from './src/language.ts'

const messages = JSON.parse(readFileSync(new URL('../ui/messages.json', import.meta.url)))

test('FR, AR and EN lookup reuse existing and new keys', () => {
  assert.equal(text(messages, 'fresh.up_to_date', 'fr'), 'À jour')
  assert.equal(text(messages, 'fresh.up_to_date', 'ar'), 'محدَّث')
  assert.equal(text(messages, 'fresh.up_to_date', 'en'), 'Up to date')
  assert.equal(text(messages, 'ui.sign_in', 'fr'), 'Se connecter')
  assert.equal(text(messages, 'ui.sign_in', 'ar'), 'تسجيل الدخول')
  assert.equal(text(messages, 'ui.sign_in', 'en'), 'Sign in')
  assert.equal(text(messages, 'fresh.delayed', 'en', { time: '15:30' }), 'Delayed, last data at 15:30')
})

test('every key used by the app exists in all three languages', () => {
  const keys = /(?:text|template)\(messages,\s*'([^']+)'|msgKey:\s*'([^']+)'/g
  const files = ['src/view.ts', 'src/App.tsx', 'src/card.ts']
  for (const file of files) {
    const src = readFileSync(new URL(`./${file}`, import.meta.url), 'utf8')
    for (const m of src.matchAll(keys)) {
      const k = m[1] || m[2]
      if (k.startsWith('fresh.')) continue
      assert.ok(messages[k], `${file}: missing message key ${k}`)
    }
  }
  const required = [
    'ui.sign_in', 'ui.email', 'ui.password', 'ui.assets', 'ui.loading', 'ui.no_assets', 'ui.language', 'lang.fr', 'lang.ar', 'lang.en',
    'ui.history', 'ui.history_gap', 'ui.history_empty', 'ui.no_alerts', 'ui.alert_line', 'ui.acknowledged',
    'alert.kind_opened', 'alert.kind_closed', 'alert.kind_reminder', 'alert.kind_data_lost', 'alert.kind_data_back', 'alert.kind_detected_later',
  ]
  for (const k of required) {
    for (const lang of LANGS) assert.ok(template(messages, k, lang), `${k}.${lang} is missing`)
  }
})

test('new card and alert keys use the same variables in FR, AR and EN', () => {
  const keys = [
    'ui.history_gap', 'ui.alert_line', 'ui.acknowledged',
  ]
  const vars = value => [...value.matchAll(/\{(\w+)\}/g)].map(m => m[1]).sort().join()
  for (const key of keys) {
    assert.equal(vars(messages[key].fr), vars(messages[key].ar), `${key}.ar variables differ`)
    assert.equal(vars(messages[key].fr), vars(messages[key].en), `${key}.en variables differ`)
  }
})

test('missing keys fail loudly instead of showing a blank screen', () => {
  assert.throws(() => template(messages, 'ui.does_not_exist', 'fr'), /missing/i)
})

test('lang and dir always change together', () => {
  assert.deepEqual(htmlAttrs('ar'), { lang: 'ar', dir: 'rtl' })
  assert.deepEqual(htmlAttrs('fr'), { lang: 'fr', dir: 'ltr' })
  assert.deepEqual(htmlAttrs('en'), { lang: 'en', dir: 'ltr' })
  const doc = { documentElement: { lang: 'fr', dir: 'ltr' } }
  setDocumentLanguage(doc, 'ar')
  assert.deepEqual(doc.documentElement, { lang: 'ar', dir: 'rtl' })
  setDocumentLanguage(doc, 'en')
  assert.deepEqual(doc.documentElement, { lang: 'en', dir: 'ltr' })
  for (const lang of LANGS) assert.equal(dirFor(lang), lang === 'ar' ? 'rtl' : 'ltr')
})
