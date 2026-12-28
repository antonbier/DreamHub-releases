import { describe, expect, it } from 'vitest'
import { activeCount, emptyExtra, extraFromQuery, extraToQuery, runtimeLabel, sameExtra } from './libraryFilters'

describe('libraryFilters', () => {
  it('round-trips through the address and drops what is off', () => {
    const f = { ...emptyExtra(), genres: ['Drama', 'Krimi'], ages: ['0', '6'], runtimes: ['90-120'], ratingMin: 7, added: '30d' as const, yearFrom: 1990 }
    const q = extraToQuery(f)
    expect(q.genres).toBe('Drama,Krimi')
    expect(q.places).toBeUndefined()
    expect(extraFromQuery(q)).toEqual(f)
    expect(activeCount(f)).toBe(2 + 2 + 1 + 1 + 1 + 1)
  })

  it('ignores values it does not know', () => {
    const f = extraFromQuery({ ages: '12,99,x', runtimes: '0-30,foo', rating: '77', added: 'never', yearFrom: '-5', genres: ' a , ,b ' })
    expect(f.ages).toEqual(['12'])
    expect(f.runtimes).toEqual(['0-30'])
    expect(f.ratingMin).toBe(0)
    expect(f.added).toBe('')
    expect(f.yearFrom).toBe(0)
    expect(f.genres).toEqual(['a', 'b'])
  })

  it('compares and labels', () => {
    expect(sameExtra(emptyExtra(), emptyExtra())).toBe(true)
    expect(sameExtra(emptyExtra(), { ...emptyExtra(), genres: ['x'] })).toBe(false)
    expect(runtimeLabel('30-60')).toBe('30–60')
    expect(runtimeLabel('120-')).toBe('120+')
  })
})
