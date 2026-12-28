import { describe, expect, it } from 'vitest'
import { filtersFromQuery, passes } from './channelFilters'

describe('channel filters', () => {
  const tuner = { kind: 'tv' as const }
  const iptvTv = { kind: 'tv' as const, stream: 'iptv' as const }
  const iptvRadio = { kind: 'radio' as const, stream: 'netcast' as const }

  it('combines Kind and Origin', () => {
    expect(passes(tuner, 'all', 'all')).toBe(true)
    expect(passes(iptvRadio, 'all', 'iptv')).toBe(true)
    expect(passes(iptvRadio, 'tv', 'iptv')).toBe(false)
    expect(passes(iptvTv, 'tv', 'tuner')).toBe(false)
    expect(passes(tuner, 'tv', 'tuner')).toBe(true)
    expect(passes(tuner, 'radio', 'all')).toBe(false)
  })

  it('reads the old and the new links', () => {
    expect(filtersFromQuery({})).toEqual({ kind: 'all', origin: 'all' })
    expect(filtersFromQuery({ kind: 'iptv' })).toEqual({ kind: 'all', origin: 'iptv' })
    expect(filtersFromQuery({ kind: 'radio' })).toEqual({ kind: 'radio', origin: 'tuner' })
    expect(filtersFromQuery({ kind: 'tv' })).toEqual({ kind: 'tv', origin: 'tuner' })
    expect(filtersFromQuery({ kind: 'tv', origin: 'iptv' })).toEqual({ kind: 'tv', origin: 'iptv' })
    expect(filtersFromQuery({ origin: 'iptv' })).toEqual({ kind: 'all', origin: 'iptv' })
    expect(filtersFromQuery({ kind: 'nonsense', origin: 'x' })).toEqual({ kind: 'all', origin: 'all' })
  })
})

describe('access filter', () => {
  const pay = { kind: 'tv' as const, pay: true }
  const free = { kind: 'tv' as const }
  it('keeps pay or free channels, and everything without the filter', () => {
    expect(passes(pay, 'all', 'all', 'pay')).toBe(true)
    expect(passes(free, 'all', 'all', 'pay')).toBe(false)
    expect(passes(pay, 'all', 'all', 'free')).toBe(false)
    expect(passes(free, 'all', 'all', 'free')).toBe(true)
    expect(passes(pay, 'all', 'all')).toBe(true)
  })
  it('treats an internet entry as free and combines with the other filters', () => {
    expect(passes({ kind: 'tv', stream: 'iptv' }, 'all', 'all', 'free')).toBe(true)
    expect(passes({ kind: 'tv', stream: 'iptv' }, 'all', 'all', 'pay')).toBe(false)
    expect(passes(pay, 'radio', 'all', 'pay')).toBe(false)
    expect(passes(pay, 'tv', 'iptv', 'pay')).toBe(false)
  })
})
