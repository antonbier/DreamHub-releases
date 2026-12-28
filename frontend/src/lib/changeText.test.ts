import { describe, expect, it } from 'vitest'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import { changeText } from './changeText'

const say = (locale: { system: { changes: { text: Record<string, string> } } }) => (key: string) => locale.system.changes.text[key.replace('system.changes.text.', '')] ?? key

describe('the change log, in the interface language', () => {
  // `dreamhub reset-auth` and `reset-pin` write these sentences (backend/cmd/dreamhub/cli.go)
  const sentences = [
    ['Web sign-in switched off from the command line (reset-auth)', 'authReset'],
    ['PIN of a profile cleared from the command line (reset-pin)', 'pinReset'],
    ['PIN of an administrator replaced from the command line (reset-pin)', 'pinReplaced'],
  ]
  for (const [sentence, id] of sentences) {
    it(`says "${id}" in English, German and Italian`, () => {
      const s = sentence // exactly what the backend stores
      for (const locale of [en, de, it_]) {
        const t = say(locale as never)
        const out = changeText(s, t as never, () => false)
        expect(out).toBe(t(`system.changes.text.${id}`))
        expect(out).not.toBe(s)
      }
    })
  }
  it('shows a sentence it does not know as it was written', () => {
    expect(changeText('Something new', (k) => k, () => false)).toBe('Something new')
  })
})
