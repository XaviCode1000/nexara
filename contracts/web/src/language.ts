export const LANGS = ['fr', 'ar', 'en'] as const
export type Lang = (typeof LANGS)[number]

export const LOCALES: Record<Lang, string> = {
  fr: 'fr-DZ',
  ar: 'ar-DZ',
  en: 'en-GB',
}

export function dirFor(lang: Lang): 'rtl' | 'ltr' {
  return lang === 'ar' ? 'rtl' : 'ltr'
}

export function htmlAttrs(lang: Lang): { lang: Lang; dir: 'rtl' | 'ltr' } {
  return { lang, dir: dirFor(lang) }
}

export interface DocumentLanguageTarget {
  documentElement: { lang: string; dir: string }
}

export function setDocumentLanguage(doc: DocumentLanguageTarget, lang: Lang): void {
  const attrs = htmlAttrs(lang)
  doc.documentElement.lang = attrs.lang
  doc.documentElement.dir = attrs.dir
}
