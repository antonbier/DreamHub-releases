import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import TabBar from './TabBar.vue'
import DropdownMenu from './DropdownMenu.vue'

const items = [
  { id: 'a', label: 'Alpha' },
  { id: 'b', label: 'Beta' },
  { id: 'c', label: 'Gamma' },
]

describe('TabBar', () => {
  it('marks the current tab and keeps only it in the Tab order', () => {
    const w = mount(TabBar, { props: { items, modelValue: 'b' } })
    const tabs = w.findAll('[role="tab"]')
    expect(tabs.map((t) => t.attributes('aria-selected'))).toEqual(['false', 'true', 'false'])
    expect(tabs.map((t) => t.attributes('tabindex'))).toEqual(['-1', '0', '-1'])
  })

  it('ties each tab to its panel when given a prefix', () => {
    const w = mount(TabBar, { props: { items, modelValue: 'b', idPrefix: 'x' } })
    const tabs = w.findAll('[role="tab"]')
    expect(tabs.map((t) => t.attributes('id'))).toEqual(['x-tab-a', 'x-tab-b', 'x-tab-c'])
    expect(tabs.every((t) => t.attributes('aria-controls') === 'x-panel')).toBe(true)
    expect(mount(TabBar, { props: { items, modelValue: 'b' } }).find('[role="tab"]').attributes('id')).toBeUndefined()
  })

  it('moves with the arrow keys, Home and End, wrapping around', async () => {
    const w = mount(TabBar, { props: { items, modelValue: 'a' }, attachTo: document.body })
    await w.find('[role="tablist"]').trigger('keydown', { key: 'ArrowRight' })
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual(['b'])
    await w.find('[role="tablist"]').trigger('keydown', { key: 'ArrowLeft' })
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual(['c']) // wraps from the first to the last
    await w.find('[role="tablist"]').trigger('keydown', { key: 'End' })
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual(['c'])
    await w.find('[role="tablist"]').trigger('keydown', { key: 'Home' })
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual(['a'])
    w.unmount()
  })

  it('clicking a tab selects it', async () => {
    const w = mount(TabBar, { props: { items, modelValue: 'a' } })
    await w.findAll('[role="tab"]')[2].trigger('click')
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual(['c'])
  })
})

describe('DropdownMenu', () => {
  const mountMenu = () =>
    mount(DropdownMenu, {
      slots: {
        trigger: '<button id="t" type="button">Open</button>',
        panel: '<button id="one" type="button">One</button><button id="two" type="button">Two</button>',
      },
      attachTo: document.body,
    })

  it('tells the trigger it opens a popup, and whether it is open', async () => {
    const w = mountMenu()
    const t = w.find('#t')
    expect(t.attributes('aria-haspopup')).toBe('true')
    expect(t.attributes('aria-expanded')).toBe('false')
    await t.trigger('click')
    expect(t.attributes('aria-expanded')).toBe('true')
    w.unmount()
  })

  it('focuses into the panel, moves with the arrows and gives focus back on Escape', async () => {
    const w = mountMenu()
    await w.find('#t').trigger('click')
    await new Promise((r) => setTimeout(r))
    expect(document.activeElement?.id).toBe('one')
    await w.find('#one').trigger('keydown', { key: 'ArrowDown' })
    expect(document.activeElement?.id).toBe('two')
    await w.find('#two').trigger('keydown', { key: 'Escape' })
    expect(w.find('#one').exists()).toBe(false)
    expect(document.activeElement?.id).toBe('t')
    w.unmount()
  })
})
