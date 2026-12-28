import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import ChannelSatellites from './ChannelSatellites.vue'

let found = true
const transponderCalls: string[] = []
vi.mock('@/api/client', () => ({
  api: {
    channels: {
      satellites: async () => ({
        found,
        source: found ? '/etc/tuxbox/satellites.xml' : '',
        satellites: found
          ? [
              { key: '192', name: 'Astra 1KR/1L/1M/1N (19.2E)', transponders: 2, services: 120, inUse: true },
              { key: '-8', name: 'Thor 5/6/7 (0.8W)', transponders: 1, services: 0, inUse: false },
              { key: '130', name: 'Hotbird 13.0E', transponders: 0, services: 0, inUse: false },
              { key: '235', transponders: 0, services: 4, inUse: true },
            ]
          : [],
      }),
      satelliteTransponders: async (key: string) => {
        transponderCalls.push(key)
        return { key, name: 'x', transponders: [{ frequency: 12663, symbolRate: 22000, polarization: 'H', system: 'DVB-S2', modulation: '8PSK', fec: '3/4' }, { frequency: 11494, symbolRate: 22000, polarization: 'V', system: 'DVB-S' }] }
      },
    },
  },
}))

async function mountIt() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: { template: '<div/>' } }, { path: '/channels', component: { template: '<div/>' } }] })
  await router.push('/')
  const preview = {
    props: ['plan', 'confirmLabel', 'error', 'busy'],
    template: '<div data-test="preview"><slot /><span data-test="label">{{ confirmLabel }}</span><button data-test="confirm" @click="$emit(\'confirm\')">go</button><button data-test="cancel" @click="$emit(\'cancel\')">x</button></div>',
  }
  const w = mount(ChannelSatellites, { global: { plugins: [i18n, router], stubs: { PlanPreview: preview } } })
  await flushPromises()
  return { w, router }
}

beforeEach(() => {
  found = true
  transponderCalls.length = 0
})

describe('ChannelSatellites', () => {
  it('lists the satellites in use first, then the others', async () => {
    const { w } = await mountIt()
    const names = w.findAll('[data-test="satellite"]').map((s) => s.find('button').text())
    expect(names[0]).toContain('Astra 1KR/1L/1M/1N (19.2E)')
    expect(names[1]).toContain('23.5° E') // in use, but not in the file: the position stands in for the name
    expect(names[2]).toContain('Thor')
    expect(names[3]).toContain('Hotbird')
    expect(w.text()).toContain('In use (2)')
    expect(w.text()).toContain('Not in use (2)')
    expect(w.text()).toContain('Read from /etc/tuxbox/satellites.xml')
  })

  it('reads the transponders of one satellite when it is opened, and not before', async () => {
    const { w } = await mountIt()
    expect(transponderCalls).toEqual([])
    await w.findAll('[data-test="satellite"]')[0].find('button').trigger('click')
    await flushPromises()
    expect(transponderCalls).toEqual(['192'])
    const rows = w.findAll('[data-test="transponders"] tbody tr').map((r) => r.findAll('td').map((c) => c.text()))
    expect(rows[0]).toEqual(['12,663', 'H', '22,000', '3/4', 'DVB-S2', '8PSK'])
    expect(rows[1].slice(0, 2)).toEqual(['11,494', 'V'])
    // opening it again closes it
    await w.findAll('[data-test="satellite"]')[0].find('button').trigger('click')
    expect(w.find('[data-test="transponders"]').exists()).toBe(false)
  })

  it('asks nothing for a position the file does not list', async () => {
    const { w } = await mountIt()
    await w.findAll('[data-test="satellite"]')[1].find('button').trigger('click')
    await flushPromises()
    expect(transponderCalls).toEqual([])
    expect(w.text()).toContain(en.channels.satellites.noTransponders)
  })

  it('links the services of a satellite to the channel finder, narrowed to it', async () => {
    const { w } = await mountIt()
    const link = w.findAll('[data-test="satellite-services"]')[0]
    expect(link.text()).toBe('120 services')
    expect(link.attributes('href')).toBe('/channels?tab=find&satellite=192')
    // a satellite without services has no link
    expect(w.findAll('[data-test="satellite-services"]')).toHaveLength(2)
  })

  it('searches by name or position', async () => {
    const { w } = await mountIt()
    await w.get('input[type="search"]').setValue('0.8')
    expect(w.findAll('[data-test="satellite"]')).toHaveLength(1)
    expect(w.text()).toContain('Thor')
  })

  it('says so when the box gave out no satellites.xml', async () => {
    found = false
    const { w } = await mountIt()
    expect(w.find('[data-test="satellites-none"]').exists()).toBe(true)
    expect(w.findAll('[data-test="satellite"]')).toHaveLength(0)
  })

  // B12: the current list

  it('has no update block any more: the satellite list is read only', async () => {
    const { w } = await mountIt()
    expect(w.find('[data-test="sat-update"]').exists()).toBe(false)
    expect(w.findAll('button').filter((b) => /list|update/i.test(b.text()) && !b.attributes('aria-expanded'))).toHaveLength(0)
  })
})
