import { describe, expect, it } from 'vitest'
import { keysBetween, sortTicked, type DraftRow, namesWithMore, placeAtNumber } from './bouquetDraft'

const row = (key: string, name: string, extra: Partial<DraftRow> = {}): DraftRow => ({ key, ref: `1:0:1:${key}:1:1:C00000:0:0:0:`, name, ...extra })
const names = (rows: DraftRow[]) => rows.map((r) => r.name)

describe('sortTicked', () => {
  const rows = [row('a', 'Zeta'), row('b', 'alpha'), { ...row('m', 'Heading'), marker: true }, row('c', 'Émile'), row('d', 'beta')]

  it('sorts the ticked rows among their own places; the rest stays where it is', () => {
    const out = sortTicked(rows, new Set(['a', 'c', 'd']), 'az', 'en')
    expect(names(out)).toEqual(['beta', 'alpha', 'Heading', 'Émile', 'Zeta'])
  })
  it('ignores case, and Z to A is the reverse', () => {
    expect(names(sortTicked(rows, new Set(['a', 'b', 'd']), 'az', 'en'))).toEqual(['alpha', 'beta', 'Heading', 'Émile', 'Zeta'])
    expect(names(sortTicked(rows, new Set(['a', 'b', 'd']), 'za', 'en'))).toEqual(['Zeta', 'beta', 'Heading', 'Émile', 'alpha'])
  })
  it('never moves a heading, even a ticked one', () => {
    expect(names(sortTicked(rows, new Set(['m', 'a', 'b']), 'az', 'en'))).toEqual(['alpha', 'Zeta', 'Heading', 'Émile', 'beta'])
  })
  it('HD first, tuner or IPTV first and free first keep the order of equals', () => {
    const list = [row('1', 'sd one', { quality: 'sd' }), row('2', 'hd one', { quality: 'hd' }), row('3', 'uhd', { quality: 'uhd' }), row('4', 'hd two', { quality: 'hd' })]
    const all = new Set(['1', '2', '3', '4'])
    expect(names(sortTicked(list, all, 'hd'))).toEqual(['uhd', 'hd one', 'hd two', 'sd one'])
    const mixed = [row('1', 'net', { stream: 'iptv' }), row('2', 'tuner'), row('3', 'pay', { pay: true }), row('4', 'free')]
    const every = new Set(['1', '2', '3', '4'])
    expect(names(sortTicked(mixed, every, 'iptv'))).toEqual(['net', 'tuner', 'pay', 'free'])
    expect(names(sortTicked(mixed, every, 'tuner'))).toEqual(['tuner', 'pay', 'free', 'net'])
    expect(names(sortTicked(mixed, every, 'free'))).toEqual(['net', 'tuner', 'free', 'pay'])
  })
  it('does not change what it is given', () => {
    const before = names(rows)
    sortTicked(rows, new Set(['a', 'b']), 'az')
    expect(names(rows)).toEqual(before)
  })
})

describe('keysBetween', () => {
  const keys = ['a', 'b', 'c', 'd', 'e']
  it('is the range from one to the other, in list order, either way round', () => {
    expect(keysBetween(keys, 'b', 'd')).toEqual(['b', 'c', 'd'])
    expect(keysBetween(keys, 'd', 'b')).toEqual(['b', 'c', 'd'])
  })
  it('is just the end when the start is not shown', () => {
    expect(keysBetween(keys, 'x', 'c')).toEqual(['c'])
    expect(keysBetween(keys, 'a', 'x')).toEqual([])
  })
})

describe('placeAtNumber', () => {
  const r = (key: string, marker = false): DraftRow => ({ key, ref: marker ? '' : `r${key}`, name: key, marker })
  const rows = [r('a'), r('h', true), r('b'), r('c'), r('d')]
  const keys = (list: DraftRow[]) => list.map((x) => x.key).join('')

  it('puts the ticked entries one after the other at the place the remote calls the number', () => {
    expect(keys(placeAtNumber(rows, new Set(['c', 'd']), 1))).toBe('cdahb')
    expect(keys(placeAtNumber(rows, new Set(['a', 'd']), 2))).toBe('hbadc')
  })
  it('does not count headings, and a number past the end goes to the end', () => {
    expect(keys(placeAtNumber(rows, new Set(['d']), 3))).toBe('ahbdc')
    expect(keys(placeAtNumber(rows, new Set(['a']), 99))).toBe('hbcda')
  })
})

describe('namesWithMore', () => {
  it('names two and counts the rest', () => {
    expect(namesWithMore(['A', 'B'])).toEqual({ shown: ['A', 'B'], more: 0 })
    expect(namesWithMore(['A', 'B', 'C', 'D', 'E'])).toEqual({ shown: ['A', 'B'], more: 3 })
  })
})
