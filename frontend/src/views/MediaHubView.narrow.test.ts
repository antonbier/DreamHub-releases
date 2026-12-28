import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import MediaHubView from './MediaHubView.vue'

const item = (title: string) => ({ path: `/m/${title}.trash`, originalPath: '/media/hdd/movie/x.ts', title, size: 4_300_000_000, modified: '2026-12-01T10:00:00Z' })
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    connectors: async () => ({ connectors: [] }),
    media: {
      folder: async () => ({ dir: '/media/hdd/movie/', root: '/media/hdd/movie/', subfolders: [], movies: [], fileOps: { available: true }, adScan: false }),
      disk: async () => ({ disks: [] }),
      undoBatch: async () => ({ batch: null }),
      trash: async () => ({ items: [item('Küstenkommissar: Ebbe'), item('Küstenkommissar: Sturm')] }),
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))

describe('MediaHubView trash rows on narrow screens (W44)', () => {
  it('lets the title wrap on its own line and names the row in both actions', async () => {
    setActivePinia(createPinia())
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/media', name: 'media', component: MediaHubView }] })
    await router.push('/media')
    const w = mount(MediaHubView, { global: { plugins: [i18n, router], stubs: { Icon: true, ProgrammeDialog: true } } })
    await flushPromises()
    await w.findAll('[role="tab"]').find((b) => b.text() === 'Trash')!.trigger('click')
    await flushPromises()
    const rows = w.findAll('li .group')
    expect(rows).toHaveLength(2)
    expect(rows[0].classes()).toContain('below-sm:flex-wrap')
    const title = rows[0].find('span.block')
    expect(title.classes()).toEqual(expect.arrayContaining(['below-sm:whitespace-normal', 'below-sm:break-words']))
    const labels = rows[1].findAll('button').map((b) => b.attributes('aria-label'))
    expect(labels).toEqual(['Restore: Küstenkommissar: Sturm', 'Delete for good: Küstenkommissar: Sturm'])
  })
})
