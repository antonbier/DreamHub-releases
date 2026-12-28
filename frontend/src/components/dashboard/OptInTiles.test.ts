import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import InboxTile from './InboxTile.vue'
import ContinueTile from './ContinueTile.vue'
import IptvFavouritesTile from './IptvFavouritesTile.vue'
import AutomationRunsTile from './AutomationRunsTile.vue'
import NextUpTile from './NextUpTile.vue'

let answers: Record<string, unknown> = {}
const fail = new Set<string>()
const ask = (k: string) => (fail.has(k) ? Promise.reject(new Error('x')) : Promise.resolve(answers[k]))

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    proposals: { list: () => ask('proposals') },
    media: { continue: () => ask('continue') },
    netcast: { library: () => ask('library') },
    rules: { list: () => ask('rules') },
    timers: () => ask('timers'),
    series: { upcoming: () => ask('upcoming') },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'Europe/Berlin' } }) }))

const RouterLink = { props: ['to'], template: '<a :data-to="JSON.stringify(to)"><slot /></a>' }
async function show(component: object) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(component, { attachTo: document.body.appendChild(document.createElement('div')), global: { plugins: [i18n], stubs: { Icon: true, RouterLink, ErrorText: { template: '<span>failed</span>' } } } })
  await flushPromises()
  return w
}

beforeEach(() => {
  fail.clear()
  answers = {}
})

describe('Inbox tile', () => {
  it('lists what waits, in the Inbox\'s words and as plain text, and opens the Inbox', async () => {
    answers.proposals = { proposals: [{ id: 1, origin: 'claude', capability: 'timer.create', reason: '<b>Tatort</b> is on tonight', input: {} }, { id: 2, origin: 'rule:3', capability: 'unknown.thing', reason: '', input: {} }] }
    const w = await show(InboxTile)
    expect(w.text()).toContain('Create a timer')
    expect(w.text()).toContain('<b>Tatort</b> is on tonight') // text, not markup
    expect(w.find('b').exists()).toBe(false)
    expect(w.text()).toContain('unknown.thing') // not in the Inbox's list: shown as it is
    expect(w.find('a').attributes('data-to')).toBe('{"path":"/discovery","query":{"tab":"inbox"}}')
    expect(w.text()).toContain('Open the Inbox (2 waiting)')
  })
  it('says when nothing waits, and when it could not ask', async () => {
    answers.proposals = { proposals: [] }
    expect((await show(InboxTile)).text()).toContain('Nothing is waiting for you.')
    fail.add('proposals')
    expect((await show(InboxTile)).text()).toContain('failed')
  })
})

describe('Continue watching tile', () => {
  it('shows the recordings stopped half-way with a way back into the picture', async () => {
    answers.continue = { available: true, items: [{ path: '/media/hdd/movie/a.ts', title: 'Tatort', resume: 1800, length: 5400, share: 0.3333, watchedAt: 1 }, { path: '/media/hdd/movie/b.ts', title: 'No length', resume: 60, watchedAt: 2 }] }
    const w = await show(ContinueTile)
    const links = w.findAll('a').map((a) => JSON.parse(a.attributes('data-to')!))
    expect(links[0]).toEqual({ path: '/stream', query: { recording: '/media/hdd/movie/a.ts', title: 'Tatort', at: '0.3333' } })
    expect(links[1]).toEqual({ path: '/media' }) // no length, no position to go to
    expect(w.text()).toContain('Tatort')
  })
  it('says why it is empty', async () => {
    answers.continue = { available: false, items: [] }
    expect((await show(ContinueTile)).text()).toContain('Only when DreamHub runs on the box.')
    answers.continue = { available: true, items: [] }
    expect((await show(ContinueTile)).text()).toContain('No recordings to resume.')
  })
})

describe('Internet favourites tile', () => {
  it('lists the starred channels, each opening IPTV at that channel', async () => {
    answers.library = { folders: [], favourites: [{ provider: 'netcast:vv', channel: 'h:1', name: 'ATV', folderId: 1 }], recent: [], hidden: [], adultAllowed: false }
    const w = await show(IptvFavouritesTile)
    // the tile has two roots (the list, then the link below it): look at the whole DOM it made
    const links = [...w.element.parentElement!.querySelectorAll('a')].map((a) => JSON.parse(a.getAttribute('data-to')!))
    expect(links[0]).toEqual({ path: '/iptv', query: { tab: 'channels', q: 'ATV' } })
    expect(links[1]).toEqual({ path: '/iptv', query: { tab: 'channels', scope: 'fav' } })
    expect(w.element.parentElement!.textContent).toContain('All 1 favourites')
  })
  it('points to IPTV when there are none', async () => {
    answers.library = { folders: [], favourites: [], recent: [], hidden: [], adultAllowed: false }
    expect((await show(IptvFavouritesTile)).text()).toContain('No favourites yet.')
  })
})

describe('Automation runs tile', () => {
  const rule = (id: number, name: string, lastRun?: { at: string; result: string }) => ({ id, rule: { name }, enabled: true, failures: 0, createdAt: '', updatedAt: '', runsToday: 0, lastRun: lastRun && { id, changes: 0, ...lastRun } })
  it('lists the last runs, newest first', async () => {
    answers.rules = { rules: [rule(1, 'Old', { at: '2026-10-27T10:00:00Z', result: 'notified' }), rule(2, 'New', { at: '2026-10-28T10:00:00Z', result: 'proposed' }), rule(3, 'Never')] }
    const w = await show(AutomationRunsTile)
    const names = w.findAll('li').map((li) => li.find('span').text())
    expect(names).toEqual(['New', 'Old'])
  })
  it('says when no rule has run, or none exists', async () => {
    answers.rules = { rules: [rule(1, 'Never')] }
    expect((await show(AutomationRunsTile)).text()).toContain('No rule has run yet.')
    answers.rules = { rules: [] }
    const empty = await show(AutomationRunsTile)
    expect(empty.text()).toContain('No automations yet.')
    // an empty tile says what to do next (R2-1-03)
    expect(empty.find('[data-test="runs-none-link"]').attributes('data-to')).toBe('"/automation"')
  })
})

describe('Next up tile', () => {
  it('points an empty tile to the TV guide, where a timer is set', async () => {
    answers.timers = { timers: [] }
    answers.upcoming = { episodes: [] }
    const w = await show(NextUpTile)
    expect(w.text()).toContain('No upcoming timers.')
    expect(w.find('[data-test="timers-empty-link"]').attributes('data-to')).toBe('"/guide"')
  })

  it('lists timers and episodes together, soonest first, each marked', async () => {
    const now = Math.floor(Date.now() / 1000)
    answers.timers = { timers: [{ serviceReference: 'a', serviceName: 'Das Erste HD', name: 'Tatort', begin: now + 7200, end: now + 10800, disabled: false, state: 0 }, { serviceReference: 'b', serviceName: 'ZDF', name: 'Disabled', begin: now + 100, end: now + 200, disabled: true, state: 3 }] }
    answers.upcoming = { episodes: [{ series: 'Dark', channel: 'RTL', startTime: now + 3600 }] }
    const w = await show(NextUpTile)
    const rows = w.findAll('li')
    expect(rows.map((r) => r.text())).toEqual([expect.stringContaining('Dark'), expect.stringContaining('Tatort')])
    expect(rows[0].text()).toContain('Episode')
    expect(rows[1].text()).toContain('Timer')
  })

  it('lists an episode that already has a timer once, as the timer', async () => {
    const now = Math.floor(Date.now() / 1000)
    answers.timers = { timers: [{ serviceReference: 'r', serviceName: 'RTL Television', name: 'HFA - S00E1', begin: now + 3600 - 300, end: now + 3600 + 1800, disabled: false, state: 0 }] }
    answers.upcoming = { episodes: [{ series: 'HFA', channel: 'RTL Television', startTime: now + 3600 }, { series: 'Dark', channel: 'RTL Television', startTime: now + 9000 }] }
    const w = await show(NextUpTile)
    expect(w.findAll('li').map((r) => r.text())).toEqual([expect.stringContaining('HFA - S00E1'), expect.stringContaining('Dark')])
  })

  it('keeps what it can when one of the two cannot be read', async () => {
    const now = Math.floor(Date.now() / 1000)
    answers.timers = { timers: [{ serviceReference: 'a', serviceName: 'Das Erste HD', name: 'Tatort', begin: now + 7200, end: now + 10800, disabled: false, state: 0 }] }
    fail.add('upcoming')
    const w = await show(NextUpTile)
    expect(w.text()).toContain('Tatort')
    fail.add('timers')
    const none = await show(NextUpTile)
    expect(none.text()).toContain("Timers aren't available.")
  })
})
