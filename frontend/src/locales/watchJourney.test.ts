import { describe, expect, it } from 'vitest'
import de from './de.json'
import en from './en.json'
import it_ from './it.json'

// R3-2-01: the tuner hints told people to press "Same as the TV", a control
// that does not exist; the button is stream.watchTv. A hint names it by its
// real label.
// R3-2-02: the empty Series page must say where series come from.
describe('the watch and record journey names real controls', () => {
  for (const [name, m] of [['en', en], ['de', de], ['it', it_]] as const) {
    it(`${name}: a busy tuner offers the TV's channel as a button instead of naming one`, () => {
      expect(m.stream.error.watchTvAction.length).toBeGreaterThan(0)
      expect(m.stream.error.noTunerHint).not.toContain('“')
    })
    it(`${name}: an empty Series page says where series come from`, () => {
      expect(m.series.trackedEmpty).toContain('SerienRecorder')
    })
  }
})

// R3-3-01: the IPTV page called its entries "providers" in the empty state
// and "sources" on the button right below it. One word: source.
describe('the IPTV journey uses one word', () => {
  for (const [name, m] of [['en', en], ['de', de], ['it', it_]] as const) {
    it(`${name}: the empty state and its button both say source`, () => {
      const word = m.iptv.sources.add.replace(/^\+\s*/, '').split(' ').pop()!.toLowerCase()
      expect(m.iptv.empty.title.toLowerCase()).toContain(word.replace(/e$/, ''))
      expect(m.iptv.providers.add.toLowerCase()).toContain(word.replace(/e$/, ''))
    })
  }
})

// R3-5: German calls the backup "Sicherung" everywhere; the tour said
// "Backup", and the current-PIN texts used the wrong gender (die PIN).
describe('settings journey wording (de)', () => {
  it('has no English "Backup" and keeps PIN feminine', () => {
    const all: [string, string][] = []
    const walk = (v: unknown, path: string) => {
      if (typeof v === 'string') all.push([path, v])
      else if (v && typeof v === 'object') for (const [k, x] of Object.entries(v)) walk(x, `${path}.${k}`)
    }
    walk(de, 'de')
    expect(all.filter(([, s]) => /Backup/.test(s)).map(([p]) => p)).toEqual([])
    expect(all.filter(([, s]) => /(aktuellen|aktueller|dein|deinen|der aktuelle) PIN\b/i.test(s)).map(([p]) => p)).toEqual([])
  })
})
