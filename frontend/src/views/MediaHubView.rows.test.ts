import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import MediaHubView from './MediaHubView.vue'

// A folder with thousands of recordings is drawn in steps: 3,000 rows at once
// took about three seconds and ~60 MiB (report E03). What is selected or open
// is kept by file name, so rows that are not drawn yet lose nothing.

const N = 3000
const movie = (i: number) => ({
  filename: `/media/hdd/movie/Demo${String(i).padStart(5, '0')}.ts`,
  title: `Demo${String(i).padStart(5, '0')}`,
  serviceName: 'ARD',
  time: 1790021700 - i, // the folder API lists newest first (media.go)
  length: 3600,
  isRecording: true,
  inUse: '',
})

vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    connectors: async () => ({ connectors: [] }),
    media: {
      folder: async () => ({ dir: '/media/hdd/movie/', root: '/media/hdd/movie/', subfolders: [], movies: Array.from({ length: N }, (_, i) => movie(i)), fileOps: { available: true }, adScan: false }),
      disk: async () => ({ disks: [] }),
      undoBatch: async () => ({ batch: null }),
      trash: async () => ({ items: [] }),
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))

const RecordingRow = {
  props: ['movie', 'selected'],
  emits: ['toggle'],
  template: '<li data-test="row" :data-selected="selected"><button class="pick" @click="$emit(\'toggle\')">{{ movie.title }}</button></li>',
}

let observers: { cb: (e: { isIntersecting: boolean }[]) => void; target?: Element; disconnected: boolean }[] = []

async function mountView() {
  setActivePinia(createPinia())
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/media', name: 'media', component: MediaHubView }] })
  await router.push('/media')
  const w = mount(MediaHubView, { global: { plugins: [i18n, router], stubs: { Icon: true, ProgrammeDialog: true, RecordingRow, MediaSelectionBar: { props: ['count'], template: '<div data-test="bar">{{ count }}</div>' } } } })
  await flushPromises()
  return w
}
const rows = (w: Awaited<ReturnType<typeof mountView>>) => w.findAll('[data-test="row"]')

describe('MediaHubView: a big folder is drawn in steps', () => {
  beforeEach(() => {
    observers = []
    vi.stubGlobal(
      'IntersectionObserver',
      class {
        entry: (typeof observers)[number]
        constructor(cb: (e: { isIntersecting: boolean }[]) => void) {
          this.entry = { cb, disconnected: false }
          observers.push(this.entry)
        }
        observe(el: Element) {
          this.entry.target = el
        }
        disconnect() {
          this.entry.disconnected = true
        }
      },
    )
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('draws the first step only and says how many there are', async () => {
    const w = await mountView()
    expect(rows(w)).toHaveLength(150)
    expect(w.get('[data-testid="more-rows"]').text()).toContain('Showing 150 of 3000')
  })

  it('draws the next step when the end of the list comes near, without a click', async () => {
    const w = await mountView()
    const live = observers.filter((o) => !o.disconnected)
    expect(live).toHaveLength(1)
    live[0].cb([{ isIntersecting: true }])
    await flushPromises()
    expect(rows(w)).toHaveLength(300)
    // armed again for the following step
    expect(observers.filter((o) => !o.disconnected)).toHaveLength(1)
  })

  it('the buttons reach the last recording for keyboard and Find', async () => {
    const w = await mountView()
    await w.get('[data-testid="rows-more"]').trigger('click')
    expect(rows(w)).toHaveLength(300)
    await w.get('[data-testid="rows-all"]').trigger('click')
    expect(rows(w)).toHaveLength(N)
    expect(rows(w)[N - 1].text()).toContain('Demo02999')
    expect(w.find('[data-testid="more-rows"]').exists()).toBe(false)
  })

  it('keeps a selection when more rows are drawn', async () => {
    const w = await mountView()
    await rows(w)[3].get('.pick').trigger('click')
    expect(w.get('[data-test="bar"]').text()).toBe('1')
    await w.get('[data-testid="rows-all"]').trigger('click')
    expect(w.get('[data-test="bar"]').text()).toBe('1')
    expect(rows(w)[3].attributes('data-selected')).toBe('true')
  })

  it('stops watching when the page is left', async () => {
    const w = await mountView()
    w.unmount()
    expect(observers.every((o) => o.disconnected)).toBe(true)
  })
})

describe('MediaHubView: the order of a folder', () => {
  beforeEach(() => {
    vi.stubGlobal('IntersectionObserver', class { observe() {} disconnect() {} })
    localStorage.clear()
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    localStorage.clear()
  })

  it('starts newest first, sorts oldest first and by title both ways, and remembers it', async () => {
    const w = await mountView()
    expect(rows(w)[0].text()).toBe('Demo00000')
    const pick = async (v: string) => w.find('[data-testid="media-sort"]').setValue(v)
    await pick('oldest')
    expect(rows(w)[0].text()).toBe('Demo02999')
    expect(localStorage.getItem('dreamhub.media.sort')).toBe('oldest')
    await pick('titleDesc')
    expect(rows(w)[0].text()).toBe('Demo02999')
    await pick('title')
    expect(rows(w)[0].text()).toBe('Demo00000')
    expect(rows(w)).toHaveLength(150)
    w.unmount()
    const again = await mountView()
    expect((again.find('[data-testid="media-sort"]').element as HTMLSelectElement).value).toBe('title')
  })
})
