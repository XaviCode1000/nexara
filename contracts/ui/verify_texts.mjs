// Checks the FR/AR/EN texts without a browser: keys, variables, plurals and visual order (UAX #9).
// Usage: node verify_texts.mjs   (first, npm ci)
import { readFileSync } from 'node:fs'
import bidiFactory from 'bidi-js'
const bidi = bidiFactory()
const M = JSON.parse(readFileSync(new URL('./messages.json', import.meta.url)))
const FSI = '\u2068', LRI = '\u2066', PDI = '\u2069'
// Single rule: every variable is isolated. Fixed LTR for technical data; FSI for names written by people.
const LTR = new Set(['time', 'value', 'range', 'from', 'to', 'n', 'shown', 'total'])
export const render = (t, v) => t.replace(/\{(\w+)\}/g, (_, k) => (LTR.has(k) ? LRI : FSI) + v[k] + PDI)
const visual = (t, dir) => {
  const e = bidi.getEmbeddingLevels(t, dir), a = [...t].map((c, i) => (e.levels[i] & 1 && bidi.getMirroredCharacter(t[i])) || t[i])
  bidi.getReorderSegments(t, e).forEach(([s, f]) => { const r = a.slice(s, f + 1).reverse(); a.splice(s, r.length, ...r) })
  return a.join('').replace(/[\u2066-\u2069]/g, '')
}
let n = 0; const failed = []
const ok = (c, m) => { n++; if (!c) failed.push(m) }
const vars = t => [...t.matchAll(/\{(\w+)\}/g)].map(m => m[1]).sort().join()
const data = { time: '08:30', value: '-18.4 °C', range: '2–8 °C', from: '08:30', to: '09:10', n: '12', shown: '42', total: '50' }
for (const [k, t] of Object.entries(M)) {
  ok(['fr', 'ar', 'en'].every(l => t[l]), `${k}: missing a language`)
  for (const l of ['fr', 'ar', 'en']) {
    const plural = typeof t[l] === 'object'
    if (plural) for (const c of new Intl.PluralRules(l).resolvedOptions().pluralCategories) ok(t[l][c], `${k}.${l}: missing plural "${c}"`)
    for (const s of plural ? Object.values(t[l]) : [t[l]]) {
      ok(!/[\u200e\u200f\u202a-\u202e\u2066-\u2069]/.test(s), `${k}.${l}: hand-written bidi control`)
      if (!plural) ok(vars(s) === vars(t.fr), `${k}.${l}: different variables`)
      for (const name of ['شاحنة 7', 'Camion 01234-116-16', 'مبرّد (B)']) {
        const v = visual(render(s, { ...data, asset: name, org: name }), l === 'ar' ? 'rtl' : 'ltr')
        for (const d of [...LTR].filter(d => s.includes(`{${d}}`))) ok(v.includes(data[d]), `${k}.${l}: "${data[d]}" appears altered in «${v}»`)
        if (/^Camion/.test(name) && /\{(asset|org)\}/.test(s)) ok(v.includes(name), `${k}.${l}: plate altered in «${v}»`)
      }
    }
  }
}
// Local time comes from the offset sent by the server (live.time_zone), never from the phone timezone:
// Morocco moved to fixed UTC+0 on 2026-09-20 and an outdated browser adds an extra hour.
export const localTime = (iso, tz, loc) => new Intl.DateTimeFormat(loc, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23', numberingSystem: 'latn', timeZone: 'UTC' })
  .format(Date.parse(iso) + tz.offsets.findLast(o => Date.parse(o.from) <= Date.parse(iso)).minutes * 6e4)
const casablanca = { name: 'Africa/Casablanca', offsets: [{ from: '2026-03-22T02:00:00Z', minutes: 60 }, { from: '2026-09-20T01:00:00Z', minutes: 0 }] }
const algiers = JSON.parse(readFileSync(new URL('./live.example.json', import.meta.url))).time_zone
for (const [iso, tz, loc, expected] of [['2026-09-20T00:59:00Z', casablanca, 'fr-MA', '01:59'], ['2026-09-20T01:00:00Z', casablanca, 'fr-MA', '01:00'], ['2026-12-23T14:30:00Z', casablanca, 'ar-MA', '14:30'],
  ['2026-12-23T14:30:00Z', algiers, 'fr-DZ', '15:30'], ['2026-12-23T14:30:00Z', algiers, 'ar-DZ', '15:30'], ['2026-12-23T14:30:00Z', algiers, 'ar-MR', '15:30']])
  ok(localTime(iso, tz, loc) === expected, `time ${iso} in ${tz.name} (${loc}): ${localTime(iso, tz, loc)}, expected ${expected}`)
// Counter-check: without isolation, the same control must fail.
const raw = visual(M['alert.opened'].ar.replace(/\{(\w+)\}/g, (_, k) => ({ ...data, asset: 'شاحنة 7' })[k]), 'rtl')
ok(!raw.includes(data.value), 'the counter-check should fail without isolation')
console.log(`${n - failed.length} of ${n} checks passed`); failed.forEach(m => console.log('FAIL', m)); process.exitCode = failed.length ? 1 : 0
