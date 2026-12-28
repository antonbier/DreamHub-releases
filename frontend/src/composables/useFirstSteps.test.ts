import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { resetFirstSteps, useFirstSteps } from './useFirstSteps'
import { useHelp } from './useHelp'
import { useNavigationStore } from '@/stores/navigation'
import type { Navigation } from '@/api/types'

const update = vi.fn(async () => ({}))
let answers: Record<string, unknown> = {}
const rejects = new Set<string>()
const ask = (k: string) => (rejects.has(k) ? Promise.reject(new Error('403')) : Promise.resolve(answers[k]))

vi.mock('@/api/client', () => ({
  api: {
    timers: () => ask('timers'),
    settings: { get: () => ask('settings'), update: (...a: unknown[]) => update(...(a as [])) },
    profiles: { list: () => ask('profiles') },
    boxes: { list: () => ask('boxes') },
    ai: { status: () => ask('ai') },
    rules: { list: () => ask('rules') },
    channels: { iptvProviders: () => ask('providers') },
    library: { instances: () => ask('library') },
  },
}))

const nav = (...items: { path: string; status?: 'available' | 'unavailable'; notConfigured?: boolean }[]): Navigation => ({
  labels: 'descriptive',
  sections: [{ id: 's', items: items.map((i) => ({ id: i.path, kind: 'hub' as const, label: i.path, icon: 'x', path: i.path, status: i.status ?? 'available', problems: i.notConfigured ? [{ code: 'connector.notConfigured' } as never] : [] })) }],
})
const step = (fs: ReturnType<typeof useFirstSteps>, id: string) => fs.steps.value.find((s) => s.id === id)

beforeEach(() => {
  setActivePinia(createPinia())
  resetFirstSteps()
  update.mockClear()
  rejects.clear()
  localStorage.clear()
  useHelp().everOpened.value = false
  answers = {
    settings: { sections: [{ fields: [{ key: 'general.firstStepsHidden', value: false }] }] },
    timers: { timers: [] },
    profiles: { profiles: [{ id: 1 }] },
    boxes: { boxes: [{ id: 'a' }] },
    ai: { configured: false },
    rules: { rules: [] },
    providers: { providers: [] },
    library: { instances: [] },
  }
  useNavigationStore().navigation = nav({ path: '/guide' }, { path: '/timers' }, { path: '/discovery' }, { path: '/automation' }, { path: '/iptv' }, { path: '/library' })
})

describe('First steps card', () => {
  // W16: one failed read must not change the progress, e.g. from 2/8 to 1/7.
  it('keeps the last known answer of a step whose read fails later', async () => {
    answers.timers = { timers: [{ id: 1 }] }
    const fs = useFirstSteps()
    await fs.load()
    const before = [fs.doneCount.value, fs.steps.value.length]
    rejects.add('timers')
    await fs.load()
    expect([fs.doneCount.value, fs.steps.value.length]).toEqual(before)
    expect(step(fs, 'record')?.done).toBe(true)
  })

  it('leaves a step out that the profile may not ask, and forgets its old answer', async () => {
    const fs = useFirstSteps()
    await fs.load()
    expect(step(fs, 'ai')).toBeDefined()
    useNavigationStore().navigation = nav({ path: '/guide' }, { path: '/timers' })
    await fs.load()
    expect(step(fs, 'ai')).toBeUndefined()
  })

  it('asks the box and ticks only what is really done', async () => {
    answers.profiles = { profiles: [{ id: 1 }, { id: 2 }] }
    answers.rules = { rules: [{ id: 1 }] }
    const fs = useFirstSteps()
    await fs.load()
    expect(fs.steps.value.map((s) => [s.id, s.done])).toEqual([
      ['record', false],
      ['profiles', true],
      ['boxes', false],
      ['ai', false],
      ['automation', true],
      ['iptv', false],
      ['library', false],
      ['help', false],
    ])
    expect(fs.doneCount.value).toBe(2)
    expect(fs.shown.value).toBe(true)
  })

  it('leaves out a step whose page this profile or box does not have, instead of showing a false open one', async () => {
    useNavigationStore().navigation = nav({ path: '/iptv' })
    rejects.add('boxes')
    const fs = useFirstSteps()
    await fs.load()
    expect(fs.steps.value.map((s) => s.id)).toEqual(['profiles', 'iptv', 'help'])
  })

  // R3-1-02: the card started with profiles, a second box and AI; recording
  // something from the guide, the core job, was not on it.
  it('starts with recording from the TV guide, ticked once the box has a timer', async () => {
    answers.timers = { timers: [{ id: 't' }] }
    const fs = useFirstSteps()
    await fs.load()
    expect(fs.steps.value[0]).toEqual({ id: 'record', done: true, to: '/guide' })
  })

  it('has one step for the film library: done once any media server is connected', async () => {
    answers.library = { instances: [{ id: 'plex-1', kind: 'plex' }, { id: 'jellyfin-1', kind: 'jellyfin' }] }
    const fs = useFirstSteps()
    await fs.load()
    expect(fs.steps.value.filter((s) => s.id === 'library')).toHaveLength(1)
    expect(step(fs, 'library')).toEqual({ id: 'library', done: true, to: '/library' })
  })

  it('leaves the library step out when the profile may not look at the servers', async () => {
    rejects.add('library')
    const fs = useFirstSteps()
    await fs.load()
    expect(step(fs, 'library')).toBeUndefined()
  })

  it('ticks "read the guide" when the guide has been opened, and goes by itself when everything is done', async () => {
    answers = { ...answers, profiles: { profiles: [{ id: 1 }, { id: 2 }] }, boxes: { boxes: [{ id: 'a' }, { id: 'b' }] }, ai: { configured: true }, rules: { rules: [{ id: 1 }] }, providers: { providers: [{ id: 1 }] } }
    useNavigationStore().navigation = nav({ path: '/discovery' }, { path: '/automation' }, { path: '/iptv' })
    const fs = useFirstSteps()
    await fs.load()
    expect(fs.shown.value).toBe(true) // the guide is still unread
    useHelp().open()
    expect(step(fs, 'help')?.done).toBe(true)
    expect(fs.allDone.value).toBe(true)
    expect(fs.shown.value).toBe(false)
  })

  it('stays away when it was put away on the box, and putting it away is remembered there', async () => {
    answers.settings = { sections: [{ fields: [{ key: 'general.firstStepsHidden', value: true }] }] }
    let fs = useFirstSteps()
    await fs.load()
    expect(fs.shown.value).toBe(false)

    resetFirstSteps()
    answers.settings = { sections: [{ fields: [{ key: 'general.firstStepsHidden', value: false }] }] }
    fs = useFirstSteps()
    await fs.load()
    await fs.hide()
    expect(update).toHaveBeenCalledWith({ 'general.firstStepsHidden': true })
    expect(fs.shown.value).toBe(false)
  })

  it('shows the card again when putting it away could not be saved', async () => {
    const fs = useFirstSteps()
    await fs.load()
    update.mockRejectedValueOnce(new Error('offline'))
    await fs.hide()
    expect(fs.shown.value).toBe(true)
  })
})
