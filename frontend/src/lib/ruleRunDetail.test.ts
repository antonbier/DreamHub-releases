import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import de from '@/locales/de.json'
import en from '@/locales/en.json'
import { runDetail } from './ruleRunDetail'

const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en, de } })
const t = (k: string, p?: Record<string, unknown>) => i18n.global.t(k, p ?? {}) as string
const te = (k: string) => i18n.global.te(k)

// The sentences are the ones the engine writes (backend/internal/rules).
describe('run detail', () => {
  it('translates the engine\'s fixed sentences', () => {
    expect(runDetail('perDay 2 reached', t, te)).toBe('Held back: the limit of 2 runs a day was reached.')
    expect(runDetail('condition 1 (disk.free.usedPercent ge) did not hold', t, te)).toBe('Condition 1 did not hold.')
    expect(runDetail('the rule already ran 7 times in the last hour', t, te)).toContain('7 times')
    expect(runDetail('the rule was paused or changed during the run; stopped before action 2 (applied before: 1)', t, te)).toBe(
      'Stopped before step 2: the rule was paused or changed during the run (1 already applied).',
    )
    i18n.global.locale.value = 'de'
    expect(runDetail('perDay 2 reached', t, te)).toContain('2 Läufen')
    i18n.global.locale.value = 'en'
  })

  it('leaves a sentence it does not know as it came', () => {
    expect(runDetail('condition 1 (disk.free.usedPercent): the read returned no row', t, te)).toBe('condition 1 (disk.free.usedPercent): the read returned no row')
    expect(runDetail('The box said no', t, te)).toBe('The box said no')
  })
})
