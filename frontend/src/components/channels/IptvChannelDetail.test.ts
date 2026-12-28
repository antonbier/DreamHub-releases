import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createPinia, setActivePinia } from 'pinia'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import IptvChannelDetail from './IptvChannelDetail.vue'
import type { NetcastRow } from './NetcastTile.vue'

const NOW = Date.parse('2026-10-27T12:30:00Z') / 1000
const at = (iso: string) => Date.parse(iso) / 1000

let guide: Record<string, unknown>
let sources: { sources: Record<string, unknown>[]; split: boolean }
const calls: string[] = []

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {
    code = ''
  },
  api: {
    netcast: {
      channelGuide: async () => guide,
      searchGuide: async (_t: string, _id: number, q: string) => {
        calls.push(`search ${q}`)
        return { loading: false, candidates: [{ source: 'g2', sourceName: 'Rytec Two', channel: 'alt.de', name: 'Alt News', now: { title: 'Alt Now', start: NOW - 60, end: NOW + 60 } }] }
      },
      matchGuide: async (_t: string, _id: number, source: string, channel: string) => {
        calls.push(`match ${source}|${channel}`)
        guide = { ...guide, manual: channel !== '', source: { id: 'g2', name: 'Rytec Two', updatedAt: NOW - 60 } }
      },
      refreshGuide: async () => {
        calls.push('refresh')
        return { loading: false, sources: 2 }
      },
      channelSources: async (provider: string, channel: string) => {
        calls.push(`sources ${provider}|${channel}`)
        return sources
      },
      splitChannel: async (provider: string, channel: string, on: boolean) => {
        calls.push(`split ${provider}|${channel}|${on}`)
        sources = { sources: sources.sources.filter((x) => x.channel !== channel), split: on }
        return { split: on }
      },
      testStream: async (provider: string, channel: string) => {
        calls.push(`test ${provider}|${channel}`)
        return { result: channel === 'bad' ? 'gone' : 'ok' }
      },
      watchStream: async (provider: string, channel: string) => {
        calls.push(`watch ${provider}|${channel}`)
        return { playable: false, why: 'ts' }
      },
      playStream: async (provider: string, channel: string) => {
        calls.push(`play ${provider}|${channel}`)
        return { played: 'x' }
      },
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))

const row = { key: 's:1', sid: 's', provider: 'netcast:s', source: 'Pluto', token: 'tok', c: { id: 1, ref: 't:news', name: 'News', group: 'DE | News', tvgId: 'news.de' } } as unknown as NetcastRow
const entry = (provider: string, providerName: string, channel: string, name = 'News') => ({ provider, providerName, channel, name, group: 'DE | News', streams: 1 })

function fresh(extra: Record<string, unknown> = {}) {
  guide = {
    programmes: [
      { title: 'Earlier', start: at('2026-10-27T10:00:00Z'), end: at('2026-10-27T12:00:00Z') },
      { title: 'Running', start: at('2026-10-27T12:00:00Z'), end: at('2026-10-27T13:00:00Z') },
      { title: 'Tomorrow show', start: at('2026-10-28T09:00:00Z'), end: at('2026-10-28T10:00:00Z') },
    ],
    source: { id: 'g1', name: 'Rytec One', updatedAt: NOW - 3 * 3600 },
    canMatch: true,
    loading: false,
    sources: 2,
    now: NOW,
    ...extra,
  }
}

async function mountPanel(canManage = true, extra: Record<string, unknown> = {}) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(IptvChannelDetail, {
    attachTo: document.body,
    props: { row, favourite: false, playing: false, busy: false, canPlay: true, canManage, canHide: true, ...extra },
    global: { plugins: [i18n, pinia], stubs: { Icon: true, NetcastLogo: true } },
  })
  await flushPromises()
  return w
}

beforeEach(() => {
  calls.length = 0
  fresh()
  sources = { sources: [entry('netcast:s', 'Pluto', 't:news'), entry('netcast:k', 'Kodi IPTV', 'k1', 'NEWS HD'), entry('p:2', 'My list', 'bad', 'News')], split: false }
})

describe('IptvChannelDetail', () => {
  it('shows today with the running programme marked, a week strip, and where the guide comes from', async () => {
    const w = await mountPanel()
    expect(w.text()).toContain('Earlier')
    expect(w.text()).toContain('Running')
    expect(w.text()).not.toContain('Tomorrow show')
    expect(w.findAll('[aria-current="true"]')).toHaveLength(1)
    expect(w.find('[aria-current="true"]').text()).toContain('Running')
    expect(w.findAll('[role="group"] button')).toHaveLength(7)
    expect(w.text()).toContain('Guide: Rytec One')
    expect(w.text()).toContain('3 hours ago')
    // an internet stream has no tuner
    expect(w.text().toLowerCase()).not.toContain('record')
    // another day
    await w.findAll('[role="group"] button')[1].trigger('click')
    expect(w.text()).toContain('Tomorrow show')
    expect(w.text()).not.toContain('Running')
  })

  it('ties the channel to another guide channel by hand, and can go back to the automatic one', async () => {
    const w = await mountPanel()
    await w.findAll('button').find((b) => b.text() === 'change')!.trigger('click')
    await new Promise((r) => setTimeout(r, 400))
    await flushPromises()
    expect(calls).toContain('search News') // starts from the channel's own name
    await w.findAll('button').find((b) => b.text().includes('Alt News'))!.trigger('click')
    await flushPromises()
    expect(calls).toContain('match g2|alt.de')
    expect(w.text()).toContain('Guide: Rytec Two')
    expect(w.text()).toContain('set by hand')
    // back to automatic
    await w.findAll('button').find((b) => b.text() === 'change')!.trigger('click')
    await flushPromises()
    await w.findAll('button').find((b) => b.text() === 'Use the automatic match')!.trigger('click')
    await flushPromises()
    expect(calls).toContain('match |')
  })

  it('offers no match to a profile that may not manage channels', async () => {
    const w = await mountPanel(false)
    expect(w.findAll('button').some((b) => b.text() === 'change')).toBe(false)
    expect(w.text()).toContain('Guide: Rytec One')
  })

  it('says so when there is no programme, and offers the match at once', async () => {
    fresh({ programmes: [], source: undefined })
    const w = await mountPanel()
    expect(w.text()).toContain('There is no programme for this channel.')
    expect(w.findAll('button').some((b) => b.text().startsWith('Choose a guide'))).toBe(true)
  })

  it('says when no guide source is set up, and when the list cannot be matched', async () => {
    fresh({ programmes: [], source: undefined, sources: 0, canMatch: true })
    expect((await mountPanel()).text()).toContain('No guide source is set up in Netcast yet.')
    fresh({ programmes: [], source: undefined, sources: 2, canMatch: false })
    const w = await mountPanel()
    expect(w.text()).toContain('cannot be matched')
    expect(w.findAll('button').some((b) => b.text().startsWith('Choose a guide'))).toBe(false)
  })

  it('loads the guide files again on the button', async () => {
    const w = await mountPanel()
    await w.findAll('button').find((b) => b.text() === 'Load again')!.trigger('click')
    await flushPromises()
    expect(calls).toContain('refresh')
  })

  it('hands play, star and folder to the screen, and closes on Escape', async () => {
    const w = await mountPanel()
    const btn = (label: string) => w.findAll('button').find((b) => b.text().includes(label))!
    await btn('Play on the TV').trigger('click')
    await btn('Add to favourites').trigger('click')
    await btn('Folder…').trigger('click')
    await w.find('[role="dialog"]').trigger('keydown', { key: 'Escape' })
    expect(w.emitted('play')).toHaveLength(1)
    expect(w.emitted('favourite')).toHaveLength(1)
    expect(w.emitted('menu')).toHaveLength(1)
    expect(w.emitted('close')).toHaveLength(1)
  })
})

describe('IptvChannelDetail: the channel sheet', () => {
  const tabButton = (w: Awaited<ReturnType<typeof mountPanel>>, name: string) => w.findAll('[role="tab"]').find((b) => b.text() === name)!

  it('has the tabs Programme and Properties, with the programme first, and says the channel is in several sources', async () => {
    const w = await mountPanel()
    expect(w.findAll('[role="tab"]').map((b) => b.text())).toEqual(['Programme', 'Properties'])
    expect(tabButton(w, 'Programme').attributes('aria-selected')).toBe('true')
    expect(w.text()).toContain('Running')
    expect(w.text()).toContain('from 3 sources')
    expect(calls).toContain('sources netcast:s|t:news')
    await tabButton(w, 'Properties').trigger('click')
    expect(tabButton(w, 'Properties').attributes('aria-selected')).toBe('true')
    expect(w.text()).not.toContain('Running')
  })

  it('lists one stream per source, marks this one, and plays or tests a stream of another source', async () => {
    const w = await mountPanel()
    await tabButton(w, 'Properties').trigger('click')
    expect(w.text()).toContain('Streams (3, one per source)')
    expect(w.text()).toContain('Kodi IPTV')
    expect(w.text()).toContain('· this one')
    const second = w.findAll('li').find((li) => li.text().includes('Kodi IPTV'))!
    await second.findAll('button').find((b) => b.text() === 'Test')!.trigger('click')
    await flushPromises()
    expect(calls).toContain('test netcast:k|k1')
    expect(second.text()).toContain('Answers.')
    await second.findAll('button').find((b) => b.text() === 'Play on the TV')!.trigger('click')
    await flushPromises()
    expect(calls).toContain('play netcast:k|k1')
    const third = w.findAll('li').find((li) => li.text().includes('My list'))!
    await third.findAll('button').find((b) => b.text() === 'Test')!.trigger('click')
    await flushPromises()
    expect(third.text()).toContain('Not found any more.')
  })

  it('tells an entry apart from the others and can join them again', async () => {
    const w = await mountPanel()
    await tabButton(w, 'Properties').trigger('click')
    const second = w.findAll('li').find((li) => li.text().includes('Kodi IPTV'))!
    await second.findAll('button').find((b) => b.text() === 'Not the same channel')!.trigger('click')
    await flushPromises()
    expect(calls).toContain('split netcast:k|k1|true')
    expect(w.text()).toContain('Streams (2, one per source)')
    expect(w.text()).not.toContain('Kodi IPTV')
    // the channel itself has no such button
    const self = w.findAll('li').find((li) => li.text().includes('· this one'))!
    expect(self.findAll('button').some((b) => b.text() === 'Not the same channel')).toBe(false)
  })

  it('offers joining again when this channel was told apart', async () => {
    sources = { sources: [entry('netcast:s', 'Pluto', 't:news')], split: true }
    const w = await mountPanel()
    await tabButton(w, 'Properties').trigger('click')
    await w.findAll('button').find((b) => b.text() === 'Join them again')!.trigger('click')
    await flushPromises()
    expect(calls).toContain('split netcast:s|t:news|false')
  })

  it('leaves out Test and splitting for a profile that may not manage channels, and Play for one that may not control', async () => {
    const w = await mountPanel(false, { canPlay: false })
    await tabButton(w, 'Properties').trigger('click')
    const labels = w.findAll('li button').map((b) => b.text())
    expect(labels).not.toContain('Test')
    expect(labels).not.toContain('Not the same channel')
    expect(labels).not.toContain('Play on the TV')
  })

  it('shows what the source says, the guide in use with a way to change it, and hides the channel on request', async () => {
    const w = await mountPanel()
    await tabButton(w, 'Properties').trigger('click')
    expect(w.text()).toContain('news.de')
    expect(w.text()).toContain('Rytec One')
    await w.findAll('button').find((b) => b.text() === 'change')!.trigger('click')
    expect(tabButton(w, 'Programme').attributes('aria-selected')).toBe('true') // the picker is on the Programme tab
    expect(w.text()).toContain('Search the guide channels')
    await tabButton(w, 'Properties').trigger('click')
    await w.findAll('button').find((b) => b.text() === 'Hide this channel')!.trigger('click')
    expect(w.emitted('hide')).toHaveLength(1)
  })

  it('has no accessibility violations on either tab', async () => {
    const w = await mountPanel()
    expect(await axeViolations(w.element)).toEqual([])
    await tabButton(w, 'Properties').trigger('click')
    expect(await axeViolations(w.element)).toEqual([])
  })

  it('does not ask for the sources of a channel without an identity', async () => {
    const plain = { ...row, c: { ...(row.c as object), ref: undefined } } as unknown as NetcastRow
    const w = await mountPanel(true, { row: plain })
    expect(calls.some((c) => c.startsWith('sources'))).toBe(false)
    await tabButton(w, 'Properties').trigger('click')
    expect(w.text()).toContain('No stream found')
  })

  it('offers Watch here for an http stream only, and says why when it cannot play and offers the TV', async () => {
    // no scheme in the test row: no button
    expect((await mountPanel()).find('[data-test="watch-here"]').exists()).toBe(false)
    const web = { ...row, c: { ...(row.c as object), scheme: 'https' } } as unknown as NetcastRow
    const w = await mountPanel(true, { row: web })
    const btn = w.find('[data-test="watch-here"]')
    expect(btn.exists()).toBe(true)
    await btn.trigger('click')
    await flushPromises()
    expect(calls).toContain('watch netcast:s|t:news')
    expect(w.text()).toContain('MPEG-TS')
    expect(await axeViolations(w.element)).toEqual([])
    // the TV is offered from the message
    await w.findAll('button').filter((b) => b.text() === 'Play on the TV').at(-1)!.trigger('click')
    expect(w.emitted('play')).toHaveLength(1)
    // Stop closes the player
    await w.findAll('button').find((b) => b.text() === 'Stop')!.trigger('click')
    expect(w.text()).not.toContain('MPEG-TS')
    // a stream the list says is no kind for a browser has no button
    sources = { sources: [{ ...entry('netcast:s', 'Pluto', 't:news'), noWeb: true }], split: false }
    expect((await mountPanel(true, { row: web })).find('[data-test="watch-here"]').exists()).toBe(false)
  })

  it('starts the player at once when opened from the menu', async () => {
    const web = { ...row, c: { ...(row.c as object), scheme: 'http' } } as unknown as NetcastRow
    await mountPanel(true, { row: web, watchOnOpen: true })
    expect(calls).toContain('watch netcast:s|t:news')
  })
})
