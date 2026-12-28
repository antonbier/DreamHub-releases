import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import MediaSelectionBar from './MediaSelectionBar.vue'
import { axeViolations } from '@/test/axe'

const props = { count: 2, canSelectAll: true, busy: false, showCovers: true, showAds: true, adsStarting: false }
const make = (over: Record<string, unknown> = {}, locale: 'en' | 'de' | 'it' = 'en', attach = false) =>
  mount(MediaSelectionBar, {
    props: { ...props, ...over },
    attachTo: attach ? document.body : undefined,
    global: { plugins: [createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })] },
  })

describe('MediaSelectionBar', () => {
  it('shows the everyday actions and keeps the specialised tools behind More', () => {
    const w = make()
    const buttons = w.findAll('button').map((b) => b.text())
    expect(buttons).toEqual(['Clear', 'Select all', 'Rename by scheme', 'Move …', 'More', 'Move to trash'])
    expect(w.find('[data-test="covers-open"]').exists()).toBe(false)
    expect(w.find('[data-testid="kodi-open"]').exists()).toBe(false)
    expect(w.find('[data-test="ads-detect"]').exists()).toBe(false)
  })

  it('opens the tools under More, and says so for assistive technology', async () => {
    const w = make()
    const more = w.get('[data-test="more"]')
    expect(more.attributes('aria-expanded')).toBe('false')
    await more.trigger('click')
    expect(more.attributes('aria-expanded')).toBe('true')
    expect(w.findAll('[data-test="more-actions"] button').map((b) => b.text())).toEqual(['Save covers', 'Kodi files', 'Detect ads'])
    await more.trigger('click')
    expect(w.find('[data-test="more-actions"]').exists()).toBe(false)
  })

  it('has no More button when none of the tools is available', () => {
    const w = make({ showCovers: false, showAds: false })
    expect(w.find('[data-test="more"]').exists()).toBe(false)
  })

  it('only offers the tools that are available', async () => {
    const w = make({ showCovers: false })
    await w.get('[data-test="more"]').trigger('click')
    expect(w.findAll('[data-test="more-actions"] button').map((b) => b.text())).toEqual(['Detect ads'])
  })

  it('tells the view what was pressed', async () => {
    const w = make()
    await w.get('[data-test="rename-open"]').trigger('click')
    await w.get('[data-testid="move-open"]').trigger('click')
    await w.get('[data-test="trash-open"]').trigger('click')
    await w.get('[data-test="more"]').trigger('click')
    await w.get('[data-test="covers-open"]').trigger('click')
    await w.get('[data-testid="kodi-open"]').trigger('click')
    await w.get('[data-test="ads-detect"]').trigger('click')
    await w.get('[data-test="clear"]').trigger('click')
    await w.get('[data-test="select-all"]').trigger('click')
    const own = ['ads', 'batch', 'clear', 'covers', 'kodi', 'move', 'selectAll', 'trash']
    expect(Object.keys(w.emitted()).filter((k) => own.includes(k)).sort()).toEqual(own)
  })

  it('disables every action while something else is open or running, and ad detection while it starts', async () => {
    const busy = make({ busy: true })
    await busy.get('[data-test="more"]').trigger('click')
    for (const b of busy.findAll('[data-test="rename-open"], [data-testid="move-open"], [data-test="trash-open"], [data-test="more-actions"] button')) {
      expect(b.attributes('disabled')).toBeDefined()
    }
    const starting = make({ adsStarting: true })
    await starting.get('[data-test="more"]').trigger('click')
    expect(starting.get('[data-test="ads-detect"]').attributes('disabled')).toBeDefined()
    expect(starting.get('[data-test="covers-open"]').attributes('disabled')).toBeUndefined()
  })

  it('says the same in German and Italian', () => {
    expect(make({}, 'de').get('[data-test="more"]').text()).toBe('Mehr')
    expect(make({}, 'it').get('[data-test="more"]').text()).toBe('Altro')
  })

  it('passes the accessibility check, open and closed', async () => {
    const w = make({}, 'en', true)
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
    await w.get('[data-test="more"]').trigger('click')
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
    w.unmount()
  })
})
