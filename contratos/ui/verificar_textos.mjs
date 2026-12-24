// Comprueba los textos FR/AR/EN sin navegador: claves, variables, plurales y orden visual (UAX #9).
// Uso: node verificar_textos.mjs   (antes, npm ci)
import { readFileSync } from 'node:fs'
import bidiFactory from 'bidi-js'
const bidi = bidiFactory()
const M = JSON.parse(readFileSync(new URL('./mensajes.json', import.meta.url)))
const FSI = '\u2068', LRI = '\u2066', PDI = '\u2069'
// Regla única: toda variable va aislada. LTR fijo para datos técnicos; FSI para nombres escritos por personas.
const LTR = new Set(['time', 'value', 'range', 'from', 'to', 'n', 'shown', 'total'])
export const render = (t, v) => t.replace(/\{(\w+)\}/g, (_, k) => (LTR.has(k) ? LRI : FSI) + v[k] + PDI)
const visual = (t, dir) => {
  const e = bidi.getEmbeddingLevels(t, dir), a = [...t].map((c, i) => (e.levels[i] & 1 && bidi.getMirroredCharacter(t[i])) || t[i])
  bidi.getReorderSegments(t, e).forEach(([s, f]) => { const r = a.slice(s, f + 1).reverse(); a.splice(s, r.length, ...r) })
  return a.join('').replace(/[\u2066-\u2069]/g, '')
}
let n = 0; const mal = []
const ok = (c, m) => { n++; if (!c) mal.push(m) }
const vars = t => [...t.matchAll(/\{(\w+)\}/g)].map(m => m[1]).sort().join()
const datos = { time: '08:30', value: '-18.4 °C', range: '2–8 °C', from: '08:30', to: '09:10', n: '12', shown: '42', total: '50' }
for (const [k, t] of Object.entries(M)) {
  ok(['fr', 'ar', 'en'].every(l => t[l]), `${k}: falta un idioma`)
  for (const l of ['fr', 'ar', 'en']) {
    const plural = typeof t[l] === 'object'
    if (plural) for (const c of new Intl.PluralRules(l).resolvedOptions().pluralCategories) ok(t[l][c], `${k}.${l}: falta el plural "${c}"`)
    for (const s of plural ? Object.values(t[l]) : [t[l]]) {
      ok(!/[\u200e\u200f\u202a-\u202e\u2066-\u2069]/.test(s), `${k}.${l}: control bidi escrito a mano`)
      if (!plural) ok(vars(s) === vars(t.fr), `${k}.${l}: variables distintas`)
      for (const nombre of ['شاحنة 7', 'Camion 01234-116-16', 'مبرّد (B)']) {
        const v = visual(render(s, { ...datos, asset: nombre, org: nombre }), l === 'ar' ? 'rtl' : 'ltr')
        for (const d of [...LTR].filter(d => s.includes(`{${d}}`))) ok(v.includes(datos[d]), `${k}.${l}: "${datos[d]}" se ve alterado en «${v}»`)
        if (/^Camion/.test(nombre) && /\{(asset|org)\}/.test(s)) ok(v.includes(nombre), `${k}.${l}: matrícula alterada en «${v}»`)
      }
    }
  }
}
// La hora local sale del desfase que manda el servidor (live.time_zone), nunca de la base horaria del teléfono:
// Marruecos pasó a UTC+0 fijo el 20-9-2026 y un navegador sin actualizar suma una hora de más.
export const hora = (iso, tz, loc) => new Intl.DateTimeFormat(loc, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23', numberingSystem: 'latn', timeZone: 'UTC' })
  .format(Date.parse(iso) + tz.offsets.findLast(o => Date.parse(o.from) <= Date.parse(iso)).minutes * 6e4)
const casa = { name: 'Africa/Casablanca', offsets: [{ from: '2026-03-22T02:00:00Z', minutes: 60 }, { from: '2026-09-20T01:00:00Z', minutes: 0 }] }
const argel = JSON.parse(readFileSync(new URL('./live.ejemplo.json', import.meta.url))).time_zone
for (const [iso, tz, loc, espera] of [['2026-09-20T00:59:00Z', casa, 'fr-MA', '01:59'], ['2026-09-20T01:00:00Z', casa, 'fr-MA', '01:00'], ['2026-12-23T14:30:00Z', casa, 'ar-MA', '14:30'],
  ['2026-12-23T14:30:00Z', argel, 'fr-DZ', '15:30'], ['2026-12-23T14:30:00Z', argel, 'ar-DZ', '15:30'], ['2026-12-23T14:30:00Z', argel, 'ar-MR', '15:30']])
  ok(hora(iso, tz, loc) === espera, `hora ${iso} en ${tz.name} (${loc}): ${hora(iso, tz, loc)}, se esperaba ${espera}`)
// Contraprueba: sin aislar, el mismo control debe fallar.
const crudo = visual(M['alert.opened'].ar.replace(/\{(\w+)\}/g, (_, k) => ({ ...datos, asset: 'شاحنة 7' })[k]), 'rtl')
ok(!crudo.includes(datos.value), 'la contraprueba debería fallar sin aislamiento')
console.log(`${n - mal.length} de ${n} comprobaciones correctas`); mal.forEach(m => console.log('FALLA', m)); process.exitCode = mal.length ? 1 : 0
