import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createPinia, setActivePinia } from 'pinia'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import { useNavigationStore } from '@/stores/navigation'
import DiscoveryHubView from './DiscoveryHubView.vue'

const { FakeApiError, state } = vi.hoisted(() => ({
  FakeApiError: class extends Error {
    constructor(
      public status: number,
      public code: string,
    ) {
      super(code)
    }
  },
  state: {
    hidden: [] as string[],
    calls: [] as string[],
    canAsk: true,
    tab: 'recommendations',
  },
}))

const NOW = Math.floor(Date.now() / 1000)
const pick = (title: string, hoursAhead: number, hasTimer = false) => ({
  title,
  serviceReference: `1:0:19:${title}`,
  serviceName: 'Das Erste HD',
  start: NOW + hoursAhead * 3600,
  duration: 3600,
  reason: `You record ${title}`,
  hasTimer,
})
const allPicks = () => [pick('Tatort', 3), pick('Dok', 5, true)]

vi.mock('vue-router', () => ({ useRoute: () => ({ query: { tab: state.tab } }), RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } }))
vi.mock('@/api/client', () => ({
  ApiError: FakeApiError,
  api: {
    discovery: {
      status: async () => ({ usedToday: 1500, dailyLimit: 200000 }),
      saved: async () => ({
        saved: {
          bouquet: 'b1',
          generatedAt: NOW,
          recommendations: allPicks().filter((p) => !state.hidden.includes(p.title)),
        },
      }),
      taste: async () => ({ recordings: ['Tatort'], series: ['Dark'], timers: [], autoTimers: [] }),
      notForMe: async () => ({ notForMe: state.hidden.map((title) => ({ title })) }),
      hide: async (title: string) => {
        state.calls.push(`hide:${title}`)
        state.hidden.push(title)
        return { title }
      },
      unhide: async (title: string) => {
        state.calls.push(`unhide:${title}`)
        state.hidden = state.hidden.filter((x) => x !== title)
      },
      continueSeries: async () => ({
        items: [
          { title: 'Dark', serviceReference: '1:0:19:dark', serviceName: 'Netflix', start: NOW + 7200, duration: 3000, source: 'followed', hasTimer: false },
        ].filter((i) => !state.hidden.includes(i.title)),
      }),
    },
    guide: { bouquets: async () => ({ bouquets: [{ serviceReference: 'b1', serviceName: 'Favourites' }] }) },
    enrich: { lookup: async () => ({ enabled: false, results: [] }) },
  },
}))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: (p: string) => (p === 'assistant.use' ? state.canAsk : true) }) }))
vi.mock('@/composables/useDisplayTimeZone', async () => {
  const { ref } = await import('vue')
  return { useDisplayTimeZone: () => ({ timeZone: ref('Europe/Berlin') }) }
})

async function mountView(aiStatus?: 'unavailable') {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const pinia = createPinia()
  if (aiStatus) {
    setActivePinia(pinia)
    useNavigationStore().navigation = { sections: [{ id: 'hubs', items: [{ id: 'discovery', label: 'hub.discovery', path: '/discovery', status: aiStatus, problems: [] }] }] } as never
  }
  const w = mount(DiscoveryHubView, { global: { plugins: [i18n, pinia], stubs: { Icon: true, HubStatusBanner: true, ChannelLogo: true, PosterImage: true } } })
  await flushPromises()
  return w
}
const button = (w: ReturnType<typeof mount>, label: string) => w.findAll('button').find((b) => b.text().includes(label))!

describe('Recommendations (AI Center)', () => {
  beforeEach(() => {
    state.hidden = []
    state.calls = []
    state.canAsk = true
    state.tab = 'recommendations'
  })

  it('still lists series to continue and the taste when no AI provider is set up', async () => {
    const w = await mountView('unavailable')
    expect(w.text()).toContain('You need an AI provider to get recommendations.')
    expect(w.find('a[href="/settings/ai"]').exists()).toBe(true)
    expect(w.text()).toContain('Dark')
    expect(w.findAll('button').some((b) => b.text().includes('Generate'))).toBe(false)
  })

  it('names the panel of the current tab for assistive technology', async () => {
    const w = await mountView()
    const panel = w.find('[role="tabpanel"]')
    expect(panel.attributes('id')).toBe('ai-panel')
    const tab = w.find(`#${panel.attributes('aria-labelledby')}`)
    expect(tab.attributes('role')).toBe('tab')
    expect(tab.attributes('aria-controls')).toBe('ai-panel')
  })

  it('shows the provider banner only where a provider is needed', async () => {
    state.tab = 'inbox'
    expect((await mountView('unavailable')).find('hub-status-banner-stub').exists()).toBe(false)
    state.tab = 'recommendations'
    // without a provider the tab says so in its own words, once
    expect((await mountView('unavailable')).find('hub-status-banner-stub').exists()).toBe(false)
    expect((await mountView()).find('hub-status-banner-stub').exists()).toBe(true)
  })

  it('has no axe-core violations', async () => {
    const w = await mountView()
    expect(await axeViolations(w.element)).toEqual([])
  })

  it('writes the token budget with thousands separators', async () => {
    const w = await mountView()
    expect(w.text()).toContain('1,500 of 200,000 tokens used today')
  })

  it('does not call a set that spans several days "today"', async () => {
    const w = await mountView()
    expect(w.find('h2').text()).toBe('For you')
    expect(w.text()).not.toContain('For you today')
  })

  it('lets a long unbroken reason wrap instead of running out of the card', async () => {
    const w = await mountView()
    expect(w.find('.line-clamp-3').classes()).toContain('break-words')
  })

  it('shows the reason on every card', async () => {
    const w = await mountView()
    expect(w.text()).toContain('Why: You record Tatort')
    expect(w.text()).toContain('Why: You record Dok')
  })

  it('"Not for me" is stored, removes the title and offers an undo', async () => {
    const w = await mountView()
    await w.find('button[aria-label="Not for me: “Tatort”"]').trigger('click')
    await flushPromises()
    expect(state.calls).toEqual(['hide:Tatort'])
    expect(w.text()).not.toContain('You record Tatort')
    expect(w.find('[role="status"]').text()).toContain('“Tatort” won’t be proposed again.')
    // The taste panel lists it under "Less of".
    expect(w.find('#taste-heading').exists()).toBe(true)
    await button(w, 'Undo').trigger('click')
    await flushPromises()
    expect(state.calls).toEqual(['hide:Tatort', 'unhide:Tatort'])
    expect(w.text()).toContain('You record Tatort')
  })

  it('lists series to continue without any AI call and hides them on "Not for me"', async () => {
    const w = await mountView()
    expect(w.text()).toContain('Series to continue')
    expect(w.text()).toContain('Dark')
    expect(w.text()).toContain('You follow it')
    await w.find('button[aria-label="Not for me: “Dark”"]').trigger('click')
    await flushPromises()
    expect(w.find('#continue-heading').exists()).toBe(false)
  })

  it('filters to what is not planned yet', async () => {
    const w = await mountView()
    await button(w, 'Not planned yet').trigger('click')
    expect(w.text()).toContain('You record Tatort')
    expect(w.text()).not.toContain('You record Dok')
    expect(button(w, 'Not planned yet').attributes('aria-pressed')).toBe('true')
  })

  it('links to the Assistant only for profiles that may use it', async () => {
    let w = await mountView()
    expect(w.text()).toContain('Open the assistant')
    state.canAsk = false
    w = await mountView()
    expect(w.text()).not.toContain('Open the assistant')
  })
})
