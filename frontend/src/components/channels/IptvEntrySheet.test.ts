import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createPinia, setActivePinia } from 'pinia'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import IptvEntrySheet from './IptvEntrySheet.vue'

let found: 'ok' | 'gone'
const calls: string[] = []

vi.mock('@/api/client', () => {
  class ApiError extends Error {
    constructor(
      public status: number,
      public code: string,
      message: string,
    ) {
      super(message)
    }
  }
  return {
    ApiError,
    api: {
      control: { zap: async (ref: string) => void calls.push(`zap ${ref}`) },
      netcast: {
        findChannel: async (ref: string) => {
          calls.push(`find ${ref}`)
          if (found === 'gone') throw new ApiError(404, 'iptv_entry_gone', 'gone')
          return { provider: 'netcast:s', providerName: 'Pluto', channel: 't:news', name: 'News' }
        },
        sources: async () => ({ available: true, installed: true, sources: [{ id: 's', name: 'Pluto', ref: 'netcast:s', kind: 'netcast', state: 'ready' }] }),
        read: async (id: string) => {
          calls.push(`read ${id}`)
          return { token: 'tok', name: 'Pluto', channels: [{ id: 3, ref: 't:news', name: 'News', host: 'h', scheme: 'https' }] }
        },
        channelGuide: async () => ({ programmes: [], canMatch: false, loading: false, sources: 0, now: 1 }),
        channelSources: async () => ({ sources: [], split: false }),
        channelBouquets: async () => ({ bouquets: [] }),
        playStream: async (p: string, c: string) => {
          calls.push(`play ${p}|${c}`)
          return { played: 'News' }
        },
      },
    },
  }
})
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))

async function mountSheet(entry: { ref: string; name: string; vavoo?: boolean } = { ref: '4097:0:1:1:0:0:0:0:0:0:http%3a//x/news.m3u8', name: 'News' }) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(IptvEntrySheet, {
    attachTo: document.body,
    props: { entry },
    global: { plugins: [i18n, pinia], stubs: { Icon: true, NetcastLogo: true } },
  })
  await flushPromises()
  return w
}

beforeEach(() => {
  found = 'ok'
  calls.length = 0
})

describe('IptvEntrySheet', () => {
  it('finds the entry in its source and opens the channel sheet, without the IPTV page’s own actions', async () => {
    const w = await mountSheet()
    expect(calls).toEqual(['find 4097:0:1:1:0:0:0:0:0:0:http%3a//x/news.m3u8', 'read s'])
    expect(w.text()).toContain('News')
    expect(w.text()).toContain('Pluto')
    expect(w.text()).toContain('Play on the TV')
    expect(w.text()).not.toContain('Folder')
    expect(w.text()).not.toContain('Star')
    await w.findAll('[role="tab"]')[1].trigger('click')
    expect(w.text()).not.toContain('Make a bouquet')
    await w.find('button.bg-accent').trigger('click')
    await flushPromises()
    expect(calls).toContain('play netcast:s|t:news')
    expect(w.emitted('message')?.[0]).toEqual(['"News" is starting on the TV.', false])
    expect(await axeViolations(w.element)).toEqual([])
    w.unmount()
  })

  it('says so when no source has the stream, and still plays it on the TV', async () => {
    found = 'gone'
    const w = await mountSheet()
    expect(w.text()).toContain('No source of yours has this stream any more')
    await w.find('button.border-line:not([aria-label])').trigger('click')
    await flushPromises()
    expect(calls).toContain('zap 4097:0:1:1:0:0:0:0:0:0:http%3a//x/news.m3u8')
    expect(await axeViolations(w.element)).toEqual([])
    w.unmount()
  })

  it('closes with Escape', async () => {
    const w = await mountSheet()
    await w.find('[role="dialog"]').trigger('keydown', { key: 'Escape' })
    expect(w.emitted('close')).toBeTruthy()
    w.unmount()
  })

  it('says a Vavoo entry plays on the TV only, as a note and not as a warning', async () => {
    found = 'gone'
    const w = await mountSheet({ ref: '4097:0:1:0:0:0:0:0:0:0:http%3a//127.0.0.1%3a4323/vavoo?url=atv', name: 'ATV', vavoo: true })
    const note = w.get('[data-test="vavoo-note"]')
    expect(note.text()).toMatch(/Vavoo helper.*only plays on the TV/)
    expect(note.classes()).not.toContain('text-warn')
    expect(w.find('[role="alert"]').exists()).toBe(false)
    expect(w.text()).not.toMatch(/None of your sources/i)
  })
})
