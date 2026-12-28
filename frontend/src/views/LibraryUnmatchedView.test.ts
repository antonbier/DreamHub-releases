import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import { axeViolations } from '@/test/axe'
import { useBoxesStore } from '@/stores/boxes'
import LibraryUnmatchedView from './LibraryUnmatchedView.vue'

const asked: (string | undefined)[] = []
// Held-back answers by reason, to reorder them (W34).
const gates: Record<string, Promise<void> | undefined> = {}
let failReason = ''
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/api/client', () => ({
  api: {
    connectors: async () => ({ connectors: [] }),
    library: {
      box: async () => ({ instance: 'box-main', available: true, entries: 1, recordings: 3, unmatched: 2, unmatchedBy: { unknown: 1, film_open: 1 } }),
      boxUnmatched: async (reason?: string) => {
        asked.push(reason)
        await gates[reason ?? '']
        if (failReason && reason === failReason) throw new Error('503')
        const all = [
          { path: '/m/a.ts', folder: '/media/hdd/movie/', title: 'Eine Sendung', time: 1700000000, reason: 'unknown' },
          { path: '/m/b.ts', folder: '/media/hdd/movie/', title: 'Ein Film', time: 1690000000, reason: 'film_open' },
        ]
        if (reason) return { total: 1, shown: 1, items: all.filter((x) => x.reason === reason) }
        return {
          total: 61,
          shown: 2,
          items: [
            { path: '/m/a.ts', folder: '/media/hdd/movie/', title: 'Eine Sendung', time: 1700000000, reason: 'unknown' },
            { path: '/m/b.ts', folder: '/media/hdd/movie/', title: 'Ein Film', time: 1690000000, reason: 'film_open' },
          ],
        }
      },
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))

async function mountView(locale: 'en' | 'de' | 'it' = 'en', url = '/library/unmatched') {
  const pinia = createPinia()
  setActivePinia(pinia)
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/library', component: { template: '<i/>' } }, { path: '/media', component: { template: '<i/>' } }, { path: '/library/unmatched', component: LibraryUnmatchedView }] })
  await router.push(url)
  const w = mount(LibraryUnmatchedView, { global: { plugins: [i18n, pinia, router], stubs: { Icon: true } } })
  await flushPromises()
  return w
}

beforeEach(() => {
  asked.length = 0
  for (const k of Object.keys(gates)) delete gates[k]
  failReason = ''
})

describe('LibraryUnmatchedView', () => {
  it('lists the recordings with the reason and a way to rename them', async () => {
    const w = await mountView()
    expect(w.findAll('[data-testid="unmatched-list"] li')).toHaveLength(2)
    expect(w.text()).toContain('no sign of a film or series')
    expect(w.get('[data-testid="unmatched-count"]').text()).toContain('2 of 61')
    expect(w.get('[data-testid="unmatched-rename"]').attributes('href')).toBe('/media?dir=/media/hdd/movie/&open=/m/a.ts')
  })

  // W17: the library's search can carry its text here; the list narrows by title.
  it('narrows the list by the text of ?q= and by typing, and says when nothing matches', async () => {
    const w = await mountView('en', '/library/unmatched?q=film')
    expect(w.findAll('[data-testid="unmatched-list"] li')).toHaveLength(1)
    expect(w.get('[data-testid="unmatched-list"]').text()).toContain('Ein Film')
    await w.get('[data-testid="unmatched-search"]').setValue('zzz')
    expect(w.find('[data-testid="unmatched-list"]').exists()).toBe(false)
    expect(w.get('[data-testid="unmatched-nomatch"]').text()).toContain('zzz')
    await w.get('[data-testid="unmatched-search"]').setValue('')
    expect(w.findAll('[data-testid="unmatched-list"] li')).toHaveLength(2)
  })

  // W18: the line on a recording needs no TMDB knowledge; the technical wording sits under "Why?".
  it('says in plain words why a film was not recognised, and keeps the technical reason under Why?', async () => {
    const w = await mountView()
    expect(w.get('[data-testid="unmatched-list"]').text()).toContain('The year is missing, so the film could not be identified for certain.')
    expect(w.get('[data-testid="unmatched-list"]').text()).not.toContain('TMDB')
    expect(w.get('[data-testid="unmatched-technical"]').text()).toContain('TMDB')
  })

  // W33: what is not on screen is not selected, so "rename 1 selected" never hides a file.
  it('drops the ticks of rows a filter hides, and offers no rename for nothing visible', async () => {
    const w = await mountView()
    useBoxesStore().boxes = [{ id: 'b', name: 'Box', allowed: true, full: true } as never]
    useBoxesStore().defaultId = 'b'
    await flushPromises()
    await w.findAll('[data-testid="unmatched-check"]')[1].setValue(true) // "Ein Film"
    expect(w.get('[data-testid="unmatched-batch"]').text()).toContain('1')
    await w.get('[data-testid="unmatched-filter-unknown"]').trigger('click')
    await flushPromises()
    expect(w.findAll('[data-testid="unmatched-check"]')).toHaveLength(1)
    expect(w.get('[data-testid="unmatched-batch"]').attributes('disabled')).toBeDefined()
  })

  // W34: the answer to an earlier filter must not replace the one pressed last.
  it('keeps the rows of the filter that was pressed last when the answers arrive in reverse', async () => {
    const w = await mountView()
    let release: () => void = () => {}
    gates.film_open = new Promise<void>((r) => (release = r))
    await w.get('[data-testid="unmatched-filter-film_open"]').trigger('click')
    await w.get('[data-testid="unmatched-filter-unknown"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-testid="unmatched-list"]').text()).toContain('Eine Sendung')
    release()
    await flushPromises()
    expect(w.get('[data-testid="unmatched-list"]').text()).toContain('Eine Sendung')
    expect(w.get('[data-testid="unmatched-list"]').text()).not.toContain('Ein Film')
    expect(w.get('[data-testid="unmatched-filter-unknown"]').attributes('aria-pressed')).toBe('true')
  })

  it('ignores a late failure of an earlier filter', async () => {
    const w = await mountView()
    let release: () => void = () => {}
    gates.film_open = new Promise<void>((r) => (release = r))
    failReason = 'film_open'
    await w.get('[data-testid="unmatched-filter-film_open"]').trigger('click')
    await w.get('[data-testid="unmatched-filter-unknown"]').trigger('click')
    await flushPromises()
    release()
    await flushPromises()
    expect(w.find('[role="alert"]').exists()).toBe(false)
    expect(w.get('[data-testid="unmatched-list"]').text()).toContain('Eine Sendung')
  })

  it('offers a chip only for a reason that holds recordings (and says nothing of the ones that hold none)', async () => {
    const w = await mountView()
    expect(w.findAll('[data-testid^="unmatched-filter-"]').map((c) => c.attributes('data-testid'))).toEqual([
      'unmatched-filter-all', 'unmatched-filter-unknown', 'unmatched-filter-film_open',
    ])
  })

  it('filters by reason', async () => {
    const w = await mountView()
    await w.get('[data-testid="unmatched-filter-film_open"]').trigger('click')
    await flushPromises()
    expect(asked).toEqual([undefined, 'film_open'])
  })

  it('is readable in de and it, without accessibility violations', async () => {
    for (const l of ['de', 'it'] as const) {
      const w = await mountView(l)
      expect(w.text()).not.toContain('library.unmatched')
      expect(await axeViolations(w.element as HTMLElement)).toEqual([])
    }
  })
})
