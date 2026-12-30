import { createElement } from 'react'
import type { ReactElement } from 'react'
import { formatTemperature, localTime, type TimeZone } from './freshness.ts'
import { text, type Messages } from './i18n.ts'
import type { Lang } from './language.ts'
import { RichText, SensorRow, type AssetData, type SensorData } from './view.ts'

export interface ReadingPoint {
  observed_at: string
  received_at: string
  value: number | null
  quality: string | null
  estimated_time: boolean
}

export interface ReadingGap {
  from: string
  to: string
}

export interface SensorReadings {
  sensor_id: string
  channel: string
  unit: string
  points: ReadingPoint[]
  gaps: ReadingGap[]
}

export interface ReadingsResponse {
  server_now: string
  asset_id: string
  from: string
  to: string
  time_zone: TimeZone
  sensors: SensorReadings[]
}

export interface AlertData {
  id: number
  asset_id: string
  rule_id?: number
  sensor_id?: string | null
  start: string
  kind: string
  incident_id?: number | null
  open: boolean
  extreme?: number | null
  acked_by?: number | null
  acked_at: string | null
  created_at?: string
}

export interface AlertsResponse {
  server_now: string
  alerts: AlertData[]
}

function rfc3339(ms: number): string {
  return new Date(ms).toISOString().replace(/\.\d{3}Z$/, 'Z')
}

export function readingsQuery(serverNowIso: string): { from: string; to: string } {
  const toMs = Date.parse(serverNowIso)
  if (Number.isNaN(toMs)) throw new Error(`invalid server_now: ${serverNowIso}`)
  return {
    from: rfc3339(toMs - 24 * 60 * 60 * 1000),
    to: rfc3339(toMs),
  }
}

export function assetHash(assetId: string | null): string {
  return assetId === null ? '' : `#/asset/${encodeURIComponent(assetId)}`
}

export function parseAssetHash(hash: string): string | null {
  const match = /^#\/asset\/([^/?#]+)$/.exec(hash)
  if (!match) return null
  try {
    return decodeURIComponent(match[1])
  } catch {
    return null
  }
}

export type HistoryEntry =
  | { kind: 'reading'; at: string; value: number | null; quality: string | null; estimated: boolean }
  | { kind: 'gap'; from: string; to: string }

export interface SensorHistory {
  sensor_id: string
  channel: string
  unit: string
  entries: HistoryEntry[]
}

export function historyTimeline(sensor: SensorReadings): HistoryEntry[] {
  const ordered: { atMs: number; entry: HistoryEntry }[] = []
  for (const point of sensor.points) {
    const atMs = Date.parse(point.observed_at)
    ordered.push({
      atMs: Number.isNaN(atMs) ? 0 : atMs,
      entry: {
        kind: 'reading',
        at: point.observed_at,
        value: point.value,
        quality: point.quality,
        estimated: point.estimated_time,
      },
    })
  }
  for (const gap of sensor.gaps) {
    const fromMs = Date.parse(gap.from)
    const toMs = Date.parse(gap.to)
    ordered.push({
      atMs: Number.isNaN(fromMs) || Number.isNaN(toMs) ? 0 : (fromMs + toMs) / 2,
      entry: { kind: 'gap', from: gap.from, to: gap.to },
    })
  }
  ordered.sort((left, right) => left.atMs - right.atMs)
  return ordered.map(item => item.entry)
}

export function buildHistoryModel(response: ReadingsResponse): SensorHistory[] {
  return response.sensors.map(sensor => ({
    sensor_id: sensor.sensor_id,
    channel: sensor.channel,
    unit: sensor.unit,
    entries: historyTimeline(sensor),
  }))
}

export function historyForSensor(model: SensorHistory[], sensor: SensorData): SensorHistory | undefined {
  return model.find(entry => entry.sensor_id === sensor.sensor_id && entry.channel === sensor.channel)
}

export function openAlerts(alerts: AlertData[]): AlertData[] {
  return alerts.filter(alert => alert.open)
}

export function alertKindText(messages: Messages, kind: string, lang: Lang): string {
  const key = `alert.kind_${kind}`
  return messages[key] ? text(messages, key, lang) : kind
}

export interface SensorHistoryProps {
  history: SensorHistory
  timeZone: TimeZone
  lang: Lang
  messages: Messages
}

export function SensorHistory({ history, timeZone, lang, messages }: SensorHistoryProps): ReactElement {
  if (history.entries.length === 0) {
    return createElement('p', { className: 'empty' },
      createElement(RichText, { messages, msgKey: 'ui.history_empty', lang }),
    )
  }
  const items = history.entries.map((entry, index) => {
    if (entry.kind === 'gap') {
      const from = localTime(entry.from, timeZone, lang)
      const to = localTime(entry.to, timeZone, lang)
      return createElement('li', {
        key: `g${index}`,
        className: 'gap',
        'aria-label': text(messages, 'ui.history_gap', lang, { from, to }),
      }, createElement(RichText, { messages, msgKey: 'ui.history_gap', lang, vars: { from, to } }))
    }
    const value = entry.value == null ? '—' : formatTemperature(entry.value, history.unit, lang)
    return createElement('li', {
      key: `p${index}`,
      className: `point${entry.value == null ? ' expired' : ''}`,
    },
    createElement('bdi', { dir: 'ltr', className: 'time' }, localTime(entry.at, timeZone, lang)),
    ' ',
    createElement('bdi', { dir: 'ltr', className: 'value' }, value))
  })
  return createElement('div', { className: 'history' },
    createElement('h3', null, createElement(RichText, { messages, msgKey: 'ui.history', lang })),
    createElement('ol', { className: 'history-list' }, ...items),
  )
}

export interface AssetCardProps {
  asset: AssetData
  alerts: AlertData[]
  readings: ReadingsResponse | null
  selectedAlertId: string | null
  nowMs: number
  timeZone: TimeZone
  lang: Lang
  messages: Messages
  onBack: () => void
  onAcknowledge: (alertId: number) => void
  ackPending: number | null
  ackError: string
}

export function AssetCard(props: AssetCardProps): ReactElement {
  const { asset, alerts, readings, selectedAlertId, nowMs, timeZone, lang, messages } = props
  const model = readings ? buildHistoryModel(readings) : []
  const assetAlerts = openAlerts(alerts).filter(alert => alert.asset_id === asset.asset_id)
  const alertsNode = assetAlerts.length === 0 ? null : createElement('div', { className: 'card-alerts' },
    ...assetAlerts.map(alert => {
      const selected = selectedAlertId !== null && String(alert.id) === selectedAlertId
      const vars = {
        asset: asset.name,
        kind: alertKindText(messages, alert.kind, lang),
        time: localTime(alert.start, timeZone, lang),
      }
      const acked = alert.acked_at
        ? createElement('p', { className: 'acked' }, createElement(RichText, {
            messages,
            msgKey: 'ui.acknowledged',
            lang,
            vars: { time: localTime(alert.acked_at, timeZone, lang) },
          }))
        : createElement('button', {
            type: 'button',
            className: 'ack',
            'data-alert-id': String(alert.id),
            disabled: props.ackPending === alert.id,
            onClick: () => props.onAcknowledge(alert.id),
          }, text(messages, 'ui.acknowledge', lang))
      return createElement('div', {
        key: alert.id,
        className: `card-alert${selected ? ' alert-highlighted' : ''}`,
        'data-alert-id': String(alert.id),
        'aria-current': selected ? 'true' : undefined,
      },
      createElement('div', { className: 'alert-line' }, createElement(RichText, {
        messages,
        msgKey: 'ui.alert_line',
        lang,
        vars,
      })),
      acked)
    }),
  )
  const sensors = asset.sensors.map(sensor => {
    const history = historyForSensor(model, sensor)
    return createElement('li', {
      key: `${sensor.sensor_id}/${sensor.channel}`,
      className: 'sensor-block',
      'data-sensor-id': sensor.sensor_id,
    },
    createElement(SensorRow, { sensor, nowMs, timeZone, lang, messages }),
    history
      ? createElement(SensorHistory, { history, timeZone, lang, messages })
      : readings
        ? createElement('p', { className: 'empty' },
            createElement(RichText, { messages, msgKey: 'ui.history_empty', lang }))
        : null)
  })
  return createElement('section', { className: 'card', 'data-asset-id': asset.asset_id },
    createElement('button', { type: 'button', className: 'back', onClick: props.onBack },
      text(messages, 'ui.back', lang)),
    createElement('h2', { className: 'card-title' },
      createElement('bdi', null, asset.name),
      asset.plate ? createElement('bdi', { dir: 'ltr', className: 'plate' }, asset.plate) : null),
    props.ackError
      ? createElement('p', { className: 'error', role: 'alert' }, createElement('bdi', null, props.ackError))
      : null,
    alertsNode,
    createElement('h2', null, createElement(RichText, { messages, msgKey: 'ui.sensors', lang })),
    createElement('ol', { className: 'card-sensors' }, ...sensors),
  )
}

export interface AlertsListProps {
  alerts: AlertData[]
  assets: AssetData[]
  timeZone: TimeZone
  lang: Lang
  messages: Messages
  onOpenAlert: (alertId: number, assetId: string) => void
}

export function AlertsList(props: AlertsListProps): ReactElement {
  const { alerts, assets, timeZone, lang, messages } = props
  const list = openAlerts(alerts)
  const heading = createElement('h2', null, createElement(RichText, { messages, msgKey: 'ui.open_now', lang }))
  if (list.length === 0) {
    return createElement('section', { className: 'alerts' },
      heading,
      createElement('p', { className: 'empty' }, createElement(RichText, { messages, msgKey: 'ui.no_alerts', lang })),
    )
  }
  return createElement('section', { className: 'alerts' },
    heading,
    createElement('ul', { className: 'alert-list' },
      ...list.map(alert => {
        const assetName = assets.find(asset => asset.asset_id === alert.asset_id)?.name ?? alert.asset_id
        const vars = {
          asset: assetName,
          kind: alertKindText(messages, alert.kind, lang),
          time: localTime(alert.start, timeZone, lang),
        }
        return createElement('li', { key: alert.id },
          createElement('button', {
            type: 'button',
            className: 'alert-row',
            'data-alert-id': String(alert.id),
            onClick: () => props.onOpenAlert(alert.id, alert.asset_id),
          },
          createElement(RichText, { messages, msgKey: 'ui.alert_line', lang, vars }),
          alert.acked_at
            ? createElement('span', { className: 'acked' }, createElement(RichText, {
                messages,
                msgKey: 'ui.acknowledged',
                lang,
                vars: { time: localTime(alert.acked_at, timeZone, lang) },
              }))
            : null))
      }),
    ),
  )
}
