import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import IptvSourcesSheet from './IptvSourcesSheet.vue'

const guide = vi.fn(async (_t: string, ids: number[]) => ({ programmes: Object.fromEntries(ids.filter((i) => i % 2 === 0).map((i) => [String(i), { now: { title: 'x' } }])), loading: false, sources: 1 }))
const refreshGuide = vi.fn(async () => ({ loading: true, sources: 1 }))

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    netcast: { guide: (t: string, ids: number[]) => guide(t, ids), refreshGuide: () => refreshGuide() },
    channels: {
      netcastSources: async () => ({ writable: true, files: [{ name: 'netcastepg_gemini.json', kind: 'epg', sources: [{ id: 'g', name: 'Gemini EPG', address: 'http://epg' }] }] }),
      guideSources: async () => ({ sources: [] }),
    },
  },
}))
vi.mock('@/composables/usePlanError', () => ({ usePlanError: () => ({ planErrorMessage: () => 'E' }) }))

const sources = [
  { id: 'a', name: 'Alpha list', ref: 'p:1', kind: 'playlist', state: 'ready' },
  { id: 'b', name: 'Beta list', ref: 'p:2', kind: 'playlist', state: 'ready' },
] as never[]
const list = { token: 'tok', channels: [0, 1, 2, 3].map((id) => ({ id, name: `Ch ${id}` })) }

async function mountSheet(props: Record<string, unknown> = {}) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(IptvSourcesSheet, {
    props: { sources, problems: [], canManage: true, readList: async () => list, ...props } as never,
    attachTo: document.body,
    global: { plugins: [i18n, createPinia()], stubs: { RouterLink: true, IptvSources: { template: '<div data-test="remembered-lists" />' } } },
  })
  await flushPromises()
  return w
}

describe('IptvSourcesSheet', () => {
  beforeEach(() => vi.clearAllMocks())

  it('counts the sources that work and names the ones that do not, with Retry and Settings', async () => {
    const w = await mountSheet({ problems: [{ id: 'b', name: 'Beta list', message: 'the server said no' }] })
    expect(w.find('[data-test="sources-card"]').text()).toBe('1 of 2 sources work')
    expect(w.text()).toContain('the server said no')
    const buttons = w.findAll('li button')
    await buttons[0].trigger('click')
    await buttons[1].trigger('click')
    expect(w.emitted('retry')).toEqual([['b']])
    expect(w.emitted('manage')).toEqual([['b']])
    w.unmount()
  })

  it('does not claim that sources work which were never opened', async () => {
    const w = await mountSheet({ sources: [...sources, { id: 'c', name: 'Gamma', ref: 'netcast:c', kind: 'netcast', state: 'fetch' }] })
    expect(w.find('[data-test="sources-card"]').text()).toBe('2 of 3 sources are known to work')
    expect(w.find('[data-test="sources-hint"]').text()).toContain('1 source has not been opened yet')
    w.unmount()
  })

  it('checks the programme of the source it was opened for, on request', async () => {
    const w = await mountSheet({ focus: 'b' })
    expect((w.find('select').element as HTMLSelectElement).value).toBe('b')
    expect(guide).not.toHaveBeenCalled()
    await w.find('[data-test="coverage-check"]').trigger('click')
    await flushPromises()
    expect(guide).toHaveBeenCalledWith('tok', [0, 1, 2, 3])
    expect(w.text()).toContain('2 of 4 channels have a programme.')
    expect(w.text()).toContain('Ch 1')
    w.unmount()
  })

  it('lists the guide files and refreshes them', async () => {
    const w = await mountSheet()
    expect(w.text()).toContain('Gemini EPG')
    await w.find('[data-test="refresh-guides"]').trigger('click')
    await flushPromises()
    expect(refreshGuide).toHaveBeenCalled()
    expect(w.text()).toContain('being loaded')
    w.unmount()
  })

  it('hides "Manage all sources" from those who may not manage', async () => {
    const w = await mountSheet({ canManage: false })
    expect(w.find('[data-test="manage-all"]').exists()).toBe(false)
    w.unmount()
  })

  it('has no accessibility violations', async () => {
    const w = await mountSheet({ problems: [{ id: 'b', name: 'Beta list', message: 'no' }] })
    expect(await axeViolations(w.element)).toEqual([])
    w.unmount()
  })

  it.each(['escape', 'button'])('hands the focus back to the button that opened it, closing by %s (F-076)', async (how) => {
    const opener = document.createElement('button')
    document.body.appendChild(opener)
    opener.focus()
    const w = await mountSheet()
    expect(document.activeElement).not.toBe(opener)
    if (how === 'escape') document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    else await w.find('button[aria-label]').trigger('click')
    expect(w.emitted('close')).toHaveLength(1)
    w.unmount()
    expect(document.activeElement).toBe(opener)
    opener.remove()
  })
})
