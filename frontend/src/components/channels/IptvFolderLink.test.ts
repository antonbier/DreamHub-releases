import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import IptvFolderLink from './IptvFolderLink.vue'

const { FakeApiError } = vi.hoisted(() => ({
  FakeApiError: class extends Error {
    code: string
    constructor(code = '') {
      super(code)
      this.code = code
    }
  },
}))
let link: Record<string, unknown> = { linked: false, new: 0, removed: 0, changed: 0 }
const folderBouquet = vi.fn(async (..._a: unknown[]) => link)
const compare = vi.fn(async (..._a: unknown[]) => ({
  token: 'tok',
  source: { id: 7 },
  items: [
    { id: 0, action: 'gone', name: 'Old' },
    { id: 1, action: 'new', name: 'Fresh' },
  ],
  unchanged: 1,
  listSize: 2,
  truncated: false,
}))
const forget = vi.fn(async (..._a: unknown[]) => undefined)
const planCompare = vi.fn(async (..._a: unknown[]) => ({ plan: { id: 'p1', action: 'channels.iptv.compare', summary: 's', changes: [{ type: 'channel.remove', before: { name: 'Old' } }], warnings: [], expiresAt: '2026-10-30T12:10:00Z' } }))
const apply = vi.fn(async (..._a: unknown[]) => undefined)
vi.mock('@/api/client', () => ({
  ApiError: FakeApiError,
  api: {
    netcast: {
      folderBouquet: (...a: unknown[]) => folderBouquet(...a),
      compareFolderBouquet: (...a: unknown[]) => compare(...a),
      forgetFolderBouquet: (...a: unknown[]) => forget(...a),
      sourceBouquet: (...a: unknown[]) => folderBouquet(...a),
      compareSourceBouquet: (...a: unknown[]) => compare(...a),
      forgetSourceBouquet: (...a: unknown[]) => forget(...a),
    },
    channels: { planIptvCompare: (...a: unknown[]) => planCompare(...a) },
    plans: { apply: (...a: unknown[]) => apply(...a) },
    health: async () => ({}),
  },
}))
vi.mock('@/composables/usePlanError', () => ({ usePlanError: () => ({ planErrorMessage: (e: { code?: string }) => `E:${e.code}` }) }))

async function mountLink(reopen = vi.fn(async () => true), props: Record<string, unknown> = { folderId: 3 }) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(IptvFolderLink, { props: { ...props, reopen }, global: { plugins: [i18n, createPinia()] } })
  await flushPromises()
  return { w, reopen }
}
const button = (w: ReturnType<typeof mount>, label: string) => w.findAll('button').find((b) => b.text() === label)!

describe('IptvFolderLink', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    link = { linked: true, state: 'in_line', bouquet: 'Kids (TV)', new: 0, removed: 0, changed: 0 }
  })

  it('shows nothing for a folder that was never made into a bouquet', async () => {
    link = { linked: false, new: 0, removed: 0, changed: 0 }
    const { w } = await mountLink()
    expect(w.find('[data-test="folder-link"]').exists()).toBe(false)
  })

  it('says a bouquet is in line, and offers no way to bring it in line', async () => {
    const { w } = await mountLink()
    expect(w.get('[data-test="folder-link-state"]').text()).toBe('Bouquet “Kids (TV)”: in line')
    expect(w.find('[data-test="bring-in-line"]').exists()).toBe(false)
  })

  it('says what differs, compares, previews and applies', async () => {
    link = { linked: true, state: 'differs', bouquet: 'Kids (TV)', new: 2, removed: 1, changed: 0 }
    const { w } = await mountLink()
    expect(w.get('[data-test="folder-link-state"]').text()).toBe('Bouquet “Kids (TV)”: 2 new, 1 removed')
    await w.get('[data-test="bring-in-line"]').trigger('click')
    await flushPromises()
    expect(compare).toHaveBeenCalledWith(3)
    // what the list gained or lost is not ticked by itself
    expect(w.findAll('input[type="checkbox"]').every((c) => !(c.element as HTMLInputElement).checked)).toBe(true)
    await w.findAll('input[type="checkbox"]')[0].setValue(true)
    await w.get('[data-test="bring-review"]').trigger('click')
    await flushPromises()
    expect(planCompare).toHaveBeenCalledWith(7, 'tok', [0], false, false)
    expect(apply).not.toHaveBeenCalled() // the preview comes first
    await button(w, en.channels.iptv.sources.confirm).trigger('click')
    await flushPromises()
    expect(apply).toHaveBeenCalledWith('p1')
    expect(w.emitted('changed')).toHaveLength(1)
  })

  it('says when the status could not be loaded, keeps a loaded link, and retries (F-052)', async () => {
    folderBouquet.mockRejectedValueOnce(new Error('down'))
    const { w } = await mountLink()
    expect(w.get('[data-test="folder-link-failed"]').text()).toContain('could not be loaded')
    await w.get('[data-test="folder-link-retry"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="folder-link-failed"]').exists()).toBe(false)
    expect(w.get('[data-test="folder-link-state"]').text()).toContain('in line')
    // a later failed refresh keeps the link that was loaded and says it may be out of date
    folderBouquet.mockRejectedValueOnce(new Error('down'))
    await w.setProps({ version: 2 })
    await flushPromises()
    expect(w.find('[data-test="folder-link-state"]').exists()).toBe(true)
    expect(w.get('[data-test="folder-link-failed"]').text()).toContain('out of date')
  })

  it('lists every change of the preview, also past the twelfth (F-048)', async () => {
    link = { linked: true, state: 'differs', bouquet: 'Kids (TV)', new: 2, removed: 1, changed: 0 }
    planCompare.mockResolvedValueOnce({ plan: { id: 'p1', action: 'channels.iptv.compare', summary: 's', changes: Array.from({ length: 13 }, (_, i) => ({ type: 'channel.remove', before: { name: `Station ${i + 1}` } })), warnings: [], expiresAt: '2026-10-30T12:10:00Z' } })
    const { w } = await mountLink()
    await w.get('[data-test="bring-in-line"]').trigger('click')
    await flushPromises()
    await w.findAll('input[type="checkbox"]')[0].setValue(true)
    await w.get('[data-test="bring-review"]').trigger('click')
    await flushPromises()
    const shown = w.get('[data-test="plan-changes"]')
    expect(shown.findAll('p')).toHaveLength(13)
    expect(shown.text()).toContain('Station 13')
  })

  it('also puts the bouquet in the folder’s order, when only the order differs', async () => {
    link = { linked: true, state: 'differs', bouquet: 'Kids (TV)', new: 0, removed: 0, changed: 0, reorder: true }
    compare.mockResolvedValueOnce({ token: 'tok', source: { id: 7 }, items: [], unchanged: 2, listSize: 2, truncated: false })
    const { w } = await mountLink()
    expect(w.get('[data-test="folder-link-state"]').text()).toBe('Bouquet “Kids (TV)”: another order')
    await w.get('[data-test="bring-in-line"]').trigger('click')
    await flushPromises()
    // the panel stays open although nothing was added or removed
    expect(w.find('[data-test="bring-panel"]').exists()).toBe(true)
    await w.get('[data-test="bring-review"]').trigger('click')
    await flushPromises()
    expect(planCompare).toHaveBeenCalledWith(7, 'tok', [], false, true)
    expect(apply).not.toHaveBeenCalled()
    // leaving the order out leaves nothing to review
    await button(w, 'Cancel').trigger('click')
    await w.get('[data-test="bring-order"]').setValue(false)
    expect((w.get('[data-test="bring-review"]').element as HTMLButtonElement).disabled).toBe(true)
  })

  it('does not guess when a source is not open, and opens it on request', async () => {
    link = { linked: true, state: 'unknown', bouquet: 'Kids (TV)', new: 0, removed: 0, changed: 0, missing: ['Toon'], missingProviders: ['netcast:kodi'] }
    const { w, reopen } = await mountLink()
    expect(w.get('[data-test="folder-link-state"]').text()).toContain('not checked')
    await button(w, 'Open the sources').trigger('click')
    await flushPromises()
    expect(reopen).toHaveBeenCalledWith(['netcast:kodi'])
  })

  it('forgets the link only after asking', async () => {
    const { w } = await mountLink()
    await w.get('[data-test="forget-link"]').trigger('click')
    expect(forget).not.toHaveBeenCalled()
    await w.get('[data-test="forget-yes"]').trigger('click')
    await flushPromises()
    expect(forget).toHaveBeenCalledWith(3)
  })

  it('serves a whole source or one of its groups the same way', async () => {
    link = { linked: true, state: 'differs', bouquet: 'Films (TV)', new: 3, removed: 0, changed: 0, reorder: true }
    const { w } = await mountLink(undefined, { source: { provider: 'p:3', group: 'Films' } })
    expect(folderBouquet).toHaveBeenCalledWith('p:3', 'Films')
    expect(w.get('[data-test="folder-link-state"]').text()).toBe('Bouquet “Films (TV)”: 3 new, another order')
    await w.get('[data-test="bring-in-line"]').trigger('click')
    await flushPromises()
    expect(compare).toHaveBeenCalledWith('p:3', 'Films')
    // a source has no order of its own to put the bouquet in
    expect(w.find('[data-test="bring-order"]').exists()).toBe(false)
    await w.findAll('input[type="checkbox"]')[0].setValue(true)
    await w.get('[data-test="bring-review"]').trigger('click')
    await flushPromises()
    expect(planCompare).toHaveBeenCalledWith(7, 'tok', [0], false, true)
  })

  it('names the source, not the folder, when it cannot tell and when asking to forget', async () => {
    link = { linked: true, state: 'unknown', bouquet: 'Films (TV)', new: 0, removed: 0, changed: 0, missing: ['Pluto'], missingProviders: ['netcast:s1'] }
    const { w, reopen } = await mountLink(undefined, { source: { provider: 'netcast:s1' } })
    expect(w.get('[data-test="folder-link-state"]').text()).toBe('Bouquet “Films (TV)”: not checked, the source is not open.')
    await button(w, 'Open the sources').trigger('click')
    await flushPromises()
    expect(reopen).toHaveBeenCalledWith(['netcast:s1'])
    await w.get('[data-test="forget-link"]').trigger('click')
    expect(w.text()).toContain('Forget the link between this source and the bouquet?')
    await w.get('[data-test="forget-yes"]').trigger('click')
    await flushPromises()
    expect(forget).toHaveBeenCalledWith('netcast:s1', undefined)
  })

  it('has no accessibility violations, with the comparison open', async () => {
    link = { linked: true, state: 'differs', bouquet: 'Kids (TV)', new: 2, removed: 1, changed: 0 }
    const { w } = await mountLink()
    await w.get('[data-test="bring-in-line"]').trigger('click')
    await flushPromises()
    expect(await axeViolations(w.element)).toEqual([])
  })
})
