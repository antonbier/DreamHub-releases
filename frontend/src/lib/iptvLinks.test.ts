import { describe, expect, it } from 'vitest'
import { iptvQuery, isOldIptvLink } from './iptvLinks'

describe('old IPTV links', () => {
  it('drops the tab and keeps what the page understands', () => {
    expect(iptvQuery({ tab: 'channels', q: 'ZDF', source: 'p:3', scope: 'fav', group: 'News', folder: '4', junk: 'x' })).toEqual({ q: 'ZDF', source: 'p:3', scope: 'fav', group: 'News', folder: '4' })
  })
  it('lets a place that was a tab open as a sheet or dialog', () => {
    expect(iptvQuery({ tab: 'guide' })).toEqual({ open: 'sources' })
    expect(iptvQuery({ tab: 'providers' })).toEqual({ open: 'manage' })
    expect(iptvQuery({ tab: 'netcast' })).toEqual({ open: 'manage' })
    expect(iptvQuery({ tab: 'bouquets' })).toEqual({})
    expect(iptvQuery({ tab: 'iptv' })).toEqual({})
  })
  it('accepts only the places it knows', () => {
    expect(iptvQuery({ open: 'manage' })).toEqual({ open: 'manage' })
    expect(iptvQuery({ open: 'evil' })).toEqual({})
    expect(iptvQuery({ q: ['a', 'b'], source: '' })).toEqual({})
  })
  it('knows an old address by its tab', () => {
    expect(isOldIptvLink({ tab: 'guide' })).toBe(true)
    expect(isOldIptvLink({ q: 'ZDF' })).toBe(false)
  })
})
