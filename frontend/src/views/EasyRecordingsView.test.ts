import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import EasyRecordingsView from './EasyRecordingsView.vue'
import { useFavourites } from '@/composables/useFavourites'

const recent: unknown[][] = []
const played: unknown[][] = []
let items: unknown[] = []
let total = 0
let available = true
let failPlay = false
let recentGate: Promise<void> | undefined // holds back the next answer (W04)
const starred: unknown[][] = []

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    favourites: {
      list: async () => ({ favourites: [] }),
      set: async (...args: unknown[]) => void starred.push(args),
    },
    media: {
      continue: async () => ({ available: true, items: [] }),
      recent: async (...args: unknown[]) => {
        recent.push(args)
        await recentGate
        return { available, total, items }
      },
      playOnTv: async (...args: unknown[]) => {
        played.push(args)
        if (failPlay) throw new Error('boom')
        return { playing: 'x' }
      },
    },
  },
}))

vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'Europe/Berlin' } }) }))

const rec = (title: string, extra: Record<string, unknown> = {}) => ({ path: `/media/hdd/movie/${title}.ts`, title, folder: '/media/hdd/movie/', time: 1790021700, ...extra })

async function mountView() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(EasyRecordingsView, { global: { plugins: [i18n, pinia], stubs: { Icon: true, PosterImage: true } } })
  await flushPromises()
  return w
}

describe('Simple view: recordings', () => {
  beforeEach(() => {
    vi.useRealTimers()
    recent.length = 0
    played.length = 0
    available = true
    failPlay = false
    starred.length = 0
    useFavourites().favourites.value = []
    items = [rec('Tatort'), rec('Inselherz', { resume: 1800, marked: true })]
    total = 2
  })

  it('lists the recordings and plays one with a tap', async () => {
    const w = await mountView()
    expect(w.text()).toContain('Tatort')
    await w.find('button[aria-label="Play Tatort on the TV"]').trigger('click')
    await flushPromises()
    expect(played).toEqual([['/media/hdd/movie/Tatort.ts', 'Tatort', undefined]])
    expect(w.text()).toContain('“Tatort” is starting on the TV.')
  })

  it('names a recording without its file name in the button a screen reader reads, and stars the series (R2-9-03)', async () => {
    items = [rec('20261101 2015 - Das Erste - Tatort: Ebbe')]
    total = 1
    const w = await mountView()
    expect(w.find('button[aria-label="Play Tatort: Ebbe on the TV"]').exists()).toBe(true)
    await w.find('button[aria-label="Add Tatort to the favourites"]').trigger('click')
    await flushPromises()
    expect(starred.at(-1)).toContain('Tatort')
  })

  it('continues where it stopped, or from the start on request', async () => {
    const w = await mountView()
    expect(w.text()).toContain('Continue from 30:00')
    expect(w.text()).toContain('Ads are skipped')
    await w.find('button[aria-label="Play Inselherz on the TV"]').trigger('click')
    await flushPromises()
    expect(played[0][2]).toBe(1800)
    await w.findAll('button').find((b) => b.text() === 'From the start')!.trigger('click')
    await flushPromises()
    expect(played[1][2]).toBeUndefined() // 0 means: from the start
  })

  it('says in a sentence when it did not start', async () => {
    failPlay = true
    const w = await mountView()
    await w.find('button[aria-label="Play Tatort on the TV"]').trigger('click')
    await flushPromises()
    expect(w.find('[role="alert"]').text()).toContain('It did not start on the TV')
  })

  it('searches by title, and says when nothing matches', async () => {
    vi.useFakeTimers()
    const w = await mountView()
    items = []
    total = 0
    await w.find('input[type="search"]').setValue('xyz')
    await vi.advanceTimersByTimeAsync(300)
    await flushPromises()
    expect(recent.at(-1)![0]).toBe('xyz')
    expect(w.text()).toContain('No recording matches “xyz”.')
  })

  it('explains when the list is only available on the box', async () => {
    available = false
    items = []
    total = 0
    const w = await mountView()
    expect(w.text()).toContain('only be listed when DreamHub runs on the box')
  })

  it('shows more when there is more', async () => {
    total = 45
    const w = await mountView()
    await w.findAll('button').find((b) => b.text() === 'Show more')!.trigger('click')
    await flushPromises()
    expect(recent.at(-1)![1]).toBe(2) // offset: what is shown already
  })

  it('stars a series and takes the star back', async () => {
    items = [rec('Tatort: Borowski und das Haus am Meer')]
    total = 1
    const w = await mountView()
    await w.find('button[aria-label="Add Tatort to the favourites"]').trigger('click')
    await flushPromises()
    expect(starred).toEqual([['recording', 'Tatort', 'Tatort', true]])
    await w.find('button[aria-label="Remove Tatort from the favourites"]').trigger('click')
    await flushPromises()
    expect(starred.at(-1)).toEqual(['recording', 'Tatort', 'Tatort', false])
  })

  it('puts the newest recording of a favourite series on top', async () => {
    useFavourites().favourites.value = [{ kind: 'recording', key: 'Tatort', title: 'Tatort' }]
    items = [rec('Tatort: Neu', { time: 1790100000 }), rec('Tatort: Alt', { time: 1700000000 }), rec('Tatortreiniger')]
    total = 3
    const w = await mountView()
    const section = w.find('section[aria-label="My favourites"]')
    expect(section.exists()).toBe(true)
    await section.find('button').trigger('click')
    await flushPromises()
    expect(played[0][0]).toBe('/media/hdd/movie/Tatort: Neu.ts') // the newest, and not "Tatortreiniger"
  })

  it('says when a favourite has no recording yet', async () => {
    useFavourites().favourites.value = [{ kind: 'recording', key: 'Dark', title: 'Dark' }]
    const w = await mountView()
    expect(w.find('section[aria-label="My favourites"]').text()).toContain('Nothing recorded yet.')
  })

  // W04: while a new search is outstanding, rows of the previous one cannot be played.
  it('removes the previous rows as soon as the search text changes', async () => {
    items = [rec('Tatort')]
    total = 1
    const w = await mountView()
    expect(w.find('button[aria-label="Play Tatort on the TV"]').exists()).toBe(true)
    let release: () => void = () => {}
    recentGate = new Promise<void>((r) => (release = r))
    await w.find('input[type="search"]').setValue('xyzxyz')
    expect(w.find('button[aria-label="Play Tatort on the TV"]').exists()).toBe(false) // during the debounce
    await new Promise((r) => setTimeout(r, 300))
    expect(w.find('button[aria-label="Play Tatort on the TV"]').exists()).toBe(false) // while loading
    items = []
    total = 0
    release()
    recentGate = undefined
    await flushPromises()
    expect(w.text()).toContain('xyzxyz')
  })

  // Report L05: a search typed just before leaving must not run afterwards.
  it('issues no queued search once the page has been left', async () => {
    vi.useFakeTimers()
    const w = await mountView()
    recent.length = 0
    await w.find('input[type="search"]').setValue('gone')
    w.unmount()
    await vi.advanceTimersByTimeAsync(500)
    expect(recent).toHaveLength(0)
  })

  it('still searches once for the final text while the page stays', async () => {
    vi.useFakeTimers()
    const w = await mountView()
    recent.length = 0
    await w.find('input[type="search"]').setValue('ab')
    await w.find('input[type="search"]').setValue('abc')
    await vi.advanceTimersByTimeAsync(500)
    expect(recent).toHaveLength(1)
    expect(recent[0]?.[0]).toBe('abc')
    w.unmount()
  })
})
