import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import PackagesPanel from './PackagesPanel.vue'

type Q = { q?: string; category?: string; status?: string }
const pkg = (name: string) => ({ name, version: '1', category: 'x', info: { source: 'curated', description: '' } })
const cat = (id: string) => ({ id, label: id, count: 1 })
const packages = vi.fn()

vi.mock('@/composables/useUpdates', () => ({ useUpdates: () => ({ summary: { value: null }, reload: async () => {} }) }))
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    admin: { packages: (...a: unknown[]) => packages(...a) },
    connectors: async () => ({ connectors: [] }),
  },
}))

function mountPanel() {
  setActivePinia(createPinia())
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  return mount(PackagesPanel, { global: { plugins: [i18n], stubs: { Icon: true, DropdownMenu: true, PlanPreview: true } } })
}

describe('PackagesPanel loading', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  // W29: switching to a view that does not hold the chosen category clears it
  // and reloads once, without another click.
  it('reloads once with the category cleared', async () => {
    packages.mockImplementation(async (o: Q) =>
      o.category ? { packages: [], categories: [cat('other')] } : { packages: [pkg('ffmpeg')], categories: [cat('other')] },
    )
    const w = mountPanel()
    await flushPromises()
    ;(w.vm as unknown as { category: string }).category = 'skins'
    await w.vm.$nextTick()
    // The same call load() makes after a tab or category click.
    await (w.vm as unknown as { load: () => Promise<void> }).load()
    await flushPromises()
    expect(w.text()).toContain('ffmpeg')
    expect(packages.mock.calls.some((c) => (c[0] as Q).category === '')).toBe(true)
  })

  // W30: the slow answer to an older term must not replace the newest one.
  it('ignores an old response that arrives after the newest search', async () => {
    let releaseOld: (v: unknown) => void = () => {}
    packages.mockReset()
    packages.mockImplementation((o: Q) => {
      if (o.q === 'dreamhub') return new Promise((r) => (releaseOld = r))
      if (o.q === 'zzzzxyz') return Promise.resolve({ packages: [], categories: [] })
      return Promise.resolve({ packages: [], categories: [] })
    })
    const w = mountPanel()
    await flushPromises()
    const input = w.get('input')
    await input.setValue('dreamhub')
    vi.advanceTimersByTime(300)
    await input.setValue('zzzzxyz')
    vi.advanceTimersByTime(300)
    await flushPromises()
    releaseOld({ packages: [pkg('dreamhub-core')], categories: [] })
    await flushPromises()
    expect(w.text()).not.toContain('dreamhub-core')
  })
})
