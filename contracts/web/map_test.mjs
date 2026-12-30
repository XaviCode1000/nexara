import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import {
  ARABIC_LAYER,
  MAP_ATTRIBUTION,
  MAP_FONT_STACK,
  MAP_URL,
  buildMapStyle,
  formatMapHash,
  mapErrorMessage,
  parseMapHash,
  placesLayer,
  tileLabel,
  cameraForKey,
} from './src/map.ts'

const messages = JSON.parse(readFileSync(new URL('../ui/messages.json', import.meta.url)))

test('map hash round-trips view, camera and selection', () => {
  const hash = formatMapHash({ map: true, center: [2.7, 27.9], zoom: 4.6, asset: 'a1' })
  assert.equal(hash, '#/map&map=2.7000,27.9000,4.60&asset=a1')
  const parsed = parseMapHash(hash)
  assert.equal(parsed.map, true)
  assert.deepEqual(parsed.center, [2.7, 27.9])
  assert.equal(parsed.zoom, 4.6)
  assert.equal(parsed.asset, 'a1')
})

test('map hash keeps the legacy asset link and the asset selection without the map', () => {
  assert.deepEqual(parseMapHash('#/asset/a1'), { map: false, center: null, zoom: null, asset: 'a1' })
  assert.equal(formatMapHash({ map: false, center: [2.7, 27.9], zoom: 4.6, asset: 'a1' }), '#/asset=a1')
  assert.equal(formatMapHash({ map: false, center: null, zoom: null, asset: null }), '')
  assert.equal(parseMapHash('#/map&map=bad,data,1').center, null)
  assert.equal(parseMapHash('').map, false)
})

test('style has no external host and draws Arabic labels locally', () => {
  const style = buildMapStyle('ar')
  const text = JSON.stringify(style)
  assert.ok(text.includes(MAP_URL), 'map source points at the same-origin mount')
  assert.equal(style.sources.basemap.url, `pmtiles://${MAP_URL}`)
  assert.equal(style.glyphs, undefined, 'glyphs must be omitted to use local TinySDF')
  assert.equal(style.sprite, undefined)
  const external = text.match(/https?:\/\/[^"']+/g) ?? []
  assert.deepEqual(external, [], 'style must not reference an external URL')
  const places = style.layers.find(layer => layer.id === ARABIC_LAYER)
  assert.ok(places, 'places layer exists')
  assert.equal(places['source-layer'], 'places')
  assert.deepEqual(places.layout['text-font'], MAP_FONT_STACK)
  assert.equal(places.layout['text-field'], '{name:ar}')
  assert.ok(MAP_ATTRIBUTION.includes('OpenStreetMap'), 'attribution names OpenStreetMap')
})

test('places layer follows the selected language', () => {
  assert.equal(tileLabel('ar'), '{name:ar}')
  assert.equal(tileLabel('fr'), '{name:fr}')
  assert.equal(tileLabel('en'), '{name}')
  assert.equal(placesLayer('fr').layout['text-field'], '{name:fr}')
})

test('map keyboard control moves the camera and keeps the zoom in range', () => {
  const start = cameraForKey('ArrowRight', [2.7, 27.9], 5)
  assert.ok(start && start.center[0] > 2.7)
  assert.equal(start.zoom, 5)
  const up = cameraForKey('ArrowUp', [2.7, 27.9], 5)
  assert.ok(up && up.center[1] > 27.9)
  assert.equal(cameraForKey('+', [2.7, 27.9], 18)?.zoom, 18)
  assert.equal(cameraForKey('-', [2.7, 27.9], 1)?.zoom, 1)
  assert.equal(cameraForKey('Tab', [2.7, 27.9], 5), null)
})

test('map failure message exists in FR, AR and EN', () => {
  for (const lang of ['fr', 'ar', 'en']) {
    const value = mapErrorMessage(messages, lang)
    assert.ok(value.length > 0, `empty message for ${lang}`)
  }
  assert.match(mapErrorMessage(messages, 'en'), /list/i)
})
