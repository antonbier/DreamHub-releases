import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { axeViolations } from '@/test/axe'
import en from '@/locales/en.json'
import { iptvQuery, isOldIptvLink } from '@/lib/iptvLinks'
import IptvHubView from './IptvHubView.vue'

enableAutoUnmount(afterEach)

let manage = true
let playlists = 0
let netcast = { available: false, installed: false, sources: [] as unknown[] }
let providersPending: Promise<void> | undefined
let providersFail = false
let netcastFail = false

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    channels: {
      iptvProviders: async () => {
        await providersPending
        if (providersFail) throw new Error('down')
        return { providers: Array.from({ length: playlists }, (_, i) => ({ id: i + 1, ref: `p:${i + 1}`, kind: 'playlist', name: 'L', address: 'http://x' })) }
      },
    },
    netcast: {
      sources: async () => {
        if (netcastFail) throw new Error('down')
        return netcast
      },
    },
  },
}))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => manage }) }))

async function mountAt(url: string, attachTo?: HTMLElement) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/iptv', beforeEnter: (to) => (isOldIptvLink(to.query) ? { path: '/iptv', query: iptvQuery(to.query), replace: true } : undefined), component: IptvHubView }],
  })
  await router.push(url)
  const w = mount(IptvHubView, {
    attachTo,
    global: { plugins: [i18n, pinia, router], stubs: { Icon: true, HubStatusBanner: true, VavooProxyLine: { template: '<div data-test="vavoo-line-stub" />' }, IptvAddSource: { template: '<div role="dialog" />' }, IptvChannels: { template: '<div data-test="channels" />' } } },
  })
  await flushPromises()
  return Object.assign(w, { router })
}

describe('IPTV shell', () => {
  beforeEach(() => {
    manage = true
    playlists = 0
    netcast = { available: false, installed: false, sources: [] }
    providersPending = undefined
    providersFail = false
    netcastFail = false
  })

  it('carries the Vavoo helper line under the introduction (R3)', async () => {
    const w = await mountAt('/iptv')
    expect(w.find('[data-test="vavoo-line-stub"]').exists()).toBe(true)
  })

  it('asks for the first source instead of an empty Channels page', async () => {
    const w = await mountAt('/iptv')
    expect(w.text()).toContain('Add your first source')
    expect(w.find('[data-test="channels"]').exists()).toBe(false)
    expect(w.find('[data-test="first-add"]').exists()).toBe(true)
    await w.find('[data-test="first-add"]').trigger('click')
    expect(w.find('[role="dialog"]').exists()).toBe(true)
  })

  it('tells someone who cannot manage to ask for a provider, without a button', async () => {
    manage = false
    const w = await mountAt('/iptv')
    expect(w.text()).toContain('Someone who manages the channel list')
    expect(w.find('[data-test="first-add"]').exists()).toBe(false)
  })

  // R3-3-04/05: with channels, the page says where a source's actions are
  // (for those who manage) and what another player uses.
  it("names the source menu's actions and what other players use", async () => {
    playlists = 1
    let w = await mountAt('/iptv')
    expect(w.find('[data-test="iptv-menu-hint"]').text()).toBe("Each source's ⋯ menu has Programme, Settings and Refresh.")
    expect(w.find('[data-test="iptv-other-players"]').text()).toContain(en.feeds.title)
    manage = false
    w = await mountAt('/iptv')
    expect(w.find('[data-test="iptv-menu-hint"]').exists()).toBe(false)
  })

  it('is one page without tabs', async () => {
    playlists = 1
    netcast = { available: true, installed: true, sources: [{ id: 'a' }] }
    const w = await mountAt('/iptv')
    expect(w.find('[data-test="channels"]').exists()).toBe(true)
    expect(w.find('[role="tablist"]').exists()).toBe(false)
    expect(w.find('nav').exists()).toBe(false)
  })

  it('turns an old ?tab= link into the page, with the sheet that took the tab\'s place', async () => {
    playlists = 1
    for (const [url, query] of [
      ['/iptv?tab=channels&q=ZDF', { q: 'ZDF' }],
      ['/iptv?tab=iptv', {}],
      ['/iptv?tab=bouquets', {}],
      ['/iptv?tab=nonsense', {}],
      ['/iptv?tab=guide', { open: 'sources' }],
      ['/iptv?tab=providers', { open: 'manage' }],
      ['/iptv?tab=netcast&source=p%3A1', { open: 'manage', source: 'p:1' }],
    ] as const) {
      const w = await mountAt(url)
      expect(w.router.currentRoute.value.query, url).toEqual(query)
    }
  })

  it('follows an old link while the page is open', async () => {
    playlists = 1
    const w = await mountAt('/iptv')
    await w.router.push('/iptv?tab=guide')
    await flushPromises()
    expect(w.router.currentRoute.value.query).toEqual({ open: 'sources' })
  })

  // Review finding 2026-12-06: a failed read looked like "no source yet".
  describe('when the sources cannot be read', () => {
    it('does not claim there is no source when both reads fail, and offers to try again', async () => {
      playlists = 1
      providersFail = true
      netcastFail = true
      const w = await mountAt('/iptv', document.body)
      const alert = w.get('[role="alert"]')
      const heading = alert.get('h2')
      expect(heading.text()).toBe('The sources could not be read')
      expect(alert.attributes('aria-labelledby')).toBe(heading.attributes('id'))
      const retry = alert.get('button').element
      expect(retry.textContent?.trim()).toBe('Retry')
      expect(retry.disabled).toBe(false)
      expect(retry.tabIndex).toBe(0)
      retry.focus()
      expect(document.activeElement).toBe(retry)
      expect(await axeViolations(w.element)).toEqual([])
      expect(w.text()).not.toContain('Add your first source')
      expect(w.find('[data-test="first-add"]').exists()).toBe(false)
      expect(w.find('[data-test="channels"]').exists()).toBe(false)
    })

    it('does not claim there is no source when one read fails and the other finds none', async () => {
      netcastFail = true // the added sources came back empty, Netcast is unknown
      const w = await mountAt('/iptv')
      expect(w.find('[data-test="iptv-load-failed"]').exists()).toBe(true)
      expect(w.text()).not.toContain('Add your first source')
    })

    it.each(['playlist', 'Netcast'])('explains the partial list when only %s could be read', async (source) => {
      playlists = source === 'playlist' ? 1 : 0
      netcast.sources = source === 'Netcast' ? [{ id: 'a' }] : []
      providersFail = source === 'Netcast'
      netcastFail = source === 'playlist'
      const w = await mountAt('/iptv')
      expect(w.find('[data-test="channels"]').exists()).toBe(true)
      expect(w.get('[role="status"]').text()).toBe('Some sources could not be read right now, so this list may be incomplete.')
      expect(w.find('[data-test="iptv-load-failed"]').exists()).toBe(false)
    })

    it('reads again on Retry and then shows what is there', async () => {
      playlists = 1
      providersFail = true
      netcastFail = true
      const w = await mountAt('/iptv')
      providersFail = false
      netcastFail = false
      let complete!: () => void
      providersPending = new Promise<void>((resolve) => { complete = resolve })
      await w.get('button[data-test="iptv-retry"]').trigger('click')
      expect(w.text()).toContain(en.common.loading)
      expect(w.find('[role="alert"]').exists()).toBe(false)
      expect(w.find('[data-test="channels"]').exists()).toBe(false)
      complete()
      await flushPromises()
      expect(w.find('[data-test="iptv-load-failed"]').exists()).toBe(false)
      expect(w.find('[data-test="channels"]').exists()).toBe(true)
      expect(w.find('[data-test="iptv-partial"]').exists()).toBe(false)
    })

    it('still asks for the first source when both reads succeed and are empty', async () => {
      const w = await mountAt('/iptv')
      expect(w.text()).toContain('Add your first source')
      expect(w.find('[data-test="iptv-load-failed"]').exists()).toBe(false)
    })
  })
})
