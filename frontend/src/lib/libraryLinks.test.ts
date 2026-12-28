import { describe, expect, it } from 'vitest'
import { boxPath, filmPath, itemTarget, seriesPath } from './libraryLinks'

describe('library addresses', () => {
  it('builds the film and the series page of one item, escaped', () => {
    expect(filmPath('plex-abc', '101')).toBe('/library/film/plex-abc/101')
    expect(seriesPath('jellyfin-x', 'a/b')).toBe('/library/series/jellyfin-x/a%2Fb')
  })

  it('opens a title of the box on its own page, not the folder', () => {
    expect(itemTarget(undefined, 'box-main', 'rec-1', 'series', '/media/hdd/movie/')).toBe('/library/box/rec-1')
  })

  it('opens a film on its page and a series on its page', () => {
    expect(itemTarget('plex', 'plex-abc', '1', 'film')).toBe('/library/film/plex-abc/1')
    expect(itemTarget(undefined, 'plex-abc', '2', 'series')).toBe('/library/series/plex-abc/2')
  })

  it('names the box in the address of a recording of a box that is not the selected one', () => {
    expect(boxPath('rec-1')).toBe('/library/box/rec-1')
    expect(boxPath('rec-1', 'attic')).toBe('/library/box/rec-1?box=attic')
    expect(itemTarget(undefined, 'box-attic', 'rec-1', 'film', undefined, 'attic')).toBe('/library/box/rec-1?box=attic')
  })
})
