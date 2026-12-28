import { describe, expect, it } from 'vitest'
import { dotOf, forEveryone, isRadio, matchesChip, moveSource, settingOf, splitSources } from './iptvSources'

const s = (over: Record<string, unknown>) => ({ name: 'X', kind: 'playlist' as const, ref: 'p:1', state: 'ready' as const, ...over })

describe('iptvSources', () => {
  it('tells radio from TV', () => {
    expect(isRadio(s({ kind: 'netcast', mediaType: 'playlist_radio', name: 'Kodi Radio' }))).toBe(true)
    expect(isRadio(s({ kind: 'netcast', mediaType: 'playlist_live', name: 'Radio Kodi' }))).toBe(false)
    expect(isRadio(s({ name: 'My Radio list' }))).toBe(true)
    expect(isRadio(s({ name: 'Radiology' }))).toBe(false)
    expect(matchesChip(s({ name: 'Music radio' }), 'tv')).toBe(false)
    expect(matchesChip(s({ name: 'Music radio' }), 'radio')).toBe(true)
    expect(matchesChip(s({ name: 'Music radio' }), 'all')).toBe(true)
  })
  it('puts Netcast in one row', () => {
    const r = splitSources([s({ kind: 'netcast', ref: 'netcast:a' }), s({ ref: 'p:2' }), s({ kind: 'xtream', ref: 'p:3' })])
    expect(r.netcast.map((x) => x.ref)).toEqual(['netcast:a'])
    expect(r.own.map((x) => x.ref)).toEqual(['p:2', 'p:3'])
  })
  it('reads the state dot', () => {
    expect(dotOf({ state: 'ready' }, false, true, true)).toBe('problem')
    expect(dotOf({ state: 'ready' }, true, false, false)).toBe('busy')
    expect(dotOf({ state: 'waiting' }, false, false, false)).toBe('idle')
    expect(dotOf({ state: 'ready' }, false, false, true)).toBe('ok')
  })
  it('moves a source and keeps the others', () => {
    const l = [{ ref: 'a' }, { ref: 'b' }, { ref: 'c' }]
    expect(moveSource(l, 'b', -1).map((x) => x.ref)).toEqual(['b', 'a', 'c'])
    expect(moveSource(l, 'a', -1)).toBe(l)
    expect(moveSource(l, 'c', 1)).toBe(l)
  })
  it('sends only the switches that are set', () => {
    expect(settingOf({ ...s({}), ref: 'p:1' } as never)).toEqual({ ref: 'p:1' })
    expect(settingOf({ ...s({}), ref: 'p:1', hidden: true, profiles: [2] } as never)).toEqual({ ref: 'p:1', hidden: true, profiles: [2] })
    expect(forEveryone({ profiles: [] })).toBe(true)
    expect(forEveryone({ profiles: [1] })).toBe(false)
  })
})
