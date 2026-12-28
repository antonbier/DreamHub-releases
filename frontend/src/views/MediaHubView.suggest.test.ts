import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import MediaHubView from './MediaHubView.vue'

// A name suggestion that arrives after Cancel (or after Cancel and Rename again) is
// not shown: it was asked for another opening of the form (Codex review of M3).

const movie = { filename: '/media/hdd/movie/Urlaub.mp4', title: 'Urlaub.mp4', serviceName: '', time: 0, length: '', isRecording: false, kind: 'video', format: 'MP4', inUse: '', fileSize: 1 }
const waiting: ((v: unknown) => void)[] = []
const planWaiting: { res: (v: unknown) => void; rej: (e: unknown) => void }[] = []

vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    connectors: async () => ({ connectors: [] }),
    media: {
      folder: async () => ({ dir: '/media/hdd/movie/', root: '/media/hdd/movie/', subfolders: [], movies: [movie], fileOps: { available: true }, adScan: false }),
      disk: async () => ({ disks: [] }),
      undoBatch: async () => ({ batch: null }),
      trash: async () => ({ items: [] }),
      suggestName: () => new Promise((res) => waiting.push(res)),
      renamePlan: () => new Promise((res, rej) => planWaiting.push({ res, rej })),
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))

async function mountView() {
  setActivePinia(createPinia())
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/media', name: 'media', component: MediaHubView }] })
  await router.push('/media')
  const w = mount(MediaHubView, { global: { plugins: [i18n, router], stubs: { Icon: true, ProgrammeDialog: true, PosterImage: true, RatingBadge: true } } })
  await flushPromises()
  return w
}
const click = async (w: Awaited<ReturnType<typeof mountView>>, text: string) => {
  const b = w.findAll('button').find((x) => x.text() === text)
  expect(b, `button ${text}`).toBeTruthy()
  await b!.trigger('click')
}
const suggestion = { suggestions: [{ name: 'Urlaub (2020)', source: 'filename', fields: { title: 'Urlaub', year: 2020 } }] }

describe('MediaHubView: a late name suggestion', () => {
  beforeEach(() => {
    waiting.length = 0
    planWaiting.length = 0
    vi.stubGlobal('IntersectionObserver', class { observe() {} disconnect() {} })
  })

  it('does not revive the row after Cancel', async () => {
    const w = await mountView()
    await click(w, 'Rename')
    await click(w, 'From the file name')
    await click(w, 'Cancel')
    waiting[0](suggestion)
    await flushPromises()
    expect(w.text()).not.toContain('Urlaub (2020)')
    expect(w.findAll('button').map((b) => b.text())).toContain('Rename') // the row has its buttons back
  })

  it('is not shown in a form opened again meanwhile', async () => {
    const w = await mountView()
    await click(w, 'Rename')
    await click(w, 'From the file name')
    await click(w, 'Cancel')
    await click(w, 'Rename')
    waiting[0](suggestion) // the answer of the first opening
    await flushPromises()
    expect(w.text()).not.toContain('Urlaub (2020)')
  })

  it('a preview answered after Cancel does not come back', async () => {
    const w = await mountView()
    await click(w, 'Rename')
    await w.find('form').trigger('submit')
    await click(w, 'Cancel')
    planWaiting[0].res({ plan: { id: 'p', action: 'media.rename', changes: [{ type: 'file.rename', before: '/a/Urlaub.mp4', after: '/a/Neu.mp4' }], warnings: [], summary: 's', createdAt: '', expiresAt: '' } })
    await flushPromises()
    expect(w.text()).not.toContain('Neu.mp4')
    expect(w.findAll('button').map((b) => b.text())).toContain('Rename')
  })

  it('a refused preview keeps the suggestion that arrived meanwhile', async () => {
    const w = await mountView()
    await click(w, 'Rename')
    await click(w, 'From the file name') // asked, still waiting
    await w.find('form').trigger('submit') // preview asked
    waiting[0](suggestion) // the suggestion arrives while the preview is on its way
    await flushPromises()
    planWaiting[0].rej(new Error('refused'))
    await flushPromises()
    expect(w.text()).toContain('Urlaub (2020)')
  })
})
