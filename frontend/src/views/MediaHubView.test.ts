import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import MediaHubView from './MediaHubView.vue'

// Controlled answers for GET /media/trash, in the order they were asked (W45).
type Gate = { resolve: (v: { items: unknown[] }) => void; reject: (e: Error) => void }
let gates: Gate[] = []
const row = (n: number) => ({ path: `/m/${n}.ts.trash`, originalPath: `/media/hdd/movie/${n}.ts`, title: `Trashed ${n}`, size: 1000, modified: '2026-12-01T10:00:00Z' })

vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    connectors: async () => ({ connectors: [] }),
    media: {
      folder: async () => ({ dir: '/media/hdd/movie/', root: '/media/hdd/movie/', subfolders: [], movies: [], fileOps: { available: true }, adScan: false }),
      disk: async () => ({ disks: [] }),
      undoBatch: async () => ({ batch: null }),
      trash: () => new Promise((resolve, reject) => gates.push({ resolve, reject })),
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))

async function mountView(locale: 'en' | 'de' | 'it' = 'en') {
  setActivePinia(createPinia())
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/media', name: 'media', component: MediaHubView }] })
  await router.push('/media')
  const w = mount(MediaHubView, { global: { plugins: [i18n, router], stubs: { Icon: true, ProgrammeDialog: true } } })
  await flushPromises()
  return w
}
const tab = (w: ReturnType<typeof mount>, label: string) => w.findAll('[role="tab"]').find((b) => b.text() === label)!

beforeEach(() => {
  gates = []
})

describe('MediaHubView trash tab (W45)', () => {
  async function toTrashAndBack(w: Awaited<ReturnType<typeof mountView>>) {
    await tab(w, 'Trash').trigger('click') // request 0
    await tab(w, 'Recordings').trigger('click')
    await tab(w, 'Trash').trigger('click') // request 1
    await flushPromises()
    expect(gates).toHaveLength(2)
  }

  it('a late success of the first request does not bring its rows and actions back over a newer empty answer', async () => {
    const w = await mountView()
    await toTrashAndBack(w)
    gates[1].resolve({ items: [] })
    await flushPromises()
    expect(w.text()).toContain('The trash is empty.')
    gates[0].resolve({ items: [row(1), row(2)] })
    await flushPromises()
    expect(w.text()).toContain('The trash is empty.')
    expect(w.text()).not.toContain('Trashed 1')
    expect(w.findAll('button').filter((b) => b.text() === 'Restore')).toHaveLength(0)
  })

  it('a late failure of the first request does not replace the newer rows with an error', async () => {
    const w = await mountView()
    await toTrashAndBack(w)
    gates[1].resolve({ items: [row(3)] })
    await flushPromises()
    gates[0].reject(new Error('503'))
    await flushPromises()
    expect(w.text()).toContain('Trashed 3')
    expect(w.text()).not.toContain('Loading')
  })

  it('an answer that arrives after the tab was left is dropped and does not leave the loading text behind', async () => {
    const w = await mountView()
    await tab(w, 'Trash').trigger('click')
    await tab(w, 'Recordings').trigger('click')
    gates[0].resolve({ items: [row(1)] })
    await flushPromises()
    await tab(w, 'Trash').trigger('click')
    // The new request is outstanding: the old answer must not be on screen.
    expect(w.text()).not.toContain('Trashed 1')
    gates[1].resolve({ items: [] })
    await flushPromises()
    expect(w.text()).toContain('The trash is empty.')
  })
})
