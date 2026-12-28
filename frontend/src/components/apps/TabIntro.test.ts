import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import TabIntro from './TabIntro.vue'
import { axeViolations } from '@/test/axe'

const stubs = { Icon: { template: '<svg aria-hidden="true" />' } }

describe('TabIntro', () => {
  it('names the settings button in words, next to the icon', () => {
    const w = mount(TabIntro, { props: { text: 'Software for the box.', gearLabel: 'Package settings' }, global: { stubs } })
    const b = w.get('[data-test="tab-settings"]')
    expect(b.text()).toBe('Package settings')
    expect(b.attributes('aria-label')).toBeUndefined() // the visible text is the name
  })

  it('opens the settings when it is pressed', async () => {
    const w = mount(TabIntro, { props: { text: 'x', gearLabel: 'Docker settings' }, global: { stubs } })
    await w.get('[data-test="tab-settings"]').trigger('click')
    expect(w.emitted('gear')).toHaveLength(1)
  })

  it('has no button on a tab without settings', () => {
    const w = mount(TabIntro, { props: { text: 'Only a sentence.' }, global: { stubs } })
    expect(w.find('button').exists()).toBe(false)
    expect(w.text()).toBe('Only a sentence.')
  })

  it('passes the accessibility check', async () => {
    const w = mount(TabIntro, { props: { text: 'Software for the box.', gearLabel: 'Package settings' }, global: { stubs }, attachTo: document.body })
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
    w.unmount()
  })
})
