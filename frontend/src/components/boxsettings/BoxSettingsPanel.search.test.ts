import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import BoxSettingsPanel from './BoxSettingsPanel.vue'

// W54: the settings search drops the old hits at the first key, tells loading,
// an unavailable catalogue, a failed request and an empty answer apart, and
// only the newest request may set the result. Nothing is ever changed here.
type Answer = { available: boolean; reason?: string; hits: unknown[] }
type Asked = { q: string; signal?: AbortSignal; resolve: (a: Answer) => void; reject: (e: Error) => void }
let asked: Asked[] = []
let everydayOn = false
// The everyday list the box answers (W53): the margin setting under a native English label.
const nativeMargin = { path: 'config.recording.margin_before', label: 'Margin before event', kind: 'number', value: 5, level: 0, levelKnown: true }
const planned: unknown[] = []

const hit = (label: string) => ({ sectionKey: 'usage', sectionTitle: 'Customize', item: { path: `config.${label}`, label, kind: 'number', value: 5, level: 0, levelKnown: true } })

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    boxSettings: {
      overview: async () => ({ available: true, writes: true, boxLevel: 1, boxLevelName: 'Advanced', sections: [{ key: 'usage', title: 'Customize', count: 3, hiddenByLevel: 0 }, { key: 'recording', title: 'Recording', count: 2, hiddenByLevel: 0 }] }),
      section: async () => ({ section: { key: 'usage', title: 'Customize', count: 0, hiddenByLevel: 0 }, items: [] }),
      everyday: async () => ({ available: true, groups: !everydayOn ? [] : [{ category: 'recording', items: [{ id: 'recMarginBefore', sectionKey: 'recording', item: nativeMargin }] }] }),
      compare: async () => ({ available: true, same: 0, rows: [] }),
      search: (q: string, signal?: AbortSignal) =>
        new Promise((resolve, reject) => {
          asked.push({ q, signal, resolve, reject })
          signal?.addEventListener('abort', () => reject(new Error('aborted')))
        }),
      plan: async (...a: unknown[]) => (planned.push(a), {}),
    },
    plans: { apply: async () => ({}) },
  },
}))
vi.mock('vue-router', () => ({ useRoute: () => ({ query: {} }), useRouter: () => ({ push: vi.fn() }) }))

async function mountPanel(locale: 'en' | 'de' | 'it' = 'en') {
  const pinia = createPinia()
  setActivePinia(pinia)
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  const w = mount(BoxSettingsPanel, { global: { plugins: [i18n, pinia], stubs: { Icon: true } } })
  await flushPromises()
  return w
}
type W = Awaited<ReturnType<typeof mountPanel>>
const typeIn = (w: W, text: string) => w.get('input[type="search"]').setValue(text)
const settle = () => vi.advanceTimersByTimeAsync(300)
const changeButtons = (w: W) => w.findAll('button').filter((b) => (b.attributes('aria-label') ?? '').startsWith('Change'))

beforeEach(() => {
  vi.useFakeTimers()
  asked = []
  everydayOn = false
  planned.length = 0
})
afterEach(() => vi.useRealTimers())

describe('BoxSettingsPanel search (W54)', () => {
  it('drops the previous hits and their change buttons at the first key, then shows loading', async () => {
    const w = await mountPanel()
    await typeIn(w, 'margin')
    await settle()
    asked[0].resolve({ available: true, hits: [hit('Margin before'), hit('Margin after')] })
    await flushPromises()
    expect(changeButtons(w)).toHaveLength(2)
    await typeIn(w, 'xyzxyz')
    expect(changeButtons(w)).toHaveLength(0) // before the debounce is over
    expect(w.find('[data-testid="boxsettings-search-loading"]').exists()).toBe(true)
    await settle()
    expect(asked[1].q).toBe('xyzxyz')
    expect(changeButtons(w)).toHaveLength(0)
    asked[1].resolve({ available: true, hits: [] })
    await flushPromises()
    expect(w.get('[data-testid="boxsettings-search-empty"]').text()).toContain('xyzxyz')
    expect(planned).toEqual([])
  })

  it('a late answer for the older text neither shows rows nor changes the state', async () => {
    const w = await mountPanel()
    await typeIn(w, 'margin')
    await settle()
    await typeIn(w, 'xyzxyz')
    await settle()
    asked[1].resolve({ available: true, hits: [] })
    await flushPromises()
    asked[0].resolve({ available: true, hits: [hit('Margin before')] })
    await flushPromises()
    expect(changeButtons(w)).toHaveLength(0)
    expect(w.find('[data-testid="boxsettings-search-empty"]').exists()).toBe(true)
  })

  it('a newer request aborts the older one, and a short text aborts it too and leaves nothing behind', async () => {
    const w = await mountPanel()
    await typeIn(w, 'margin')
    await settle()
    await typeIn(w, 'm') // too short to search
    expect(asked[0].signal?.aborted).toBe(true)
    await flushPromises()
    expect(w.find('[data-testid="boxsettings-search-loading"]').exists()).toBe(false)
    await typeIn(w, 'ma')
    await settle()
    asked[0].resolve({ available: true, hits: [hit('Late answer')] }) // already abandoned
    await flushPromises()
    expect(changeButtons(w)).toHaveLength(0)
    expect(w.find('[data-testid="boxsettings-search-loading"]').exists()).toBe(true)
  })

  it('a failed request is a search error with a retry for the current text, not "no setting matches"', async () => {
    const w = await mountPanel()
    await typeIn(w, 'margin')
    await settle()
    asked[0].resolve({ available: true, hits: [hit('Margin before')] })
    await flushPromises()
    await typeIn(w, 'margins')
    await settle()
    asked[1].reject(new Error('503'))
    await flushPromises()
    expect(w.find('[data-testid="boxsettings-search-failed"]').text()).toContain(en.boxsettings.searchFailed)
    expect(w.find('[data-testid="boxsettings-search-empty"]').exists()).toBe(false)
    expect(changeButtons(w)).toHaveLength(0)
    await w.get('[data-testid="boxsettings-search-retry"]').trigger('click')
    expect(asked[2].q).toBe('margins')
    asked[2].resolve({ available: true, hits: [hit('Margin before')] })
    await flushPromises()
    expect(w.find('[data-testid="boxsettings-search-failed"]').exists()).toBe(false)
    expect(changeButtons(w)).toHaveLength(1)
  })

  it('a box without a catalogue says so instead of "no setting matches"', async () => {
    const w = await mountPanel()
    await typeIn(w, 'margin')
    await settle()
    asked[0].resolve({ available: false, reason: 'plugin', hits: [] })
    await flushPromises()
    expect(w.get('[data-testid="boxsettings-search-unavailable"]').text()).toBe(en.boxsettings.needsPlugin)
    expect(w.find('[data-testid="boxsettings-search-empty"]').exists()).toBe(false)
  })

  it('reads in German and Italian with the real locale files', async () => {
    for (const [loc, text] of [['de', de.boxsettings.searchFailed], ['it', it_.boxsettings.searchFailed]] as const) {
      const w = await mountPanel(loc)
      await typeIn(w, 'margin')
      await settle()
      asked[asked.length - 1].reject(new Error('503'))
      await flushPromises()
      expect(w.get('[data-testid="boxsettings-search-failed"]').text()).toContain(text)
      w.unmount()
    }
  })
})

describe('BoxSettingsPanel search finds the everyday wording (W53)', () => {
  beforeEach(() => {
    everydayOn = true
  })
  const rows = (w: W) => w.findAllComponents({ name: 'BoxSettingRow' })
  const searchFor = async (w: W, text: string, native: unknown[] = []) => {
    await typeIn(w, text)
    await settle()
    asked[asked.length - 1].resolve({ available: true, hits: native })
    await flushPromises()
  }

  it('the German label finds the setting although the receiver catalogue is English', async () => {
    const w = await mountPanel('de')
    await searchFor(w, 'Aufnahmen früher starten')
    expect(rows(w)).toHaveLength(1)
    expect(rows(w)[0].props('item')).toMatchObject({ path: 'config.recording.margin_before', value: 5 })
    expect(rows(w)[0].props('editable')).toBe(true)
    expect(w.text()).toContain('Aufnahmen früher starten') // in DreamHub's words
    expect(w.find('[data-testid="boxsettings-search-empty"]').exists()).toBe(false)
  })

  it('a common word from the explanation (Vorlauf, Sendebeginn) finds it too, without accents mattering', async () => {
    const w = await mountPanel('de')
    await searchFor(w, 'vorlauf')
    expect(rows(w)).toHaveLength(1)
    await searchFor(w, 'fruher starten')
    expect(rows(w)).toHaveLength(1)
    await searchFor(w, 'sendebeginn minuten')
    expect(rows(w)).toHaveLength(1)
  })

  it('a native hit for the same path is not listed twice and keeps the box\'s section, value and rights', async () => {
    const w = await mountPanel('de')
    const native = { sectionKey: 'usage', sectionTitle: 'Customize', item: { ...nativeMargin, value: 7 } }
    await searchFor(w, 'margin', [native])
    // "margin" is not in the German wording; the native hit stands alone.
    expect(rows(w)).toHaveLength(1)
    await searchFor(w, 'vorlauf', [native])
    expect(rows(w)).toHaveLength(1)
    expect(rows(w)[0].props('item').value).toBe(7)
    expect(w.text()).toContain('Customize')
    expect(w.text()).not.toContain('Recording')
  })

  it('other hits stay, the everyday match is added in its own section, and the other languages work', async () => {
    const w = await mountPanel('en')
    await searchFor(w, 'earlier', [{ sectionKey: 'usage', sectionTitle: 'Customize', item: { path: 'config.usage.x', label: 'Earlier thing', kind: 'number', value: 1, level: 0, levelKnown: true } }])
    expect(rows(w)).toHaveLength(2)
    expect(w.text()).toContain('Start recordings earlier')
    const it = await mountPanel('it')
    await searchFor(it, 'inizia le registrazioni')
    expect(rows(it)).toHaveLength(1)
  })

  it('a text that matches nothing still says so, and an unavailable catalogue stays unavailable', async () => {
    const w = await mountPanel('de')
    await searchFor(w, 'xyzxyz')
    expect(w.find('[data-testid="boxsettings-search-empty"]').exists()).toBe(true)
    await typeIn(w, 'vorlauf')
    await settle()
    asked[asked.length - 1].resolve({ available: false, reason: 'plugin', hits: [] })
    await flushPromises()
    expect(w.find('[data-testid="boxsettings-search-unavailable"]').exists()).toBe(true)
    expect(rows(w)).toHaveLength(0)
  })
})
