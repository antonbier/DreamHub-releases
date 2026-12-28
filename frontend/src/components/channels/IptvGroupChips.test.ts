import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import IptvGroupChips from './IptvGroupChips.vue'

const groups = [
  { name: 'Films', count: 12 },
  { name: 'News', count: 5 },
  { name: '', count: 1 },
]
function mountChips(active?: string, list = groups) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  return mount(IptvGroupChips, { props: { groups: list, active }, global: { plugins: [i18n] } })
}

describe('IptvGroupChips', () => {
  it('lists All and the groups in the order given, and marks the chosen one', () => {
    const w = mountChips('News')
    const chips = w.findAll('button')
    expect(chips.map((c) => c.text())).toEqual(['All', 'Films 12', 'News 5', '— 1'])
    expect(chips.map((c) => c.attributes('aria-pressed'))).toEqual(['false', 'false', 'true', 'false'])
    expect(mountChips().get('[data-test="chip-all"]').attributes('aria-pressed')).toBe('true')
  })

  it('says which group was picked, or none for All', async () => {
    const w = mountChips()
    await w.findAll('button')[1].trigger('click')
    await w.get('[data-test="chip-all"]').trigger('click')
    expect(w.emitted('pick')).toEqual([['Films'], [undefined]])
  })

  it('shows nothing for a source without groups, and has no accessibility violations otherwise', async () => {
    expect(mountChips(undefined, []).find('[data-test="group-chips"]').exists()).toBe(false)
    expect(await axeViolations(mountChips('Films').element)).toEqual([])
  })
})
