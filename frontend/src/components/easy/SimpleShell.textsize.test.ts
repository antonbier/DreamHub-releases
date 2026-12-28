import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import SimpleShell from './SimpleShell.vue'
import { useTextSize } from '@/lib/textSize'

vi.mock('@/api/client', () => ({
  api: { library: { instances: async () => ({ instances: [] }) }, profiles: { setMySimple: async () => ({}), endSession: async () => undefined } },
}))
vi.mock('vue-router', () => ({
  RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
  RouterView: { template: '<div />' },
  useRoute: () => ({ path: '/easy/recordings' }),
  useRouter: () => ({ push: vi.fn() }),
}))

async function shell() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(SimpleShell, { global: { plugins: [i18n, pinia], stubs: { Icon: true, NowPlayingLine: true, ProfileAvatar: true } } })
  await flushPromises()
  return w
}
// happy-dom does not know the `zoom` property, so read what was written to the style attribute.
const zoomOf = (w: Awaited<ReturnType<typeof shell>>) => /zoom:\s*([\d.]+)/.exec(w.find('div.fixed').attributes('style') ?? '')?.[1] ?? ''

describe('Simple view: text size', () => {
  beforeEach(() => {
    localStorage.clear()
    useTextSize().set('normal')
  })

  it('keeps "A−" and "A+" in their order on a right-to-left page (R2-9-07)', async () => {
    const w = await shell()
    for (const label of ['Smaller text', 'Larger text']) expect(w.find(`button[aria-label="${label}"] [dir="ltr"]`).exists()).toBe(true)
  })

  it('is not zoomed at normal size', async () => {
    expect(zoomOf(await shell())).toBe('')
  })

  it('grows in two steps, shrinks back, and remembers the choice on the device', async () => {
    const w = await shell()
    await w.find('button[aria-label="Larger text"]').trigger('click')
    expect(zoomOf(w)).toBe('1.15')
    await w.find('button[aria-label="Larger text"]').trigger('click')
    expect(zoomOf(w)).toBe('1.3')
    expect(w.find('button[aria-label="Larger text"]').attributes('disabled')).toBeDefined() // the end
    expect(localStorage.getItem('dreamhub.textSize')).toBe('larger')
    await w.find('button[aria-label="Smaller text"]').trigger('click')
    expect(zoomOf(w)).toBe('1.15')
  })

  it('shrinks below normal in two steps and stops at the smallest', async () => {
    const w = await shell()
    expect(w.find('button[aria-label="Smaller text"]').attributes('disabled')).toBeUndefined()
    await w.find('button[aria-label="Smaller text"]').trigger('click')
    expect(zoomOf(w)).toBe('0.86')
    await w.find('button[aria-label="Smaller text"]').trigger('click')
    expect(zoomOf(w)).toBe('0.72')
    expect(w.find('button[aria-label="Smaller text"]').attributes('disabled')).toBeDefined()
    expect(localStorage.getItem('dreamhub.textSize')).toBe('smallest')
  })

  it('gives the profile name a least width, so it wraps to its own line instead of being squeezed (R2-9-08)', async () => {
    const w = await shell()
    expect(w.get('[data-test="profile-name"]').classes()).toContain('min-w-[7rem]')
  })
})
