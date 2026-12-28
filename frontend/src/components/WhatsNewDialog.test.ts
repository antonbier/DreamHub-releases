import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createRouter, createMemoryHistory } from 'vue-router'
import en from '@/locales/en.json'
import WhatsNewDialog from './WhatsNewDialog.vue'
import { SEEN_KEY } from '@/lib/whatsNew'
import { useWhatsNew } from '@/composables/useTour'

let version = '0.15.0'
vi.mock('@/api/client', () => ({ api: { health: async () => ({ version }) } }))

async function mountIt() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<i/>' } }] })
  const w = mount(WhatsNewDialog, { global: { plugins: [i18n, router] } })
  await flushPromises()
  return w
}

describe('WhatsNewDialog', () => {
  beforeEach(() => {
    localStorage.clear()
    version = '0.15.0'
  })

  it('says nothing on the first visit, only remembers the version', async () => {
    const w = await mountIt()
    expect(w.find('[data-test="whatsnew"]').exists()).toBe(false)
    expect(localStorage.getItem(SEEN_KEY)).toBe('0.15.0')
  })

  it('shows the release once after an update, and not again', async () => {
    localStorage.setItem(SEEN_KEY, '0.13.1')
    let w = await mountIt()
    expect(w.find('[data-test="whatsnew"]').text()).toContain('DreamHub on your TV')
    // The tail is folded until asked for.
    expect(w.find('[data-test="whatsnew"]').text()).not.toContain('Recordings as films and series')
    await w.find('[data-test="whatsnew-more"]').trigger('click')
    expect(w.find('[data-test="whatsnew"]').text()).toContain('Recordings as films and series')
    expect(w.find('[data-test="whatsnew"]').text()).toContain('On your TV')
    await w.find('[data-test="whatsnew-close"]').trigger('click')
    expect(w.find('[data-test="whatsnew"]').exists()).toBe(false)
    w = await mountIt()
    expect(w.find('[data-test="whatsnew"]').exists()).toBe(false)
  })

  it('opens again on request (profile menu), even when it was seen, and its link goes to the release page', async () => {
    localStorage.setItem(SEEN_KEY, '0.15.0')
    const w = await mountIt()
    expect(w.find('[data-test="whatsnew"]').exists()).toBe(false)
    useWhatsNew().open()
    await flushPromises()
    expect(w.find('[data-test="whatsnew"]').exists()).toBe(true)
    expect(w.find('[data-test="whatsnew-all"]').attributes('href')).toContain('DreamHub-releases/releases')
  })

  it('treats a release candidate like its release and shows nothing for a release without an entry', async () => {
    localStorage.setItem(SEEN_KEY, '0.13.1')
    version = '0.15.0~rc5'
    expect((await mountIt()).find('[data-test="whatsnew"]').exists()).toBe(true)
    localStorage.setItem(SEEN_KEY, '0.15.0')
    version = '0.15.0'
    expect((await mountIt()).find('[data-test="whatsnew"]').exists()).toBe(false)
  })

  it('closes on Esc wherever the focus is and gives the focus back', async () => {
    localStorage.setItem(SEEN_KEY, '0.13.1')
    document.body.innerHTML = '<button id="opener">menu</button>'
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<i/>' } }] })
    const opener = document.getElementById('opener') as HTMLElement
    opener.focus()
    const w = mount(WhatsNewDialog, { global: { plugins: [i18n, router] }, attachTo: document.body })
    await flushPromises()
    expect(w.find('[data-test="whatsnew"]').exists()).toBe(true)
    expect(document.activeElement).toBe(w.find('[data-test="whatsnew"]').element) // the top, not the last button
    opener.focus() // the focus slipped out of the dialog
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await flushPromises()
    expect(w.find('[data-test="whatsnew"]').exists()).toBe(false)
    expect(document.activeElement).toBe(opener)
    w.unmount()
  })
})
