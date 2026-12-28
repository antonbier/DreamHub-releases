import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import LibraryRememberButton from './LibraryRememberButton.vue'
import { resetWatchlist } from '@/composables/useWatchlist'
import { rememberProps } from '@/lib/libraryLinks'

const watchlist = vi.fn()
const watchAdd = vi.fn()
const watchRemove = vi.fn()
vi.mock('@/api/client', () => ({
  api: { library: { watchlist: (...a: unknown[]) => watchlist(...a), watchAdd: (...a: unknown[]) => watchAdd(...a), watchRemove: (...a: unknown[]) => watchRemove(...a) } },
}))

const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
const entry = { titleKey: 'film:603', kind: 'film', title: 'The Matrix', year: 1999, ids: ['tmdb:603'], sources: [], onBox: false }

function mountIt() {
  return mount(LibraryRememberButton, {
    props: { ...rememberProps({ kind: 'movie', title: 'Matrix, The', year: 1999, id: 603 }), source: 'guide' },
    global: { plugins: [i18n] },
  })
}

describe('LibraryRememberButton', () => {
  beforeEach(() => {
    resetWatchlist()
    vi.clearAllMocks()
  })

  it('remembers with the ids the source knows, and writes nothing else', async () => {
    watchlist.mockResolvedValue({ watchlist: [] })
    watchAdd.mockResolvedValue({ entry })
    const w = mountIt()
    await flushPromises()
    await w.get('[data-testid=remember-button]').trigger('click')
    await flushPromises()
    expect(watchAdd).toHaveBeenCalledWith({ kind: 'film', title: 'Matrix, The', year: 1999, ids: ['tmdb:603'], source: 'guide' })
    expect(w.get('[data-testid=remember-button]').attributes('aria-pressed')).toBe('true')
  })

  it('is lit when an id agrees, and forgets on a second press', async () => {
    watchlist.mockResolvedValue({ watchlist: [entry] })
    watchRemove.mockResolvedValue(undefined)
    const w = mountIt()
    await flushPromises()
    expect(w.get('[data-testid=remember-button]').attributes('aria-pressed')).toBe('true')
    await w.get('[data-testid=remember-button]').trigger('click')
    await flushPromises()
    expect(watchRemove).toHaveBeenCalledWith('film:603')
    expect(w.get('[data-testid=remember-button]').attributes('aria-pressed')).toBe('false')
  })

  it('joins an entry kept by name only (same kind, title, year)', async () => {
    watchlist.mockResolvedValue({ watchlist: [{ ...entry, titleKey: 'local:watch:film:the matrix:1999', ids: [] }] })
    const w = mount(LibraryRememberButton, { props: { kind: 'film', title: 'The  Matrix', year: 1999, source: 'guide' }, global: { plugins: [i18n] } })
    await flushPromises()
    expect(w.get('[data-testid=remember-button]').attributes('aria-pressed')).toBe('true')
  })

  it('says so when it could not be saved', async () => {
    watchlist.mockResolvedValue({ watchlist: [] })
    watchAdd.mockRejectedValue(new Error('x'))
    const w = mountIt()
    await flushPromises()
    await w.get('[data-testid=remember-button]').trigger('click')
    await flushPromises()
    expect(w.get('[role=alert]').text()).toContain('Could not save')
    expect(w.get('[data-testid=remember-button]').attributes('aria-pressed')).toBe('false')
  })
})
