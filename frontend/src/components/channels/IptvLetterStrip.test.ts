import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import IptvLetterStrip from './IptvLetterStrip.vue'

function mountStrip(present = ['A', 'C', 'Z']) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  return mount(IptvLetterStrip, { props: { present }, attachTo: document.body, global: { plugins: [i18n] } })
}

describe('IptvLetterStrip', () => {
  it('shows every letter and greys those the list has nothing for', () => {
    const w = mountStrip()
    const buttons = w.findAll('button')
    expect(buttons).toHaveLength(27)
    expect(buttons.filter((b) => b.attributes('disabled') === undefined).map((b) => b.text())).toEqual(['A', 'C', 'Z'])
    expect(buttons[0].attributes('aria-label')).toBe('Digits and symbols')
  })

  it('jumps on a keyboard activation and while a pointer slides along it', async () => {
    const w = mountStrip()
    const nav = w.get('nav').element as HTMLElement
    nav.getBoundingClientRect = () => ({ top: 0, height: 270, left: 0, right: 20, bottom: 270, width: 20, x: 0, y: 0, toJSON: () => ({}) })
    await w.get('[data-letter="C"]').trigger('click', { detail: 0 })
    expect(w.emitted('jump')?.[0]).toEqual(['C'])
    // the pointer: the cells are 10px high; the cell of "B" is greyed, so the next letter with channels answers
    await w.get('nav').trigger('pointerdown', { clientY: 5, pointerId: 1, button: 0 })
    await w.get('nav').trigger('pointermove', { clientY: 25, pointerId: 1 })
    await w.get('nav').trigger('pointermove', { clientY: 26, pointerId: 1 })
    expect(w.emitted('jump')?.slice(1)).toEqual([['A'], ['C']]) // once per letter, not per move
    expect(w.get('[data-test="strip-letter"]').text()).toBe('C')
    await w.get('nav').trigger('pointerup', { clientY: 26, pointerId: 1 })
    expect(w.find('[data-test="strip-letter"]').exists()).toBe(false)
  })

  it('has no accessibility violations', async () => {
    expect(await axeViolations(mountStrip().element)).toEqual([])
  })
})
