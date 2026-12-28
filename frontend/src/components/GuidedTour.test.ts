import { describe, expect, it } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createRouter, createMemoryHistory } from 'vue-router'
import en from '@/locales/en.json'
import GuidedTour from './GuidedTour.vue'
import { useTour } from '@/composables/useTour'

async function mountTour() {
  document.body.innerHTML = '<nav><a href="/media">Rec</a><a href="/stream">TV</a></nav>'
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<i/>' } }] })
  await router.push('/')
  const w = mount(GuidedTour, { global: { plugins: [i18n, router] }, attachTo: document.body })
  return { w, router }
}

describe('GuidedTour', () => {
  it('is closed until started, visits only reachable pages and can be ended at any step', async () => {
    const { w, router } = await mountTour()
    const tour = useTour()
    expect(w.find('[data-test="tour"]').exists()).toBe(false)
    tour.start()
    await flushPromises()
    expect(w.find('[data-test="tour"]').text()).toContain('Step 1 of 3') // start page, recordings, live TV
    await w.find('[data-test="tour-next"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/media')
    expect(document.querySelector('a[href="/media"]')?.hasAttribute('data-tour-target')).toBe(true)
    await w.find('[data-test="tour-end"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="tour"]').exists()).toBe(false)
    expect(document.querySelector('[data-tour-target]')).toBeNull()
    w.unmount()
  })

  it('ends on Esc wherever the focus is (a step moves to another page, the card loses it)', async () => {
    const { w } = await mountTour()
    useTour().start()
    await flushPromises()
    await w.find('[data-test="tour-next"]').trigger('click')
    await flushPromises()
    ;(document.querySelector('nav a') as HTMLElement).focus()
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await flushPromises()
    expect(w.find('[data-test="tour"]').exists()).toBe(false)
    w.unmount()
  })

  describe('follows real route changes (W55)', () => {
    const progress = (w: Awaited<ReturnType<typeof mountTour>>['w']) => w.find('[data-test="tour"]').text()

    it('browser Back to an earlier step\'s page moves the card and the highlight there', async () => {
      const { w, router } = await mountTour()
      useTour().start()
      await flushPromises()
      await w.find('[data-test="tour-next"]').trigger('click') // /media
      await flushPromises()
      await w.find('[data-test="tour-next"]').trigger('click') // /stream
      await flushPromises()
      expect(progress(w)).toContain('Step 3 of 3')
      router.back()
      await flushPromises()
      expect(router.currentRoute.value.path).toBe('/media')
      expect(progress(w)).toContain('Step 2 of 3')
      expect(document.querySelector('a[href="/media"]')?.hasAttribute('data-tour-target')).toBe(true)
      expect(document.querySelector('a[href="/stream"]')?.hasAttribute('data-tour-target')).toBe(false)
      router.forward()
      await flushPromises()
      expect(progress(w)).toContain('Step 3 of 3')
      expect(document.querySelector('a[href="/stream"]')?.hasAttribute('data-tour-target')).toBe(true)
      w.unmount()
    })

    it('a page that is not a step ends the tour, and so does a page of a profile with fewer pages', async () => {
      const { w, router } = await mountTour()
      useTour().start()
      await flushPromises()
      await w.find('[data-test="tour-next"]').trigger('click')
      await flushPromises()
      await router.push('/settings') // not in this profile's menu, so not a step
      await flushPromises()
      expect(w.find('[data-test="tour"]').exists()).toBe(false)
      expect(document.querySelector('[data-tour-target]')).toBeNull()
      w.unmount()
    })

    it('the tour\'s own buttons, a sub-page of the step and a query change keep the step', async () => {
      const { w, router } = await mountTour()
      useTour().start()
      await flushPromises()
      await w.find('[data-test="tour-next"]').trigger('click')
      await flushPromises()
      await router.push({ path: '/media', query: { dir: '/x/' } })
      await flushPromises()
      expect(progress(w)).toContain('Step 2 of 3')
      await w.find('[data-test="tour-back"]').trigger('click')
      await flushPromises()
      expect(progress(w)).toContain('Step 1 of 3')
      expect(router.currentRoute.value.path).toBe('/')
      w.unmount()
    })
  })
})
