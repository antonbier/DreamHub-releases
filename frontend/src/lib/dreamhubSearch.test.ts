import { describe, expect, it } from 'vitest'
import { helpHits, matchesAll, plainText } from './dreamhubSearch'

const guide = {
  lang: 'en',
  title: 'Guide',
  chapters: [
    { id: 'rec', title: 'Recordings', sections: [
      { id: 'cut', title: 'Cutting a recording', body: 'Trim the **start** and the end.' },
      { id: 'play', title: 'Playing', body: 'Open the cutting tool from the list.' },
    ] },
  ],
}

describe('dreamhubSearch', () => {
  it('matches every word, ignoring case and accents', () => {
    expect(matchesAll('Fernbedienung Größe', 'fernbed grosse')).toBe(true)
    expect(matchesAll('Fernbedienung', 'fernbed lautstärke')).toBe(false)
    expect(matchesAll('x', '  ')).toBe(false)
  })
  it('reduces markdown to words', () => {
    expect(plainText('a **b** [link](http://x) `code`')).toBe('a b link code')
  })
  it('lists a title match before a topic that only mentions the words', () => {
    expect(helpHits(guide, 'cutting').map((h) => [h.id, h.rank])).toEqual([['cut', 0], ['play', 1]])
  })
  it('does not search the text for a very short query', () => {
    expect(helpHits(guide, 'tr')).toEqual([])
    expect(helpHits(null, 'cutting')).toEqual([])
  })
})
