import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import IptvSourceList from './IptvSourceList.vue'
import type { SourceRowModel } from './IptvSourceRow.vue'

const row = (id: string, over: Partial<SourceRowModel> & { kind?: 'netcast' | 'playlist' } = {}): SourceRowModel => ({
  source: { id, name: `Source ${id}`, ref: `${over.kind === 'netcast' ? 'netcast' : 'p'}:${id}`, kind: over.kind ?? 'playlist', state: 'ready' },
  count: 12,
  dot: 'ok',
  activeAll: false,
  active: false,
  ...over,
})

function mountList(props: { netcast?: SourceRowModel[]; own?: SourceRowModel[]; canManage?: boolean } = {}) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  return mount(IptvSourceList, { props: { netcast: [], own: [], canManage: true, ...props }, attachTo: document.body, global: { plugins: [i18n] } })
}

describe('IptvSourceList', () => {
  it('shows the add button with one plus, the one in its text', () => {
    const w = mountList()
    const b = w.find('[data-test="add-source"]')
    expect(b.text()).toBe('+ Add source')
    expect(b.find('svg').exists()).toBe(false)
  })

  it('shows Netcast as one row that unfolds into its sources', async () => {
    const w = mountList({ netcast: [row('a', { kind: 'netcast' }), row('b', { kind: 'netcast' })], own: [row('1')] })
    expect(w.find('[data-test="netcast-row"]').attributes('aria-expanded')).toBe('false')
    expect(w.find('#iptv-netcast-rows').isVisible()).toBe(false)
    await w.find('[data-test="netcast-row"]').trigger('click')
    expect(w.find('#iptv-netcast-rows').isVisible()).toBe(true)
    expect(w.text()).toContain('Source a')
    w.unmount()
  })

  it('unfolds Netcast by itself when one of its sources is chosen, and flags a problem on the folded row', () => {
    const open = mountList({ netcast: [row('a', { kind: 'netcast', activeAll: true, active: true })] })
    expect(open.find('[data-test="netcast-row"]').attributes('aria-expanded')).toBe('true')
    open.unmount()
    const bad = mountList({ netcast: [row('a', { kind: 'netcast', dot: 'problem' })] })
    expect(bad.find('[role="img"]').attributes('aria-label')).toBe('1 source with a problem')
    bad.unmount()
  })

  it('offers Refresh, Programme and Settings in the ⋯ menu, and Settings only to those who manage', async () => {
    const w = mountList({ own: [row('1')] })
    await w.find('[data-test="source-menu"]').trigger('click')
    expect(w.findAll('[role="menuitem"]').map((m) => m.text())).toEqual(['Refresh', 'Programme…', 'Settings…'])
    await w.find('[data-test="source-programme"]').trigger('click')
    expect(w.emitted('programme')).toEqual([['1']])
    expect(w.find('[role="menu"]').exists()).toBe(false)
    await w.find('[data-test="source-menu"]').trigger('click')
    await w.find('[data-test="source-settings"]').trigger('click')
    expect(w.emitted('settings')).toEqual([['1']])
    await w.setProps({ canManage: false })
    await w.find('[data-test="source-menu"]').trigger('click')
    expect(w.find('[data-test="source-settings"]').exists()).toBe(false)
    expect(w.find('[data-test="add-source"]').exists()).toBe(false)
    w.unmount()
  })

  it('selects a source and one of its groups, and asks to add', async () => {
    const w = mountList({ own: [row('1', { active: true, groups: [{ name: 'News', count: 3, active: false }] })] })
    await w.findAll('button').find((b) => b.text().startsWith('Source 1'))!.trigger('click')
    await w.findAll('button').find((b) => b.text().startsWith('News'))!.trigger('click')
    await w.find('[data-test="add-source"]').trigger('click')
    expect(w.emitted('select')).toEqual([['1', undefined], ['1', 'News']])
    expect(w.emitted('add')).toHaveLength(1)
    w.unmount()
  })

  it('has no accessibility violations', async () => {
    const w = mountList({ netcast: [row('a', { kind: 'netcast', dot: 'problem' })], own: [row('1', { activeAll: true, active: true, groups: [{ name: 'News', count: 3, active: false }] })] })
    await w.find('[data-test="source-menu"]').trigger('click')
    expect(await axeViolations(w.element)).toEqual([])
    w.unmount()
  })
})
