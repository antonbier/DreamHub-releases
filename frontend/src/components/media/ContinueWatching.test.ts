import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import ContinueWatching from './ContinueWatching.vue'

let answer: { available: boolean; items: unknown[] } = { available: true, items: [] }
const played: unknown[][] = []

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    media: {
      continue: async () => answer,
      playOnTv: async (...args: unknown[]) => {
        played.push(args)
        return { playing: 'x' }
      },
    },
  },
}))

const item = { path: '/media/hdd/movie/a.ts', title: 'Tatort', folder: '/media/hdd/movie/', resume: 1800, length: 5400, watchedAt: 1, share: 1 / 3 }

async function mountRow(streamOn = true) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(ContinueWatching, {
    props: { streamOn },
    global: { plugins: [i18n, pinia], stubs: { RouterLink: { props: ['to'], template: '<a :href="JSON.stringify(to)"><slot /></a>' } } },
  })
  await flushPromises()
  return w
}

describe('ContinueWatching', () => {
  beforeEach(() => {
    played.length = 0
    answer = { available: true, items: [item] }
  })

  it('shows nothing when there is nothing to continue, or off the box', async () => {
    answer = { available: true, items: [] }
    expect((await mountRow()).find('section').exists()).toBe(false)
    answer = { available: false, items: [item] }
    expect((await mountRow()).find('section').exists()).toBe(false)
  })

  it('starts folded with the count and remembers being opened', async () => {
    localStorage.removeItem('dreamhub.continue.open')
    let w = await mountRow()
    const list = () => w.find('ul').element as HTMLElement
    expect(w.find('[data-test="continue-toggle"]').text()).toContain('(1)')
    expect(list().style.display).toBe('none')
    await w.find('[data-test="continue-toggle"]').trigger('click')
    expect(list().style.display).not.toBe('none')
    w = await mountRow()
    expect(list().style.display).not.toBe('none')
    localStorage.removeItem('dreamhub.continue.open')
  })

  it('shows where it stopped and continues on the TV from there', async () => {
    const w = await mountRow()
    expect(w.text()).toContain('Stopped at 30:00')
    expect(w.text()).toContain('of 1:30:00')
    await w.findAll('button').find((b) => b.text() === 'Continue on the TV')!.trigger('click')
    await flushPromises()
    expect(played).toEqual([['/media/hdd/movie/a.ts', 'Tatort', 1800]])
    expect(w.text()).toContain('Playing on the TV from where you stopped.')
  })

  it('links the browser player to the same place, only when the stream page is on', async () => {
    const w = await mountRow(true)
    expect(w.find('a').attributes('href')).toContain('"at":"0.3333"')
    expect((await mountRow(false)).find('a').exists()).toBe(false)
  })
})
