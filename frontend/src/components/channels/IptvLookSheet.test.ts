import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import IptvLookSheet from './IptvLookSheet.vue'

const found = {
  channels: [
    {
      provider: 'netcast:one', channel: 'c1', name: 'Das Erste', group: 'DE',
      guide: { state: 'none' },
      twin: { suggested: { ref: '1:0:19:1', name: 'Das Erste HD', hd: true }, candidates: [{ ref: '1:0:19:1', name: 'Das Erste HD', hd: true }, { ref: '1:0:1:2', name: 'Das Erste' }] },
      picon: { has: false, candidates: [{ path: 'countries/germany/das-erste-de.png', name: 'das-erste-de', country: 'germany' }] },
    },
    {
      provider: 'netcast:one', channel: 'c2', name: 'Alpen Journal',
      guide: { state: 'ok', source: 'Guide A' },
      twin: { candidates: [] },
      picon: { has: true, candidates: [] },
    },
  ],
  missing: 1,
  guideLoading: false,
}
const lookAt = vi.fn(async (..._a: unknown[]) => found)
const planLook = vi.fn(async (..._a: unknown[]) => ({
  plan: {
    id: 'p1', action: 'channels.iptv.review', summary: 's', warnings: [], expiresAt: '2026-10-30T12:10:00Z',
    changes: [{ type: 'iptv.review.twin', after: { name: 'Das Erste', service: 'Das Erste HD' } }, { type: 'iptv.review.picon', after: { name: 'Das Erste', picture: 'countries/germany/das-erste-de.png' } }],
  },
}))
const apply = vi.fn(async (..._a: unknown[]) => undefined)
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    netcast: { lookAt: (...a: unknown[]) => lookAt(...a), planLook: (...a: unknown[]) => planLook(...a) },
    plans: { apply: (...a: unknown[]) => apply(...a) },
    channels: { logoPreview: async () => new Blob(['x'], { type: 'image/png' }) },
    health: async () => ({}),
  },
}))
vi.mock('@/composables/usePlanError', () => ({ usePlanError: () => ({ planErrorMessage: (e: { message?: string }) => `E:${e.message}` }) }))
vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: () => 'blob:x', revokeObjectURL: () => undefined }))

function mountIt() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  return mount(IptvLookSheet, {
    props: { rows: [{ provider: 'netcast:one', channel: 'c1' }, { provider: 'netcast:one', channel: 'c2' }] },
    global: { plugins: [i18n, createPinia()] },
    attachTo: document.body,
  })
}

describe('IptvLookSheet', () => {
  beforeEach(() => vi.clearAllMocks())

  it('looks at the selection, shows ✓ / ✗ and presets the suggestions, and saves nothing by itself', async () => {
    const w = mountIt()
    await flushPromises()
    expect(lookAt).toHaveBeenCalledWith([{ provider: 'netcast:one', channel: 'c1' }, { provider: 'netcast:one', channel: 'c2' }])
    expect(w.get('[data-test="look-summary"]').text()).toBe('1 of 2 channels have a programme.')
    const guides = w.findAll('[data-test="look-guide"]').map((g) => g.text())
    expect(guides).toEqual(['Programme ✗ none found', 'Programme ✓ Guide A'])
    expect((w.get('[data-test="look-twin"]').element as HTMLSelectElement).value).toBe('1:0:19:1')
    expect((w.get('[data-test="look-picon"]').element as HTMLSelectElement).value).toBe('countries/germany/das-erste-de.png')
    expect(w.text()).toContain('1 channel is no longer in its source')
    expect(planLook).not.toHaveBeenCalled()
    expect(apply).not.toHaveBeenCalled()
    w.unmount()
  })

  it('turns the choices into one plan, and applies it only on confirm', async () => {
    const w = mountIt()
    await flushPromises()
    await w.get('[data-test="look-preview"]').trigger('click')
    await flushPromises()
    expect(planLook).toHaveBeenCalledWith({
      twins: [{ provider: 'netcast:one', channel: 'c1', service: '1:0:19:1' }],
      picons: [{ provider: 'netcast:one', channel: 'c1', path: 'countries/germany/das-erste-de.png' }],
    })
    expect(apply).not.toHaveBeenCalled()
    expect(w.text()).toContain('Das Erste: show the guide of “Das Erste HD”')
    expect(w.text()).toContain('Das Erste: take the picture “das-erste-de”')
    await w.findAll('button').find((b) => b.text() === en.iptv.look.confirm)!.trigger('click')
    await flushPromises()
    expect(apply).toHaveBeenCalledWith('p1')
    expect(w.emitted('saved')).toBeTruthy()
    expect(w.find('[data-test="look-saved"]').exists()).toBe(true)
    w.unmount()
  })

  it('leaves out what is set to "Leave as it is"', async () => {
    const w = mountIt()
    await flushPromises()
    await w.get('[data-test="look-twin"]').setValue('')
    await w.get('[data-test="look-preview"]').trigger('click')
    await flushPromises()
    expect(planLook.mock.calls[0][0]).toMatchObject({ twins: [] })
    w.unmount()
  })

  it('says why when the look fails, and has no violations', async () => {
    const w = mountIt()
    await flushPromises()
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
    w.unmount()
    lookAt.mockRejectedValueOnce(new Error('down'))
    const failed = mountIt()
    await flushPromises()
    expect(failed.get('[role="alert"]').text()).toContain('E:down')
    failed.unmount()
  })
})
