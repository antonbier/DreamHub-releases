// i18n setup — CONCEPT.md, "Internationalization". v1 bundles German,
// Italian and English; missing strings fall back to English, never to an
// empty label. Runtime-added locales (dropped into
// /data/dreamhub/locales/) are a later Foundation item — see ROADMAP.md.
import { watch } from 'vue'
import { createI18n } from 'vue-i18n'
import en from '../locales/en.json'
import de from '../locales/de.json'
import it from '../locales/it.json'

export const SUPPORTED_LOCALES = ['de', 'it', 'en'] as const
export type Locale = (typeof SUPPORTED_LOCALES)[number]

// Language *names*, not flags (CONCEPT.md: flags represent countries, not
// languages) — always shown in the language itself, regardless of the
// current UI locale, so this is deliberately not translated.
export const LOCALE_NAMES: Record<Locale, string> = {
  de: 'Deutsch',
  it: 'Italiano',
  en: 'English',
}

export function isSupportedLocale(value: string): value is Locale {
  return (SUPPORTED_LOCALES as readonly string[]).includes(value)
}

// The device remembers the last language it showed, so screens before any
// profile's settings are known — login, the profile picker — already speak
// it; else the browser's language when supported.
const DEVICE_LANGUAGE_KEY = 'dreamhub.language'

function deviceLanguage(): Locale {
  try {
    const stored = localStorage.getItem(DEVICE_LANGUAGE_KEY)
    if (stored && isSupportedLocale(stored)) return stored
  } catch {
    // Private browsing or a blocked store: fall through.
  }
  const browser = (navigator.language || 'en').slice(0, 2)
  return isSupportedLocale(browser) ? browser : 'en'
}

/** Whether this device has ever shown a language of its own (not just the browser's guess). */
export function hasRememberedDeviceLanguage(): boolean {
  try {
    const stored = localStorage.getItem(DEVICE_LANGUAGE_KEY)
    return !!stored && isSupportedLocale(stored)
  } catch {
    return false
  }
}

export function rememberDeviceLanguage(locale: Locale) {
  try {
    localStorage.setItem(DEVICE_LANGUAGE_KEY, locale)
  } catch {
    // See deviceLanguage.
  }
}

export const i18n = createI18n({
  legacy: false,
  locale: deviceLanguage(),
  fallbackLocale: 'en',
  messages: { en, de, it },
})

// The document's own language follows the interface language from the first render on (screen readers choose
// their voice and hyphenation by it), also before any profile's settings are known: the login and the profile
// picker use the device language, not the `en` the HTML file ships with.
watch(
  i18n.global.locale,
  (locale) => {
    if (typeof document !== 'undefined') document.documentElement.lang = locale
  },
  { immediate: true },
)
