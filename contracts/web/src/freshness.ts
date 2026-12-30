import { LOCALES, type Lang } from './language.ts'

export type FreshnessState = 'up_to_date' | 'delayed' | 'no_data' | 'never'

export interface FreshnessWindow {
  fresh_until: string | null
  lost_at: string | null
}

export interface SensorLike {
  value?: number | null
  unit?: string
  observed_at?: string | null
  freshness?: FreshnessWindow | null
}

export interface ServerAnchor {
  serverMs: number
  monotonicMs: number
}

export interface TimeZone {
  name: string
  offsets: { from: string; minutes: number }[]
}

export function createServerAnchor(serverNowIso: string, monotonicMs: number): ServerAnchor {
  const serverMs = Date.parse(serverNowIso)
  if (Number.isNaN(serverMs)) throw new Error(`invalid server_now: ${serverNowIso}`)
  return { serverMs, monotonicMs }
}

export function serverClockNow(anchor: ServerAnchor, monotonicMs: number): number {
  return anchor.serverMs + (monotonicMs - anchor.monotonicMs)
}

export function sensorFreshness(sensor: SensorLike, serverNowMs: number): FreshnessState {
  const observed = sensor.observed_at
  const freshUntil = sensor.freshness?.fresh_until
  const lostAt = sensor.freshness?.lost_at
  if (!observed || !freshUntil || !lostAt) return 'never'
  const fresh = Date.parse(freshUntil)
  const lost = Date.parse(lostAt)
  if (Number.isNaN(fresh) || Number.isNaN(lost)) return 'never'
  if (serverNowMs < fresh) return 'up_to_date'
  if (serverNowMs < lost) return 'delayed'
  return 'no_data'
}

const BIDI_CONTROLS = /[\u200e\u200f\u202a-\u202e\u2066-\u2069]/g

function cleanIntl(value: string): string {
  return value.replace(BIDI_CONTROLS, '')
}

export function localTime(iso: string | null | undefined, timeZone: TimeZone, lang: Lang): string {
  if (!iso) return '—'
  const ms = Date.parse(iso)
  if (Number.isNaN(ms)) return '—'
  const offset = timeZone.offsets
    .filter(entry => {
      const from = Date.parse(entry.from)
      return !Number.isNaN(from) && from <= ms
    })
    .reduce<TimeZone['offsets'][number] | undefined>((best, entry) => (
      best === undefined || Date.parse(entry.from) > Date.parse(best.from) ? entry : best
    ), undefined)
  const shifted = ms + (offset?.minutes ?? 0) * 60_000
  return cleanIntl(new Intl.DateTimeFormat(LOCALES[lang], {
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
    numberingSystem: 'latn',
    timeZone: 'UTC',
  }).format(shifted))
}

export function formatTemperature(value: number, unit: string, lang: Lang): string {
  const number = cleanIntl(new Intl.NumberFormat(LOCALES[lang], {
    minimumFractionDigits: 1,
    maximumFractionDigits: 1,
    numberingSystem: 'latn',
  }).format(value))
  if (!unit) return number
  const symbol = unit === 'Cel' ? '°C' : unit
  return `${number} ${symbol}`
}
