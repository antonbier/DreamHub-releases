import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createPinia } from 'pinia'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import { defineComponent, h } from 'vue'
import en from '@/locales/en.json'
import SettingsView from './SettingsView.vue'
import type { SettingSection } from '@/api/types'

// The settings page: six groups of folding cards (src/lib/settingsTabs.ts); the
// old tab addresses and #sections still land on the right group and card.

const field = (key: string, label: string, type = 'string', extra: object = {}) => ({ key, type, scope: 'global', label, hasValue: false, isDefault: true, value: type === 'bool' ? true : '', ...extra })
const sec = (id: string, tab: string, fields: unknown[]) => ({ id, label: `settings.${id}`, tab, fields }) as unknown as SettingSection

const sections: SettingSection[] = [
  sec('general', 'general', [field('general.language', 'settings.general.language')]),
  sec('webcontrol', 'general', [field('webcontrol.url', 'settings.webcontrol.url')]),
  sec('tmdb', 'library', [field('tmdb.apiKey', 'settings.tmdb.apiKey', 'secret')]),
  sec('omdb', 'library', [field('omdb.apiKey', 'settings.omdb.apiKey', 'secret')]),
  sec('plex', 'library', [field('plex.url', 'settings.plex.url')]),
  sec('auth', 'access', [field('auth.enabled', 'settings.auth.enabled', 'bool', { value: false }), field('auth.username', 'settings.auth.username'), field('auth.password', 'settings.auth.password', 'password')]),
  sec('network', 'access', [field('network.allowedHosts', 'settings.network.allowedHosts')]),
  sec('mcp', 'ai', [field('mcp.enabled', 'settings.mcp.enabled', 'bool')]),
  // The real TV section: its six fields are all hidden (the card edits them itself).
  sec('tv', 'tv', [field('tv.profile', 'settings.tv.profile', 'int', { value: 0, hidden: true }), field('tv.autoSignIn', 'settings.tv.autoSignIn', 'bool', { hidden: true })]),
  sec('library', 'library', [field('library.sourcePreference', 'settings.library.sourcePreference', 'enum', { value: 'auto', options: ['auto', 'box_first', 'server_first'] })]),
]

let updateImpl: (values: Record<string, unknown>) => Promise<{ sections: SettingSection[] }> = async () => ({ sections })

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    settings: { get: async () => ({ sections }), update: async (values: Record<string, unknown>) => updateImpl(values) },
    connectors: async () => ({ connectors: [{ id: 'serienrecorder', state: 'ok' }] }),
  },
}))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))

async function open(path: string) {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/settings/:tab?', component: SettingsView }, { path: '/other', component: { render: () => h('p', 'other') } }] })
  await router.push(path)
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const w = mount(defineComponent({ render: () => h(RouterView) }), { global: { plugins: [router, i18n, createPinia()], stubs: { LibraryServersPanel: true, ApiTokensPanel: true, PushPanel: true, InstallPanel: true, SecureConnectionPanel: true, BackupPanel: true, TakeoverIncoming: true, AboutPanel: true, MyPinPanel: true, ProfilesPanel: true, BoxesPanel: true } } })
  await flushPromises()
  await flushPromises()
  return { w, router }
}

const cardIds = (w: ReturnType<typeof mount>) => w.findAll('section[id]').map((s) => s.attributes('id'))

describe('Settings page', () => {
  beforeEach(() => window.scrollTo?.(0, 0))

  it('lists six groups and shows the first one with its first card open', async () => {
    const { w } = await open('/settings')
    const nav = w.find('nav[aria-label]')
    for (const g of ['General', 'Recordings & library', 'Connections & services', 'TV', 'Access & profiles', 'Boxes', 'System & backup']) expect(nav.text()).toContain(g)
    expect(cardIds(w)).toEqual(['general', 'install'])
    expect(w.find('#general').attributes('data-open')).toBe('true')
    expect(w.find('#setting-general\\.language').exists()).toBe(true)
    // The card says what is set while it is closed too.
    expect(w.find('#general').text()).toContain('Language')
  })

  it('puts the box login under Boxes, which is always there', async () => {
    const { w } = await open('/settings/boxes')
    expect(cardIds(w)).toEqual(['boxes', 'webcontrol'])
    expect(w.find('boxes-panel-stub').exists()).toBe(true)
  })

  it('shows servers, the title-info sources merged in one card and the source preference', async () => {
    const { w } = await open('/settings/media')
    expect(cardIds(w)).toEqual(['library', 'tmdb'])
    // The servers card is big, so it is closed until asked for: preference, series line, servers panel.
    await w.find('#library button').trigger('click')
    expect(w.find('p#seriesSource').text()).toContain('SerienRecorder on this box')
    expect(w.find('library-servers-panel-stub').exists()).toBe(true)
    expect(w.find('#tmdb').text()).toContain('Title info')
    // Each provider is named in the card, with its own key field and where to get the key (nothing folded away).
    await w.find('#tmdb button').trigger('click')
    const text = w.find('#tmdb').text()
    for (const name of ['TMDB', 'OMDb']) expect(text).toContain(name)
    expect(w.find('#setting-omdb\\.apiKey').exists()).toBe(true)
    expect(w.find('#omdb').exists()).toBe(true)
    expect(w.findAll('#tmdb a[href^="https://"]').map((a) => a.attributes('href'))).toEqual(expect.arrayContaining(['https://www.omdbapi.com/apikey.aspx']))
  })

  it.each([
    ['/settings/library', '/settings/media'],
    ['/settings/recordings', '/settings/media'],
    ['/settings/ai', '/settings/services'],
    ['/settings/notifications', '/settings/services'],
    ['/settings/profiles', '/settings/access'],
    ['/settings/services#plex', '/settings/services#plex'],
  ])('the old address %s lands on %s', async (from, to) => {
    const { router } = await open(from)
    expect(router.currentRoute.value.fullPath).toBe(to === '/settings/services#plex' ? '/settings/media#plex' : to)
  })

  it('/settings#tmdb lands on the group and opens the card', async () => {
    const { w, router } = await open('/settings#tmdb')
    expect(router.currentRoute.value.fullPath).toBe('/settings/media#tmdb')
    expect(w.find('#tmdb').attributes('data-open')).toBe('true')
    expect(w.find('#setting-tmdb\\.apiKey').exists()).toBe(true)
  })

  it('opens the card of an old section that is part of another card', async () => {
    const { w } = await open('/settings/media#plex')
    expect(w.find('#library').attributes('data-open')).toBe('true')
  })

  it('shows the sign-in name and password only once sign-in is required', async () => {
    const { w } = await open('/settings/access#auth')
    expect(w.find('#setting-auth\\.enabled').exists()).toBe(true)
    expect(w.find('#setting-auth\\.username').exists()).toBe(false)
    await w.find('#setting-auth\\.enabled').trigger('click')
    expect(w.find('#setting-auth\\.username').exists()).toBe(true)
    expect(w.find('#setting-auth\\.password').exists()).toBe(true)
  })

  it('keeps the allowed host names in a closed card, after the usual ones', async () => {
    const { w } = await open('/settings/access')
    const ids = cardIds(w)
    expect(ids).toEqual(['profiles', 'auth', 'tokens', 'network', 'secure'])
    expect(w.find('#network').attributes('data-open')).toBe('false')
  })

  it('has the TV in a group of its own, found by searching "tv", and the assistant switch with the services', async () => {
    const { w } = await open('/settings/services')
    expect(cardIds(w)).toEqual(['mcp'])
    const tv = await open('/settings/tv')
    expect(tv.w.find('nav[aria-label]').text()).toContain('TV')
    // The TV card has only hidden schema fields (it edits them itself) and is open at once.
    expect(cardIds(tv.w)).toEqual(['tv'])
    expect(tv.w.find('#tv').attributes('data-open')).toBe('true')
    expect(tv.w.find('[data-testid="tv-card"]').exists()).toBe(true)
    await tv.w.find('[data-test="settings-search"]').setValue('tv')
    expect(tv.w.find('[data-test="settings-results"]').text()).toContain('TV')
    expect((await open('/settings/access')).w.find('#mcp').exists()).toBe(false)
  })

  it('the old /settings/tv address is still the TV', async () => {
    const { router } = await open('/settings/tv')
    expect(router.currentRoute.value.path).toBe('/settings/tv')
  })

  it('searches groups, cards and fields, and a hit opens the field', async () => {
    const { w, router } = await open('/settings')
    await w.find('[data-test="settings-search"]').setValue('language')
    const links = w.findAll('[data-test="settings-results"] a')
    const hit = links.at(-1)!
    expect(links.length).toBeGreaterThan(1)
    await hit.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/settings/general#setting-general.language')
    await w.find('[data-test="settings-search"]').setValue('zzz-nothing')
    expect(w.find('[data-test="settings-results"]').text()).toContain('Nothing found')
  })

  // W24: the simple view has no field of its own; the search leads to the profiles card and says where to choose it.
  it('finds the simple view and leads to the profiles card', async () => {
    const { w, router } = await open('/settings')
    await w.find('[data-test="settings-search"]').setValue('simple view')
    const hit = w.findAll('[data-test="settings-results"] a').find((a) => a.text().includes('When editing a profile'))!
    expect(hit).toBeTruthy()
    await hit.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/settings/access#profiles')
  })

  it('shows a bar that sticks to the bottom while something is unsaved, and discards from it', async () => {
    const { w } = await open('/settings/general')
    expect(w.find('[data-test="save-bar"]').exists()).toBe(false)
    await w.find('#setting-general\\.language').setValue('de')
    expect(w.find('[data-test="save-bar"]').text()).toContain('1 card with unsaved changes')
    expect(w.find('[data-test="group-general"]').text()).toContain('Unsaved changes')
    await w.find('[data-test="discard-all"]').trigger('click')
    expect(w.find('[data-test="save-bar"]').exists()).toBe(false)
  })

  it('asks in its own dialog before leaving with unsaved changes', async () => {
    const { w, router } = await open('/settings/general')
    await w.find('#setting-general\\.language').setValue('de')
    const going = router.push('/other')
    await flushPromises()
    expect(w.find('[data-test="leave-dialog"]').exists()).toBe(true)
    await w.find('[data-test="leave-stay"]').trigger('click')
    await going
    expect(router.currentRoute.value.path).toBe('/settings/general')
    const again = router.push('/other')
    await flushPromises()
    await w.find('[data-test="leave-go"]').trigger('click')
    await again
    expect(router.currentRoute.value.path).toBe('/other')
  })

  // Review of 2026-12-06 (UX): after a partial Save all the person had to work out from
  // what vanished from the bar which section had taken effect.
  describe('Save all with one section refused', () => {
    it('says which cards were saved and which were not, and offers to retry the failed ones', async () => {
      // two cards of the Media group: the title-info sources (refused) and the library preference (saved)
      updateImpl = async (values) => {
        if ('tmdb.apiKey' in values) throw new Error('refused')
        return { sections }
      }
      const { w } = await open('/settings/media#tmdb')
      await w.find('#setting-tmdb\\.apiKey').setValue('a-key')
      await w.find('#library button').trigger('click') // open the library card
      await flushPromises()
      await w.find('#setting-library\\.sourcePreference').setValue('server_first')
      await w.find('[data-test="save-all"]').trigger('click')
      await flushPromises()
      await flushPromises()
      const msg = w.find('[data-test="save-failed"]').text()
      expect(msg).toMatch(/^Saved: .+\. Not saved: .+\./)
      expect(msg).not.toMatch(/Saved: [^.]*\. Not saved: [^.]*Saved/) // each card named on its own side
      expect(w.find('[data-test="save-all"]').text()).toBe('Retry failed changes')
    })

    it('keeps the plain wording when nothing could be saved', async () => {
      updateImpl = async () => {
        throw new Error('refused')
      }
      const { w } = await open('/settings/media#tmdb')
      await w.find('#setting-tmdb\\.apiKey').setValue('a-key')
      await w.find('[data-test="save-all"]').trigger('click')
      await flushPromises()
      await flushPromises()
      expect(w.find('[data-test="save-failed"]').text()).toBe('Some changes could not be saved; the marked fields say why.')
    })
  })
})
