// Map view for H1-19: MapLibre GL 6.22 + PMTiles served by gps api from the
// same origin. The style is built in code (map.ts): no external glyphs,
// sprites or tiles, so no request leaves the page origin.
import { useEffect, useRef, useState } from 'react'
import type { KeyboardEvent as ReactKeyboardEvent, ReactElement, ReactNode } from 'react'
import {
  AttributionControl,
  Map as MapLibreMap,
  NavigationControl,
  addProtocol,
  setWorkerUrl,
  type StyleSpecification,
} from 'maplibre-gl'
import { Protocol } from 'pmtiles'
import 'maplibre-gl/dist/maplibre-gl.css'
// Vite emits the worker as a hashed same-origin asset; MapLibre would look for
// it next to the entry chunk by name, so the URL is configured explicitly.
import maplibreWorkerUrl from 'maplibre-gl/dist/maplibre-gl-worker.mjs?url'
import { text, type Messages } from './i18n.ts'
import type { Lang } from './language.ts'
import {
  ARABIC_LAYER,
  DEFAULT_CENTER,
  DEFAULT_ZOOM,
  MAP_ATTRIBUTION,
  MAP_URL,
  buildMapStyle,
  cameraForKey,
  mapErrorMessage,
  tileLabel,
} from './map.ts'

export interface MapViewProps {
  lang: Lang
  messages: Messages
  center: [number, number] | null
  zoom: number | null
  onCamera: (center: [number, number], zoom: number) => void
  children?: ReactNode
}

let workerConfigured = false
let protocolRegistered = false

function configureMapLibre(): void {
  if (!workerConfigured) {
    // MapLibre would guess its worker next to the entry chunk; Vite emits it
    // as a separate hashed asset, so point MapLibre at that URL explicitly.
    setWorkerUrl(maplibreWorkerUrl)
    workerConfigured = true
  }
  if (!protocolRegistered) {
    const protocol = new Protocol()
    addProtocol('pmtiles', (params, controller) => protocol.tile(params, controller))
    protocolRegistered = true
  }
}

function isEditable(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  return target.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName)
}

export function MapView({ lang, messages, center, zoom, onCamera, children }: MapViewProps): ReactElement {
  const containerRef = useRef<HTMLDivElement | null>(null)
  const mapRef = useRef<MapLibreMap | null>(null)
  const onCameraRef = useRef(onCamera)
  const [failed, setFailed] = useState(false)
  const [ready, setReady] = useState(false)

  useEffect(() => {
    onCameraRef.current = onCamera
  }, [onCamera])

  useEffect(() => {
    const el = containerRef.current
    if (!el) return
    configureMapLibre()
    let map: MapLibreMap
    try {
      map = new MapLibreMap({
        container: el,
        style: buildMapStyle(lang) as unknown as StyleSpecification,
        center: center ?? DEFAULT_CENTER,
        zoom: zoom ?? DEFAULT_ZOOM,
        attributionControl: false,
        fadeDuration: 0,
      })
    } catch {
      setFailed(true)
      return
    }
    mapRef.current = map
    // Test hook for the map e2e (e2e.mjs -- map): the container exposes the
    // live map so the browser test can assert rendered labels and layers.
    ;(el as HTMLDivElement & { __nexaraMap?: MapLibreMap }).__nexaraMap = map
    map.addControl(new AttributionControl({ compact: false, customAttribution: MAP_ATTRIBUTION }), 'bottom-right')
    map.addControl(new NavigationControl({ showCompass: false }), 'top-right')

    map.on('load', () => {
      setReady(true)
      const c = map.getCenter()
      onCameraRef.current([c.lng, c.lat], map.getZoom())
    })
    map.on('moveend', () => {
      const c = map.getCenter()
      onCameraRef.current([c.lng, c.lat], map.getZoom())
    })
    const onError = (event: unknown) => {
      // A missing archive or an unreadable tile means the map cannot be
      // trusted: show the localized error and keep the asset list usable.
      const err = event as { sourceId?: string; error?: Error } | null
      if (!err) return
      if (err.sourceId === 'basemap' || String(err.error?.message ?? '').includes(MAP_URL)) {
        setFailed(true)
      }
    }
    map.on('error', onError)

    return () => {
      map.off('error', onError)
      map.remove()
      delete (el as HTMLDivElement & { __nexaraMap?: MapLibreMap }).__nexaraMap
      mapRef.current = null
      setReady(false)
    }
    // The map is created once per mount; style and language updates follow below.
  }, [])

  useEffect(() => {
    const map = mapRef.current
    if (!map || !ready || !map.getLayer(ARABIC_LAYER)) return
    map.setLayoutProperty(ARABIC_LAYER, 'text-field', tileLabel(lang))
  }, [lang, ready])

  function onKeyDown(event: ReactKeyboardEvent<HTMLDivElement>): void {
    if (isEditable(event.target)) return
    const map = mapRef.current
    if (!map) return
    const c = map.getCenter()
    const next = cameraForKey(event.key, [c.lng, c.lat], map.getZoom())
    if (!next) return
    event.preventDefault()
    map.jumpTo({ center: next.center, zoom: next.zoom })
    onCamera(next.center, next.zoom)
  }

  return (
    <section className="map-panel" aria-label={text(messages, 'ui.map', lang)}>
      <div
        className="map-canvas-wrap"
        tabIndex={0}
        role="application"
        aria-label={text(messages, 'ui.map', lang)}
        onKeyDown={onKeyDown}
      >
        <div
          ref={containerRef}
          className="map-canvas"
          data-map-state={failed ? 'failed' : ready ? 'ready' : 'loading'}
          data-map-source={MAP_URL}
        />
      </div>
      {failed ? (
        <p className="map-error" role="alert">
          <bdi>{mapErrorMessage(messages, lang)}</bdi>
        </p>
      ) : null}
      {children}
    </section>
  )
}
