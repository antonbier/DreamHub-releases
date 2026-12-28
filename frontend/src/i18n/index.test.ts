import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

// The document's language is the interface language from the first render (screen readers pick their voice by it),
// including the signed-out screens, before any profile's setting is known.
async function freshI18n(browserLanguage: string, remembered?: string) {
  localStorage.clear()
  if (remembered) localStorage.setItem('dreamhub.language', remembered)
  vi.stubGlobal('navigator', { ...navigator, language: browserLanguage })
  document.documentElement.lang = 'en' // what index.html ships with
  vi.resetModules()
  return import('./index')
}

describe('document language', () => {
  beforeEach(() => vi.resetModules())
  afterEach(() => vi.unstubAllGlobals())

  it.each([
    ['de-DE', 'de'],
    ['it-IT', 'it'],
    ['en-GB', 'en'],
    ['fr-FR', 'en'], // not bundled: English, and the document says so
  ])('browser language %s with no saved preference gives lang=%s before any render', async (browser, lang) => {
    const { i18n } = await freshI18n(browser)
    expect(i18n.global.locale.value).toBe(lang)
    expect(document.documentElement.lang).toBe(lang)
  })

  it('the device’s remembered language wins over the browser’s', async () => {
    await freshI18n('en-GB', 'it')
    expect(document.documentElement.lang).toBe('it')
  })

  it('follows the interface language when it changes (a profile’s language after sign-in)', async () => {
    const { i18n } = await freshI18n('de-DE')
    expect(document.documentElement.lang).toBe('de')
    i18n.global.locale.value = 'it'
    await Promise.resolve() // the watcher runs on the next tick
    expect(document.documentElement.lang).toBe('it')
    i18n.global.locale.value = 'en'
    await Promise.resolve()
    expect(document.documentElement.lang).toBe('en')
  })
})
