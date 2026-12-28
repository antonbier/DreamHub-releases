import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import ChannelHistory from './ChannelHistory.vue'

let backups: { filename: string; createdAt: string; summary: string; available?: boolean; hasCopy?: boolean }[] = []
const applied: string[] = []
const restoreAsked: string[] = []
let planned: unknown = { id: 'p1', summary: 'Restore', changes: [], expiresAt: '' }

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    channels: {
      backups: async () => ({ backups, dir: '/tmp' }),
      planRestore: async (filename: string) => {
        restoreAsked.push(filename)
        return { plan: planned }
      },
    },
    plans: { apply: async (id: string) => void applied.push(id) },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))

function mountIt(editor = true) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  return mount(ChannelHistory, { props: { editor }, global: { plugins: [i18n], stubs: { PlanPreview: { props: ['plan'], emits: ['confirm'], template: '<div><slot /><button data-test="confirm" @click="$emit(\'confirm\')">go</button></div>' } } } })
}

beforeEach(() => {
  applied.length = 0
  restoreAsked.length = 0
  backups = [
    { filename: 'dreamhub_a', createdAt: '2026-11-30T10:00:00Z', summary: 'Deleted bouquet "Kids"', available: true },
    { filename: 'dreamhub_b', createdAt: '2026-11-29T10:00:00Z', summary: 'Moved 3 channels', available: false },
    { filename: 'dreamhub_d', createdAt: '2026-11-29T09:00:00Z', summary: '3 moved', available: false, hasCopy: true },
    { filename: 'dreamhub_c', createdAt: '2026-11-28T10:00:00Z', summary: 'Renamed', available: undefined },
  ]
})

describe('ChannelHistory', () => {
  it('says plainly that the box loses its backups when it restarts', async () => {
    const w = mountIt()
    await flushPromises()
    expect(w.get('[data-test="history-tmp-note"]').text()).toContain('/tmp')
    expect(w.get('[data-test="history-tmp-note"]').text()).toContain('restarts')
  })

  it('offers no restore for a backup whose file is gone, one where it is there or not known', async () => {
    const w = mountIt()
    await flushPromises()
    const rows = w.findAll('li')
    expect(rows).toHaveLength(4)
    expect(rows[0].text()).toContain('Restore')
    expect(rows[1].find('[data-test="history-gone"]').exists()).toBe(true)
    expect(rows[1].text()).not.toContain('Restore')
    // The box's file is gone but DreamHub holds its own copy: restorable.
    expect(rows[2].find('[data-test="history-gone"]').exists()).toBe(false)
    expect(rows[2].text()).toContain('Restore')
    expect(rows[3].text()).toContain('Restore')
    expect(rows[3].find('[data-test="history-gone"]').exists()).toBe(false)
  })

  it('previews, applies and tells the page it is done', async () => {
    const w = mountIt()
    await flushPromises()
    await w.findAll('li')[0].find('button').trigger('click')
    await flushPromises()
    expect(restoreAsked).toEqual(['dreamhub_a'])
    await w.get('[data-test="confirm"]').trigger('click')
    await flushPromises()
    expect(applied).toEqual(['p1'])
    expect(w.emitted('done')?.[0]?.[0]).toBe(en.channels.backups.restored)
  })

  it('lists what a restore from the held copy changes (F-030)', async () => {
    planned = { id: 'p1', summary: 'Restore', expiresAt: '', changes: [{ type: 'channel.rename', before: { name: 'Das Erste' }, after: { newName: 'Erste' } }] }
    const w = mountIt()
    await flushPromises()
    await w.findAll('li')[2].find('button').trigger('click')
    await flushPromises()
    expect(w.get('[data-test="restore-ask"]').text()).toContain('Below is what changes')
    expect(w.get('[data-test="restore-changes"]').text()).toContain('Das Erste')
  })

  it('warns about the whole list when the plan restores the box backup, also for a row with a copy (F-030)', async () => {
    planned = { id: 'p1', summary: 'Restore', expiresAt: '', changes: [{ type: 'channels.restore', after: { filename: 'dreamhub_d' } }] }
    const w = mountIt()
    await flushPromises()
    await w.findAll('li')[2].find('button').trigger('click')
    await flushPromises()
    expect(w.get('[data-test="restore-ask"]').text()).toContain('Everything changed since is lost')
    expect(w.find('[data-test="restore-changes"]').exists()).toBe(false)
  })

  it('without the editor plugin it says so and asks for nothing', async () => {
    backups = []
    const w = mountIt(false)
    await flushPromises()
    expect(w.text()).toContain(en.channels.noEditor)
    expect(w.find('[data-test="history-list"]').exists()).toBe(false)
  })
})
