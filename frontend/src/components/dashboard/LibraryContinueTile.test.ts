import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import LibraryContinueTile from './LibraryContinueTile.vue'
import { resetLibrary } from '@/composables/useLibrary'

let instances: { id: string; kind: string; online: boolean }[] = []
let fail = false

vi.mock('@/api/client', () => ({
  api: {
    library: {
      instances: async () => ({ instances }),
      continue: async () => {
        if (fail) throw new Error('down')
        return {
          items: [
            { instance: 'p1', ref: '1', type: 'movie', title: 'Heat', duration: 7200000, viewOffset: 1800000, poster: { Kind: 'poster', Ref: 'x' } },
            { instance: 'j1', ref: 'e2', type: 'episode', title: 'Pilot', showTitle: 'Dark', parentIndex: 1, index: 2 },
          ],
        }
      },
    },
  },
}))

async function tile() {
  resetLibrary()
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(LibraryContinueTile, {
    global: { plugins: [i18n], stubs: { PosterImage: true, RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } },
  })
  await flushPromises()
  return w
}

describe('Start page tile: continue watching (library hub)', () => {
  beforeEach(() => {
    fail = false
    instances = [
      { id: 'p1', kind: 'plex', online: true },
      { id: 'j1', kind: 'jellyfin', online: true },
    ]
  })

  it('lists the started films and next episodes of every server, each opening its page', async () => {
    const w = await tile()
    const links = w.findAll('a').map((a) => a.attributes('href'))
    expect(links).toEqual(['/library/film/p1/1', '/library/series/j1/e2'])
    expect(w.text()).toContain('Heat')
    expect(w.text()).toContain('Dark')
    expect(w.text()).toContain('S01E02')
    expect(w.text()).not.toContain(en.dashboard.libraryTile.offline)
  })

  // The server names a picture with capitalised keys (Kind, Ref), as the film
  // page reads them; reading lower-case keys asked for "kind=undefined" and
  // every card of the row stayed grey.
  it('asks for the picture the server named', async () => {
    const w = await tile()
    expect(w.findComponent({ name: 'PosterImage' }).props('library')).toEqual({ instance: 'p1', kind: 'poster', ref: 'x' })
  })

  it('says so when a server is off', async () => {
    instances[0].online = false
    expect((await tile()).text()).toContain(en.dashboard.libraryTile.offline)
  })

  it('points to the settings when no server is connected', async () => {
    instances = []
    const w = await tile()
    expect(w.text()).toContain(en.dashboard.libraryTile.notConfigured)
    expect(w.find('a').attributes('href')).toBe('/settings/library')
  })

  it('says it cannot be reached when the list fails', async () => {
    fail = true
    expect((await tile()).text()).toContain(en.dashboard.libraryTile.unavailable)
  })
})
