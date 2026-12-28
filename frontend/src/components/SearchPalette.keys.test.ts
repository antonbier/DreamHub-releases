import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import SearchPalette from './SearchPalette.vue'

// W57: the arrow keys scroll the active row into view of its own list, the typing
// focus stays in the field and the active row is told to assistive technology.
type Hit = { hubId: string; hubLabel: string; title: string; path: string }
const asked: Array<{ resolve: (r: { results: Hit[] | null }) => void }> = []

vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/api/client', () => ({
  api: {
    search: () => new Promise((resolve) => asked.push({ resolve })),
    settings: { get: async () => ({ sections: [] }) },
    help: async () => null,
    apps: { installed: async () => ({ apps: [] }) },
    extensions: { list: async () => ({ extensions: [] }) },
    guide: { bouquets: async () => ({ bouquets: [] }), grid: async () => ({ channels: [] }) },
    library: { continue: async () => ({ items: [] }) },
    plans: { apply: async () => ({}) },
    health: async () => ({ time: new Date().toISOString() }),
  },
}))
vi.mock('vue-router', () => ({ useRouter: () => ({ push: () => {} }), useRoute: () => ({ path: '/' }) }))
vi.mock('@/composables/useHelp', () => ({ useHelp: () => ({ open: () => {} }) }))

const hits = (n: number): Hit[] => Array.from({ length: n }, (_, i) => ({ hubId: 'timers', hubLabel: 'hub.timers', title: `Timer ${i + 1}`, path: `/timers?t=${i}` }))
const scrolled: string[] = []

async function openWithRows(n = 15) {
  setActivePinia(createPinia())
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', missingWarn: false, fallbackWarn: false, messages: { en } })
  const w = mount(SearchPalette, { global: { plugins: [i18n] }, attachTo: document.body })
  document.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true }))
  await flushPromises()
  await w.find('input').setValue('Timer')
  await vi.advanceTimersByTimeAsync(200)
  for (const a of asked) a.resolve({ results: hits(n) })
  await flushPromises()
  return w
}
const press = async (w: Awaited<ReturnType<typeof openWithRows>>, key: string, n = 1) => {
  for (let i = 0; i < n; i++) {
    await w.find('input').trigger('keydown', { key })
    await flushPromises()
  }
}
const rows = (w: Awaited<ReturnType<typeof openWithRows>>) => w.findAll('[role="option"]')

beforeEach(() => {
  vi.useFakeTimers()
  asked.length = 0
  scrolled.length = 0
  Element.prototype.scrollIntoView = function (this: Element) {
    scrolled.push(this.textContent?.trim() ?? '')
  }
})
afterEach(() => {
  vi.useRealTimers()
  document.body.innerHTML = ''
})

describe('SearchPalette keyboard list (W57)', () => {
  it('ArrowDown scrolls the active row into view, the focus stays in the field', async () => {
    const w = await openWithRows()
    expect(rows(w).length).toBeGreaterThan(8)
    const last = rows(w).length - 1
    await press(w, 'ArrowDown', last + 3) // past the end stays on the last row
    expect(scrolled.at(-1)).toBe(rows(w)[last].text())
    expect(rows(w)[last].attributes('aria-selected')).toBe('true')
    expect(document.activeElement).toBe(w.find('input').element)
  })

  it('ArrowUp scrolls back up', async () => {
    const w = await openWithRows()
    const last = rows(w).length - 1
    await press(w, 'ArrowDown', last)
    scrolled.length = 0
    await press(w, 'ArrowUp', 3)
    expect(scrolled.at(-1)).toBe(rows(w)[last - 3].text())
  })

  it('the field names the active option and exactly that row is selected', async () => {
    const w = await openWithRows()
    const input = w.find('input')
    expect(input.attributes('role')).toBe('combobox')
    const list = w.find('[role="listbox"]')
    expect(input.attributes('aria-controls')).toBe(list.attributes('id'))
    await press(w, 'ArrowDown', 2)
    const sel = rows(w).filter((r) => r.attributes('aria-selected') === 'true')
    expect(sel).toHaveLength(1)
    expect(input.attributes('aria-activedescendant')).toBe(sel[0].attributes('id'))
    expect(sel[0].element).toBe(rows(w)[2].element)
    // every option is inside the listbox
    expect(list.findAll('[role="option"]')).toHaveLength(rows(w).length)
  })

  it('a new text starts at the top again and the field has no stale active option when nothing is listed', async () => {
    const w = await openWithRows()
    await press(w, 'ArrowDown', 5)
    await w.find('input').setValue('Timers')
    await flushPromises()
    expect(rows(w)[0]?.attributes('aria-selected') ?? 'true').toBe('true')
    await w.find('input').setValue('')
    await flushPromises()
    expect(w.find('input').attributes('aria-activedescendant')).toBeUndefined()
  })
})
