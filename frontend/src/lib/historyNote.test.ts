import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import { historyNote } from './historyNote'

const say = (locale: 'en' | 'de' | 'it') => {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  return (s: string) => historyNote(s, i18n.global.t as never)
}

describe('historyNote', () => {
  it('says the backend’s English sentences in the interface language', () => {
    const de_ = say('de')
    expect(de_('Deleted bouquet "ZZ Test (TV)"')).toBe('Bouquet „ZZ Test (TV)“ gelöscht')
    expect(de_('Changed the internet entry "DHTest Stream" of bouquet "ZZ"')).toBe('Internet-Eintrag „DHTest Stream“ in „ZZ“ geändert')
    expect(de_('"Free TV", "Favourites": 3 moved, 1 removed')).toBe('„Free TV“, „Favourites“: 3 verschoben, 1 entfernt')
    expect(de_('"ZZ (TV)": 2 added')).toBe('„ZZ (TV)“: 2 hinzugefügt')
    expect(de_('Restored the bouquets as of 2026-12-01 19:20: 1 moved')).toBe('Bouquets auf den Stand von 2026-12-01 19:20 zurückgebracht: 1 verschoben')
    expect(de_('Locked 3 channels')).toBe('3 Sender unter Kindersicherung gestellt')
    expect(say('it')('Renamed bouquet "A" to "B"')).toBe('Bouquet «A» rinominato in «B»')
  })

  it('keeps English as English, plural by the number, and an unknown sentence as it is', () => {
    const e = say('en')
    expect(e('Imported 1 channel(s) into bouquet "X"')).toBe('Imported 1 channel into “X”')
    expect(e('Imported 4 channel(s) into bouquet "X"')).toBe('Imported 4 channels into “X”')
    expect(e('Something new')).toBe('Something new')
    expect(say('de')('Netcast sources: add Foo')).toBe('Netcast sources: add Foo')
  })
})
