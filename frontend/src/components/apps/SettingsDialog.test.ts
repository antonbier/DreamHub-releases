import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import SettingsDialog from './SettingsDialog.vue'

function mountDialog() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  return mount(SettingsDialog, {
    props: { title: 'Package settings' },
    slots: { default: '<button id="inner">Inner</button>' },
    attachTo: document.body,
    global: { plugins: [i18n] },
  })
}

describe('SettingsDialog (F-074)', () => {
  it('keeps Tab and Shift+Tab inside the dialog', async () => {
    const w = mountDialog()
    const close = w.find('button').element as HTMLElement
    const inner = w.find('#inner').element as HTMLElement
    expect(document.activeElement).toBe(close)
    close.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', shiftKey: true, bubbles: true, cancelable: true }))
    expect(document.activeElement).toBe(inner)
    inner.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true }))
    expect(document.activeElement).toBe(close)
    w.unmount()
  })

  it.each(['escape', 'button'])('closes by %s and returns focus to the opener', async (how) => {
    const opener = document.createElement('button')
    document.body.appendChild(opener)
    opener.focus()
    const w = mountDialog()
    if (how === 'escape') document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    else await w.find('button').trigger('click')
    expect(w.emitted('close')).toHaveLength(1)
    w.unmount()
    expect(document.activeElement).toBe(opener)
    opener.remove()
  })
})
