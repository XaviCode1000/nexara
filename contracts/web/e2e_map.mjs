// Map scenario for H1-19, run with `pnpm run e2e -- map` from e2e.mjs.
// Asserts the acceptance items of docs/BACKLOG.md H1-19 that need a real
// browser: no request leaves the page origin, the map draws Arabic labels,
// the attribution is visible, a reload keeps camera and selection, and a
// failing map data file keeps the asset list working.
import { spawn } from 'node:child_process'
import { existsSync, mkdirSync, readFileSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { tmpdir } from 'node:os'
import {
  CDP, CHROME, GPS_ORIGIN, PASSWORD, asRole, contractsDir, psql, replaceDbname, run,
  sleep, stopChild, waitFor, webDir,
} from './e2e_harness.mjs'

const repoRoot = resolve(webDir, '..', '..')
const MAP_FILE = join(repoRoot, 'map', 'algeria.pmtiles')

function skip(reason) {
  console.log(`SKIP e2e map: ${reason}`)
  process.exit(0)
}

if (!process.env.PG_DSN) skip('PG_DSN is not set')
if (!existsSync(CHROME)) skip(`${CHROME} is not installed`)
if (!existsSync(MAP_FILE)) skip(`${MAP_FILE} is not present (map data is not committed)`)

const KEY_PARAMS = { ArrowRight: 39, Tab: 9, Enter: 13 }
const keyFor = name => ({ key: name, code: name, windowsVirtualKeyCode: KEY_PARAMS[name], nativeVirtualKeyCode: KEY_PARAMS[name], ...(name === 'Enter' ? { text: '\r' } : {}) })

let tempDir
let scratchName
let adminDsn
let apiProcess
let chromeProcess
let cdp

try {
  const baseDsn = process.env.PG_DSN
  adminDsn = replaceDbname(baseDsn, 'postgres')
  scratchName = `nexara_e2e_map_${process.pid}_${Date.now().toString(36)}`
  psql(adminDsn, `create database ${scratchName}`)
  const scratchDsn = replaceDbname(baseDsn, scratchName)
  const appDsn = asRole(scratchDsn, 'app_api')

  run('pnpm', ['run', 'build'], { cwd: webDir, inherit: true })

  tempDir = mkdtempSync(join(tmpdir(), 'nexara-e2e-map-'))
  const gpsBin = join(tempDir, 'gps')
  run('go', ['build', '-o', gpsBin, './cmd/gps'], { cwd: join(contractsDir, 'go') })

  const migrateEnv = { ...process.env, GPS_DB_MIGRATE: scratchDsn }
  run(gpsBin, ['migrate'], { cwd: contractsDir, env: migrateEnv })

  psql(scratchDsn, `
    insert into security.org(kind, name) values ('platform', 'PlatformMap');
    insert into security.org(kind, name, parent_id)
      select 'customer', 'OwnerOrg', id from security.org where name = 'PlatformMap';
    insert into asset(org_id, name, kind)
      select id, 'Camion 12', 'trailer' from security.org where name = 'OwnerOrg';
    insert into security.sensor(mac, org_id, label)
      select '7CD9F4000302', id, 'Fond' from security.org where name = 'OwnerOrg';
    insert into reading_state(org_id, asset_id, sensor_id, channel, value, observed_at, received_at, last_attempt_at, last_quality)
      select o.id, a.id, s.id, 'temperature', 4.2,
        now() - interval '10 seconds', now() - interval '8 seconds', now() - interval '10 seconds', 'valid'
      from security.org o
      join asset a on a.org_id = o.id
      cross join security.sensor s
      where o.name = 'OwnerOrg' and a.name = 'Camion 12' and s.mac = '7CD9F4000302';
  `)

  run(gpsBin, ['user', 'create', '--email', 'ana@example.com', '--org', 'OwnerOrg', '--role', 'operator'], {
    cwd: contractsDir,
    env: migrateEnv,
    input: `${PASSWORD}\n`,
  })

  let apiOut = ''
  let apiErr = ''
  apiProcess = spawn(gpsBin, ['api'], {
    cwd: contractsDir,
    env: {
      ...process.env,
      GPS_DB_API: appDsn,
      GPS_HTTP_ADDR: '127.0.0.1:0',
      GPS_ORIGIN,
      GPS_MAP_FILE: MAP_FILE,
    },
    stdio: ['ignore', 'pipe', 'pipe'],
  })
  apiProcess.stdout.on('data', chunk => { apiOut += String(chunk) })
  apiProcess.stderr.on('data', chunk => { apiErr += String(chunk) })
  const listening = await waitFor(() => {
    if (apiProcess.exitCode !== null) throw new Error(`gps api exited ${apiProcess.exitCode}: ${apiErr}`)
    return /api listening on (\S+)/.exec(apiOut)?.[1]
  }, 15000, 'gps api listening')
  const baseUrl = `http://${listening}`

  const profileDir = join(tempDir, 'chrome-profile')
  let chromeErr = ''
  chromeProcess = spawn(CHROME, [
    '--headless=new',
    '--no-sandbox',
    '--use-gl=swiftshader',
    '--enable-unsafe-swiftshader',
    '--disable-dev-shm-usage',
    '--remote-debugging-port=0',
    '--remote-allow-origins=*',
    `--user-data-dir=${profileDir}`,
    'about:blank',
  ], { stdio: ['ignore', 'ignore', 'pipe'] })
  chromeProcess.stderr.on('data', chunk => { chromeErr += String(chunk) })
  const activePortFile = join(profileDir, 'DevToolsActivePort')
  const devtoolsPort = await waitFor(() => {
    if (chromeProcess.exitCode !== null) throw new Error(`chrome exited ${chromeProcess.exitCode}: ${chromeErr}`)
    if (!existsSync(activePortFile)) return null
    return readFileSync(activePortFile, 'utf8').split('\n')[0].trim() || null
  }, 15000, 'Chrome DevTools port')
  const target = await waitFor(async () => {
    const response = await fetch(`http://127.0.0.1:${devtoolsPort}/json/list`)
    if (!response.ok) return null
    const list = await response.json()
    return list.find(item => item.type === 'page') ?? null
  }, 15000, 'Chrome page target')

  const hosts = new Set()
  const mapRequests = []
  const consoleErrors = []
  cdp = new CDP(target.webSocketDebuggerUrl)
  await cdp.send('Page.enable')
  await cdp.send('Runtime.enable')
  await cdp.send('Network.enable')
  await cdp.send('Fetch.enable', { patterns: [{ urlPattern: '*', requestStage: 'Request' }] })
  cdp.on('Network.requestWillBeSent', event => {
    try {
      const url = new URL(event.request.url)
      if (url.protocol === 'http:' || url.protocol === 'https:') hosts.add(url.host)
      if (url.pathname === '/map/algeria.pmtiles') {
        mapRequests.push(event.request.headers?.Range ?? (Array.isArray(event.request.headers) ? '' : ''))
      }
    } catch {
      // blob: and data: requests are same-origin by construction.
    }
  })
  cdp.on('Runtime.consoleAPICalled', event => {
    if (event.type !== 'error') return
    consoleErrors.push((event.args ?? []).map(arg => arg.value ?? arg.description ?? '').join(' '))
  })
  cdp.on('Runtime.exceptionThrown', event => {
    consoleErrors.push(event.exceptionDetails?.text ?? 'exception')
  })
  cdp.on('Fetch.requestPaused', async ({ requestId, request }) => {
    try {
      if (request.method === 'POST' && request.url.startsWith(`${baseUrl}/api/v1/`)) {
        const entries = Array.isArray(request.headers)
          ? request.headers
          : Object.entries(request.headers ?? {}).map(([name, value]) => ({ name, value }))
        const headers = entries
          .filter(header => header.name.toLowerCase() !== 'origin')
          .concat([{ name: 'Origin', value: GPS_ORIGIN }])
        await cdp.send('Fetch.continueRequest', { requestId, headers })
      } else {
        await cdp.send('Fetch.continueRequest', { requestId })
      }
    } catch (error) {
      if (!/Invalid InterceptionId|No resource with given identifier/i.test(error.message)) {
        console.error(`Fetch continue failed: ${error.message}`)
      }
    }
  })

  async function evaluate(expression) {
    const result = await cdp.send('Runtime.evaluate', {
      expression,
      returnByValue: true,
      awaitPromise: true,
    })
    if (result.exceptionDetails) {
      throw new Error(result.exceptionDetails.text ?? 'evaluation failed')
    }
    return result.result.value
  }

  async function pressKey(name) {
    const key = keyFor(name)
    await cdp.send('Input.dispatchKeyEvent', { type: 'keyDown', ...key })
    await cdp.send('Input.dispatchKeyEvent', {
      type: 'keyUp',
      key: key.key,
      code: key.code,
      windowsVirtualKeyCode: key.windowsVirtualKeyCode,
      nativeVirtualKeyCode: key.nativeVirtualKeyCode,
    })
    await sleep(150)
  }

  async function tabTo(match, label, maxTabs = 120) {
    for (let i = 0; i < maxTabs; i++) {
      const info = await evaluate(`(() => {
        const el = document.activeElement
        if (!el) return null
        return { tag: el.tagName, id: el.id, cls: String(el.className || ''), text: (el.textContent || '').trim() }
      })()`)
      if (info && match(info)) return info
      await pressKey('Tab')
    }
    throw new Error(`could not reach ${label} with Tab`)
  }

  // The session cookie is Secure, so it does not survive an http page reload
  // in this test: every navigation signs in again and the map state must come
  // back from the URL hash alone.
  async function signIn() {
    await waitFor(() => evaluate(`document.querySelector('#email') !== null`), 15000, 'sign-in form')
    await tabTo(info => info.id === 'email', 'email input')
    await cdp.send('Input.insertText', { text: 'ana@example.com' })
    await tabTo(info => info.id === 'password', 'password input')
    await cdp.send('Input.insertText', { text: PASSWORD })
    await tabTo(info => info.tag === 'BUTTON' && info.text === 'Se connecter', 'sign-in button')
    await pressKey('Enter')
    await waitFor(() => evaluate(`document.querySelector('.views') !== null`), 15000, 'view navigation after sign-in')
  }

  await cdp.send('Page.navigate', { url: `${baseUrl}/` })
  await signIn()
  await waitFor(() => evaluate(`document.querySelector('.asset-open') !== null`), 15000, 'asset list after sign-in')

  const mapButton = await evaluate(`[...document.querySelectorAll('.views button')].some(el => el.textContent.trim() === 'Carte')`)
  if (!mapButton) throw new Error('map tab button is not present in the view navigation')

  await tabTo(info => info.tag === 'BUTTON' && info.text === 'Carte', 'map tab')
  await pressKey('Enter')
  await waitFor(() => evaluate(`document.querySelector('.map-canvas') !== null`), 15000, 'map container')
  await waitFor(() => evaluate(`document.querySelector('.map-canvas')?.dataset.mapState === 'ready'`), 30000, 'map ready')

  // The acceptance item is about Arabic labels, so the scenario switches the
  // interface to Arabic first: the places layer must then ask for name:ar.
  await evaluate(`document.querySelector('.lang button[lang="ar"]').click()`)
  await waitFor(() => evaluate(`(() => {
    const map = document.querySelector('.map-canvas')?.__nexaraMap
    return map ? map.getLayoutProperty('algeria-places-ar', 'text-field') === '{name:ar}' : false
  })()`), 10000, 'Arabic label field on the places layer')

  const state1 = await evaluate(`(() => {
    const wrap = document.querySelector('.map-canvas')
    const map = wrap && wrap.__nexaraMap
    const attribution = document.querySelector('.maplibregl-ctrl-attrib')?.textContent ?? ''
    const layers = map ? map.getStyle().layers.map(layer => layer.id) : []
    const textField = map ? map.getLayoutProperty('algeria-places-ar', 'text-field') : null
    const fonts = map ? map.getLayoutProperty('algeria-places-ar', 'text-font') : null
    return {
      layers,
      textField,
      fonts,
      attribution,
      hash: location.hash,
      center: map ? [map.getCenter().lng, map.getCenter().lat] : null,
      zoom: map ? map.getZoom() : null,
      listVisible: document.querySelectorAll('.asset-open').length > 0,
      canvas: document.querySelector('.map-canvas canvas') !== null,
    }
  })()`)
  if (!state1.canvas) throw new Error('map canvas is not rendered')
  if (!state1.attribution.includes('OpenStreetMap')) {
    throw new Error(`OpenStreetMap attribution is not visible: ${JSON.stringify(state1.attribution)}`)
  }
  if (!state1.listVisible) throw new Error('asset list is not visible alongside the map')
  if (!String(state1.textField ?? '').includes('name:ar')) {
    throw new Error(`places layer does not prefer Arabic names: ${JSON.stringify(state1.textField)}`)
  }
  const mapData = await evaluate(`(() => {
    const wrap = document.querySelector('.map-canvas')
    const map = wrap.__nexaraMap
    const rendered = map ? map.queryRenderedFeatures({ layers: ['algeria-places-ar'] }) : []
    return rendered.slice(0, 40).map(feature => feature.properties && feature.properties['name:ar']).filter(Boolean)
  })()`)
  if (mapData.length === 0) throw new Error('no rendered place feature carries a name:ar label')

  const beforeHash = await evaluate('location.hash')
  await tabTo(info => info.cls.includes('map-canvas-wrap'), 'map keyboard focus')
  await pressKey('ArrowRight')
  await waitFor(async () => (await evaluate('location.hash')) !== beforeHash, 10000, 'camera hash change after ArrowRight')
  const afterMove = await evaluate(`(() => {
    const map = document.querySelector('.map-canvas').__nexaraMap
    return { hash: location.hash, center: [map.getCenter().lng, map.getCenter().lat], zoom: map.getZoom() }
  })()`)

  await tabTo(info => info.tag === 'BUTTON' && info.cls.split(/\s+/).includes('asset-open'), 'asset row on the map view')
  await pressKey('Enter')
  await waitFor(() => evaluate(`document.querySelector('.card') !== null`), 15000, 'asset card opened from the map view')
  const selection = await evaluate(`(() => ({ hash: location.hash, card: document.querySelector('.card h2')?.textContent ?? '' }))()`)

  const requestsBeforeReload = mapRequests.length
  await cdp.send('Page.reload', { ignoreCache: false })
  await signIn()
  await waitFor(() => evaluate(`document.querySelector('.map-canvas')?.dataset.mapState === 'ready'`), 30000, 'map ready after reload')
  await waitFor(() => evaluate(`document.querySelector('.card') !== null`), 15000, 'card restored after reload')
  await sleep(1200)
  const restored = await evaluate(`(() => {
    const map = document.querySelector('.map-canvas').__nexaraMap
    return {
      hash: location.hash,
      center: [map.getCenter().lng, map.getCenter().lat],
      zoom: map.getZoom(),
      card: document.querySelector('.card h2')?.textContent ?? '',
    }
  })()`)
  if (!restored.hash.startsWith('#/map&map=') || !restored.hash.includes('&asset=')) {
    throw new Error(`reload did not keep the map state in the URL hash: ${restored.hash}`)
  }
  if (restored.card !== selection.card) {
    throw new Error(`reload lost the selection: ${JSON.stringify(selection.card)} -> ${JSON.stringify(restored.card)}`)
  }
  // The hash stores 4 decimals of degrees (about 11 m) and 2 of zoom, so the
  // restored camera is compared at that resolution, not bit for bit.
  const drift = Math.abs(restored.center[0] - afterMove.center[0]) + Math.abs(restored.center[1] - afterMove.center[1])
  if (drift > 2e-4 || Math.abs(restored.zoom - afterMove.zoom) > 0.01) {
    throw new Error(`reload moved the map: ${JSON.stringify(afterMove)} -> ${JSON.stringify(restored)}`)
  }
  if (mapRequests.length <= requestsBeforeReload) {
    throw new Error('reload made no PMTiles range request: the map did not reload')
  }

  const foreign = [...hosts].filter(host => host !== new URL(baseUrl).host)
  if (foreign.length > 0) throw new Error(`requests left the page origin: ${foreign.join(', ')}`)
  const cspErrors = consoleErrors.filter(message => /Content Security Policy|Refused to/i.test(message))
  if (cspErrors.length > 0) throw new Error(`CSP violations: ${cspErrors.join(' | ')}`)

  const shotsDir = process.env.E2E_SHOTS
  if (shotsDir) {
    mkdirSync(shotsDir, { recursive: true })
    // Evidence for the Arabic acceptance item: Arabic interface, a city-level
    // view where place labels are dense, and a taller viewport so the whole
    // panel (attribution included) is inside the picture.
    await cdp.send('Emulation.setDeviceMetricsOverride', { width: 900, height: 1000, deviceScaleFactor: 1, mobile: false })
    await evaluate(`document.querySelector('.lang button[lang="ar"]').click()`)
    await evaluate(`(() => {
      const map = document.querySelector('.map-canvas').__nexaraMap
      map.jumpTo({ center: [3.05, 36.75], zoom: 7.4 })
      return true
    })()`)
    await waitFor(() => evaluate(`(() => {
      const map = document.querySelector('.map-canvas').__nexaraMap
      return map && map.loaded() && map.getLayoutProperty('algeria-places-ar', 'text-field') === '{name:ar}'
        && map.queryRenderedFeatures({ layers: ['algeria-places-ar'] }).length > 0
    })()`), 20000, 'Arabic labels rendered for the screenshot')
    await sleep(800)
    const box = await evaluate(`(() => {
      const r = document.querySelector('.map-panel').getBoundingClientRect()
      return { x: r.x, y: r.y, width: r.width, height: r.height }
    })()`)
    const shot = await cdp.send('Page.captureScreenshot', {
      format: 'png',
      clip: { x: box.x, y: box.y, width: box.width, height: box.height, scale: 1 },
    })
    const shotPath = join(shotsDir, 'chrome_map_ar.png')
    writeFileSync(shotPath, Buffer.from(shot.data, 'base64'))
    console.log(`screenshot: ${shotPath}`)
    await cdp.send('Emulation.clearDeviceMetricsOverride')
  }

  // A failing map data file must show the localized error and keep the list.
  await cdp.send('Network.setBlockedURLs', { urls: ['*/map/algeria.pmtiles*'] })
  // A different query string forces a real document load (a hash-only change
  // would keep the already signed-in document and skip the map mount).
  await cdp.send('Page.navigate', { url: `${baseUrl}/?blocked=1#/map` })
  await signIn()
  await waitFor(() => evaluate(`document.querySelector('.map-canvas') !== null`), 15000, 'map container with blocked data')
  await waitFor(() => evaluate(`document.querySelector('.map-canvas')?.dataset.mapState === 'failed'`), 20000, 'map failure state')
  await waitFor(() => evaluate(`document.querySelector('.map-error') !== null && document.querySelectorAll('.asset-open').length > 0`), 15000, 'map error with usable asset list')
  const failure = await evaluate(`(() => ({
    error: document.querySelector('.map-error')?.textContent ?? '',
    role: document.querySelector('.map-error')?.getAttribute('role') ?? '',
    list: document.querySelectorAll('.asset-open').length,
  }))()`)
  if (!failure.error.trim() || failure.role !== 'alert' || failure.list < 1) {
    throw new Error(`map failure did not degrade cleanly: ${JSON.stringify(failure)}`)
  }

  console.log(`e2e map ok: same-origin requests only; ${mapData.length} Arabic place labels (${mapData[0]}); attribution; reload kept camera and selection; failed map keeps the list (${failure.error.trim()})`)
} catch (error) {
  if (cdp) {
    try {
      const state = await cdp.send('Runtime.evaluate', {
        expression: `({ url: location.href, text: document.body ? document.body.innerText.slice(0, 600) : '' })`,
        returnByValue: true,
      })
      console.error(`page state: ${JSON.stringify(state.result?.value)}`)
    } catch {
      // The browser may already be gone.
    }
  }
  throw error
} finally {
  cdp?.close()
  await stopChild(chromeProcess, 'chrome')
  await stopChild(apiProcess, 'api')
  if (scratchName && adminDsn) {
    try {
      psql(adminDsn, `drop database if exists ${scratchName} with (force)`)
    } catch (error) {
      console.error(`warning: could not drop scratch database ${scratchName}: ${error.message}`)
    }
  }
  if (tempDir) {
    try {
      rmSync(tempDir, { recursive: true, force: true })
    } catch (error) {
      console.error(`warning: could not remove ${tempDir}: ${error.message}`)
    }
  }
}
