import { Fragment, createElement } from 'react'
import type { ReactElement } from 'react'
import { formatTemperature, localTime, sensorFreshness, type FreshnessState, type SensorLike, type TimeZone } from './freshness.ts'
import { rawTemplate, type Messages } from './i18n.ts'
import type { Lang } from './language.ts'

export const LTR_VARS = new Set(['time', 'value', 'range', 'from', 'to', 'n', 'shown', 'total'])

export const STATE_ICON: Record<FreshnessState, string> = {
  up_to_date: '●',
  delayed: '◐',
  no_data: '○',
  never: '–',
}

export interface RichTextProps {
  messages: Messages
  msgKey: string
  lang: Lang
  vars?: Record<string, string | number>
}

export function RichText({ messages, msgKey, lang, vars = {} }: RichTextProps): ReactElement {
  const raw = rawTemplate(messages, msgKey, lang, Number(vars.n ?? 0))
  const parts: (string | ReactElement)[] = []
  const re = /\{(\w+)\}/g
  let last = 0
  let index = 0
  let match: RegExpExecArray | null
  while ((match = re.exec(raw)) !== null) {
    if (match.index > last) parts.push(raw.slice(last, match.index))
    const name = match[1]
    const value = vars[name]
    parts.push(createElement('bdi', {
      key: `v${index++}`,
      dir: LTR_VARS.has(name) ? 'ltr' : undefined,
    }, value == null ? '' : String(value)))
    last = re.lastIndex
  }
  if (last < raw.length) parts.push(raw.slice(last))
  return createElement(Fragment, null, ...parts)
}

export interface SensorData extends SensorLike {
  sensor_id: string
  label: string
  channel: string
  value: number | null
  unit: string
  observed_at: string | null
}

export interface AssetData {
  asset_id: string
  name: string
  plate: string
  sensors: SensorData[]
}

export interface SensorRowProps {
  sensor: SensorData
  nowMs: number
  timeZone: TimeZone
  lang: Lang
  messages: Messages
}

export function SensorRow({ sensor, nowMs, timeZone, lang, messages }: SensorRowProps): ReactElement {
  const state = sensorFreshness(sensor, nowMs)
  const expired = state === 'no_data' || state === 'never' || sensor.value == null
  const valueText = expired ? '—' : formatTemperature(sensor.value as number, sensor.unit, lang)
  const vars: Record<string, string> = {}
  if ((state === 'delayed' || state === 'no_data') && sensor.observed_at) {
    vars.time = localTime(sensor.observed_at, timeZone, lang)
  }
  const children: ReactElement[] = []
  if (sensor.label) children.push(createElement('bdi', { key: 'label', className: 'sensor-label' }, sensor.label))
  children.push(createElement('bdi', { key: 'value', dir: 'ltr', className: `value${expired ? ' expired' : ''}` }, valueText))
  children.push(createElement('div', { key: 'status', className: `status fresh_${state}` },
    createElement('span', { 'aria-hidden': 'true' }, `${STATE_ICON[state]} `),
    createElement(RichText, { messages, msgKey: `fresh.${state}`, lang, vars }),
  ))
  if ((state === 'no_data' || state === 'never') && sensor.observed_at && sensor.value != null) {
    const lastVars = {
      value: formatTemperature(sensor.value, sensor.unit, lang),
      time: localTime(sensor.observed_at, timeZone, lang),
    }
    children.push(createElement('div', { key: 'last', className: 'last-valid' },
      createElement(RichText, { messages, msgKey: 'ui.last_valid', lang, vars: lastVars }),
    ))
  }
  return createElement('div', { className: 'sensor' }, ...children)
}

export interface AssetRowProps {
  asset: AssetData
  nowMs: number
  timeZone: TimeZone
  lang: Lang
  messages: Messages
  onOpenAsset?: (assetId: string) => void
}

export function AssetRow({ asset, nowMs, timeZone, lang, messages, onOpenAsset }: AssetRowProps): ReactElement {
  const name = createElement('bdi', { key: 'name', className: 'name' }, asset.name)
  const plate = createElement('bdi', { key: 'plate', dir: 'ltr', className: 'plate' }, asset.plate)
  return createElement('li', { className: 'asset', 'data-asset-id': asset.asset_id },
    createElement('div', { className: 'asset-head' },
      onOpenAsset
        ? createElement('button', {
            type: 'button',
            className: 'asset-open',
            onClick: () => onOpenAsset(asset.asset_id),
          }, name, plate)
        : [name, plate],
    ),
    createElement('div', { className: 'sensors' },
      ...asset.sensors.map(sensor => createElement(SensorRow, {
        key: sensor.sensor_id,
        sensor,
        nowMs,
        timeZone,
        lang,
        messages,
      })),
    ),
  )
}

export interface AssetListProps {
  assets: AssetData[]
  nowMs: number
  timeZone: TimeZone
  lang: Lang
  messages: Messages
  onOpenAsset?: (assetId: string) => void
}

export function AssetList({ assets, nowMs, timeZone, lang, messages, onOpenAsset }: AssetListProps): ReactElement {
  if (assets.length === 0) {
    return createElement('p', { className: 'empty' }, createElement(RichText, { messages, msgKey: 'ui.no_assets', lang }))
  }
  return createElement('ul', { className: 'list' },
    ...assets.map(asset => createElement(AssetRow, {
      key: asset.asset_id,
      asset,
      nowMs,
      timeZone,
      lang,
      messages,
      onOpenAsset,
    })),
  )
}
