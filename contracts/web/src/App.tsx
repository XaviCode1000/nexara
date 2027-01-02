import { Suspense, lazy, useEffect, useRef, useState } from 'react'
import messages from '../../ui/messages.json'
import { acknowledgeAlert, restoreSession, signIn } from './api.ts'
import {
  AlertsList,
  AssetCard,
  readingsQuery,
  type AlertsResponse,
  type AssetCardProps,
  type ReadingsResponse,
} from './card.ts'
import { createServerAnchor, serverClockNow } from './freshness.ts'
import { text } from './i18n.ts'
import { LANGS, setDocumentLanguage, type Lang } from './language.ts'
import { AssetList, RichText } from './view.ts'
import { DEFAULT_ZOOM, formatMapHash, parseMapHash } from './map.ts'

interface LiveSensorData {
  sensor_id: string
  label: string
  channel: string
  value: number | null
  unit: string
  observed_at: string | null
  freshness: { fresh_until: string | null; lost_at: string | null }
}

interface LiveAssetData {
  asset_id: string
  name: string
  plate: string
  sensors: LiveSensorData[]
}

interface LiveResponse {
  server_now: string
  poll_after_s: number
  time_zone: { name: string; offsets: { from: string; minutes: number }[] }
  assets: LiveAssetData[]
}

type ListView = 'assets' | 'alerts' | 'map'

// The map (MapLibre GL) is far larger than the rest of the app, so it loads
// only when the map view is opened: the initial budget stays at H1-17's 150 KB.
const MapView = lazy(() => import('./MapView.tsx').then(module => ({ default: module.MapView })))

interface MapCamera {
  center: [number, number]
  zoom: number
}

export function App() {
  const [lang, setLang] = useState<Lang>('fr')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [signedIn, setSignedIn] = useState(false)
  const [checkingSession, setCheckingSession] = useState(true)
  const [live, setLive] = useState<LiveResponse | null>(null)
  const [anchor, setAnchor] = useState<{ serverMs: number; monotonicMs: number } | null>(null)
  const [, setTick] = useState(0)
  const [view, setView] = useState<ListView>('assets')
  const [selectedAssetId, setSelectedAssetId] = useState<string | null>(null)
  const [selectedAlertId, setSelectedAlertId] = useState<string | null>(null)
  const [alerts, setAlerts] = useState<AlertsResponse | null>(null)
  const [readings, setReadings] = useState<ReadingsResponse | null>(null)
  const [ackPending, setAckPending] = useState<number | null>(null)
  const [ackError, setAckError] = useState('')
  const [mapCamera, setMapCamera] = useState<MapCamera | null>(null)
  const pollRef = useRef(15)

  useEffect(() => {
    let cancelled = false
    restoreSession()
      .then(result => {
        if (!cancelled) setSignedIn(result.signedIn)
      })
      .catch(() => {
        if (!cancelled) setSignedIn(false)
      })
      .finally(() => {
        if (!cancelled) setCheckingSession(false)
      })
    return () => {
      cancelled = true
    }
  }, [])

  useEffect(() => {
    setDocumentLanguage(document, lang)
  }, [lang])

  useEffect(() => {
    const initial = parseMapHash(window.location.hash)
    if (initial.asset !== null) setSelectedAssetId(initial.asset)
    if (initial.map) {
      setView('map')
      if (initial.center && initial.zoom !== null) setMapCamera({ center: initial.center, zoom: initial.zoom })
    }
  }, [])

  useEffect(() => {
    const next = formatMapHash({
      map: view === 'map',
      center: mapCamera?.center ?? null,
      zoom: mapCamera?.zoom ?? null,
      asset: selectedAssetId,
    })
    if (window.location.hash === next) return
    history.replaceState(null, '', next || `${window.location.pathname}${window.location.search}`)
  }, [view, mapCamera, selectedAssetId])

  useEffect(() => {
    if (!signedIn) return
    const id = setInterval(() => setTick(value => value + 1), 1000)
    return () => clearInterval(id)
  }, [signedIn])

  useEffect(() => {
    if (!signedIn) return
    let stopped = false
    let timer: ReturnType<typeof setTimeout> | undefined

    function clear() {
      if (timer !== undefined) {
        clearTimeout(timer)
        timer = undefined
      }
    }

    function schedule() {
      clear()
      if (stopped || document.visibilityState === 'hidden') return
      timer = setTimeout(load, pollRef.current * 1000)
    }

    async function loadAlerts() {
      try {
        const response = await fetch('/api/v1/alerts', {
          credentials: 'same-origin',
          headers: { Accept: 'application/json' },
        })
        if (response.ok) {
          const data = await response.json() as AlertsResponse
          if (!stopped) setAlerts(data)
        }
      } catch {
        // Offline: keep the last alerts; the next poll tries again.
      }
    }

    async function load() {
      clear()
      if (stopped || document.visibilityState === 'hidden') return
      try {
        const response = await fetch('/api/v1/assets', {
          credentials: 'same-origin',
          headers: { Accept: 'application/json' },
        })
        if (response.ok) {
          const data = await response.json() as LiveResponse
          if (stopped) return
          pollRef.current = Math.max(1, Number(data.poll_after_s) || 15)
          setLive(data)
          setAnchor(createServerAnchor(data.server_now, performance.now()))
        }
      } catch {
        // Offline: keep the last fetched data; freshness still advances locally.
      }
      if (!stopped) await loadAlerts()
      schedule()
    }

    function onVisibility() {
      if (document.visibilityState === 'visible') load()
      else clear()
    }

    document.addEventListener('visibilitychange', onVisibility)
    load()
    return () => {
      stopped = true
      clear()
      document.removeEventListener('visibilitychange', onVisibility)
    }
  }, [signedIn])

  useEffect(() => {
    setReadings(null)
    setAckError('')
  }, [selectedAssetId])

  const liveServerNow = live?.server_now ?? null
  useEffect(() => {
    if (!signedIn || !selectedAssetId || !liveServerNow) return
    let cancelled = false
    const query = readingsQuery(liveServerNow)
    const params = new URLSearchParams({ from: query.from, to: query.to })
    fetch(`/api/v1/assets/${encodeURIComponent(selectedAssetId)}/readings?${params.toString()}`, {
      credentials: 'same-origin',
      headers: { Accept: 'application/json' },
    }).then(async response => {
      if (!response.ok) return
      const data = await response.json() as ReadingsResponse
      if (!cancelled) setReadings(data)
    }).catch(() => {
      // Offline: keep the last history already loaded for this asset.
    })
    return () => {
      cancelled = true
    }
  }, [signedIn, selectedAssetId, liveServerNow])

  async function submit(event: React.FormEvent) {
    event.preventDefault()
    if (busy) return
    setBusy(true)
    setError('')
    try {
      const result = await signIn(email, password)
      if (!result.ok) {
        setError(result.message)
        return
      }
      setPassword('')
      setSignedIn(true)
    } catch {
      setError('network error')
    } finally {
      setBusy(false)
    }
  }

  function openView(next: ListView) {
    setView(next)
    setSelectedAssetId(null)
    setSelectedAlertId(null)
  }

  function setCamera(center: [number, number], zoom: number) {
    setMapCamera(current => {
      if (current && current.zoom === zoom && current.center[0] === center[0] && current.center[1] === center[1]) return current
      return { center, zoom }
    })
  }

  function openAsset(assetId: string) {
    setSelectedAlertId(null)
    setSelectedAssetId(assetId)
  }

  function openAlert(alertId: number, assetId: string) {
    setView('alerts')
    setSelectedAlertId(String(alertId))
    setSelectedAssetId(assetId)
  }

  function closeCard() {
    setSelectedAssetId(null)
    setSelectedAlertId(null)
  }

  async function acknowledge(alertId: number) {
    if (ackPending !== null) return
    setAckPending(alertId)
    setAckError('')
    try {
      const result = await acknowledgeAlert(alertId)
      if (!result.ok) {
        setAckError(result.message)
        return
      }
      setAlerts(current => {
        if (!current) return current
        return {
          ...current,
          alerts: current.alerts.map(alert => (
            alert.id === alertId && result.ackedAt
              ? { ...alert, acked_at: result.ackedAt }
              : alert
          )),
        }
      })
    } catch {
      setAckError('network error')
    } finally {
      setAckPending(null)
    }
  }

  const nowMs = anchor ? serverClockNow(anchor, performance.now()) : null
  const selectedAsset = live?.assets.find(asset => asset.asset_id === selectedAssetId) ?? null
  const cardNowMs = nowMs ?? (live ? Date.parse(live.server_now) : 0)
  const cardReadings = readings && selectedAsset && readings.asset_id === selectedAsset.asset_id ? readings : null
  const cardProps: AssetCardProps | null = selectedAsset && live ? {
    asset: selectedAsset,
    alerts: alerts?.alerts ?? [],
    readings: cardReadings,
    selectedAlertId,
    nowMs: cardNowMs,
    timeZone: live.time_zone,
    lang,
    messages,
    onBack: closeCard,
    onAcknowledge: acknowledge,
    ackPending,
    ackError,
  } : null

  return (
    <>
      <header>
        <h1>{text(messages, 'ui.assets', lang)}</h1>
        <nav className="lang" aria-label={text(messages, 'ui.language', lang)}>
          {LANGS.map(code => (
            <button
              key={code}
              type="button"
              lang={code}
              aria-current={code === lang ? 'true' : undefined}
              onClick={() => setLang(code)}
            >
              {text(messages, `lang.${code}`, lang)}
            </button>
          ))}
        </nav>
      </header>
      <main>
        {checkingSession ? (
          <p><RichText messages={messages} msgKey="ui.loading" lang={lang} /></p>
        ) : !signedIn ? (
          <form className="sign-in" onSubmit={submit}>
            <h1>{text(messages, 'ui.sign_in', lang)}</h1>
            <label htmlFor="email">{text(messages, 'ui.email', lang)}</label>
            <input
              id="email"
              name="email"
              type="email"
              autoComplete="username"
              value={email}
              onChange={event => setEmail(event.target.value)}
              required
            />
            <label htmlFor="password">{text(messages, 'ui.password', lang)}</label>
            <input
              id="password"
              name="password"
              type="password"
              autoComplete="current-password"
              value={password}
              onChange={event => setPassword(event.target.value)}
              required
            />
            {error ? <p className="error" role="alert"><bdi>{error}</bdi></p> : null}
            <button type="submit" disabled={busy}>{text(messages, 'ui.sign_in', lang)}</button>
          </form>
        ) : (
          <section>
            <nav className="views" aria-label={text(messages, 'ui.assets', lang)}>
              <button
                type="button"
                aria-current={view === 'assets' && !selectedAsset ? 'true' : undefined}
                onClick={() => openView('assets')}
              >
                {text(messages, 'ui.assets', lang)}
              </button>
              <button
                type="button"
                aria-current={view === 'alerts' && !selectedAsset ? 'true' : undefined}
                onClick={() => openView('alerts')}
              >
                {text(messages, 'ui.alerts', lang)}
              </button>
              <button
                type="button"
                aria-current={view === 'map' ? 'true' : undefined}
                onClick={() => openView('map')}
              >
                {text(messages, 'ui.map', lang)}
              </button>
            </nav>
            {view === 'map' ? (
              <>
                <Suspense fallback={<p><RichText messages={messages} msgKey="ui.loading" lang={lang} /></p>}>
                  <MapView
                    lang={lang}
                    messages={messages}
                    center={mapCamera?.center ?? null}
                    zoom={mapCamera?.zoom ?? DEFAULT_ZOOM}
                    onCamera={setCamera}
                  />
                </Suspense>
                {cardProps ? (
                  <AssetCard {...cardProps} />
                ) : live && nowMs !== null ? (
                  <AssetList
                    assets={live.assets}
                    nowMs={nowMs}
                    timeZone={live.time_zone}
                    lang={lang}
                    messages={messages}
                    onOpenAsset={openAsset}
                  />
                ) : (
                  <p><RichText messages={messages} msgKey="ui.loading" lang={lang} /></p>
                )}
              </>
            ) : cardProps ? (
              <AssetCard {...cardProps} />
            ) : live && nowMs !== null ? (
              view === 'alerts' ? (
                <AlertsList
                  alerts={alerts?.alerts ?? []}
                  assets={live.assets}
                  timeZone={live.time_zone}
                  lang={lang}
                  messages={messages}
                  onOpenAlert={openAlert}
                />
              ) : (
                <AssetList
                  assets={live.assets}
                  nowMs={nowMs}
                  timeZone={live.time_zone}
                  lang={lang}
                  messages={messages}
                  onOpenAsset={openAsset}
                />
              )
            ) : (
              <p><RichText messages={messages} msgKey="ui.loading" lang={lang} /></p>
            )}
          </section>
        )}
      </main>
    </>
  )
}
