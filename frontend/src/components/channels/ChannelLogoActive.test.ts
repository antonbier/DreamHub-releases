import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import ChannelLogoActive from './ChannelLogoActive.vue'

const logoActive = vi.fn()
const reapplyLogos = vi.fn()
vi.mock('@/api/client', () => ({
  api: { channels: { logoActive: () => logoActive(), reapplyLogos: () => reapplyLogos() } },
}))

const mountIt = (locale = 'en') => mount(ChannelLogoActive, { global: { plugins: [createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de } })] } })
const set = { name: 'samplelogos6', path: '/data/piconpool/samplelogos6', source: 'gemini' }

beforeEach(() => vi.clearAllMocks())

describe('ChannelLogoActive', () => {
  it('names the set the TV shows and that only Gemini is verified', async () => {
    logoActive.mockResolvedValue({ set, local: true, applied: 2, missing: 0 })
    const w = mountIt()
    await flushPromises()
    expect(w.get('[data-test="logo-active-set"]').text()).toBe('Active on the TV: samplelogos6')
    expect(w.text()).toContain('Only the Gemini image is checked')
    expect(w.find('[data-test="logo-missing-line"]').exists()).toBe(false)
  })

  it('says it in German', async () => {
    logoActive.mockResolvedValue({ set, local: true, applied: 0, missing: 0 })
    const w = mountIt('de')
    await flushPromises()
    expect(w.get('[data-test="logo-active-set"]').text()).toBe('Am Fernseher aktiv: samplelogos6')
  })

  it('shows a quiet line with Apply again when the set lost pictures, and writes them again', async () => {
    logoActive.mockResolvedValue({ set, local: true, applied: 3, missing: 2 })
    reapplyLogos.mockResolvedValue({ written: 2 })
    const w = mountIt()
    await flushPromises()
    expect(w.get('[data-test="logo-missing-line"]').text()).toContain('2 pictures are missing')
    logoActive.mockResolvedValue({ set, local: true, applied: 3, missing: 0 })
    await w.get('[data-test="logo-reapply"]').trigger('click')
    await flushPromises()
    expect(reapplyLogos).toHaveBeenCalled()
    expect(w.text()).toContain('Written again: 2.')
    expect(w.find('[data-test="logo-missing-line"]').exists()).toBe(false)
  })

  it('says when there is no set, and when DreamHub is not on the box', async () => {
    logoActive.mockResolvedValue({ set: null, local: false, applied: 0, missing: 0 })
    const w = mountIt()
    await flushPromises()
    expect(w.find('[data-test="logo-active-none"]').exists()).toBe(true)
    logoActive.mockResolvedValue({ set, local: false, applied: 0, missing: 0 })
    const r = mountIt()
    await flushPromises()
    expect(r.find('[data-test="logo-remote"]').exists()).toBe(true)
    expect(r.find('[data-test="logo-missing-line"]').exists()).toBe(false)
  })
})
