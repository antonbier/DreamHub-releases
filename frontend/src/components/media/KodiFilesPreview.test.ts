import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import KodiFilesPreview from './KodiFilesPreview.vue'

const applied: string[] = []
let fanart = true

vi.mock('@/api/client', () => {
  class ApiError extends Error {
    code: string
    constructor(code: string) {
      super(code)
      this.code = code
    }
  }
  return {
    ApiError,
    api: {
      media: {
        kodiPlan: async (paths: string[]) => ({
          plan: { id: 'k1', changes: [{ type: 'file.create' }, { type: 'file.create' }, { type: 'file.create' }] },
          fanart,
          shows: [{ folder: 'Bones (2005)', title: 'Bones', files: ['tvshow.nfo', 'season03-poster.jpg'], kept: ['poster.jpg'] }],
          items: [
            { path: paths[0], title: 'Bones', kind: 'episode', season: 3, episode: 7, status: 'write', show: 'Bones (2005)', files: ['Bones - s03e07.nfo'] },
            { path: '/m/Heat.ts', title: 'Heat', kind: 'movie', status: 'has_files', kept: ['Heat.nfo'] },
            { path: '/m/Loose.ts', title: 'Bones', kind: 'episode', season: 4, episode: 1, status: 'skipped', reason: 'no_show_folder' },
          ],
        }),
      },
      plans: {
        apply: async (id: string) => {
          applied.push(id)
          return {}
        },
      },
    },
  }
})

function mountIt() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  return mount(KodiFilesPreview, { props: { paths: ['/m/Bones (2005)/Season 03/Bones - s03e07.ts'] }, global: { plugins: [i18n] } })
}

describe('KodiFilesPreview', () => {
  beforeEach(() => {
    applied.length = 0
    fanart = true
  })

  it('lists the show folder, each recording and what stays, and writes on the yes', async () => {
    const w = mountIt()
    await flushPromises()
    expect(w.text()).toContain('3 files to write')
    const show = w.find('[data-testid="kodi-show"]').text()
    expect(show).toContain('tvshow.nfo · season03-poster.jpg')
    expect(show).toContain('Already there, left as is: poster.jpg')
    const rows = w.findAll('[data-testid="kodi-item"]').map((r) => r.text())
    expect(rows[0]).toContain('Bones · season 3, episode 7')
    expect(rows[0]).toContain('Bones - s03e07.nfo')
    expect(rows[1]).toContain('there already')
    expect(rows[2]).toContain('not in a series folder')
    expect(w.find('[data-testid="kodi-no-fanart"]').exists()).toBe(false)
    expect(applied).toEqual([])
    await w.find('button.btn-primary').trigger('click')
    await flushPromises()
    expect(applied).toEqual(['k1'])
    expect(w.emitted('done')?.[0]).toEqual([3])
  })

  it('says logos need a fanart.tv key', async () => {
    fanart = false
    const w = mountIt()
    await flushPromises()
    expect(w.find('[data-testid="kodi-no-fanart"]').exists()).toBe(true)
  })

  it('has its texts in German and Italian', () => {
    const keys = (o: Record<string, unknown>, p = ''): string[] =>
      Object.entries(o).flatMap(([k, v]) => (typeof v === 'object' && v ? keys(v as Record<string, unknown>, `${p}${k}.`) : [`${p}${k}`]))
    type L = { media: { kodi: Record<string, unknown> }; error: { media: Record<string, string> } }
    const want = keys((en as unknown as L).media.kodi)
    expect(keys((de as unknown as L).media.kodi)).toEqual(want)
    expect(keys((it_ as unknown as L).media.kodi)).toEqual(want)
    for (const l of [en, de, it_] as unknown as L[]) {
      expect(l.error.media.no_episode).toBeTruthy()
      expect(l.error.media.no_show_folder).toBeTruthy()
    }
  })
})
