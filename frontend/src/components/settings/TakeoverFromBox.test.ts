import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { computed } from 'vue'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import TakeoverFromBox from './TakeoverFromBox.vue'
import type { BoxInfo } from '@/api/types'

const calls: { name: string; args: unknown[] }[] = []
let boxes: Partial<BoxInfo>[] = []
let polls = 0

vi.mock('@/api/client', () => ({
  api: {
    boxes: { list: async () => ({ boxes, default: 'main' }) },
    system: {
      takeoverStart: async (...args: unknown[]) => {
        calls.push({ name: 'start', args })
        return { id: 't1', box: 'main', expiresAt: '2026-11-10T12:10:00Z' }
      },
      takeoverRestorePlan: async (...args: unknown[]) => {
        calls.push({ name: 'restore', args })
        polls++
        if (polls < 2) return { state: 'pending', expiresAt: '2026-11-10T12:10:00Z' }
        return { plan: { id: 'p1', action: 'system.restore', createdAt: '', expiresAt: '', changes: [{ type: 'dashboard' }], warnings: [] } }
      },
      takeoverCancel: async (...args: unknown[]) => {
        calls.push({ name: 'cancel', args })
      },
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: computed(() => 'UTC') }) }))
vi.mock('@/composables/usePlanError', () => ({ usePlanError: () => ({ planErrorMessage: (e: { code?: string }) => `error:${e.code}` }) }))

async function mountIt(props = { password: 'correct horse battery', ready: true, include: { secrets: true, ca: false } }) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(TakeoverFromBox, { props, global: { plugins: [i18n] }, attachTo: document.body })
  await flushPromises()
  return w
}

describe('Take over from the box', () => {
  beforeEach(() => {
    polls = 0
  })
  afterEach(() => {
    vi.useRealTimers()
    document.body.innerHTML = ''
    calls.length = 0
    boxes = []
  })

  it('is only offered with a paired box', async () => {
    boxes = [{ id: 'main', name: 'Living room', paired: false }]
    const w = await mountIt()
    expect(w.text()).toBe('')
  })

  it('asks, waits for the box and hands the plan on', async () => {
    boxes = [{ id: 'main', name: 'Living room', paired: true }]
    const w = await mountIt()
    expect(await axeViolations(w.element)).toEqual([])
    vi.useFakeTimers()
    await w.find('button').trigger('click')
    await flushPromises()
    expect(calls[0]).toEqual({ name: 'start', args: ['main', 'correct horse battery', { secrets: true, ca: false }] })
    expect(w.text()).toContain('Waiting for Living room')

    await vi.advanceTimersByTimeAsync(3000)
    expect(w.text()).toContain('Waiting for Living room')
    await vi.advanceTimersByTimeAsync(3000)
    await flushPromises()
    expect(calls.filter((c) => c.name === 'restore')).toHaveLength(2)
    expect(calls[1].args).toEqual(['t1', { password: 'correct horse battery' }])
    const planned = w.emitted('planned')
    expect(planned?.[0]?.[0]).toMatchObject({ id: 't1', password: 'correct horse battery', plan: { id: 'p1' } })
  })

  it('cancels while waiting', async () => {
    boxes = [{ id: 'main', name: 'Living room', paired: true }]
    const w = await mountIt()
    vi.useFakeTimers()
    await w.find('button').trigger('click')
    await flushPromises()
    await w.findAll('button').find((b) => b.text() === 'Cancel')!.trigger('click')
    await flushPromises()
    expect(calls.at(-1)).toEqual({ name: 'cancel', args: ['t1'] })
    await vi.advanceTimersByTimeAsync(6000)
    expect(calls.filter((c) => c.name === 'restore')).toHaveLength(0)
  })
})
