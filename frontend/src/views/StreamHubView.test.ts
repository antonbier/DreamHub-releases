import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import StreamHubView from './StreamHubView.vue'

const TV = '1:0:19:99:1:1:C00000:0:0:0:'
const mk = (n: number, first = 1) =>
  Array.from({ length: n }, (_, i) => ({ serviceReference: `1:0:19:${first + i}:1:1:C00000:0:0:0:`, serviceName: `Station ${first + i}` }))
// The long list holds the channel the TV shows; the short one does not.
const lists: Record<string, { serviceReference: string; serviceName: string }[]> = {
  long: [...mk(9), { serviceReference: TV, serviceName: 'On TV One' }],
  short: mk(2, 50),
}

// What the box lists as bouquets, when a test wants something else (W19).
let bqs: { serviceReference: string; serviceName: string }[] | null = null
// A list whose answer a test holds back (W20).
const gate: Record<string, Promise<void> | undefined> = {}

vi.mock('vue-router', () => ({
  useRoute: () => ({ query: {} }),
  useRouter: () => ({ replace: vi.fn() }),
}))
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    stream: {
      bouquets: async () => ({
        bouquets: bqs ?? [
          { serviceReference: 'long', serviceName: 'Long list' },
          { serviceReference: 'short', serviceName: 'Short list' },
        ],
      }),
      channels: async (b: string) => {
        await gate[b]
        return { channels: lists[b], playing: TV }
      },
    },
  },
}))
vi.mock('@/streaming/tsPlayer', () => ({
  TsPlayer: class {},
  emptyStats: () => ({}),
}))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => false }) }))
vi.mock('@/composables/useDisplayTimeZone', async () => {
  const { ref } = await import('vue')
  return { useDisplayTimeZone: () => ({ timeZone: ref('Europe/Berlin') }) }
})

async function view() {
  const w = mount(StreamHubView, {
    global: {
      plugins: [createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } }), createPinia()],
      stubs: { ChannelLogo: true, HubStatusBanner: true, FeedsSheet: true, Icon: true, ErrorText: true },
    },
  })
  await flushPromises()
  return w
}
async function pick(w: Awaited<ReturnType<typeof view>>, bouquet: string) {
  await w.get('select[aria-label="Channel list"]').setValue(bouquet)
  await flushPromises()
}

describe('Live TV channel list', () => {
  beforeEach(() => {
    localStorage.clear()
    bqs = null
    ;(window as unknown as Record<string, unknown>).VideoFrame = class {}
    ;(window as unknown as Record<string, unknown>).AudioContext = class {}
  })

  // F-013: a term typed in a long list must not silently empty a short list.
  it('drops the search term when another list is chosen, so a short list shows its channels', async () => {
    const w = await view()
    await w.get('input[type="search"]').setValue('Station 3')
    expect(w.findAll('ul > li')).toHaveLength(1)
    await pick(w, 'short')
    expect(w.findAll('ul > li')).toHaveLength(2)
  })

  // W20: while the chosen list loads, the previous list's rows are gone.
  it('shows no channels of the previous list while the new one loads', async () => {
    const w = await view()
    expect(w.findAll('ul > li').length).toBeGreaterThan(2)
    let release: () => void = () => {}
    gate.short = new Promise<void>((r) => (release = r))
    await pick(w, 'short')
    expect(w.findAll('ul > li')).toHaveLength(0)
    release()
    await flushPromises()
    gate.short = undefined
    expect(w.findAll('ul > li')).toHaveLength(2)
  })

  // W19: "no list", "an empty list" and "loading" are different things, and none asks for a pick that cannot be made.
  it('says there is no channel list when the box lists none', async () => {
    bqs = []
    const w = await view()
    expect(w.find('[data-test="no-bouquets"]').exists()).toBe(true)
    expect(w.get('[data-test="player-overlay"]').text()).toContain('no channel to play')
    expect(w.get('[data-test="player-overlay"]').text()).not.toContain('Pick a channel')
  })

  it('says a list is empty, with a way to reload it', async () => {
    bqs = [{ serviceReference: 'none', serviceName: 'Nothing' }]
    lists.none = []
    const w = await view()
    expect(w.find('[data-test="empty-bouquet"]').exists()).toBe(true)
    expect(w.get('[data-test="player-overlay"]').text()).not.toContain('Pick a channel')
    delete lists.none
  })

  it('says so when a search finds nothing and clears it with one action', async () => {
    const w = await view()
    await w.get('input[type="search"]').setValue('zzz')
    expect(w.findAll('ul > li')).toHaveLength(0)
    expect(w.find('[data-test="channels-no-match"]').exists()).toBe(true)
    await w.get('[data-test="channels-no-match"] button').trigger('click')
    expect(w.findAll('ul > li')).toHaveLength(10)
  })

  // F-014: the TV still shows that channel whichever list is open.
  it('keeps the shortcut to what the TV shows when the open list does not contain it', async () => {
    const w = await view()
    expect(w.find('button[title="On TV One"]').exists()).toBe(true)
    await pick(w, 'short')
    const btn = w.find('button[title="On TV One"]')
    expect(btn.exists()).toBe(true)
    expect(btn.text()).toContain("Watch the TV's current channel in the browser")
  })
})
