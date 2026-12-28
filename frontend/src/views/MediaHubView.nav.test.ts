import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import MediaHubView from './MediaHubView.vue'

// Folder, tab and details dialog stay consistent with the address (W46, W47).
const ROOT = '/media/hdd/movie/'
const SUB = '/media/hdd/movie/Coast/'
const movie = (dir: string, name: string) => ({
  serviceReference: '', title: name, description: '', descriptionExtended: '', serviceName: 'Ch', time: 1700000000,
  length: '45:00', filename: `${dir}${name}.ts`, fileSize: 1, isRecording: true,
})
const folders: Record<string, unknown> = {
  [ROOT]: { dir: ROOT, root: ROOT, subfolders: [{ path: SUB, name: 'Coast' }], movies: [movie(ROOT, 'Root film')], fileOps: { available: true }, adScan: false },
  [SUB]: { dir: SUB, root: ROOT, parent: ROOT, subfolders: [], movies: [movie(SUB, 'Ebbe')], fileOps: { available: true }, adScan: false },
}

vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    connectors: async () => ({ connectors: [] }),
    media: {
      folder: async (dir?: string) => folders[dir ?? ROOT],
      disk: async () => ({ disks: [] }),
      undoBatch: async () => ({ batch: null }),
      trash: async () => ({ items: [] }),
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', async () => {
  const { ref } = await import('vue')
  const timeZone = ref('UTC')
  return { useDisplayTimeZone: () => ({ timeZone }) }
})

async function mountAt(url: string) {
  setActivePinia(createPinia())
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en, de, it: it_ } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/media', name: 'media', component: MediaHubView }] })
  await router.push(url)
  const w = mount(MediaHubView, { global: { plugins: [i18n, router], stubs: { Icon: true, ProgrammeDialog: true } } })
  await flushPromises()
  return { w, router }
}
const tab = (w: ReturnType<typeof mount>, label: string) => w.findAll('[role="tab"]').find((b) => b.text() === label)!
const dialog = (w: ReturnType<typeof mount>) => w.findComponent({ name: 'ProgrammeDialog' })
const selected = (w: ReturnType<typeof mount>) => w.findAll('[role="tab"]').find((b) => b.attributes('aria-selected') === 'true')?.text()

beforeEach(() => vi.clearAllMocks())

describe('MediaHubView: following a link while in the trash tab (W46)', () => {
  it('a folder link switches to the recordings tab', async () => {
    const { w, router } = await mountAt('/media')
    await tab(w, 'Trash').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('The trash is empty.')
    await router.push({ path: '/media', query: { dir: SUB } })
    await flushPromises()
    expect(selected(w)).toBe('Recordings')
    expect(w.text()).toContain('Ebbe')
    expect(w.text()).not.toContain('The trash is empty.')
  })

  it('a link with a recording of another folder shows recordings and opens its details', async () => {
    const { w, router } = await mountAt('/media')
    await tab(w, 'Trash').trigger('click')
    await router.push({ path: '/media', query: { dir: SUB, open: `${SUB}Ebbe.ts` } })
    await flushPromises()
    expect(selected(w)).toBe('Recordings')
    expect(dialog(w).exists()).toBe(true)
    expect(dialog(w).props('title')).toBe('Ebbe')
    expect(router.currentRoute.value.query.open).toBeUndefined()
  })

  it('a link with a recording of the folder already shown opens the details too', async () => {
    const { w, router } = await mountAt(`/media?dir=${encodeURIComponent(SUB)}`)
    await tab(w, 'Trash').trigger('click')
    await router.push({ path: '/media', query: { dir: SUB, open: `${SUB}Ebbe.ts` } })
    await flushPromises()
    expect(selected(w)).toBe('Recordings')
    expect(dialog(w).exists()).toBe(true)
    expect(router.currentRoute.value.query.open).toBeUndefined()
  })

  it('a recording that is not in the folder opens no other recording', async () => {
    const { w, router } = await mountAt('/media')
    await tab(w, 'Trash').trigger('click')
    await router.push({ path: '/media', query: { dir: SUB, open: `${SUB}Gone.ts` } })
    await flushPromises()
    expect(selected(w)).toBe('Recordings')
    expect(dialog(w).exists()).toBe(false)
  })
})

describe('MediaHubView: Back and Forward with the details dialog (W47)', () => {
  it('Back out of the folder closes the dialog of a recording in it', async () => {
    const { w, router } = await mountAt('/media')
    await router.push({ path: '/media', query: { dir: SUB } })
    await flushPromises()
    await w.findAll('button').find((b) => b.text().includes('Ebbe'))!.trigger('click')
    expect(dialog(w).exists()).toBe(true)
    router.back()
    await flushPromises()
    expect(router.currentRoute.value.query.dir).toBeUndefined()
    expect(dialog(w).exists()).toBe(false)
    expect(w.text()).toContain('Root film')
  })

  it('Back from the trash after entering a folder shows the recordings of the folder that is now in the address', async () => {
    const { w, router } = await mountAt('/media')
    await router.push({ path: '/media', query: { dir: SUB } })
    await flushPromises()
    await tab(w, 'Trash').trigger('click')
    router.back()
    await flushPromises()
    expect(selected(w)).toBe('Recordings')
    expect(w.text()).toContain('Root film')
  })

  it('a reload of the same folder (after a rename) keeps the dialog', async () => {
    const { w, router } = await mountAt(`/media?dir=${encodeURIComponent(SUB)}&open=${encodeURIComponent(SUB + 'Ebbe.ts')}`)
    expect(dialog(w).exists()).toBe(true)
    expect(router.currentRoute.value.query.open).toBeUndefined()
  })
})
