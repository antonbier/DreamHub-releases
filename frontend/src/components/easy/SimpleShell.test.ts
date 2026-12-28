import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import SimpleShell from './SimpleShell.vue'
import { resetLibrary } from '@/composables/useLibrary'
import { useHelp } from '@/composables/useHelp'

let plexConfigured = false
let jellyfinConfigured = false

vi.mock('@/api/client', () => ({
  api: {
    library: { instances: async () => ({ instances: [...(plexConfigured ? [{ id: 'p1', kind: 'plex' }] : []), ...(jellyfinConfigured ? [{ id: 'j1', kind: 'jellyfin' }] : [])] }) },
    profiles: { setMySimple: async () => ({}), endSession: async () => undefined },
  },
}))
vi.mock('vue-router', () => ({
  RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
  RouterView: { template: '<div />' },
  useRoute: () => ({ path: '/easy/recordings' }),
  useRouter: () => ({ push: vi.fn() }),
}))

async function shell() {
  resetLibrary()
  const pinia = createPinia()
  setActivePinia(pinia)
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(SimpleShell, { global: { plugins: [i18n, pinia], stubs: { Icon: true, NowPlayingLine: true, ProfileAvatar: true, HelpPanel: { template: '<aside data-test="help-panel" />' } } } })
  await flushPromises()
  return w
}

describe('Simple view: the bottom bar', () => {
  beforeEach(() => {
    plexConfigured = false
    jellyfinConfigured = false
  })

  it('has recordings, TV and remote', async () => {
    const links = (await shell()).findAll('nav a').map((a) => a.text())
    expect(links).toEqual(['Recordings', 'TV', 'Remote'])
  })

  it('adds Films only when Plex is connected', async () => {
    plexConfigured = true
    const links = (await shell()).findAll('nav a').map((a) => a.text())
    expect(links).toEqual(['Recordings', 'TV', 'Films', 'Remote'])
  })

  it('adds Films when only Jellyfin / Emby is connected', async () => {
    jellyfinConfigured = true
    const links = (await shell()).findAll('nav a').map((a) => a.text())
    expect(links).toEqual(['Recordings', 'TV', 'Films', 'Remote'])
  })
})

// R3-6-03: someone stuck in the simple view reaches the guide without
// leaving it.
describe('Simple view: Help', () => {
  it('has a Help button that opens the guide beside the page', async () => {
    const w = await shell()
    useHelp().close()
    expect(w.find('[data-test="help-panel"]').exists()).toBe(true)
    const b = w.find('[data-test="easy-help"]')
    expect(b.text()).toBe(en.help.toggle)
    await b.trigger('click')
    expect(useHelp().isOpen.value).toBe(true)
    expect(b.attributes('aria-expanded')).toBe('true')
    useHelp().close()
  })

  it('lets the bottom bar shrink to the screen: columns may be narrower than a long word, which is hyphenated', async () => {
    const nav = (await shell()).find('nav')
    expect(nav.attributes('style')).toContain('minmax(0, 1fr)')
    expect(nav.find('a span').classes()).toEqual(expect.arrayContaining(['hyphens-auto', 'break-words']))
  })
})
