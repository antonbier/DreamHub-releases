import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import IptvRepoPicker from './IptvRepoPicker.vue'

const listGithub = vi.fn(async (_a: string) => ({ repo: 'a/b', ref: 'main', dir: '', files: [], dirs: [] }))
vi.mock('@/api/client', () => ({ api: { channels: { listGithub: (a: string) => listGithub(a) } } }))

const mountIt = () => {
  setActivePinia(createPinia())
  const i18n = createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false, messages: { en: {} } })
  return mount(IptvRepoPicker, { global: { plugins: [i18n] } })
}

describe('IptvRepoPicker', () => {
  it('holds no <form> of its own (it sits inside the add form; forms must not nest)', () => {
    expect(mountIt().find('form').exists()).toBe(false)
  })

  it('lists the files on Enter and on the button, without submitting a surrounding form', async () => {
    const w = mountIt()
    await w.find('input').setValue('https://github.com/a/b')
    await w.find('input').trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(listGithub).toHaveBeenCalledWith('https://github.com/a/b')
    listGithub.mockClear()
    await w.find('button[type="button"]').trigger('click')
    expect(listGithub).toHaveBeenCalledTimes(1)
  })
})
