import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createRouter, createMemoryHistory } from 'vue-router'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import { axeViolations } from '@/test/axe'
import LibrarySources from './LibrarySources.vue'
import { resetLibrary, useLibrary } from '@/composables/useLibrary'

const sources = vi.fn()
const linkPlan = vi.fn()
const items = vi.fn()
const apply = vi.fn()
vi.mock('@/api/client', () => ({
  api: { library: { sources: (...a: unknown[]) => sources(...a), linkPlan: (...a: unknown[]) => linkPlan(...a), items: (...a: unknown[]) => items(...a), instances: vi.fn() }, plans: { apply: (...a: unknown[]) => apply(...a) } },
}))

const row = (instance: string, ref: string, title = 'Alien') => ({ instance, ref, kind: 'film', title, year: 1979, titleKey: 'film:tmdb:348' })
const plan = { id: 'p1', action: 'library.link.split', createdAt: '', expiresAt: '', changes: [], warnings: [] }

function make(locale: 'en' | 'de' = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<div/>' } }] })
  return mount(LibrarySources, { props: { instance: 'plex-a', itemRef: 'a1', title: 'Alien', kind: 'film' }, global: { plugins: [createPinia(), i18n, router] } })
}

describe('LibrarySources', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    setActivePinia(createPinia())
    resetLibrary()
    useLibrary().instances.value = [
      { id: 'plex-a', kind: 'plex', name: 'Plex A', online: true },
      { id: 'jf-b', kind: 'jellyfin', name: 'Jelly B', online: false },
    ] as never
  })

  it('puts the correction under its own heading and explanation, beside the sources', async () => {
    sources.mockResolvedValue({ sources: [row('plex-a', 'a1'), row('jf-b', 'b1')], corrected: false })
    const w = make()
    await flushPromises()
    const box = w.find('[data-testid="library-correction"]')
    expect(box.find('h3').text()).toBe('Is this the same title?')
    expect(box.find('p').text()).toContain('same film or series')
    expect(box.find('[data-testid="library-split"]').exists()).toBe(true)
    expect(box.find('[data-testid="library-link-open"]').exists()).toBe(true)
    expect(w.find('[data-testid="library-other-sources"]').element.closest('[data-testid="library-correction"]')).toBeNull()
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
  })

  it('names servers with one name by their kind and says a second copy on the same server is one', async () => {
    useLibrary().instances.value = [
      { id: 'plex-a', kind: 'plex', name: 'Unraid', online: true },
      { id: 'jf-b', kind: 'jellyfin', name: 'Unraid', online: true },
    ] as never
    sources.mockResolvedValue({ sources: [row('plex-a', 'a1'), row('plex-a', 'a2'), row('jf-b', 'b1')], corrected: false })
    const w = make()
    await flushPromises()
    const li = w.findAll('[data-testid="library-other-sources"] li')
    expect(li).toHaveLength(2)
    expect(li[0].text()).toContain('Unraid (Plex)')
    expect(li[0].find('[data-testid="library-source-same-server"]').text()).toBe('another copy on this server')
    expect(li[1].text()).toContain('Unraid (Jellyfin)')
    expect(li[1].find('[data-testid="library-source-same-server"]').exists()).toBe(false)
  })

  it('lists the other servers a title is on and offers the correction', async () => {
    sources.mockResolvedValue({ sources: [row('plex-a', 'a1'), row('jf-b', 'b1')], corrected: false })
    const w = make()
    await flushPromises()
    const li = w.findAll('[data-testid="library-other-sources"] li')
    expect(li).toHaveLength(1)
    expect(li[0].text()).toContain('Jelly B')
    expect(w.find('[data-testid="library-split"]').exists()).toBe(true)
    expect(w.find('[data-testid="library-reset"]').exists()).toBe(false)
  })

  it('splits a copy off only after the preview is confirmed', async () => {
    sources.mockResolvedValue({ sources: [row('plex-a', 'a1'), row('jf-b', 'b1')], corrected: false })
    linkPlan.mockResolvedValue({ plan })
    apply.mockResolvedValue({})
    const w = make()
    await flushPromises()
    await w.get('[data-testid="library-split"]').trigger('click')
    await flushPromises()
    expect(linkPlan).toHaveBeenCalledWith({ op: 'split', instance: 'plex-a', ref: 'a1' })
    expect(apply).not.toHaveBeenCalled()
    expect(w.get('[data-testid="library-link-plan"]').text()).toContain('own title')
    sources.mockResolvedValue({ sources: [row('plex-a', 'a1')], corrected: true })
    await w.get('[data-testid="library-link-plan"] button.bg-accent').trigger('click')
    await flushPromises()
    expect(apply).toHaveBeenCalledWith('p1')
    expect(w.find('[data-testid="library-link-plan"]').exists()).toBe(false)
    expect(w.find('[data-testid="library-reset"]').exists()).toBe(true)
    expect(w.emitted('changed')).toBeTruthy()
  })

  it('links a copy to another title found by search, with a preview', async () => {
    sources.mockResolvedValue({ sources: [row('plex-a', 'a1')], corrected: false })
    items.mockResolvedValue({ items: [{ ...row('jf-b', 'b9', 'Alien (1979)'), sources: [{ instance: 'jf-b', ref: 'b9' }] }], total: 1, meta: [] })
    linkPlan.mockResolvedValue({ plan: { ...plan, action: 'library.link.link' } })
    vi.useFakeTimers()
    const w = make()
    await flushPromises()
    await w.get('[data-testid="library-link-open"]').trigger('click')
    await w.get('[data-testid="library-link-search"]').setValue('alien')
    vi.advanceTimersByTime(300)
    vi.useRealTimers()
    await flushPromises()
    await w.get('[data-testid="library-link-candidate"]').trigger('click')
    await flushPromises()
    expect(linkPlan).toHaveBeenCalledWith({ op: 'link', instance: 'plex-a', ref: 'a1', target: { instance: 'jf-b', ref: 'b9' } })
    expect(w.get('[data-testid="library-link-plan"]').text()).toContain('Alien (1979)')
  })

  it('speaks German', async () => {
    sources.mockResolvedValue({ sources: [row('plex-a', 'a1'), row('jf-b', 'b1')], corrected: true })
    const w = make('de')
    await flushPromises()
    expect(w.text()).toContain('Nicht derselbe Titel')
    expect(w.text()).toContain('Meine Korrektur rückgängig machen')
  })

  it('has no accessibility violations', async () => {
    sources.mockResolvedValue({ sources: [row('plex-a', 'a1'), row('jf-b', 'b1')], corrected: true })
    const w = mount(LibrarySources, { props: { instance: 'plex-a', itemRef: 'a1', title: 'Alien', kind: 'film' }, attachTo: document.body, global: { plugins: [createPinia(), createI18n({ legacy: false, locale: 'en', messages: { en } }), createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<div/>' } }] })] } })
    await flushPromises()
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
    w.unmount()
  })

  it("lists the box's recording as a source named Box and opens its page", async () => {
    sources.mockResolvedValue({
      sources: [row('plex-a', 'a1'), { ...row('box-main', 'rec-2'), box: { certainty: 'probable', folder: '/media/hdd/movie/', files: 1 } }],
      corrected: true,
    })
    const w = make()
    await flushPromises()
    const li = w.findAll('[data-testid="library-other-sources"] li')
    expect(li).toHaveLength(1)
    expect(li[0].text()).toContain('Box')
    expect(li[0].text()).not.toContain('box-main')
    expect(li[0].find('[role="img"]').attributes('aria-label')).toBe('reachable')
    expect(li[0].find('[data-testid="library-source-open"]').attributes('href')).toBe('/library/box/rec-2')
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
  })
})
