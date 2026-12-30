export const MAP_URL = '/map/algeria.pmtiles'

export const MAP_ATTRIBUTION = '© OpenStreetMap contributors'

export const MAP_FONT_STACK = ['Noto Sans Arabic', 'Noto Naskh Arabic', 'sans-serif']

export const ARABIC_LAYER = 'algeria-places-ar'

export interface MapStyle {
  version: 8
  sources: Record<string, unknown>
  layers: Record<string, unknown>[]
  [key: string]: unknown
}

export interface MapSize {
  width: number
  height: number
}

const PALETTE: Record<string, string> = {
  earth: '#ece7d8',
  water: '#b6d3e8',
  landuse: '#dce7d0',
  roads: '#ffffff',
  boundaries: '#b3a894',
  text: '#3a2f1e',
  halo: '#ffffff',
}

// tileLabel picks the Arabic name first, then French, then the default name.
export function tileLabel(lang: string): string {
  return lang === 'ar' ? '{name:ar}' : lang === 'fr' ? '{name:fr}' : '{name}'
}

// placesLayer draws the Arabic labels of places with a local Arabic-capable
// font stack: glyphs are omitted on purpose so MapLibre uses its local
// TinySDF fallback instead of a remote glyph server (H1-19).
export function placesLayer(lang: string): Record<string, unknown> {
  return {
    id: ARABIC_LAYER,
    type: 'symbol',
    source: 'basemap',
    'source-layer': 'places',
    layout: {
      'text-field': tileLabel(lang),
      'text-font': MAP_FONT_STACK,
      'text-size': 12,
    },
    paint: {
      'text-color': PALETTE.text,
      'text-halo-color': PALETTE.halo,
      'text-halo-width': 1,
    },
  }
}

// buildMapStyle returns a style with no external URL: only the same-origin
// PMTiles archive, no glyphs server and no sprites.
export function buildMapStyle(lang: string): MapStyle {
  return {
    version: 8,
    sources: {
      basemap: { type: 'vector', url: `pmtiles://${MAP_URL}`, attribution: MAP_ATTRIBUTION },
    },
    layers: [
      { id: 'earth', type: 'fill', source: 'basemap', 'source-layer': 'earth', paint: { 'fill-color': PALETTE.earth } },
      { id: 'landuse', type: 'fill', source: 'basemap', 'source-layer': 'landuse', paint: { 'fill-color': PALETTE.landuse, 'fill-opacity': 0.6 } },
      { id: 'water', type: 'fill', source: 'basemap', 'source-layer': 'water', paint: { 'fill-color': PALETTE.water } },
      { id: 'boundaries', type: 'line', source: 'basemap', 'source-layer': 'boundaries', paint: { 'line-color': PALETTE.boundaries, 'line-width': 1 } },
      { id: 'roads', type: 'line', source: 'basemap', 'source-layer': 'roads', paint: { 'line-color': PALETTE.roads, 'line-width': 1 } },
      placesLayer(lang),
    ],
  }
}

export interface MapHash {
  map: boolean
  center: [number, number] | null
  zoom: number | null
  asset: string | null
}

export const DEFAULT_CENTER: [number, number] = [2.7, 27.9]
export const DEFAULT_ZOOM = 4.6

function parseNumber(value: string): number | null {
  const n = Number(value)
  return Number.isFinite(n) ? n : null
}

// parseMapHash reads the "#/..." hash: "map" selects the map view, optional
// "map=<lon>,<lat>,<zoom>" carries the camera and "asset=<id>" or the legacy
// "#/asset/<id>" carries the open selection.
export function parseMapHash(hash: string): MapHash {
  const out: MapHash = { map: false, center: null, zoom: null, asset: null }
  const legacy = /^#\/asset\/([^/?#]+)$/.exec(hash)
  if (legacy) {
    try {
      out.asset = decodeURIComponent(legacy[1])
    } catch {
      out.asset = null
    }
    return out
  }
  if (!hash.startsWith('#/')) return out
  for (const part of hash.slice(2).split('&')) {
    if (part === 'map') {
      out.map = true
      continue
    }
    const [rawKey, ...rest] = part.split('=')
    const value = rest.join('=')
    if (rawKey === 'map') {
      const nums = value.split(',').map(parseNumber)
      if (nums.length === 3 && nums.every(n => n !== null)) {
        out.center = [nums[0] as number, nums[1] as number]
        out.zoom = nums[2] as number
      }
    }
    if (rawKey === 'asset' && value !== '') {
      try {
        out.asset = decodeURIComponent(value)
      } catch {
        out.asset = null
      }
    }
  }
  return out
}

export interface MapHashState {
  map: boolean
  center: [number, number] | null
  zoom: number | null
  asset: string | null
}

// formatMapHash is the inverse of parseMapHash: it always keeps the asset
// selection, and includes the camera only while the map is the active view.
export function formatMapHash(state: MapHashState): string {
  const parts: string[] = []
  if (state.map) {
    parts.push('map')
    if (state.center && state.zoom !== null) {
      parts.push(`map=${state.center[0].toFixed(4)},${state.center[1].toFixed(4)},${state.zoom.toFixed(2)}`)
    }
  }
  if (state.asset) parts.push(`asset=${encodeURIComponent(state.asset)}`)
  return parts.length === 0 ? '' : `#/${parts.join('&')}`
}

export function mapHashParts(hash: string): { view: 'map' | null; center: [number, number] | null; zoom: number | null; asset: string | null } {
  const parsed = parseMapHash(hash)
  return { view: parsed.map ? 'map' : null, center: parsed.center, zoom: parsed.zoom, asset: parsed.asset }
}

export function registerPmtilesProtocol(
  protocol: { add(value: unknown): void },
  Protocol: new (options?: unknown) => unknown,
): void {
  protocol.add(new Protocol())
}

// cameraForKey moves the camera for the keyboard controls of the map.
export function cameraForKey(
  key: string,
  center: [number, number],
  zoom: number,
): { center: [number, number]; zoom: number } | null {
  const lonStep = 180 / 2 ** Math.max(1, zoom)
  const latStep = lonStep / 2
  switch (key) {
    case 'ArrowLeft':
      return { center: [center[0] - lonStep, center[1]], zoom }
    case 'ArrowRight':
      return { center: [center[0] + lonStep, center[1]], zoom }
    case 'ArrowUp':
      return { center: [center[0], center[1] + latStep], zoom }
    case 'ArrowDown':
      return { center: [center[0], center[1] - latStep], zoom }
    case '+':
    case '=':
      return { center, zoom: Math.min(18, zoom + 1) }
    case '-':
    case '_':
      return { center, zoom: Math.max(1, zoom - 1) }
    default:
      return null
  }
}

export function mapErrorMessage(messages: Record<string, any>, lang: string): string {
  const entry = messages['ui.map_error']
  const value = entry && entry[lang]
  if (typeof value === 'string') return value
  throw new Error(`missing message key: ui.map_error.${lang}`)
}
