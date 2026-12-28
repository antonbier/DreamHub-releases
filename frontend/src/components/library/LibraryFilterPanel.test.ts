import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import LibraryFilterPanel from './LibraryFilterPanel.vue'
import { emptyExtra, type LibraryExtraFilters } from '@/lib/libraryFilters'
import type { LibraryFacets } from '@/api/types'

const facets: LibraryFacets = {
  instances: { a: 5, 'box-1': 2 },
  genres: Array.from({ length: 10 }, (_, i) => ({ name: `G${i}`, count: 10 - i })),
  ages: { '0': 3, '12': 2, unknown: 1 },
  runtimes: { '90-120': 4 },
  yearMin: 1950,
  yearMax: 2026,
}
const places = [{ id: 'a', label: 'Unraid', count: 5 }, { id: 'box-1', label: 'Box: ONE', count: 2 }]

function mountIt(model: LibraryExtraFilters = emptyExtra(), hidden = 0, open = true) {
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const w = mount(LibraryFilterPanel, {
    props: { modelValue: model, open, facets, places, hidden, 'onUpdate:modelValue': (v: LibraryExtraFilters) => w.setProps({ modelValue: v }) },
    global: { plugins: [i18n] },
  })
  return w
}

describe('LibraryFilterPanel', () => {
  it('shows the top eight genres with counts and the rest on request', async () => {
    const w = mountIt()
    expect(w.findAll('[data-testid=library-filter-genre]')).toHaveLength(8)
    expect(w.get('[data-testid=library-filter-genre]').text()).toBe('G010')
    await w.get('[data-testid=library-filter-genre-more]').trigger('click')
    expect(w.findAll('[data-testid=library-filter-genre]')).toHaveLength(10)
  })

  it('toggles chips, shows the active ones and takes one off by tapping it', async () => {
    const w = mountIt()
    await w.findAll('[data-testid=library-filter-age]')[0].trigger('click')
    await w.get('[data-testid=library-filter-place]').trigger('click')
    const chips = w.findAll('[data-testid=library-filter-chip]')
    expect(chips.map((c) => c.text())).toEqual(['Place: Unraid ✕', 'Age rating: 0 ✕'])
    await chips[0].trigger('click')
    expect(w.findAll('[data-testid=library-filter-chip]')).toHaveLength(1)
    await w.get('[data-testid=library-filter-clear]').trigger('click')
    expect(w.find('[data-testid=library-filter-active]').exists()).toBe(false)
  })

  it('keeps a chosen genre visible when it is not among the top ones', () => {
    const w = mountIt({ ...emptyExtra(), genres: ['G9'] })
    expect(w.findAll('[data-testid=library-filter-genre]').map((c) => c.text())).toContain('G91')
  })

  it('sets a year range and a rating, and says how many titles had no data', async () => {
    const w = mountIt(emptyExtra(), 3)
    await w.get('[data-testid=library-filter-year-from]').setValue('1990')
    await w.get('[data-testid=library-filter-rating]').trigger('click')
    expect(w.findAll('[data-testid=library-filter-chip]').map((c) => c.text())).toEqual(['Year: 1990–2026 ✕', 'Rating: from 6 ✕'])
    expect(w.get('[data-testid=library-filter-hidden]').text()).toContain('3 titles are left out')
  })

  it('hides the panel but still shows the active chips when closed', () => {
    const w = mountIt({ ...emptyExtra(), added: '7d' }, 0, false)
    expect(w.find('[data-testid=library-filter-panel]').exists()).toBe(false)
    expect(w.find('[data-testid=library-filter-chip]').exists()).toBe(true)
  })
})
