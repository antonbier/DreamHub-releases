import { beforeEach, describe, expect, it } from 'vitest'
import { areaOfHub, didYouMean, editDistance, highlight, loadArea, loadRecent, rememberSearch, saveArea } from './searchAreas'

describe('searchAreas', () => {
  beforeEach(() => localStorage.clear())

  it('puts hubs into the popup areas', () => {
    expect(areaOfHub('timer')).toBe('tv')
    expect(areaOfHub('plex')).toBe('library')
    expect(areaOfHub('library-discover')).toBe('library')
    expect(areaOfHub('device')).toBe('dreamhub')
  })

  it('marks the matched words, ignoring case and accents', () => {
    expect(highlight('Star Wars: Andor', 'wars star')).toEqual([
      { text: 'Star', hit: true },
      { text: ' ', hit: false },
      { text: 'Wars', hit: true },
      { text: ': Andor', hit: false },
    ])
    expect(highlight('Über uns', 'uber')).toEqual([
      { text: 'Über', hit: true },
      { text: ' uns', hit: false },
    ])
    expect(highlight('abc', '')).toEqual([{ text: 'abc', hit: false }])
  })

  it('suggests the closest known title for a typo, and only then', () => {
    expect(editDistance('wrs', 'wars')).toBe(1)
    expect(didYouMean('star wrs', ['Star Wars', 'Timer'])).toBe('Star Wars')
    expect(didYouMean('star wars', ['Star Wars'])).toBeNull() // already a match
    expect(didYouMean('xyz', ['Star Wars'])).toBeNull() // too short
    expect(didYouMean('quantum', ['Star Wars'])).toBeNull() // nothing close
  })

  it('remembers the last searches (newest first, no duplicates, five at most) and the area', () => {
    for (const q of ['a1', 'b2', 'c3', 'd4', 'e5', 'f6', 'B2']) rememberSearch(q)
    expect(loadRecent()).toEqual(['B2', 'f6', 'e5', 'd4', 'c3'])
    expect(loadArea()).toBe('all')
    saveArea('tv')
    expect(loadArea()).toBe('tv')
  })
})
