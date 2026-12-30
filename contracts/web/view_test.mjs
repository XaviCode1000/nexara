import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import React from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { AssetList } from './src/view.ts'
import { createServerAnchor, serverClockNow } from './src/freshness.ts'

const messages = JSON.parse(readFileSync(new URL('../ui/messages.json', import.meta.url)))
const tz = { name: 'Africa/Algiers', offsets: [{ from: '2026-01-01T00:00:00Z', minutes: 60 }] }

const asset = {
  asset_id: 'a1', name: 'شاحنة 7', plate: '01234-116-16', kind: 'trailer',
  position: null, position_why: 'no_permission', position_owner: 'org_X',
  sensors: [
    {
      sensor_id: 's1', label: 'Fond', channel: 'temperature', value: 11.6, unit: 'Cel',
      observed_at: '2026-12-23T09:30:00Z', observed_at_estimated: true, received_at: '2026-12-23T09:30:02Z',
      freshness: { fresh_until: '2026-12-23T09:31:00Z', lost_at: '2026-12-23T09:35:00Z' },
      last_attempt: { at: '2026-12-23T09:30:00Z', quality: 'valid' }, cause: null,
    },
    {
      sensor_id: 's2', label: 'Porte', channel: 'temperature', value: 5.1, unit: 'Cel',
      observed_at: '2026-12-23T09:28:00Z', observed_at_estimated: true, received_at: '2026-12-23T09:28:02Z',
      freshness: { fresh_until: '2026-12-23T09:29:00Z', lost_at: '2026-12-23T09:33:00Z' },
      last_attempt: { at: '2026-12-23T10:30:00Z', quality: 'valid' }, cause: null,
    },
    {
      sensor_id: 's3', label: 'Revers', channel: 'temperature', value: null, unit: 'Cel',
      observed_at: null, observed_at_estimated: false, received_at: null,
      freshness: { fresh_until: null, lost_at: null },
      last_attempt: { at: '2026-12-23T10:30:00Z', quality: 'sensor_silent' }, cause: null,
    },
  ],
  alerts: { open: 0, highest: null },
}

function html(nowMs, lang = 'fr') {
  return renderToStaticMarkup(React.createElement(AssetList, { assets: [asset], nowMs, timeZone: tz, lang, messages }))
}

test('rows show name, plate, values and freshness isolated for bidi', () => {
  const anchor = createServerAnchor('2026-12-23T09:30:30Z', 0)
  const out = html(serverClockNow(anchor, 0), 'fr')
  assert.match(out, /<bdi(?![^>]*\bdir=)[^>]*>شاحنة 7<\/bdi>/)
  assert.match(out, /<bdi dir="ltr"[^>]*>01234-116-16<\/bdi>/)
  assert.match(out, /<bdi dir="ltr"[^>]*>11,6 °C<\/bdi>/)
  assert.match(out, /À jour/)
  assert.match(out, /En retard, dernière donnée à <bdi dir="ltr"[^>]*>10:28<\/bdi>/)
  assert.match(out, /–/)
})

test('an expired sensor shows an em dash and the time and value of the last valid reading', () => {
  const anchor = createServerAnchor('2026-12-23T10:30:00Z', 0)
  const out = html(serverClockNow(anchor, 0), 'fr')
  assert.match(out, /—/)
  assert.match(out, /Sans données depuis <bdi dir="ltr"[^>]*>10:28<\/bdi>/)
  assert.match(out, /Dernière valeur valide : <bdi dir="ltr"[^>]*>5,1 °C<\/bdi> à <bdi dir="ltr"[^>]*>10:28<\/bdi>/)
})

test('never received shows an em dash without an invented time', () => {
  const anchor = createServerAnchor('2026-12-23T10:30:00Z', 0)
  const out = html(serverClockNow(anchor, 0), 'en')
  assert.match(out, /Never received/)
  assert.match(out, /<bdi dir="ltr"[^>]*>—<\/bdi>/)
})

test('rendered DOM text has no Unicode bidi controls', () => {
  const anchor = createServerAnchor('2026-12-23T10:30:00Z', 0)
  for (const lang of ['fr', 'ar', 'en']) {
    const out = html(serverClockNow(anchor, 0), lang)
    assert.doesNotMatch(out, /[\u200e\u200f\u202a-\u202e\u2066-\u2069]/)
  }
})

test('Arabic switches text and direction without changing the data', () => {
  const anchor = createServerAnchor('2026-12-23T10:30:00Z', 0)
  const out = html(serverClockNow(anchor, 0), 'ar')
  assert.match(out, /لا توجد بيانات منذ <bdi dir="ltr"[^>]*>10:28<\/bdi>/)
  assert.match(out, /آخر قيمة صالحة: <bdi dir="ltr"[^>]*>5,1 °C<\/bdi> في <bdi dir="ltr"[^>]*>10:28<\/bdi>/)
})

test('a never-received sensor with a last valid value shows the value and time', () => {
  const silent = {
    ...asset,
    sensors: [{
      ...asset.sensors[2],
      value: 4.2,
      observed_at: '2026-12-23T09:00:00Z',
      freshness: { fresh_until: null, lost_at: null },
    }],
  }
  const anchor = createServerAnchor('2026-12-23T10:30:00Z', 0)
  const out = renderToStaticMarkup(React.createElement(AssetList, { assets: [silent], nowMs: serverClockNow(anchor, 0), timeZone: tz, lang: 'en', messages }))
  assert.match(out, /Never received/)
  assert.match(out, /Last valid value: <bdi dir="ltr"[^>]*>4.2 °C<\/bdi> at <bdi dir="ltr"[^>]*>10:00<\/bdi>/)
})
