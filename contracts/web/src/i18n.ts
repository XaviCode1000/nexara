import type { Lang } from './language.ts'

export type MessageEntry = Partial<Record<Lang, string | Record<string, string>>>
export type Messages = Record<string, MessageEntry>

export function rawTemplate(messages: Messages, key: string, lang: Lang, count = 0): string {
  const entry = messages[key]
  if (!entry) throw new Error(`missing message key: ${key}`)
  let value = entry[lang]
  if (typeof value !== 'string') {
    if (!value) throw new Error(`missing message language: ${key}.${lang}`)
    const plural = new Intl.PluralRules(lang === 'ar' ? 'ar-DZ' : lang === 'fr' ? 'fr-DZ' : 'en-GB').select(count)
    value = value[plural] || value.other
  }
  if (typeof value !== 'string') throw new Error(`missing message text: ${key}.${lang}`)
  return value
}

export function template(messages: Messages, key: string, lang: Lang, vars: Record<string, string | number> = {}): string {
  return rawTemplate(messages, key, lang, Number(vars.n ?? 0))
    .replace(/\{(\w+)\}/g, (_, name: string) => String(vars[name] ?? ''))
}

export function text(messages: Messages, key: string, lang: Lang, vars: Record<string, string | number> = {}): string {
  return template(messages, key, lang, vars)
}
