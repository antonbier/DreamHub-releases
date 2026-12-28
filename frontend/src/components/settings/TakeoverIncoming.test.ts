import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { computed } from 'vue'
import { createI18n } from 'vue-i18n'
import { createPinia, setActivePinia } from 'pinia'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import TakeoverIncoming from './TakeoverIncoming.vue'
import type { IncomingTakeover } from '@/api/types'

const calls: { name: string; args: unknown[] }[] = []
let request: IncomingTakeover | null = null

vi.mock('@/api/client', () => ({
  api: {
    system: {
      takeoverIncoming: async () => ({ request }),
      takeoverConfirmPlan: async (...args: unknown[]) => {
        calls.push({ name: 'plan', args })
        return {
          plan: {
            id: 'p1',
            action: 'system.takeover',
            createdAt: '',
            expiresAt: '',
            changes: [
              { type: 'takeover.to', after: { hub: 'Hub: unraid', address: '192.168.1.50' } },
              { type: 'takeover.settings', after: 12 },
              { type: 'takeover.dashboard' },
              { type: 'takeover.section.iptv' },
              { type: 'takeover.secret.tmdb.apiKey' },
              { type: 'takeover.profile', after: 'Anna' },
              { type: 'takeover.ca' },
            ],
            warnings: [{ code: 'takeover.caLeaves' }],
          },
        }
      },
      takeoverDecline: async (...args: unknown[]) => {
        calls.push({ name: 'decline', args })
      },
    },
    plans: {
      apply: async (id: string) => {
        calls.push({ name: 'apply', args: [id] })
        return { planId: id }
      },
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: computed(() => 'UTC') }) }))
vi.mock('@/composables/usePlanError', () => ({ usePlanError: () => ({ planErrorMessage: (e: { code?: string }) => `error:${e.code}` }) }))

async function mountIt() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(TakeoverIncoming, { global: { plugins: [i18n] }, attachTo: document.body })
  await flushPromises()
  return w
}

const button = (w: VueWrapper, text: string) => w.findAll('button').find((b) => b.text() === text)!

const pending: IncomingTakeover = {
  id: 'r1',
  hub: 'Hub: unraid',
  address: '192.168.1.50',
  secrets: true,
  ca: true,
  encrypted: true,
  state: 'pending',
  createdAt: '2026-11-10T12:00:00Z',
  expiresAt: '2026-11-10T12:10:00Z',
}

describe('A takeover request on the box', () => {
  beforeEach(() => setActivePinia(createPinia()))
  afterEach(() => {
    document.body.innerHTML = ''
    calls.length = 0
    request = null
  })

  it('shows nothing without a request', async () => {
    const w = await mountIt()
    expect(w.text()).toBe('')
  })

  it('names the asking hub and its address, and lists what would leave by name', async () => {
    request = { ...pending }
    const w = await mountIt()
    expect(w.text()).toContain('Hub: unraid at 192.168.1.50')
    expect(w.text()).toContain('secrets and profiles')
    expect(w.text()).toContain('the certificate authority')
    expect(await axeViolations(w.element)).toEqual([])

    await button(w, 'Review…').trigger('click')
    await flushPromises()
    expect(calls).toEqual([{ name: 'plan', args: ['r1'] }])
    const text = w.text()
    expect(text).toContain('Hands this to Hub: unraid (192.168.1.50), once:')
    expect(text).toContain('12 settings')
    expect(text).toContain('IPTV favourites and folders')
    expect(text).toContain('secrets: TMDB')
    expect(text).toContain('profiles with their PINs: Anna')

    await button(w, 'Hand over').trigger('click')
    await flushPromises()
    expect(calls[1]).toEqual({ name: 'apply', args: ['p1'] })
    expect(w.text()).toContain('Backup handed over.')
  })

  it('declines', async () => {
    request = { ...pending, secrets: false, ca: false, encrypted: false }
    const w = await mountIt()
    expect(w.text()).toContain('nothing secret leaves')
    await button(w, 'Decline').trigger('click')
    await flushPromises()
    expect(calls).toEqual([{ name: 'decline', args: ['r1'] }])
    expect(w.text()).toBe('')
  })
})
