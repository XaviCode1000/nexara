import { useEffect, useRef, useState } from 'react'
import messages from '../../ui/messages.json'
import { signIn } from './api.ts'
import { createServerAnchor, serverClockNow } from './freshness.ts'
import { text } from './i18n.ts'
import { LANGS, setDocumentLanguage, type Lang } from './language.ts'
import { AssetList, RichText } from './view.ts'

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

export function App() {
  const [lang, setLang] = useState<Lang>('fr')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [signedIn, setSignedIn] = useState(false)
  const [live, setLive] = useState<LiveResponse | null>(null)
  const [anchor, setAnchor] = useState<{ serverMs: number; monotonicMs: number } | null>(null)
  const [, setTick] = useState(0)
  const pollRef = useRef(15)

  useEffect(() => {
    setDocumentLanguage(document, lang)
  }, [lang])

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

  const nowMs = anchor ? serverClockNow(anchor, performance.now()) : null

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
        {!signedIn ? (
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
            {live && nowMs !== null ? (
              <AssetList
                assets={live.assets}
                nowMs={nowMs}
                timeZone={live.time_zone}
                lang={lang}
                messages={messages}
              />
            ) : (
              <p><RichText messages={messages} msgKey="ui.loading" lang={lang} /></p>
            )}
          </section>
        )}
      </main>
    </>
  )
}
