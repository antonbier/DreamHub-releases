import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import IptvChannelProperties from './IptvChannelProperties.vue'

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: { netcast: { channelBouquets: async () => ({ bouquets: [] }) }, channels: {}, health: async () => ({}) },
}))
vi.mock('@/components/channels/ChannelLogoPicker.vue', () => ({ default: { props: ['channel'], template: '<div data-test="picker">{{ channel.ref }}|{{ channel.name }}</div>' } }))

const row = { provider: 'netcast:one', source: 'One', c: { id: 1, name: 'Alpen', ref: 'c1' }, token: 't' }
const self = { provider: 'netcast:one', providerName: 'One', channel: 'c1', name: 'Alpen', streams: 1, logoRef: 'iptv:abc' }

function mountIt(props: Record<string, unknown> = {}) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  return mount(IptvChannelProperties, {
    props: { row: row as never, sources: [self], loading: false, split: false, guideName: '', byHand: false, canPlay: true, canManage: true, canChangeGuide: false, canHide: false, ...props },
    global: { plugins: [i18n, createPinia()] },
  })
}

describe('IptvChannelProperties picon', () => {
  it('offers the picon picker for the channel itself, under its alias', async () => {
    const w = mountIt()
    await flushPromises()
    expect(w.find('[data-test="picker"]').exists()).toBe(false)
    await w.get('[data-test="picon-open"]').trigger('click')
    expect(w.get('[data-test="picker"]').text()).toBe('iptv:abc|Alpen')
  })

  it('has no picon section for someone who may not manage channels', async () => {
    const w = mountIt({ canManage: false })
    await flushPromises()
    expect(w.find('[data-test="picon-open"]').exists()).toBe(false)
  })
})

describe('IptvChannelProperties guide', () => {
  it('says where the programme comes from, or that none was found and what to do', async () => {
    let w = mountIt({ guideName: 'rytec de basic', guideReady: true, canChangeGuide: true })
    expect(w.text()).toContain('Programme from: rytec de basic')
    w = mountIt({ guideReady: true, hasProgramme: true })
    expect(w.text()).toContain("Programme from the box's own guide.")
    w = mountIt({ guideReady: true, canChangeGuide: true })
    expect(w.text()).toContain('No programme found.')
    expect(w.text()).toContain('Find a guide…')
    w = mountIt({ guideReady: false })
    expect(w.text()).not.toContain('No programme found.')
  })
})
