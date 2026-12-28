import { describe, expect, it } from 'vitest'
import en from './en.json'
import de from './de.json'
import it_ from './it.json'

// Pages are named in the menu: "AppsHub" was the code name of the Apps page.
describe('names of pages in texts', () => {
  for (const [lang, loc] of Object.entries({ en, de, it: it_ })) {
    it(`${lang}: no text sends the reader to a page called AppsHub`, () => {
      expect(JSON.stringify(loc)).not.toContain('AppsHub')
    })
  }
})
