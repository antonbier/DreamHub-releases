import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { reactive, ref } from 'vue'
import en from '@/locales/en.json'
import SeerrConnectionTest from './SeerrConnectionTest.vue'

const requestTest = vi.fn()
vi.mock('@/api/client', () => ({ api: { library: { requestTest: (...a: unknown[]) => requestTest(...a) } } }))

const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
const section = { id: 'jellyseerr', fields: [] } as never
function form(saveSection = vi.fn()) {
  return { drafts: reactive({ 'jellyseerr.url': 'http://x', 'jellyseerr.apiKey': 'k' }), savingSection: ref(''), saveSection } as never
}
const mountIt = (f: never, dirty = false) => mount(SeerrConnectionTest, { props: { section, form: f, dirty }, global: { plugins: [i18n] } })

describe('SeerrConnectionTest', () => {
  beforeEach(() => vi.clearAllMocks())

  it('tests the saved settings and words each answer', async () => {
    const w = mountIt(form())
    for (const [answer, text] of [
      [{ ok: true, code: 'ok', version: '2.1.0' }, 'Connected. Jellyseerr 2.1.0.'],
      [{ ok: false, code: 'unauthorized' }, 'rejects this key'],
      [{ ok: false, code: 'unreachable' }, 'does not answer at this address'],
      [{ ok: false, code: 'not_configured' }, 'Enter the address'],
    ] as const) {
      requestTest.mockResolvedValueOnce(answer)
      await w.get('[data-testid=seerr-test-button]').trigger('click')
      await flushPromises()
      expect(w.get('[data-testid=seerr-test-result]').text()).toContain(text)
    }
    expect(w.get('[data-testid=seerr-test-button]').text()).toBe('Test connection')
  })

  it('saves unsaved changes first, and does not test when the save fails', async () => {
    const save = vi.fn().mockResolvedValue(undefined)
    const w = mountIt(form(save), true)
    expect(w.get('[data-testid=seerr-test-button]').text()).toBe('Save and test')
    requestTest.mockResolvedValue({ ok: true, code: 'ok' })
    await w.get('[data-testid=seerr-test-button]').trigger('click')
    await flushPromises()
    expect(save).toHaveBeenCalledOnce()
    expect(requestTest).toHaveBeenCalledOnce()

    const failing = mountIt(form(vi.fn().mockRejectedValue(new Error('field'))), true)
    await failing.get('[data-testid=seerr-test-button]').trigger('click')
    await flushPromises()
    expect(requestTest).toHaveBeenCalledOnce()
    expect(failing.find('[data-testid=seerr-test-result]').exists()).toBe(false)
  })

  it('says unreachable when the request itself fails', async () => {
    requestTest.mockRejectedValue(new Error('network'))
    const w = mountIt(form())
    await w.get('[data-testid=seerr-test-button]').trigger('click')
    await flushPromises()
    expect(w.get('[data-testid=seerr-test-result]').text()).toContain('does not answer')
  })
})
