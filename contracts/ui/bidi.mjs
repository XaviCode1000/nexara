// Real visual order (UAX #9) of risk texts inside an Arabic sentence.
// Usage: node bidi.mjs   (bidi-js is the same library MapLibre 6 uses for its labels)
import bidiFactory from 'bidi-js'
const bidi = bidiFactory()
const visual = (t, dir) => {
  const e = bidi.getEmbeddingLevels(t, dir), a = [...t].map((c, i) => bidi.getMirroredCharacter(t[i]) && e.levels[i] & 1 ? bidi.getMirroredCharacter(t[i]) : t[i])
  bidi.getReorderSegments(t, e).forEach(([s, f]) => { const r = a.slice(s, f + 1).reverse(); a.splice(s, r.length, ...r) })
  return a.join('').replace(/[\u2066-\u2069\u200e\u200f]/g, '')
}
const LRI = '\u2066', PDI = '\u2069'
const cases = {
  'below-zero temperature': '-18.4 °C',
  'temperature with minus U+2212': '−18.4 °C',
  'range 2–8 °C': '2–8 °C',
  'Algerian plate': '01234-116-16',
  'time span': '08:30 → 09:10',
  'sensor MAC': '7C:D9:F4:00:00:01',
  'phone': '+213 000 00 00 00',
  'coordinates': '36.7201, 3.1852',
}
let failed = 0, failedIsolated = 0
for (const [n, v] of Object.entries(cases)) {
  const withoutIsolation = visual(`الحرارة ${v} الآن`, 'rtl'), withIsolation = visual(`الحرارة ${LRI}${v}${PDI} الآن`, 'rtl')
  const okRaw = withoutIsolation.includes(v), okIsolated = withIsolation.includes(v)
  failed += !okRaw; failedIsolated += !okIsolated
  const x = withoutIsolation.replace(/[\u0600-\u06ff]/g, '').trim()
  console.log(`${okRaw ? 'ok  ' : 'FAIL'} unisolated | ${okIsolated ? 'ok  ' : 'FAIL'} isolated | ${n}: written «${v}», shown «${x}»`)
}
console.log(`\nUnisolated: ${failed} of ${Object.keys(cases).length} fail; isolated: ${failedIsolated} fail.`)
// Free Arabic names inside a French sentence: isolation is also needed in LTR.
const f = 'Alerte : شاحنة 3 capteurs muets', g = `Alerte : \u2068شاحنة${PDI} 3 capteurs muets`
console.log('\nFR + Arabic name, unisolated:', visual(f, 'ltr')); console.log('FR + Arabic name, isolated:   ', visual(g, 'ltr'))
// Numbers and plurals per language
for (const l of ['fr-DZ', 'ar-DZ', 'en-GB']) {
  const pr = new Intl.PluralRules(l); console.log(l, new Intl.NumberFormat(l, { minimumFractionDigits: 1 }).format(-1234.5).replace(/[\u200e\u200f\u061c]/g, m => `[U+${m.codePointAt(0).toString(16)}]`),
    '| time', new Intl.DateTimeFormat(l, { timeZone: 'Africa/Algiers', dateStyle: 'medium', timeStyle: 'short', hourCycle: 'h23' }).format(new Date('2026-12-23T08:05:00Z')),
    '| plurals', [0, 1, 2, 3, 11, 100].map(n => `${n}:${pr.select(n)}`).join(' '))
}
process.exitCode = failedIsolated ? 1 : 0
