import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import en from './en.json'
import de from './de.json'
import it_ from './it.json'

// The limits of a rule are usually small numbers, so "1 runs a day" and
// "1 changes per run" showed up in the confirmation of nearly every rule.
describe('rule limit texts read right for one and for many', () => {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en, de, it: it_ } })
  const t = i18n.global.t as (key: string, named?: Record<string, unknown>, plural?: number) => string
  const at = (locale: 'en' | 'de' | 'it') => {
    i18n.global.locale.value = locale
    return {
      day: (n: number) => t('automation.envelope.perDay', { n }),
      hour: (n: number) => t('automation.envelope.perHour', { n }),
      run: (n: number) => t('automation.envelope.perRun', { changes: n, items: 1 }, n),
      limits: (perDay: number, maxChanges: number) =>
        t('automation.confirm.limits', { runs: t('automation.confirm.limitsRuns', { n: perDay }), changes: t('automation.confirm.limitsChanges', { n: maxChanges }) }),
    }
  }

  it('in English', () => {
    const s = at('en')
    expect(s.day(1)).toBe('At most 1 run a day.')
    expect(s.day(5)).toBe('At most 5 runs a day.')
    expect(s.hour(1)).toBe('At most 1 run an hour.')
    expect(s.run(1)).toBe('At most 1 change per run, 1 per action.')
    expect(s.run(2)).toBe('At most 2 changes per run, 1 per action.')
    expect(s.limits(1, 1)).toBe('Limits: at most 1 run a day and 1 change per run.')
    expect(s.limits(3, 2)).toBe('Limits: at most 3 runs a day and 2 changes per run.')
  })

  it('in German', () => {
    const s = at('de')
    expect(s.day(1)).toBe('Höchstens 1 Lauf pro Tag.')
    expect(s.run(1)).toBe('Höchstens 1 Änderung pro Lauf, 1 pro Aktion.')
    expect(s.limits(1, 1)).toBe('Grenzen: höchstens 1 Lauf pro Tag und 1 Änderung pro Lauf.')
    expect(s.limits(3, 2)).toBe('Grenzen: höchstens 3 Läufe pro Tag und 2 Änderungen pro Lauf.')
  })

  it('in Italian', () => {
    const s = at('it')
    expect(s.day(1)).toBe('Al massimo 1 esecuzione al giorno.')
    expect(s.hour(1)).toBe("Al massimo 1 esecuzione all'ora.")
    expect(s.run(1)).toBe('Al massimo 1 modifica per esecuzione, 1 per azione.')
    expect(s.limits(1, 1)).toBe('Limiti: al massimo 1 esecuzione al giorno e 1 modifica per esecuzione.')
    expect(s.limits(3, 2)).toBe('Limiti: al massimo 3 esecuzioni al giorno e 2 modifiche per esecuzione.')
  })
})

// Texts that once said "change(s)", "Änderung(en)", "modifica/modifiche".
describe('counted texts read right for one and for many', () => {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en, de, it: it_ } })
  const t = i18n.global.t as (key: string, named?: Record<string, unknown>) => string
  it('in all three languages', () => {
    i18n.global.locale.value = 'de'
    expect(t('notification.rule.proposed', { name: 'R', count: 1 })).toBe('Regel „R“ schlägt 1 Änderung vor — siehe KI-Zentrale → Eingang')
    expect(t('system.changes.text.renamed', { n: 3 })).toBe('3 Aufnahmen umbenannt')
    i18n.global.locale.value = 'en'
    expect(t('notification.package.upgradable', { count: 1 })).toBe('1 package update available')
    expect(t('system.changes.text.adsCut', { n: 2 })).toBe('2 ad breaks cut out')
    i18n.global.locale.value = 'it'
    expect(t('automation.dry.changes', { count: 1 })).toBe('preparerebbe 1 modifica')
  })
  it('no "(s)", "(en)", "(n)" or "/i" counting left where a count is passed', () => {
    for (const [name, m] of [['en', en], ['de', de], ['it', it_]] as const) {
      const bad: string[] = []
      const walk = (o: unknown, path: string) => {
        if (typeof o === 'string') {
          if (/\{(n|count)\}/.test(o) && /\w\((s|en|n|e)\)|\w\/(i|e|blöcke|modifiche)\b/.test(o)) bad.push(path)
        } else if (o && typeof o === 'object') for (const [k, v] of Object.entries(o)) walk(v, `${path}.${k}`)
      }
      walk(m, name)
      expect(bad).toEqual([])
    }
  })
})
