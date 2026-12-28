import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import ScreenView from './ScreenView.vue'

let resolveShot: (b: Blob) => void = () => {}
const screenshot = vi.fn(() => new Promise<Blob>((r) => (resolveShot = r)))

vi.mock('@/api/client', () => ({ api: { control: { screenshot: () => screenshot() } } }))

describe('ScreenView', () => {
  afterEach(() => vi.restoreAllMocks())

  it('drops a capture that arrives after the view was left', async () => {
    const create = vi.fn(() => 'blob:x')
    vi.stubGlobal('URL', { createObjectURL: create, revokeObjectURL: vi.fn() })
    setActivePinia(createPinia())
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const w = mount(ScreenView, { global: { plugins: [i18n], stubs: { Icon: true } } })
    await flushPromises()
    expect(screenshot).toHaveBeenCalledTimes(1)
    w.unmount()
    resolveShot(new Blob(['x']))
    await flushPromises()
    // Without the guard the object URL is made and never revoked.
    expect(create).not.toHaveBeenCalled()
    vi.unstubAllGlobals()
  })

  // W23: the refresh button is a comfortable touch target.
  it('makes the refresh button 44 px', async () => {
    setActivePinia(createPinia())
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const w = mount(ScreenView, { global: { plugins: [i18n], stubs: { Icon: true } } })
    const b = w.get(`button[aria-label="${en.control.screenshot.refresh}"]`)
    expect(b.classes()).toEqual(expect.arrayContaining(['h-11', 'w-11']))
    w.unmount()
  })
})
