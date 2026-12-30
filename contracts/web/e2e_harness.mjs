// Shared harness for the browser scenarios that need PostgreSQL, the real gps
// binary and headless Chrome over CDP (e2e_map.mjs). No package dependency.
import { spawn, spawnSync } from 'node:child_process'
import { existsSync, readFileSync, mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

export const webDir = fileURLToPath(new URL('.', import.meta.url))
export const contractsDir = resolve(webDir, '..')
export const CHROME = '/usr/bin/google-chrome'
export const PASSWORD = 'correct horse battery staple'
export const GPS_ORIGIN = 'http://app.example'

export const sleep = ms => new Promise(resolve => setTimeout(resolve, ms))

export function run(command, args, options = {}) {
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

export function replaceDbname(dsn, dbname) {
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

export function asRole(dsn, role) {
  return dsn.replace(/\buser=[^\s]+/, `user=${role}`)
}

export const psqlBin = process.env.PG_BIN ? join(process.env.PG_BIN, 'psql') : 'psql'
export function psql(dsn, sql) {
  return run(psqlBin, ['-v', 'ON_ERROR_STOP=1', '-d', dsn, '-q', '-t', '-A', '-c', sql])
}

export async function waitFor(check, timeoutMs, label) {
  const deadline = Date.now() + timeoutMs
  let lastError
  while (Date.now() < deadline) {
    try {
      const value = await check()
      if (value) return value
    } catch (error) {
      lastError = error
    }
    await sleep(150)
  }
  throw new Error(`timed out waiting for ${label}${lastError ? `: ${lastError.message}` : ''}`)
}

export async function stopChild(child, name) {
  if (!child || child.exitCode !== null) return
  child.kill('SIGTERM')
  const exited = await Promise.race([
    new Promise(resolve => child.once('exit', () => resolve(true))),
    sleep(5000).then(() => false),
  ])
  if (!exited) {
    child.kill('SIGKILL')
    console.error(`warning: ${name} did not stop on SIGTERM; killed`)
  }
}


export class CDP {
  constructor(url) {
    this.nextId = 1
    this.pending = new Map()
    this.handlers = new Map()
    this.ws = new WebSocket(url)
    this.ready = new Promise((resolveReady, rejectReady) => {
      this.ws.addEventListener('open', () => resolveReady())
      this.ws.addEventListener('error', event => rejectReady(new Error(`CDP socket error: ${event.message ?? 'unknown'}`)))
    })
    this.ws.addEventListener('message', event => {
      const message = JSON.parse(String(event.data))
      if (message.id !== undefined) {
        const pending = this.pending.get(message.id)
        if (!pending) return
        this.pending.delete(message.id)
        if (message.error) pending.reject(new Error(message.error.message ?? JSON.stringify(message.error)))
        else pending.resolve(message.result)
        return
      }
      for (const handler of this.handlers.get(message.method) ?? []) {
        try {
          handler(message.params)
        } catch (error) {
          console.error(`handler ${message.method} failed: ${error.message}`)
        }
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
    return new Promise((resolveSend, rejectSend) => {
      this.pending.set(id, { resolve: resolveSend, reject: rejectSend })
      this.ws.send(JSON.stringify({ id, method, params }))
    })
  }

  close() {
    try {
      this.ws.close()
    } catch {
      // The socket may already be closed.
    }
  }
}

