import { describe, expect, it } from 'vitest'
import { buildSame, byChannelNumber, dedupeSame, fromCount, letterAt, nearestLetter, programmeFor, stripLetters, channelKey, columnsFor, compareNames, effectiveMode, letterOf, letterStarts, matchRank, moveCursor, nameRef, languageRank, scrollFor, sectionsOf, sortGroups, windowRange } from './iptvChannels'

describe('iptv channels helpers', () => {
  it('lets the amount decide only when nothing was chosen', () => {
    expect(effectiveMode(null)).toBe('tiles')
    expect(effectiveMode('tiles')).toBe('tiles')
    expect(effectiveMode('list')).toBe('list')
  })

  it('files names under a letter without accents, symbols and digits under #', () => {
    expect(letterOf('Äpfel TV')).toBe('A')
    expect(letterOf('ÖRF 1')).toBe('O')
    expect(letterOf('13th Street')).toBe('#')
    expect(letterOf('...')).toBe('#')
    expect(letterOf('')).toBe('#')
  })

  it('sorts # first, then A–Z, numbers by value', () => {
    const names = ['Zeta', 'ard 10', '1Live', 'ARD 2', 'Äther', '[x]']
    expect([...names].sort(compareNames)).toEqual(['[x]', '1Live', 'ARD 2', 'ard 10', 'Äther', 'Zeta'])
  })

  it('finds the first index of every letter', () => {
    const m = letterStarts(['1Live', 'ARD', 'Arte', 'BR', 'Zeta'])
    expect([...m]).toEqual([['#', 0], ['A', 1], ['B', 3], ['Z', 4]])
  })

  it('ranks a name that starts with the search above one that merely contains it', () => {
    expect(matchRank('News 24', 'news')).toBe(0)
    expect(matchRank('DE | News', 'news')).toBe(1)
    expect(matchRank('Euronews', 'news')).toBe(2)
    expect(matchRank('Sport', 'news')).toBe(-1)
    expect(matchRank('anything', '  ')).toBe(0)
    expect(matchRank('Das Erste', 'ÄRSTE')).toBe(-1)
    expect(matchRank('Ärzte TV', 'arzte')).toBe(0)
  })

  it('fits tiles to the width', () => {
    expect(columnsFor(100)).toBe(1)
    expect(columnsFor(1000)).toBe(5)
  })

  it('renders only the lines in view and a margin', () => {
    expect(windowRange(0, 400, 50, 1500)).toEqual({ start: 0, end: 11 })
    expect(windowRange(5000, 400, 50, 1500)).toEqual({ start: 97, end: 111 })
    expect(windowRange(0, 400, 50, 0)).toEqual({ start: 0, end: 0 })
    expect(windowRange(99999, 400, 50, 10).end).toBe(10)
  })

  it('scrolls the least that brings a line into view', () => {
    expect(scrollFor(2, 50, 0, 400)).toBe(0)
    expect(scrollFor(20, 50, 0, 400)).toBe(650)
    expect(scrollFor(1, 50, 300, 400)).toBe(50)
  })

  it('moves the cursor with the arrows, mirrored in right-to-left', () => {
    expect(moveCursor('ArrowDown', 3, 100, 4, false)).toBe(7)
    expect(moveCursor('ArrowUp', 1, 100, 4, false)).toBe(0)
    expect(moveCursor('ArrowRight', 3, 100, 4, false)).toBe(4)
    expect(moveCursor('ArrowRight', 3, 100, 4, true)).toBe(2)
    expect(moveCursor('ArrowRight', 3, 100, 1, false)).toBeNull()
    expect(moveCursor('ArrowDown', 98, 100, 4, false)).toBe(99)
    expect(moveCursor('End', 0, 100, 4, false)).toBe(99)
    expect(moveCursor('a', 0, 100, 4, false)).toBeNull()
    expect(moveCursor('ArrowDown', 0, 0, 4, false)).toBeNull()
  })
})

describe('favourites, folders, language', () => {
  it('keys a channel by provider and identity', () => {
    expect(channelKey('p:1', 't:a')).not.toBe(channelKey('p:1t', ':a'))
    expect(nameRef('ORF 1')).toBe('name:ORF 1')
  })

  it('reads the language out of a group name', () => {
    expect(languageRank('DE | News', 'de')).toBe(0)
    expect(languageRank('Deutschland', 'de')).toBe(0)
    expect(languageRank('Österreich', 'de-AT')).toBe(0)
    expect(languageRank('IT: Sport', 'de')).toBe(1)
    expect(languageRank('Italia', 'it')).toBe(0)
    expect(languageRank('Sussex', 'en')).toBe(1)
    expect(languageRank('UK | Film', 'en')).toBe(0)
    expect(languageRank('Anything', 'fr')).toBe(1)
  })

  it('puts the groups of the language first, then by name', () => {
    const names = sortGroups([{ name: 'IT | Sport' }, { name: 'Sonstiges' }, { name: 'DE | News' }, { name: 'Deutschland' }, { name: 'DE | Film' }], 'de', 'en').map((g) => g.name)
    expect(names).toEqual(['DE | Film', 'DE | News', 'Deutschland', 'IT | Sport', 'Sonstiges'])
  })

  it('sorts favourites into their folders, "No folder" first, empty folders kept', () => {
    const folders = [{ id: 5, name: 'News' }, { id: 7, name: 'Kids' }]
    const s = sectionsOf(folders, [
      { folderId: 5, item: 'a' },
      { folderId: 0, item: 'b' },
      { folderId: 99, item: 'c' }, // a folder that is gone: loose
    ])
    expect(s.map((x) => [x.id, x.name, x.items])).toEqual([[0, null, ['b', 'c']], [5, 'News', ['a']], [7, 'Kids', []]])
    expect(sectionsOf(folders, []).map((x) => x.id)).toEqual([5, 7])
  })
})

describe('programmeFor', () => {
  it('offers the grid for a folder and for a small source, and says why not otherwise', () => {
    expect(programmeFor('fav', true, 3)).toBe('folder')
    expect(programmeFor('fav', false, 3)).toBe('big')
    expect(programmeFor('source', false, 142)).toBe('channels')
    expect(programmeFor('source', false, 200)).toBe('channels')
    expect(programmeFor('source', false, 201)).toBe('big')
    expect(programmeFor('source', false, 0)).toBe('none')
    expect(programmeFor('all', false, 50)).toBe('big')
    expect(programmeFor('foryou', false, 5)).toBe('big')
  })
})

describe('stripLetters', () => {
  it('shows every letter and greys those the list has none for', () => {
    const l = stripLetters(['#', 'A', 'Z', 'Ä'])
    expect(l[0]).toEqual({ letter: '#', has: true })
    expect(l.find((x) => x.letter === 'B')?.has).toBe(false)
    expect(l.find((x) => x.letter === 'Z')?.has).toBe(true)
    expect(l[l.length - 1]).toEqual({ letter: 'Ä', has: true })
    expect(l).toHaveLength(28)
  })
  it('finds the letter under a finger and the nearest one the list has', () => {
    expect(letterAt(0, 0, 270, 27)).toBe(0)
    expect(letterAt(269, 0, 270, 27)).toBe(26)
    expect(letterAt(-5, 0, 270, 27)).toBe(0)
    expect(letterAt(999, 0, 270, 27)).toBe(26)
    const l = stripLetters(['A', 'D'])
    expect(nearestLetter(l, 2)).toBe('D') // B is greyed: the next one
    expect(nearestLetter(l, 20)).toBe('D') // none after: the one before
    expect(nearestLetter(stripLetters([]), 3)).toBeUndefined()
  })
})

describe('the same channel once', () => {
  const same = buildSame([
    [
      { provider: 'p:1', channel: 'a' },
      { provider: 'p:2', channel: 'a2' },
      { provider: 'netcast:x', channel: 'a3' },
    ],
  ])
  const rows = [
    { k: 'p:1|a' },
    { k: 'p:1|b' },
    { k: 'p:2|a2' },
    { k: 'netcast:x|a3' },
  ]
  const keys = (r: { k: string }) => {
    const [p, c] = r.k.split('|')
    return [channelKey(p, c)]
  }
  it('keeps the first of a group and every channel of no group', () => {
    expect(dedupeSame(rows, keys, same).map((r) => r.k)).toEqual(['p:1|a', 'p:1|b'])
    expect(dedupeSame(rows, keys, null)).toHaveLength(4)
  })
  it('counts the sources', () => {
    expect(fromCount(rows[0], keys, same)).toBe(3)
    expect(fromCount(rows[1], keys, same)).toBe(1)
    expect(fromCount(rows[1], keys, null)).toBe(1)
  })
})

describe('byChannelNumber', () => {
  it('puts the numbered channels first by number and keeps the rest in their order', () => {
    const items = [{ n: 'c' }, { n: 'x', no: 7 }, { n: 'a', no: 2 }, { n: 'b' }, { n: 'y', no: 2 }]
    expect(byChannelNumber(items, (i) => (i as { no?: number }).no).map((i) => i.n)).toEqual(['a', 'y', 'x', 'c', 'b'])
  })
})
