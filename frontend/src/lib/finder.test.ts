import { describe, expect, it } from 'vitest'
import { appendServices, finderProviders, findChannels, noFinderFilters, providerKey, splitForBouquet, symbolsLast, takeable } from './finder'
import type { ChannelInfo } from '@/api/types'

const ch = (o: Partial<ChannelInfo> & { ref: string; name: string }): ChannelInfo => ({ kind: 'tv', firstSeen: 0, bouquets: [], ...o })
const all: ChannelInfo[] = [
  ch({ ref: '1:0:19:1:1:1:C00000:0:0:0:', name: 'Das Erste HD', quality: 'hd', satellite: '192', provider: 'ARD', bouquets: ['Free'] }),
  ch({ ref: '1:0:1:2:1:1:C00000:0:0:0:', name: 'Sky Cinema', quality: 'sd', satellite: '192', provider: 'Sky', pay: true, new: true }),
  ch({ ref: '1:0:1:3:1:1:EEEE0000:0:0:0:', name: 'ZDF DVB-T', satellite: 'T', provider: 'ZDF' }),
  ch({ ref: '1:0:2:4:1:1:C00000:0:0:0:', name: 'Radio X', kind: 'radio', satellite: '192' }),
  ch({ ref: '4097:0:1:0:0:0:0:0:0:0:http://x:Vavoo', name: 'Vavoo One', stream: 'iptv', bouquets: ['Net'] }),
  ch({ ref: '1:0:1:5:1:1:C00000:0:0:0:', name: 'Old', gone: true }),
]
const names = (l: ChannelInfo[]) => l.map((c) => c.name)

describe('findChannels', () => {
  it('shows everything without a filter', () => {
    expect(findChannels(all, noFinderFilters(), 'en')).toHaveLength(6)
  })
  it('filters by Empfang: a satellite, the antenna', () => {
    expect(names(findChannels(all, { ...noFinderFilters(), reception: '192' }, 'en'))).toEqual(['Das Erste HD', 'Sky Cinema', 'Radio X'])
    expect(names(findChannels(all, { ...noFinderFilters(), reception: 'T' }, 'en'))).toEqual(['ZDF DVB-T'])
  })
  it('suspends Empfang and Anbieter while IPTV is chosen, as their controls are hidden then (F-036)', () => {
    const f = { ...noFinderFilters(), origin: 'iptv' as const, reception: '192', provider: providerKey('ARD') }
    expect(names(findChannels(all, f, 'en'))).toEqual(['Vavoo One'])
    // the constraints are back as soon as the origin is not IPTV
    expect(names(findChannels(all, { ...f, origin: 'all' }, 'en'))).toEqual(['Das Erste HD'])
  })
  it('filters by Qualität', () => {
    expect(names(findChannels(all, { ...noFinderFilters(), quality: 'hd' }, 'en'))).toEqual(['Das Erste HD'])
  })
  it('filters by Neu seit dem Suchlauf and In keinem Bouquet', () => {
    expect(names(findChannels(all, { ...noFinderFilters(), onlyNew: true }, 'en'))).toEqual(['Sky Cinema'])
    expect(names(findChannels(all, { ...noFinderFilters(), onlyUnused: true }, 'en'))).not.toContain('Das Erste HD')
    expect(names(findChannels(all, { ...noFinderFilters(), onlyUnused: true }, 'en'))).not.toContain('Vavoo One')
  })
  it('filters by Zugang and Art', () => {
    expect(names(findChannels(all, { ...noFinderFilters(), access: 'pay' }, 'en'))).toEqual(['Sky Cinema'])
    expect(names(findChannels(all, { ...noFinderFilters(), kind: 'radio' }, 'en'))).toEqual(['Radio X'])
  })
  it('searches names and providers', () => {
    expect(names(findChannels(all, { ...noFinderFilters(), search: 'sky' }, 'en'))).toEqual(['Sky Cinema'])
  })
  // W21: a chosen provider whose channels the search removes stays in the choices, with 0.
  it('keeps the chosen provider listed with a count of 0 when the search leaves none of its channels', () => {
    const f = { ...noFinderFilters(), provider: providerKey('ARD'), search: 'zdf' }
    const p = finderProviders(all, f, 'en')
    expect(p.find((x) => x.name === 'ARD')).toEqual({ key: 'ard', name: 'ARD', count: 0 })
  })
  it('offers the providers of what else passes', () => {
    const p = finderProviders(all, { ...noFinderFilters(), reception: '192' }, 'en')
    expect(p.map((x) => x.name)).toEqual(['', 'ARD', 'Sky'])
  })
})

describe('providers spelled several ways, and symbol names', () => {
  const spelled = [
    ch({ ref: '1:0:1:1:1:1:C00000:0:0:0:', name: 'A', provider: 'DIGITAL+' }),
    ch({ ref: '1:0:1:2:1:1:C00000:0:0:0:', name: 'B', provider: 'DIGITAL+' }),
    ch({ ref: '1:0:1:3:1:1:C00000:0:0:0:', name: 'C', provider: 'Digital +' }),
    ch({ ref: '1:0:1:4:1:1:C00000:0:0:0:', name: 'D', provider: 'Cyfrowy Polsat S.A.' }),
    ch({ ref: '1:0:1:5:1:1:C00000:0:0:0:', name: 'E', provider: 'Cyfrowy Polsat S. A.' }),
  ]
  it('counts one provider once, under the spelling most channels use, and the filter finds every spelling', () => {
    const p = finderProviders(spelled, noFinderFilters(), 'en')
    expect(p.map((x) => [x.name, x.count])).toEqual([['Cyfrowy Polsat S.A.', 2], ['DIGITAL+', 3]])
    expect(names(findChannels(spelled, { ...noFinderFilters(), provider: providerKey('Digital+') }, 'en'))).toEqual(['A', 'B', 'C'])
  })
  it('lists symbol names after the others', () => {
    const l = [{ name: '!ARABIA' }, { name: '#VAMOS' }, { name: 'Das Erste' }, { name: '3sat' }]
    expect(symbolsLast(l).map((c) => c.name)).toEqual(['Das Erste', '3sat', '!ARABIA', '#VAMOS'])
  })
})

describe('taking channels into a bouquet', () => {
  it('only the box’s own, present services can be taken', () => {
    expect(all.filter(takeable)).toHaveLength(4)
  })
  it('keeps the channels of the bouquet’s kind and names the others', () => {
    const r = splitForBouquet(all.slice(0, 4), 'tv')
    expect(names(r.fit)).toEqual(['Das Erste HD', 'Sky Cinema', 'ZDF DVB-T'])
    expect(names(r.other)).toEqual(['Radio X'])
  })
  it('appends at the end and skips what the bouquet holds', () => {
    const r = appendServices([{ ref: '1:0:19:1:1:1:C00000:0:0:0:', name: 'Das Erste HD' }, { ref: '', name: 'Head', marker: true }], all.slice(0, 2))
    expect(r.added).toBe(1)
    expect(r.already).toBe(1)
    expect(r.entries.map((e) => e.name)).toEqual(['Das Erste HD', 'Head', 'Sky Cinema'])
  })
})

describe('serviceKey', () => {
  it('is the first ten fields, upper case', async () => {
    const { serviceKey } = await import('./serviceList')
    expect(serviceKey('1:0:19:abc:1:1:c00000:0:0:0:extra')).toBe('1:0:19:ABC:1:1:C00000:0:0:0')
  })
})
