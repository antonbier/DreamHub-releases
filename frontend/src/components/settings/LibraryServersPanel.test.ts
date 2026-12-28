import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createPinia, setActivePinia } from 'pinia'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import { axeViolations } from '@/test/axe'
import { resetLibrary } from '@/composables/useLibrary'
import { useBoxesStore } from '@/stores/boxes'
import LibraryServersPanel from './LibraryServersPanel.vue'

// Settings → Library → Media servers (L3c): the list, and add / change /
// remove, each through a preview; nothing is written before it is confirmed.

const calls: { name: string; args: unknown[] }[] = []
let list: { id: string; slot: string; kind: string; name: string; online: boolean; items: number; syncedAt?: number; error?: string }[]
let pinChecks = 0

// A test can hold back or replace the Plex sign-in answers (report L02).
const hooks = vi.hoisted(() => ({
  start: null as null | (() => Promise<unknown>),
  check: null as null | (() => Promise<unknown>),
}))

const { FakeApiError } = vi.hoisted(() => ({
  FakeApiError: class extends Error {
    code: string
    details?: unknown
    status = 409
    constructor(code: string, details?: unknown) {
      super(code)
      this.code = code
      this.details = details
    }
  },
}))

const plan = (action: string, changes: unknown[], warnings: unknown[] = []) => ({
  plan: { id: 'p1', action, createdAt: '', expiresAt: '', changes, warnings },
})

vi.mock('@/api/client', () => ({
  ApiError: FakeApiError,
  api: {
    health: async () => ({ time: new Date().toISOString(), timeZone: 'UTC' }),
    plans: {
      apply: async (id: string) => {
        calls.push({ name: 'apply', args: [id] })
        return { planId: id, action: 'x' }
      },
    },
    library: {
      instances: async () => ({ instances: list }),
      instanceSettings: async () => ({ slot: 'plex', kind: 'plex', name: 'Cellar', url: 'http://nas:32400', fallbackUrls: ['http://nas.lan:32400'], libraries: ['1'], playOnBox: false, keySet: true }),
      libraries: async () => ({
        libraries: [
          { instance: 'plex-a', id: '1', title: 'Films', kind: 'movie', selected: true, items: 5, syncedAt: 1 },
          { instance: 'plex-a', id: '2', title: 'Shows', kind: 'show', selected: false, items: 2, syncedAt: 1 },
        ],
      }),
      instancePlan: async (id: string, body: unknown) => {
        calls.push({ name: 'instancePlan', args: [id, body] })
        if ((body as { op: string }).op === 'remove') {
          return plan('library.instance.remove', [
            { type: 'library.instance.remove', before: { name: 'Cellar', kind: 'plex', items: 7 } },
            { type: 'library.instance.dormant', after: { favourites: 3, corrections: 2 } },
          ])
        }
        return plan(
          'library.instance.edit',
          [
            { type: 'library.instance.set', before: { field: 'name', value: 'Cellar' }, after: { field: 'name', value: 'Wohnzimmer' } },
            { type: 'library.instance.secret' },
          ],
          [{ code: 'library.instanceUnreachable' }],
        )
      },
      addPlan: async (body: unknown) => {
        calls.push({ name: 'addPlan', args: [body] })
        return plan('library.instance.add', [{ type: 'library.instance.add', after: { kind: 'jellyfin', dialect: 'emby', name: 'Büro', url: 'http://emby:8096' } }])
      },
      accounts: async (body: unknown) => {
        calls.push({ name: 'accounts', args: [body] })
        if ((body as { secret: string }).secret === 'wrong') throw new FakeApiError('library_unauthorized')
        return { accounts: [{ id: 'u1', name: 'anna' }, { id: 'u2', name: 'ben' }], dialect: 'emby' }
      },
      instanceAccounts: async () => ({ accounts: [], dialect: 'jellyfin' }),
      sync: async (id: string) => {
        calls.push({ name: 'sync', args: [id] })
        return { started: true }
      },
      plexSignIn: {
        start: async () => (hooks.start ? hooks.start() : { id: 4711, code: 'DH42', expiresAt: '', linkUrl: 'https://plex.tv/link' }),
        check: async () => hooks.check ? hooks.check() : (++pinChecks < 2 ? { state: 'waiting' } : { state: 'linked', servers: [{ id: 'm1', name: 'Cellar', owned: true, connections: [{ uri: 'http://nas:32400', local: true }] }] }),
        plan: async (id: number, serverId: string, url: string) => {
          calls.push({ name: 'plexPlan', args: [id, serverId, url] })
          return plan('library.instance.add', [{ type: 'library.instance.add', after: { kind: 'plex', name: 'Cellar', url } }])
        },
      },
    },
  },
}))

function mountPanel(messages = { en } as Record<string, unknown>, locale = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: messages as never })
  const pinia = createPinia()
  setActivePinia(pinia)
  return mount(LibraryServersPanel, { global: { plugins: [i18n, pinia], stubs: { RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } }, attachTo: document.body })
}

describe('LibraryServersPanel', () => {
  beforeEach(() => {
    calls.length = 0
    pinChecks = 0
    hooks.start = null
    hooks.check = null
    resetLibrary()
    list = [
      { id: 'plex-a', slot: 'plex', kind: 'plex', name: 'Cellar', online: true, items: 7, syncedAt: 1731000000 },
      { id: 'jellyfin-b', slot: 'i1', kind: 'jellyfin', name: 'Büro', online: false, items: 1, error: 'unauthorized' },
    ]
  })

  it('lists the servers with their state, and nothing else is asked', async () => {
    const w = mountPanel()
    await flushPromises()
    expect(w.get('[data-testid="server-plex"]').text()).toContain('Cellar')
    expect(w.get('[data-testid="server-i1"]').text()).toContain('key refused')
    expect(w.text()).toContain('Add a Plex server')
    expect(calls).toEqual([])
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
    w.unmount()
  })

  it('shows the empty state', async () => {
    list = []
    const w = mountPanel()
    await flushPromises()
    expect(w.text()).toContain('No server is connected yet.')
    w.unmount()
  })

  it('changes a server only after the preview is confirmed, and says what the preview names', async () => {
    const w = mountPanel()
    await flushPromises()
    await w.get('[data-testid="server-plex"] button').trigger('click') // Edit
    await flushPromises()
    await w.get('input[type="text"]').setValue('Wohnzimmer')
    await w.get('input[type="password"]').setValue('new-key')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(calls.find((c) => c.name === 'instancePlan')?.args[1]).toEqual({ op: 'edit', name: 'Wohnzimmer', secret: 'new-key' })
    expect(calls.some((c) => c.name === 'apply')).toBe(false)
    const text = w.get('[data-testid="server-plan"]').text()
    expect(text).toContain('Name: Cellar → Wohnzimmer')
    expect(text).toContain('Replace the key')
    expect(text).not.toContain('new-key')
    expect(text).toContain('isn’t responding') // the unreachable warning
    await w.get('[data-testid="server-plan"] button:last-of-type').trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.name === 'apply')?.args).toEqual(['p1'])
    expect(w.find('[data-testid="server-plan"]').exists()).toBe(false)
    w.unmount()
  })

  it('removes a server through a preview that names what stays', async () => {
    const w = mountPanel()
    await flushPromises()
    const remove = w.findAll('[data-testid="server-plex"] button').find((b) => b.text() === 'Remove')!
    await remove.trigger('click')
    await flushPromises()
    const text = w.get('[data-testid="server-plan"]').text()
    expect(text).toContain('Remove “Cellar”')
    expect(text).toContain('7 films and series leave')
    expect(text).toContain('keeps 3 favourites and 2 corrections')
    expect(calls.some((c) => c.name === 'apply')).toBe(false)
    // Cancel leaves everything as it was.
    await w.findAll('[data-testid="server-plan"] button').find((b) => b.text() === 'Cancel')!.trigger('click')
    expect(w.find('[data-testid="server-plan"]').exists()).toBe(false)
    expect(calls.some((c) => c.name === 'apply')).toBe(false)
    w.unmount()
  })

  it('adds a Jellyfin or Emby server: address and key, accounts, preview, confirm', async () => {
    const w = mountPanel()
    await flushPromises()
    await w.findAll('button').find((b) => b.text().startsWith('Add a Jellyfin'))!.trigger('click')
    const form = w.get('[data-testid="jellyfin-add"]')
    await form.get('input[type="url"]').setValue('http://emby:8096')
    await form.get('input[type="password"]').setValue('secret-key')
    await form.trigger('submit')
    await flushPromises()
    expect(calls.find((c) => c.name === 'accounts')?.args[0]).toEqual({ kind: 'jellyfin', url: 'http://emby:8096', secret: 'secret-key' })
    await w.findAll('[data-testid="jellyfin-add"] input[type="radio"]')[1].setValue(true)
    await w.findAll('[data-testid="jellyfin-add"] button').find((b) => b.text() === 'Preview the change')!.trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.name === 'addPlan')?.args[0]).toMatchObject({ kind: 'jellyfin', userId: 'u2', dialect: 'emby' })
    expect(w.get('[data-testid="server-plan"]').text()).toContain('Add the Emby server “Büro” at http://emby:8096')
    expect(calls.some((c) => c.name === 'apply')).toBe(false)
    await w.get('[data-testid="server-plan"] button:last-of-type').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.name === 'apply')).toBe(true)
    w.unmount()
  })

  it('says why a key was refused', async () => {
    const w = mountPanel()
    await flushPromises()
    await w.findAll('button').find((b) => b.text().startsWith('Add a Jellyfin'))!.trigger('click')
    const form = w.get('[data-testid="jellyfin-add"]')
    await form.get('input[type="url"]').setValue('http://emby:8096')
    await form.get('input[type="password"]').setValue('wrong')
    await form.trigger('submit')
    await flushPromises()
    expect(w.text()).toContain('The server refused the key')
    w.unmount()
  })

  it('adds a Plex server with the code sign-in and previews the chosen address', async () => {
    vi.useFakeTimers()
    const w = mountPanel()
    await flushPromises()
    await w.findAll('button').find((b) => b.text() === 'Add a Plex server')!.trigger('click')
    await flushPromises()
    expect(w.get('[data-testid="plex-signin"]').text()).toContain('DH42')
    await vi.advanceTimersByTimeAsync(2000)
    await vi.advanceTimersByTimeAsync(2000)
    await flushPromises()
    expect(w.get('[data-testid="plex-signin"]').text()).toContain('http://nas:32400')
    await w.findAll('[data-testid="plex-signin"] button').find((b) => b.text() === 'Preview the change')!.trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.name === 'plexPlan')?.args).toEqual([4711, 'm1', 'http://nas:32400'])
    expect(w.get('[data-testid="server-plan"]').text()).toContain('Plex server “Cellar”')
    vi.useRealTimers()
    w.unmount()
  })

  describe('Plex sign-in that ends early', () => {
    const deferred = <T,>() => {
      let resolve!: (v: T) => void
      const promise = new Promise<T>((r) => (resolve = r))
      return { promise, resolve }
    }
    const pinA = { id: 1, code: 'AAAA', expiresAt: '', linkUrl: 'https://plex.tv/link' }
    const pinB = { id: 2, code: 'BBBB', expiresAt: '', linkUrl: 'https://plex.tv/link' }
    const addPlex = (w: ReturnType<typeof mountPanel>) => w.findAll('button').find((b) => b.text() === 'Add a Plex server')!.trigger('click')
    const cancelPanel = (w: ReturnType<typeof mountPanel>) => w.findAll('[data-testid="plex-signin"] button').find((b) => b.text() === 'Cancel')!.trigger('click')

    afterEach(() => {
      vi.useRealTimers()
    })

    it('Cancel before the code arrives leaves no polling behind', async () => {
      vi.useFakeTimers()
      const started = deferred<typeof pinA>()
      hooks.start = () => started.promise
      let checks = 0
      hooks.check = async () => (++checks, { state: 'waiting' })
      const w = mountPanel()
      await flushPromises()
      await addPlex(w)
      await cancelPanel(w)
      expect(w.find('[data-testid="plex-signin"]').exists()).toBe(false)
      started.resolve(pinA)
      await vi.advanceTimersByTimeAsync(10_000)
      expect(checks).toBe(0)
      expect(w.find('[data-testid="plex-signin"]').exists()).toBe(false)
      w.unmount()
    })

    it('leaving the page before the code arrives leaves no polling behind', async () => {
      vi.useFakeTimers()
      const started = deferred<typeof pinA>()
      hooks.start = () => started.promise
      let checks = 0
      hooks.check = async () => (++checks, { state: 'waiting' })
      const w = mountPanel()
      await flushPromises()
      await addPlex(w)
      w.unmount()
      started.resolve(pinA)
      await vi.advanceTimersByTimeAsync(10_000)
      expect(checks).toBe(0)
    })

    it('a check that is already out when Cancel is pressed changes nothing', async () => {
      vi.useFakeTimers()
      hooks.start = async () => pinA
      const answer = deferred<unknown>()
      let checks = 0
      hooks.check = () => (++checks, answer.promise)
      const w = mountPanel()
      await flushPromises()
      await addPlex(w)
      await vi.advanceTimersByTimeAsync(2000)
      expect(checks).toBe(1)
      // Slow answer: no second check starts on top of it.
      await vi.advanceTimersByTimeAsync(6000)
      expect(checks).toBe(1)
      await cancelPanel(w)
      answer.resolve({ state: 'linked', servers: [{ id: 'm1', name: 'Cellar', owned: true, connections: [{ uri: 'http://nas:32400', local: true }] }] })
      await vi.advanceTimersByTimeAsync(6000)
      expect(checks).toBe(1)
      expect(w.find('[data-testid="plex-signin"]').exists()).toBe(false)
      w.unmount()
    })

    it('start A, cancel, start B, A answers last: only B shows and polls', async () => {
      vi.useFakeTimers()
      const a = deferred<typeof pinA>()
      const b = deferred<typeof pinB>()
      hooks.start = vi.fn().mockReturnValueOnce(a.promise).mockReturnValueOnce(b.promise)
      hooks.check = async () => ({ state: 'waiting' })
      const w = mountPanel()
      await flushPromises()
      await addPlex(w)
      await cancelPanel(w)
      await addPlex(w)
      b.resolve(pinB)
      await flushPromises()
      a.resolve(pinA)
      await flushPromises()
      expect(w.get('[data-testid="plex-signin"]').text()).toContain('BBBB')
      expect(w.get('[data-testid="plex-signin"]').text()).not.toContain('AAAA')
      w.unmount()
    })
  })

  it('starts a read now for one server', async () => {
    const w = mountPanel()
    await flushPromises()
    await w.findAll('[data-testid="server-plex"] button').find((b) => b.text() === 'Refresh library now')!.trigger('click')
    await flushPromises()
    expect(calls.find((c) => c.name === 'sync')?.args).toEqual(['plex-a'])
    expect(w.get('[data-testid="server-plex"]').text()).toContain('DreamHub is refreshing the library')
    w.unmount()
  })

  it('speaks German too', async () => {
    const w = mountPanel({ en, de }, 'de')
    await flushPromises()
    expect(w.text()).toContain('Medienserver')
    expect(w.text()).toContain('Plex-Server hinzufügen')
    w.unmount()
  })
})

describe('Settings → Library points to the boxes', () => {
  it('names the place of the switch Show in the library only with more than one box', async () => {
    list = []
    const one = mountPanel()
    await flushPromises()
    expect(one.find('[data-testid="library-boxes-pointer"]').exists()).toBe(false)
    one.unmount()
    const w = mountPanel()
    useBoxesStore().boxes = [{ id: 'a' }, { id: 'b' }] as never
    await flushPromises()
    const p = w.get('[data-testid="library-boxes-pointer"]')
    expect(p.text()).toContain('Settings → Boxes')
    expect(p.get('a').attributes('href')).toBe('/settings/boxes')
    w.unmount()
  })
})
