import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import ChannelActions from './ChannelActions.vue'

const zap = vi.fn(async () => ({}))
vi.mock('@/api/client', () => ({ api: { control: { zap: (...a: unknown[]) => zap(...(a as [])) } } }))

function mountIt() {
  return mount(ChannelActions, {
    props: { channel: { serviceReference: '1:0:19:1:1:1:C00000:0:0:0:', serviceName: 'Das Erste HD' }, nowTitle: 'Tagesschau', showProgramme: true },
    slots: { default: 'Das Erste HD' },
    attachTo: document.body,
    global: { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en } }), createPinia()], stubs: { RouterLink: true } },
  })
}

describe('ChannelActions', () => {
  it('a click opens a panel and switches nothing', async () => {
    zap.mockClear()
    const w = mountIt()
    await w.get('button').trigger('click')
    expect(document.body.textContent).toContain('Change channel on the box')
    expect(document.body.textContent).toContain('Tagesschau')
    expect(zap).not.toHaveBeenCalled()
    w.unmount()
  })

  it('switching is a second, explicit click; the programme choice is emitted', async () => {
    zap.mockClear()
    const w = mountIt()
    await w.get('button').trigger('click')
    const buttons = Array.from(document.body.querySelectorAll<HTMLButtonElement>('[role=dialog] button'))
    buttons[0].click()
    await flushPromises()
    expect(zap).toHaveBeenCalledWith('1:0:19:1:1:1:C00000:0:0:0:')
    buttons[1].click()
    await flushPromises()
    expect(w.emitted('programme')).toHaveLength(1)
    w.unmount()
  })
})
