import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import IptvFolderBouquet from './IptvFolderBouquet.vue'

const { FakeApiError } = vi.hoisted(() => ({
  FakeApiError: class extends Error {
    code: string
    constructor(code = '') {
      super(code)
      this.code = code
    }
  },
}))
let planError: string | null = null
const planIptv = vi.fn(async (..._a: unknown[]) => {
  if (planError) throw new FakeApiError(planError)
  return {
    plan: { id: 'p1', action: 'channels.iptv', summary: 's', changes: [{ type: 'bouquet.create', after: { name: 'Kids (TV)' } }, { type: 'channel.add', after: { name: 'Toon', to: 1 } }], warnings: [], expiresAt: '2026-10-28T12:10:00Z' },
    skipped: null,
    logos: { count: 0, hosts: null },
  }
})
const apply = vi.fn(async (..._a: unknown[]) => undefined)
const testIptv = vi.fn(async (..._a: unknown[]) => ({ results: [{ id: 0, result: 'ok' }, { id: 1, result: 'gone' }] }))
vi.mock('@/api/client', () => ({ ApiError: FakeApiError, api: { channels: { planIptv: (...a: unknown[]) => planIptv(...a), testIptv: (...a: unknown[]) => testIptv(...a) }, plans: { apply: (...a: unknown[]) => apply(...a) }, health: async () => ({}) } }))
vi.mock('@/composables/usePlanError', () => ({ usePlanError: () => ({ planErrorMessage: (e: { code?: string }) => `E:${e.code}` }) }))

const list = (over: Record<string, unknown> = {}) => ({
  token: 'tok',
  name: 'Kids',
  source: '',
  fromFile: false,
  folderId: 3,
  channels: [
    { id: 0, name: 'Toon', host: 'h', scheme: 'http', group: 'Kids' },
    { id: 1, name: 'Cartoon', host: 'h', scheme: 'http', group: 'Kids' },
  ],
  groups: [],
  skipped: [],
  truncated: false,
  limit: 5000,
  missing: [],
  ...over,
})

async function mountPanel(props: Record<string, unknown> = {}) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<div />' } }] })
  await router.push('/')
  const w = mount(IptvFolderBouquet, { props: { list: list(), folderName: 'Kids', bouquets: [], editor: true, ...props }, global: { plugins: [i18n, router, createPinia()] } })
  await flushPromises()
  return w
}
const button = (w: ReturnType<typeof mount>, label: string) => w.findAll('button').find((b) => b.text() === label)!

describe('IptvFolderBouquet', () => {
  beforeEach(() => {
    planError = null
    planIptv.mockClear()
    apply.mockClear()
  })

  it('starts with every channel ticked and the folder name as the bouquet name', async () => {
    const w = await mountPanel()
    expect(w.text()).toContain('2 of 2 ticked')
    expect((w.find('[data-test="panel-name"]').element as HTMLInputElement).value).toBe('Kids')
    expect(button(w, 'Review').attributes('disabled')).toBeUndefined()
  })

  it('tests the ticked streams, marks the ones that do not answer, and unticks them', async () => {
    const w = await mountPanel()
    await button(w, en.channels.iptv.test.button).trigger('click')
    await flushPromises()
    expect(testIptv).toHaveBeenCalledWith('tok', [0, 1])
    expect(w.findAll('[data-test="panel-probe-badge"]')).toHaveLength(2)
    expect(w.text()).toContain('1 answer')
    await w.get('[data-test="panel-untick-bad"]').trigger('click')
    expect(w.text()).toContain('1 of 2 ticked')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(planIptv).toHaveBeenCalledWith(expect.objectContaining({ ids: [0] }))
  })

  it('reviews, then adds only after the confirmation, and says what it made', async () => {
    const w = await mountPanel()
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(planIptv).toHaveBeenCalledWith(expect.objectContaining({ token: 'tok', ids: [0, 1], newName: 'Kids', kind: 'tv' }))
    expect(apply).not.toHaveBeenCalled()
    expect(w.text()).toContain('valid until')
    await button(w, 'Add channels').trigger('click')
    await flushPromises()
    expect(apply).toHaveBeenCalledWith('p1')
    expect(w.find('[data-test="bouquet-saved"]').text()).toContain('Added 1 channel to "Kids (TV)"')
    expect(w.emitted('done')).toHaveLength(1)
  })

  it('sends only the ticked channels', async () => {
    const w = await mountPanel()
    await w.findAll('input[type="checkbox"]')[1].setValue(false)
    expect(w.text()).toContain('1 of 2 ticked')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(planIptv).toHaveBeenCalledWith(expect.objectContaining({ ids: [0] }))
  })

  it('refuses a name that is taken, before any request', async () => {
    const w = await mountPanel({ bouquets: [{ ref: 'b1', name: 'Kids (TV)', kind: 'tv', count: 2 }] })
    expect(w.text()).toContain('A bouquet with that name exists already.')
    expect(button(w, 'Review').attributes('disabled')).toBeDefined()
    expect(planIptv).not.toHaveBeenCalled()
  })

  it('offers to read the folder again when its list expired', async () => {
    planError = 'iptv_session_gone'
    const w = await mountPanel()
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(w.find('[data-test="bouquet-gone"]').exists()).toBe(true)
    await button(w, 'Read the folder again').trigger('click')
    expect(w.emitted('reread')).toHaveLength(1)
  })

  it('warns about duplicates and a mixed kind, and closes with Escape', async () => {
    const w = await mountPanel({ list: list({ duplicates: ['Toon'], channels: [{ id: 0, name: 'Toon', host: 'h', scheme: 'http' }, { id: 1, name: 'Radio X', host: 'h', scheme: 'http', radio: true }] }) })
    expect(w.find('[data-test="panel-duplicates"]').text()).toContain('Toon is in this folder from more than one provider')
    expect(w.text()).toContain('both TV and radio channels')
    await w.find('[role="dialog"]').trigger('keydown', { key: 'Escape' })
    expect(w.emitted('close')).toHaveLength(1)
  })

  it('says a folder stays linked to its bouquet, and a selection does not', async () => {
    const folder = await mountPanel()
    expect(folder.find('[data-test="panel-link-note"]').exists()).toBe(true)
    const selection = await mountPanel({ list: list({ folderId: 0 }) })
    expect(selection.find('[data-test="panel-link-note"]').exists()).toBe(false)
  })

  it('names the channels it left out, with the reason', async () => {
    const w = await mountPanel({ list: list({ leftOut: [{ name: 'Night', reason: 'adult' }] }) })
    expect(w.get('[data-test="panel-left-out"]').text()).toContain('1 channel excluded')
    expect(w.get('[data-test="panel-left-out"]').text()).toContain('Night · adult group, not for this profile')
  })
})
