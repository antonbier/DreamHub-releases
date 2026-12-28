import { describe, expect, it } from 'vitest'
import de from './de.json'
import en from './en.json'
import it_ from './it.json'

// A line break written as the two characters "\n" shows up on screen as
// backslash-n (the secure-connection steps once did).
function strings(v: unknown, path: string, out: [string, string][]) {
  if (typeof v === 'string') out.push([path, v])
  else if (v && typeof v === 'object') for (const [k, x] of Object.entries(v)) strings(x, `${path}.${k}`, out)
}

describe('locale strings', () => {
  for (const [name, messages] of [['de', de], ['en', en], ['it', it_]] as const) {
    it(`${name} has no literal backslash-n`, () => {
      const all: [string, string][] = []
      strings(messages, name, all)
      expect(all.filter(([, s]) => s.includes('\\n')).map(([p]) => p)).toEqual([])
    })
  }
})
