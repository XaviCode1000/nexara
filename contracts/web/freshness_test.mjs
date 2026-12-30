import test from 'node:test'
import assert from 'node:assert/strict'
import {
  createServerAnchor,
  formatTemperature,
  localTime,
  sensorFreshness,
  serverClockNow,
} from './src/freshness.ts'

const tz = { name: 'Africa/Algiers', offsets: [{ from: '2026-01-01T00:00:00Z', minutes: 60 }] }

function sensor(observedAt, freshUntil, lostAt, value = 4.8) {
  return {
    sensor_id: 's1', label: 'Fond', channel: 'temperature', value, unit: 'Cel',
    observed_at: observedAt,
    freshness: { fresh_until: freshUntil, lost_at: lostAt },
    last_attempt: { at: observedAt ?? '2026-12-23T10:30:00Z', quality: 'valid' },
    cause: null,
  }
}

test('freshness thresholds come from server_now plus the monotonic clock', () => {
  // Server time is on 2026-12-23 while the phone clock is somewhere else entirely.
  const anchor = createServerAnchor('2026-12-23T10:30:00Z', 0)
  const s = sensor('2026-12-23T10:30:00Z', '2026-12-23T10:31:00Z', '2026-12-23T10:35:00Z')
  assert.equal(sensorFreshness(s, serverClockNow(anchor, 0)), 'up_to_date')
  assert.equal(sensorFreshness(s, serverClockNow(anchor, 59_999)), 'up_to_date')
  assert.equal(sensorFreshness(s, serverClockNow(anchor, 60_000)), 'delayed')
  assert.equal(sensorFreshness(s, serverClockNow(anchor, 299_999)), 'delayed')
  assert.equal(sensorFreshness(s, serverClockNow(anchor, 300_000)), 'no_data')
  assert.equal(serverClockNow(anchor, 5000), Date.parse('2026-12-23T10:30:05Z'))
})

test('never received has no reading and no invented time', () => {
  const s = sensor(null, null, null, null)
  assert.equal(sensorFreshness(s, Date.parse('2026-12-23T10:30:00Z')), 'never')
})

test('freshness keeps advancing offline from the last fetched response', () => {
  const anchor = createServerAnchor('2026-12-23T10:30:00Z', 0)
  const s = sensor('2026-12-23T10:30:00Z', '2026-12-23T10:31:00Z', '2026-12-23T10:35:00Z')
  assert.equal(sensorFreshness(s, serverClockNow(anchor, 0)), 'up_to_date')
  assert.equal(sensorFreshness(s, serverClockNow(anchor, 61_000)), 'delayed')
  assert.equal(sensorFreshness(s, serverClockNow(anchor, 300_001)), 'no_data')
})

test('times use server offsets, 24 h and latn digits', () => {
  const iso = '2026-12-23T14:30:00Z'
  assert.equal(localTime(iso, tz, 'fr'), '15:30')
  assert.equal(localTime(iso, tz, 'ar'), '15:30')
  assert.equal(localTime(iso, tz, 'en'), '15:30')
  assert.match(localTime(iso, tz, 'ar'), /^[0-9]{2}:[0-9]{2}$/)
})

test('temperature values use the locale and isolate the unit', () => {
  assert.equal(formatTemperature(11.6, 'Cel', 'fr'), '11,6 °C')
  assert.equal(formatTemperature(11.6, 'Cel', 'en'), '11.6 °C')
  assert.match(formatTemperature(-18.4, 'Cel', 'ar'), /^[0-9\u2212-]+[.,][0-9] °C$/)
  assert.equal(formatTemperature(5.1, '%', 'en'), '5.1 %')
})

test('localTime uses the latest offset at or before the instant even when offsets are unsorted', () => {
  const unsorted = {
    name: 'Test/Zone',
    offsets: [
      { from: '2026-03-01T00:00:00Z', minutes: 120 },
      { from: '2025-01-01T00:00:00Z', minutes: 60 },
    ],
  }
  assert.equal(localTime('2025-06-01T10:00:00Z', unsorted, 'en'), '11:00')
  assert.equal(localTime('2026-06-01T10:00:00Z', unsorted, 'en'), '12:00')
})
