// Orden visual real (UAX #9) de los textos de riesgo dentro de una frase árabe.
// Uso: node bidi.mjs   (bidi-js es la misma librería que MapLibre 6 usa para sus etiquetas)
import bidiFactory from 'bidi-js'
const bidi = bidiFactory()
const visual = (t, dir) => {
  const e = bidi.getEmbeddingLevels(t, dir), a = [...t].map((c, i) => bidi.getMirroredCharacter(t[i]) && e.levels[i] & 1 ? bidi.getMirroredCharacter(t[i]) : t[i])
  bidi.getReorderSegments(t, e).forEach(([s, f]) => { const r = a.slice(s, f + 1).reverse(); a.splice(s, r.length, ...r) })
  return a.join('').replace(/[\u2066-\u2069\u200e\u200f]/g, '')
}
const LRI = '\u2066', PDI = '\u2069'
const casos = {
  'temperatura bajo cero': '-18.4 °C',
  'temperatura con menos U+2212': '−18.4 °C',
  'rango 2–8 °C': '2–8 °C',
  'matrícula argelina': '01234-116-16',
  'tramo horario': '08:30 → 09:10',
  'MAC del sensor': '7C:D9:F4:00:00:01',
  'teléfono': '+213 000 00 00 00',
  'coordenadas': '36.7201, 3.1852',
}
let mal = 0, malAislado = 0
for (const [n, v] of Object.entries(casos)) {
  const sin = visual(`الحرارة ${v} الآن`, 'rtl'), con = visual(`الحرارة ${LRI}${v}${PDI} الآن`, 'rtl')
  const okSin = sin.includes(v), okCon = con.includes(v)
  mal += !okSin; malAislado += !okCon
  const x = sin.replace(/[\u0600-\u06ff]/g, '').trim()
  console.log(`${okSin ? 'bien' : 'MAL '} sin aislar | ${okCon ? 'bien' : 'MAL '} aislado | ${n}: se escribe «${v}», se ve «${x}»`)
}
console.log(`\nSin aislar fallan ${mal} de ${Object.keys(casos).length}; aislados fallan ${malAislado}.`)
// Nombres libres en árabe dentro de una frase francesa: el aislamiento también hace falta en LTR.
const f = 'Alerte : شاحنة 3 capteurs muets', g = `Alerte : \u2068شاحنة${PDI} 3 capteurs muets`
console.log('\nFR + nombre árabe, sin aislar:', visual(f, 'ltr')); console.log('FR + nombre árabe, aislado:   ', visual(g, 'ltr'))
// Números y plurales por idioma
for (const l of ['fr-DZ', 'ar-DZ', 'en-GB']) {
  const pr = new Intl.PluralRules(l); console.log(l, new Intl.NumberFormat(l, { minimumFractionDigits: 1 }).format(-1234.5).replace(/[\u200e\u200f\u061c]/g, m => `[U+${m.codePointAt(0).toString(16)}]`),
    '| hora', new Intl.DateTimeFormat(l, { timeZone: 'Africa/Algiers', dateStyle: 'medium', timeStyle: 'short', hourCycle: 'h23' }).format(new Date('2026-12-23T08:05:00Z')),
    '| plurales', [0, 1, 2, 3, 11, 100].map(n => `${n}:${pr.select(n)}`).join(' '))
}
process.exitCode = malAislado ? 1 : 0
