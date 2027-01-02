// End-to-end check for H1-18: real gps api, real PostgreSQL and headless Chrome via CDP.
// Skips cleanly when PG_DSN is unset or Chrome is missing; adds no package dependency.
import { spawn, spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

// `pnpm run e2e -- map` runs the H1-19 map scenario (e2e_map.mjs) instead of
// the H1-18 card scenario below.
if (process.argv.includes('map')) {
  await import('./e2e_map.mjs')
  process.exit(0)
}

const webDir = fileURLToPath(new URL('.', import.meta.url))
const contractsDir = resolve(webDir, '..')
const CHROME = '/usr/bin/google-chrome'
const PASSWORD = 'correct horse battery staple'
const GPS_ORIGIN = 'http://app.example'

function skip(reason) {
  console.log(`SKIP e2e: ${reason}`)
  process.exit(0)
}

if (!process.env.PG_DSN) skip('PG_DSN is not set')
if (!existsSync(CHROME)) skip(`${CHROME} is not installed`)

const sleep = ms => new Promise(resolve => setTimeout(resolve, ms))

function run(command, args, options = {}) {
  const result = spawnSync(command, args, {
    cwd: options.cwd ?? contractsDir,
    env: options.env ?? process.env,
    input: options.input,
    encoding: 'utf8',
    stdio: options.inherit ? 'inherit' : ['pipe', 'pipe', 'pipe'],
  })
  if (result.error) throw result.error
  if (result.status !== 0) {
    throw new Error(`${command} ${args.join(' ')} exited ${result.status}\n${result.stdout ?? ''}${result.stderr ?? ''}`)
  }
  return result.stdout ?? ''
}

function replaceDbname(dsn, dbname) {
  const fields = dsn.trim().split(/\s+/)
  let found = false
  const out = fields.map(field => {
    if (field.startsWith('dbname=')) {
      found = true
      return `dbname=${dbname}`
    }
    return field
  })
  if (!found) out.push(`dbname=${dbname}`)
  return out.join(' ')
}

function asRole(dsn, role) {
  return dsn.replace(/\buser=[^\s]+/, `user=${role}`)
}

const psqlBin = process.env.PG_BIN ? join(process.env.PG_BIN, 'psql') : 'psql'
function psql(dsn, sql) {
  return run(psqlBin, ['-v', 'ON_ERROR_STOP=1', '-d', dsn, '-q', '-t', '-A', '-c', sql])
}

async function waitFor(check, timeoutMs, label) {
  const deadline = Date.now() + timeoutMs
  let lastError
  while (Date.now() < deadline) {
    try {
      const value = await check()
      if (value) return value
    } catch (error) {
      lastError = error
    }
    await sleep(100)
  }
  throw new Error(`timed out waiting for ${label}${lastError ? `: ${lastError.message}` : ''}`)
}

async function stopChild(child, name) {
  if (!child || child.exitCode !== null) return
  child.kill('SIGTERM')
  const exited = await Promise.race([
    new Promise(resolve => child.once('exit', () => resolve(true))),
    sleep(5000).then(() => false),
  ])
  if (!exited) {
    child.kill('SIGKILL')
    await new Promise(resolve => child.once('exit', () => resolve(true)))
  }
  if (name) void name
}

class CDP {
  constructor(url) {
    this.nextId = 1
    this.pending = new Map()
    this.handlers = new Map()
    this.ws = new WebSocket(url)
    this.ready = new Promise((resolve, reject) => {
      this.ws.addEventListener('open', () => resolve())
      this.ws.addEventListener('error', () => reject(new Error('CDP WebSocket error')))
    })
    this.ws.addEventListener('message', event => {
      const message = JSON.parse(String(event.data))
      if (message.id) {
        const pending = this.pending.get(message.id)
        if (!pending) return
        this.pending.delete(message.id)
        if (message.error) pending.reject(new Error(`${pending.method}: ${message.error.message}`))
        else pending.resolve(message.result)
        return
      }
      if (!message.method) return
      for (const handler of this.handlers.get(message.method) ?? []) {
        Promise.resolve(handler(message.params)).catch(() => {})
      }
    })
  }

  on(method, handler) {
    const list = this.handlers.get(method) ?? []
    list.push(handler)
    this.handlers.set(method, list)
  }

  async send(method, params = {}) {
    await this.ready
    const id = this.nextId++
    return new Promise((resolvePromise, reject) => {
      this.pending.set(id, { resolve: resolvePromise, reject, method })
      this.ws.send(JSON.stringify({ id, method, params }))
    })
  }

  close() {
    try {
      this.ws.close()
    } catch {
      // Already closed.
    }
  }
}

const KEYS = {
  Tab: { key: 'Tab', code: 'Tab', windowsVirtualKeyCode: 9, nativeVirtualKeyCode: 9 },
  Enter: { key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13, nativeVirtualKeyCode: 13, text: '\r' },
  Space: { key: ' ', code: 'Space', windowsVirtualKeyCode: 32, nativeVirtualKeyCode: 32, text: ' ' },
}

let tempDir
let scratchName
let adminDsn
let apiProcess
let chromeProcess
let cdp

try {
  const baseDsn = process.env.PG_DSN
  adminDsn = replaceDbname(baseDsn, 'postgres')
  scratchName = `nexara_e2e_${process.pid}_${Date.now().toString(36)}`
  psql(adminDsn, `create database ${scratchName}`)
  const scratchDsn = replaceDbname(baseDsn, scratchName)
  const appDsn = asRole(scratchDsn, 'app_api')

  run('pnpm', ['run', 'build'], { cwd: webDir, inherit: true })

  tempDir = mkdtempSync(join(tmpdir(), 'nexara-e2e-'))
  const gpsBin = join(tempDir, 'gps')
  run('go', ['build', '-o', gpsBin, './cmd/gps'], { cwd: join(contractsDir, 'go') })

  const migrateEnv = { ...process.env, GPS_DB_MIGRATE: scratchDsn }
  run(gpsBin, ['migrate'], { cwd: contractsDir, env: migrateEnv })

  const seedSql = `
    insert into security.org(kind, name) values ('platform', 'PlatformE2E');
    insert into security.org(kind, name, parent_id)
      select 'customer', 'OwnerOrg', id from security.org where name = 'PlatformE2E';
    insert into asset(org_id, name, kind)
      select id, 'Camion 12', 'trailer' from security.org where name = 'OwnerOrg';
    insert into security.sensor(mac, org_id, label)
      select '7CD9F4000301', id, 'Fond' from security.org where name = 'OwnerOrg';
    insert into rule(org_id, name, channel, min)
      select id, 'Cold', 'temperature', 2 from security.org where name = 'OwnerOrg';
    insert into incident(org_id, rule_id, asset_id, sensor_id, start, origin)
      select o.id, r.id, a.id, s.id, now() - interval '20 minutes', 'live'
      from security.org o
      join rule r on r.org_id = o.id
      join asset a on a.org_id = o.id
      cross join security.sensor s
      where o.name = 'OwnerOrg' and a.name = 'Camion 12' and s.mac = '7CD9F4000301';
    insert into notice(org_id, rule_id, asset_id, sensor_id, incident_id, start, kind)
      select o.id, r.id, a.id, s.id, i.id, now() - interval '20 minutes', 'opened'
      from security.org o
      join rule r on r.org_id = o.id
      join asset a on a.org_id = o.id
      join incident i on i.asset_id = a.id
      cross join security.sensor s
      where o.name = 'OwnerOrg' and a.name = 'Camion 12' and s.mac = '7CD9F4000301';
    insert into reading_state(org_id, asset_id, sensor_id, channel, value, observed_at, received_at, last_attempt_at, last_quality)
      select o.id, a.id, s.id, 'temperature', 11.6,
        now() - interval '10 seconds', now() - interval '8 seconds', now() - interval '10 seconds', 'valid'
      from security.org o
      join asset a on a.org_id = o.id
      cross join security.sensor s
      where o.name = 'OwnerOrg' and a.name = 'Camion 12' and s.mac = '7CD9F4000301';
    insert into reading(org_id, asset_id, sensor_id, channel, observed_at, estimated_time, received_at, value, quality, error, device_id)
      select o.id, a.id, s.id, 'temperature', v.ts, false, v.ts + interval '2 seconds', v.val, 'valid', null, 21
      from security.org o
      join asset a on a.org_id = o.id
      cross join security.sensor s
      cross join (values
        (now() - interval '2 hours', 4.1::real),
        (now() - interval '2 hours' + interval '10 seconds', 4.2::real),
        (now() - interval '1 hour 50 minutes', 4.3::real),
        (now() - interval '10 seconds', 11.6::real)
      ) as v(ts, val)
      where o.name = 'OwnerOrg' and a.name = 'Camion 12' and s.mac = '7CD9F4000301';
  `
  psql(scratchDsn, seedSql)

  run(gpsBin, ['user', 'create', '--email', 'ana@example.com', '--org', 'OwnerOrg', '--role', 'operator'], {
    cwd: contractsDir,
    env: migrateEnv,
    input: `${PASSWORD}\n`,
  })

  let apiOut = ''
  let apiErr = ''
  apiProcess = spawn(gpsBin, ['api'], {
    cwd: contractsDir,
    env: { ...process.env, GPS_DB_API: appDsn, GPS_HTTP_ADDR: '127.0.0.1:0', GPS_ORIGIN },
    stdio: ['ignore', 'pipe', 'pipe'],
  })
  apiProcess.stdout.on('data', chunk => { apiOut += String(chunk) })
  apiProcess.stderr.on('data', chunk => { apiErr += String(chunk) })
  const listening = await waitFor(() => {
    if (apiProcess.exitCode !== null) throw new Error(`gps api exited ${apiProcess.exitCode}: ${apiErr}`)
    return /api listening on (\S+)/.exec(apiOut)?.[1]
  }, 15000, 'gps api listening')
  const baseUrl = `http://${listening}`
  const apiPathPrefix = `${baseUrl}/api/v1/`

  const profileDir = join(tempDir, 'chrome-profile')
  let chromeErr = ''
  chromeProcess = spawn(CHROME, [
    '--headless=new',
    '--no-sandbox',
    '--disable-gpu',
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

  cdp = new CDP(target.webSocketDebuggerUrl)
  await cdp.send('Page.enable')
  await cdp.send('Runtime.enable')
  await cdp.send('Fetch.enable', { patterns: [{ urlPattern: '*', requestStage: 'Request' }] })
  cdp.on('Fetch.requestPaused', async ({ requestId, request }) => {
    try {
      if (request.method === 'POST' && request.url.startsWith(apiPathPrefix)) {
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
    const key = KEYS[name]
    await cdp.send('Input.dispatchKeyEvent', { type: 'keyDown', ...key })
    await cdp.send('Input.dispatchKeyEvent', {
      type: 'keyUp',
      key: key.key,
      code: key.code,
      windowsVirtualKeyCode: key.windowsVirtualKeyCode,
      nativeVirtualKeyCode: key.nativeVirtualKeyCode,
    })
    await sleep(100)
  }

  async function activeInfo() {
    return evaluate(`(() => {
      const el = document.activeElement
      if (!el) return null
      return { tag: el.tagName, id: el.id, cls: String(el.className || ''), text: (el.textContent || '').trim() }
    })()`)
  }

  async function tabTo(match, label, maxTabs = 120) {
    for (let i = 0; i < maxTabs; i++) {
      const info = await activeInfo()
      if (info && match(info)) return info
      await pressKey('Tab')
    }
    throw new Error(`could not reach ${label} with Tab`)
  }

  await cdp.send('Page.navigate', { url: `${baseUrl}/` })
  await waitFor(() => evaluate(`document.querySelector('#email') !== null`), 15000, 'sign-in form')

  await tabTo(info => info.id === 'email', 'email input')
  await cdp.send('Input.insertText', { text: 'ana@example.com' })
  await tabTo(info => info.id === 'password', 'password input')
  await cdp.send('Input.insertText', { text: PASSWORD })
  await tabTo(info => info.tag === 'BUTTON' && info.text === 'Se connecter', 'sign-in button')
  await pressKey('Enter')
  await waitFor(() => evaluate(`document.querySelector('.views') !== null && document.querySelector('.asset-open') !== null`), 15000, 'asset list after sign-in')

  await cdp.send('Page.reload', { ignoreCache: true })
  await waitFor(() => evaluate(`document.querySelector('.views') !== null && document.querySelector('.asset-open') !== null`), 15000, 'asset list after reload')
  if (await evaluate(`document.querySelector('#email') !== null`)) {
    throw new Error('reload dropped the session and showed the sign-in form again')
  }

  await tabTo(info => info.tag === 'BUTTON' && info.text === 'Alertes', 'alerts tab')
  await pressKey('Enter')
  await waitFor(() => evaluate(`document.querySelector('.alert-row') !== null`), 15000, 'open alert row')

  await tabTo(info => info.tag === 'BUTTON' && info.cls.split(/\s+/).includes('alert-row'), 'alert row')
  await pressKey('Enter')
  await waitFor(() => evaluate(`document.querySelector('.card') !== null && document.querySelector('.alert-highlighted') !== null && document.querySelectorAll('.card .gap').length > 0`), 15000, 'asset card with history gaps')

  const gapCheck = await evaluate(`(() => {
    const gaps = [...document.querySelectorAll('.card .gap')]
    return {
      count: gaps.length,
      labelled: gaps.every(el => el.classList.contains('gap') && ((el.getAttribute('aria-label') || '').length > 0 || (el.textContent || '').trim().length > 0)),
      hasSvg: document.querySelector('.card svg') !== null,
    }
  })()`)
  if (gapCheck.count < 1 || !gapCheck.labelled || gapCheck.hasSvg) {
    throw new Error(`gaps are not rendered as explicit gap segments: ${JSON.stringify(gapCheck)}`)
  }

  const beforeAck = await evaluate(`document.querySelector('.alert-highlighted .ack') !== null`)
  if (!beforeAck) throw new Error('highlighted alert has no "I\'m on it" button before acknowledgement')

  await tabTo(info => info.tag === 'BUTTON' && info.cls.split(/\s+/).includes('ack'), '"I\'m on it" button')
  await pressKey('Space')
  await waitFor(() => evaluate(`document.querySelector('.alert-highlighted .acked') !== null && document.querySelector('.alert-highlighted .ack') === null`), 15000, 'acknowledged state without reload')

  const ackedRows = psql(scratchDsn, `select count(*) from notice where acked_at is not null and acked_by is not null`).trim()
  if (ackedRows !== '1') throw new Error(`database acknowledges = ${ackedRows}, want 1`)

  console.log(`e2e ok: keyboard-only alert -> card -> "I'm on it" acknowledged; ${gapCheck.count} gaps rendered with class gap`)
} catch (error) {
  if (cdp) {
    try {
      const state = await cdp.send('Runtime.evaluate', {
        expression: `({ url: location.href, text: document.body ? document.body.innerText.slice(0, 600) : '', active: document.activeElement ? document.activeElement.outerHTML.slice(0, 200) : null })`,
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
