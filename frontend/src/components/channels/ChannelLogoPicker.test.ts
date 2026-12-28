import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import ChannelLogoPicker from './ChannelLogoPicker.vue'

const uploadLogo = vi.fn()
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    channels: {
      logoSets: async () => ({ sets: [], custom: false, identity: 'tuner' }),
      uploadLogo: (...a: unknown[]) => uploadLogo(...a),
      searchLogos: vi.fn(),
      logoPreview: async () => new Blob(),
      piconInSet: async () => new Blob(),
    },
  },
}))

async function pick(w: ReturnType<typeof mountPicker>) {
  const input = w.get('input[type="file"]')
  Object.defineProperty(input.element, 'files', { value: [new File(['x'], 'a.png')], configurable: true })
  await input.trigger('change')
  await flushPromises()
}

function mountPicker(locale: 'en' | 'de' = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de } })
  return mount(ChannelLogoPicker, { props: { channel: { ref: '1:0:1:0:0:0:0:0:0:0:', name: 'ATV' } }, global: { plugins: [i18n], stubs: { ChannelLogo: true, LogoThumb: true } } })
}

describe('ChannelLogoPicker', () => {
  it('says where the online search looks and that it only runs on a tap', async () => {
    const w = mountPicker()
    await flushPromises()
    const note = w.get('[data-test="logo-online-note"]').text()
    expect(note).toContain('GitHub')
    expect(note).toContain('only when you tap Search')
  })

  it('says it in German too', async () => {
    const w = mountPicker('de')
    await flushPromises()
    expect(w.get('[data-test="logo-online-note"]').text()).toContain('nur, wenn du auf Suchen tippst')
  })

  it('says the picture is also in the TV\'s set, and that the TV shows it after a restart for channels it already showed', async () => {
    uploadLogo.mockResolvedValue({ saved: true, applied: 'written', set: 'tvset', identity: 'tuner' })
    const w = mountPicker()
    await flushPromises()
    await pick(w)
    expect(w.get('[data-test="logo-applied"]').text()).toContain('“tvset”')
    expect(w.get('[data-test="logo-restart"]').text()).toContain('only after the TV software restarts')
    expect(w.find('[data-test="logo-identity"]').exists()).toBe(false)
  })

  it('offers an identity of its own for an entry without one, and says so', async () => {
    uploadLogo.mockResolvedValue({ saved: true, applied: 'shared', set: 'tvset', identity: 'shared' })
    const w = mountPicker()
    await flushPromises()
    await pick(w)
    expect(w.get('[data-test="logo-applied"]').text()).toContain('no identity of its own')
    expect(w.find('[data-test="logo-restart"]').exists()).toBe(false)
    await w.get('[data-test="logo-identity"]').trigger('click')
    expect(w.emitted('identity')).toHaveLength(1)
  })

  it('says a remote box keeps its own pictures, and what a twin means', async () => {
    uploadLogo.mockResolvedValueOnce({ saved: true, applied: 'remote', set: '', identity: 'tuner' })
    const w = mountPicker()
    await flushPromises()
    await pick(w)
    expect(w.get('[data-test="logo-applied"]').text()).toContain("isn't running on this box")
    uploadLogo.mockResolvedValueOnce({ saved: true, applied: 'twin', set: 'tvset', identity: 'twin' })
    await pick(w)
    expect(w.get('[data-test="logo-applied"]').text()).toContain('can’t use a separate logo')
  })

  it('says a refused picture in the interface language, not in the backend’s English', async () => {
    const { ApiError } = await import('@/api/client')
    uploadLogo.mockRejectedValueOnce(Object.assign(new (ApiError as unknown as new () => Error)(), { code: 'logo_invalid', message: "that isn't a usable picture" }))
    const w = mountPicker('de')
    await flushPromises()
    await pick(w)
    expect(w.get('[role="alert"]').text()).toContain('kein brauchbares Bild')
  })
})
