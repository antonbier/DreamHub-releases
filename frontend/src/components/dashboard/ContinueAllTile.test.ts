import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import ContinueAllTile from './ContinueAllTile.vue'
import { resetLibrary } from '@/composables/useLibrary'

let failLibrary = false
let failRecordings = false
let empty = false
let libraryCalls = 0
let recordingCalls = 0

vi.mock('@/api/client', () => ({
  api: {
    library: {
      instances: async () => ({ instances: [{ id: 'p1', kind: 'plex', online: true }] }),
      continue: async () => {
        libraryCalls++
        if (failLibrary) throw new Error('down')
        if (empty) return { items: [] }
        return { items: [{ instance: 'p1', ref: '1', type: 'movie', title: 'Heat', duration: 7200000, viewOffset: 1800000 }] }
      },
    },
    media: {
      continue: async () => {
        recordingCalls++
        if (failRecordings) throw new Error('down')
        if (empty) return { available: true, items: [] }
        return { available: true, items: [{ path: '/m/a.ts', title: 'News', resume: 60, length: 600, share: 0.1 }] }
      },
    },
  },
}))

async function tile() {
  resetLibrary()
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(ContinueAllTile, {
    global: { plugins: [i18n], stubs: { PosterImage: true, ErrorText: true, RouterLink: { props: ['to'], template: '<a><slot /></a>' } } },
  })
  await flushPromises()
  return w
}

describe('Start page tile: continue watching (both sources)', () => {
  beforeEach(() => {
    failLibrary = false
    failRecordings = false
    empty = false
    libraryCalls = 0
    recordingCalls = 0
  })

  // F-010: each entry says what activating it does, before the click.
  it('labels a recording as playing in the browser and a server film as opening its details', async () => {
    const w = await tile()
    expect(w.find('[data-test="continue-action-recording"]').text()).toBe('Resume in the browser')
    expect(w.find('[data-test="continue-action-library"]').text()).toBe('Open details')
  })

  // F-011: a failed read is not "nothing to continue".
  it('does not say "nothing" when both reads fail, and offers a retry per source', async () => {
    failLibrary = true
    failRecordings = true
    const w = await tile()
    expect(w.find('[data-test="continue-empty"]').exists()).toBe(false)
    expect(w.find('[data-test="continue-failed-library"]').exists()).toBe(true)
    expect(w.find('[data-test="continue-failed-recordings"]').exists()).toBe(true)
  })

  it('keeps the entries of the source that answered and retries only the failed one', async () => {
    failRecordings = true
    const w = await tile()
    expect(w.text()).toContain('Heat')
    expect(w.find('[data-test="continue-failed-library"]').exists()).toBe(false)
    expect(w.find('[data-test="continue-failed-recordings"]').exists()).toBe(true)
    const lib = libraryCalls
    failRecordings = false
    await w.get('[data-test="continue-failed-recordings"] button').trigger('click')
    await flushPromises()
    expect(libraryCalls).toBe(lib)
    expect(w.text()).toContain('Heat')
    expect(w.text()).toContain('News')
    expect(w.find('[data-test="continue-failed-recordings"]').exists()).toBe(false)
  })

  it('still says "nothing" for a successful empty result', async () => {
    empty = true
    const w = await tile()
    expect(w.find('[data-test="continue-empty"]').exists()).toBe(true)
  })
})
