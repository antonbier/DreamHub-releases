import { describe, it, expect, beforeEach } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import LibrarySourcesStatus from './LibrarySourcesStatus.vue'
import type { LibraryBoxView } from '@/api/types'

const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
const base: LibraryBoxView = { instance: 'box-main', available: true, entries: 23, recordings: 781, unmatched: 40 }
const mountWith = (box: LibraryBoxView) => mount(LibrarySourcesStatus, { props: { box }, global: { plugins: [i18n] } })

describe('LibrarySourcesStatus', () => {
  beforeEach(() => setActivePinia(createPinia()))

  it('says plainly when there is no source beyond the recordings', () => {
    const w = mountWith(base)
    expect(w.find('[data-testid="sources-none"]').exists()).toBe(true)
    expect(w.find('[data-testid="sources-edm"]').exists()).toBe(false)
  })

  it('shows each source apart, with counts and the age of the file, and no title', () => {
    const w = mountWith({
      ...base,
      plugin: {
        enabled: true, state: 'ok', checked: 6, found: 1, ambiguous: 0, asked: 13, denied: 0,
        fileModified: 1797370707, dreamMediaInfo: { available: true, fileModified: 1797432351 },
      },
      outside: { search: 4, details: 1, episodes: 0, images: 9, other: 2, errors: 1 },
    })
    expect(w.get('[data-testid="sources-edm-state"]').text()).toContain('Available')
    expect(w.get('[data-testid="sources-edm-counts"]').text()).toContain('13')
    expect(w.get('[data-testid="sources-edm-age"]').text()).toContain('age of the file')
    expect(w.find('[data-testid="sources-dmi-age"]').exists()).toBe(true)
    expect(w.get('[data-testid="sources-outside"]').text()).toContain('4 searches')
    expect(w.get('[data-testid="sources-outside"]').text()).toContain('1 failed')
  })

  it('names the reason when the plugin is off, busy or not this receiver', () => {
    const off = mountWith({ ...base, plugin: { enabled: false, state: 'off', checked: 0, found: 0, ambiguous: 0, asked: 0, denied: 0 } })
    expect(off.get('[data-testid="sources-edm-state"]').text()).toContain('Switched off')
    const busy = mountWith({ ...base, plugin: { enabled: true, state: 'busy', checked: 0, found: 0, ambiguous: 0, asked: 0, denied: 0 } })
    expect(busy.get('[data-testid="sources-edm-state"]').text()).toContain('locked the database')
    const notHere = mountWith({ ...base, plugin: { enabled: true, state: 'ok', checked: 0, found: 0, ambiguous: 0, asked: 0, denied: 7 } })
    expect(notHere.get('[data-testid="sources-edm-state"]').text()).toContain('DreamHub runs on another box')
    expect(notHere.get('[data-testid="sources-edm-denied"]').text()).toContain('DreamHub skipped 7 titles')
  })
})
