import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import React from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import {
  AlertsList,
  AssetCard,
  assetHash,
  buildHistoryModel,
  historyTimeline,
  parseAssetHash,
  readingsQuery,
} from './src/card.ts'
import { AssetList } from './src/view.ts'

const messages = JSON.parse(readFileSync(new URL('../ui/messages.json', import.meta.url)))
const tz = { name: 'Africa/Algiers', offsets: [{ from: '2026-01-01T00:00:00Z', minutes: 60 }] }

const asset = {
  asset_id: 'a1', name: 'شاحنة 7', plate: '01234-116-16',
  sensors: [
    {
      sensor_id: 's1', label: 'Fond', channel: 'temperature', value: 11.6, unit: 'Cel',
      observed_at: '2026-12-30T08:30:00Z',
      freshness: { fresh_until: '2026-12-30T08:31:00Z', lost_at: '2026-12-30T08:35:00Z' },
    },
    {
      sensor_id: 's2', label: 'Porte', channel: 'temperature', value: 5.1, unit: 'Cel',
      observed_at: '2026-12-30T08:28:00Z',
      freshness: { fresh_until: '2026-12-30T08:29:00Z', lost_at: '2026-12-30T08:33:00Z' },
    },
  ],
}

function readingPoint(at, value) {
  return { observed_at: at, received_at: at, value, quality: 'valid', estimated_time: false }
}

const readings = {
  server_now: '2026-12-30T09:30:00Z',
  asset_id: 'a1',
  from: '2026-12-29T09:30:00Z',
  to: '2026-12-30T09:30:00Z',
  time_zone: tz,
  sensors: [
    {
      sensor_id: 's1', channel: 'temperature', unit: 'Cel',
      points: [
        readingPoint('2026-12-30T08:00:00Z', 4.1),
        readingPoint('2026-12-30T08:00:30Z', 4.2),
        readingPoint('2026-12-30T08:12:30Z', 4.3),
      ],
      gaps: [
        { from: '2026-12-30T08:00:30Z', to: '2026-12-30T08:12:30Z' },
        { from: '2026-12-30T08:12:30Z', to: '2026-12-30T09:30:00Z' },
      ],
    },
    {
      sensor_id: 's2', channel: 'temperature', unit: 'Cel',
      points: [],
      gaps: [{ from: '2026-12-29T09:30:00Z', to: '2026-12-30T09:30:00Z' }],
    },
  ],
}

const alert = {
  id: 7, asset_id: 'a1', rule_id: 1, sensor_id: 's1',
  start: '2026-12-30T08:05:00Z', kind: 'opened', incident_id: 3,
  open: true, extreme: 11.6, acked_by: null, acked_at: null,
  created_at: '2026-12-30T08:06:00Z',
}

const nowMs = Date.parse('2026-12-30T08:30:20Z')

test('readings query uses server_now as to and exactly 24 h earlier as from', () => {
  assert.deepEqual(readingsQuery('2026-12-30T10:30:00Z'), {
    from: '2026-12-29T10:30:00Z',
    to: '2026-12-30T10:30:00Z',
  })
  assert.throws(() => readingsQuery('not a time'), /server_now/i)
})

test('history timeline keeps gaps explicit and never interpolates a reading across them', () => {
  const timeline = historyTimeline(readings.sensors[0])
  assert.deepEqual(timeline.map(entry => entry.kind), ['reading', 'reading', 'gap', 'reading', 'gap'])
  const values = timeline.filter(entry => entry.kind === 'reading').map(entry => entry.value)
  assert.deepEqual(values, [4.1, 4.2, 4.3])
  const gap = timeline[2]
  assert.equal(gap.kind, 'gap')
  assert.equal(gap.from, '2026-12-30T08:00:30Z')
  assert.equal(gap.to, '2026-12-30T08:12:30Z')
  const model = buildHistoryModel(readings)
  assert.equal(model.length, 2)
  assert.equal(model[1].entries.length, 1)
  assert.equal(model[1].entries[0].kind, 'gap')
})

test('asset card renders sensors one by one with history gaps as gaps', () => {
  const out = renderToStaticMarkup(React.createElement(AssetCard, {
    asset, alerts: [alert], readings, selectedAlertId: '7', nowMs,
    timeZone: tz, lang: 'fr', messages,
    onBack() {}, onAcknowledge() {}, ackPending: null, ackError: '',
  }))
  assert.match(out, /data-sensor-id="s1"/)
  assert.match(out, /data-sensor-id="s2"/)
  assert.ok(out.indexOf('data-sensor-id="s1"') < out.indexOf('data-sensor-id="s2"'))
  assert.match(out, /11,6 °C/)
  assert.match(out, /5,1 °C/)
  assert.match(out, /À jour/)
  assert.match(out, /Historique 24 h/)
  assert.match(out, /<li[^>]*class="gap"[^>]*aria-label="[^"]*Trou de 09:00 à 09:12[^"]*"/)
  assert.match(out, /Trou de <bdi dir="ltr"[^>]*>09:00<\/bdi> à <bdi dir="ltr"[^>]*>09:12<\/bdi>/)
  assert.match(out, /<li[^>]*class="gap"[^>]*aria-label="[^"]*Trou de 09:12 à 10:30[^"]*"/)
  assert.doesNotMatch(out, /<svg|<polyline|<path|<line\b/)
})

test('card highlight and "I\'m on it" button are native keyboard targets, and acked state replaces it', () => {
  let out = renderToStaticMarkup(React.createElement(AssetCard, {
    asset, alerts: [alert], readings, selectedAlertId: '7', nowMs,
    timeZone: tz, lang: 'en', messages,
    onBack() {}, onAcknowledge() {}, ackPending: null, ackError: '',
  }))
  assert.match(out, /class="card-alert alert-highlighted"[^>]*data-alert-id="7"/)
  assert.match(out, /<button type="button" class="ack"[^>]*>I(?:'|&#x27;)m on it<\/button>/)
  assert.match(out, /<button type="button" class="back">Back<\/button>/)
  assert.doesNotMatch(out, /role="button"/)
  const acked = { ...alert, acked_at: '2026-12-30T08:20:00Z', acked_by: 2 }
  out = renderToStaticMarkup(React.createElement(AssetCard, {
    asset, alerts: [acked], readings, selectedAlertId: '7', nowMs,
    timeZone: tz, lang: 'en', messages,
    onBack() {}, onAcknowledge() {}, ackPending: null, ackError: '',
  }))
  assert.match(out, /Acknowledged at <bdi dir="ltr"[^>]*>09:20<\/bdi>/)
  assert.doesNotMatch(out, /class="ack"/)
})

test('alert list shows open alerts with the asset as a keyboard button; closed ones are not listed', () => {
  const closed = { ...alert, id: 8, open: false, kind: 'closed' }
  const out = renderToStaticMarkup(React.createElement(AlertsList, {
    alerts: [alert, closed], assets: [asset], timeZone: tz, lang: 'fr', messages,
    onOpenAlert() {},
  }))
  assert.match(out, /<button type="button" class="alert-row" data-alert-id="7"/)
  assert.match(out, /شاحنة 7/)
  assert.match(out, /Ouvert/)
  assert.match(out, /depuis <bdi dir="ltr"[^>]*>09:05<\/bdi>/)
  assert.doesNotMatch(out, /data-alert-id="8"/)
  assert.match(out, /<h2>En cours<\/h2>/)
})

test('asset list opens the card from a native button while keeping the list markup', () => {
  const out = renderToStaticMarkup(React.createElement(AssetList, {
    assets: [asset], nowMs, timeZone: tz, lang: 'fr', messages,
    onOpenAsset() {},
  }))
  assert.match(out, /<button type="button" class="asset-open"[^>]*>/)
  assert.match(out, /<bdi(?![^>]*\bdir=)[^>]*>شاحنة 7<\/bdi>/)
  assert.match(out, /<bdi dir="ltr"[^>]*>01234-116-16<\/bdi>/)
})

test('card figures, times and names are isolated for bidi in all languages', () => {
  for (const lang of ['fr', 'ar', 'en']) {
    const out = renderToStaticMarkup(React.createElement(AssetCard, {
      asset, alerts: [alert], readings, selectedAlertId: '7', nowMs,
      timeZone: tz, lang, messages,
      onBack() {}, onAcknowledge() {}, ackPending: null, ackError: '',
    }))
    assert.match(out, /<bdi>شاحنة 7<\/bdi>/)
    assert.match(out, /<bdi dir="ltr"[^>]*>01234-116-16<\/bdi>/)
    assert.match(out, /<bdi dir="ltr"[^>]*>11,6 °C<\/bdi>|<bdi dir="ltr"[^>]*>11\.6 °C<\/bdi>/)
    assert.doesNotMatch(out, /[\u200e\u200f\u202a-\u202e\u2066-\u2069]/)
  }
})

test('asset hash round-trips and unknown hashes fall back to the list', () => {
  assert.equal(assetHash('a1'), '#/asset/a1')
  assert.equal(assetHash(null), '')
  assert.equal(parseAssetHash('#/asset/a1'), 'a1')
  assert.equal(parseAssetHash('#/asset/%D8%B4'), 'ش')
  assert.equal(parseAssetHash(''), null)
  assert.equal(parseAssetHash('#/other'), null)
})

test('interactive controls never rely on mouse-only handlers', () => {
  for (const file of ['src/card.ts', 'src/view.ts', 'src/App.tsx']) {
    const source = readFileSync(new URL(`./${file}`, import.meta.url), 'utf8')
    assert.doesNotMatch(source, /onMouseDown|onMouseUp|onPointerDown/, `${file} has a mouse-only handler`)
  }
})
