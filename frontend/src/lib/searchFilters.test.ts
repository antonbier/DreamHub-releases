import { beforeEach, describe, expect, it } from 'vitest'
import { applyFilter, emptyFilter, facet, loadStored, pageCount, pageSlice, saveStored, type PageHit } from '@/lib/searchFilters'

const h = (title: string, source: string, kind = 'x'): PageHit => ({ key: title, area: 'tv', source, sourceLabel: source, kind, title })
const hits = [h('b', 'guide'), h('a', 'timer'), h('C', 'guide', 'channel')]

describe('searchFilters', () => {
  it('filters by source and kind, sorts by title, keeps relevance otherwise', () => {
    expect(applyFilter(hits, { ...emptyFilter(), sources: ['guide'] }).map((x) => x.title)).toEqual(['b', 'C'])
    expect(applyFilter(hits, { ...emptyFilter(), kinds: ['channel'] }).map((x) => x.title)).toEqual(['C'])
    expect(applyFilter(hits, { ...emptyFilter(), sort: 'title' }).map((x) => x.title)).toEqual(['a', 'b', 'C'])
    expect(applyFilter(hits, emptyFilter()).map((x) => x.title)).toEqual(['b', 'a', 'C'])
  })
  it('counts the values of a facet', () => {
    expect(facet(hits, 'source').find((f) => f.value === 'guide')?.count).toBe(2)
  })
  it('pages', () => {
    expect(pageSlice([1, 2, 3, 4, 5], 2, 2)).toEqual([3, 4])
    expect(pageCount(0, 20)).toBe(1)
    expect(pageCount(41, 20)).toBe(3)
  })
  describe('remembered per profile', () => {
    beforeEach(() => localStorage.clear())
    it('keeps each profile apart and survives junk', () => {
      saveStored('anna', { last: { tv: { sources: ['guide'], kinds: [], sort: 'title' } }, saved: {} })
      expect(loadStored('anna').last.tv?.sources).toEqual(['guide'])
      expect(loadStored('ben').last.tv).toBeUndefined()
      localStorage.setItem('dreamhub.searchFilters.cy', '{nope')
      expect(loadStored('cy')).toEqual({ last: {}, saved: {} })
    })
  })
})
