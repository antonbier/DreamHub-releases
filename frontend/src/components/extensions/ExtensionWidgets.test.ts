import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import ExtensionWidgets from './ExtensionWidgets.vue'
import type { ExtensionWidget } from '@/api/types'

vi.mock('qrcode', () => ({ default: { toDataURL: vi.fn(async (text: string) => 'data:image/png;base64,' + btoa(text.slice(0, 8))) } }))

function mountWidgets(widgets: ExtensionWidget[], props: Record<string, unknown> = {}, locale = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  return mount(ExtensionWidgets, { props: { widgets, ...props }, global: { plugins: [i18n] } })
}

const EVIL = '<img src=x onerror=alert(1)><a href="http://evil.example">click</a>'

// One of every shape, as a declarative extension delivers them.
const demo: ExtensionWidget[] = [
  { type: 'status', label: 'State', value: 'Soundbar', tone: 'good', section: 'Plug' },
  { type: 'value', label: 'Power', value: '212.5', unit: 'W', trend: 'up', section: 'Plug' },
  { type: 'meter', label: 'Load', current: 100, min: 0, max: 200, unit: 'W' },
  { type: 'toggle', label: 'Plug', checked: true, actionId: 'off' },
  { type: 'buttons', label: '', buttons: [{ actionId: 'restart', label: 'Restart' }, { actionId: 'off', label: 'Switch off' }] },
  { type: 'action', label: 'Restart', actionId: 'restart', buttonLabel: 'Restart now' },
  { type: 'list', label: 'All', rows: [{ label: 'on', value: 'true' }] },
  { type: 'table', label: 'Numbers', head: ['Watts', 'Name'], body: [['212.5', 'Soundbar']] },
  { type: 'chips', label: '', chips: [{ label: 'Wi-Fi', value: '-52' }] },
  { type: 'text', label: '', text: 'A short paragraph' },
  { type: 'qr', label: 'Guest Wi-Fi', text: 'WIFI:S:guest;T:WPA;P:pw;;' },
  { type: 'timeline', label: 'Recent', entries: [{ at: '2026-10-27T11:59:00Z', label: 'plug_off', value: 'false' }] },
]

describe('ExtensionWidgets', () => {
  it('draws every widget type', async () => {
    const w = mountWidgets(demo, { columns: 2, timeZone: 'UTC' })
    await flushPromises()
    const text = w.text()
    for (const s of ['Soundbar', '212.5', 'W', '100W / 200W', 'Restart', 'Switch off', 'Restart now', 'Wi-Fi', '-52', 'A short paragraph', 'plug_off', 'Watts', 'On']) {
      expect(text).toContain(s)
    }
    expect(w.find('h3').text()).toBe('Plug') // one heading for two widgets in a section
    expect(w.findAll('h3')).toHaveLength(1)
    expect(w.find('[role=meter]').attributes('aria-valuenow')).toBe('100')
    expect(w.find('[role=meter] > div').attributes('style')).toContain('width: 50%')
    expect(w.find('table th').text()).toBe('Watts')
    expect(w.find('time').attributes('datetime')).toBe('2026-10-27T11:59:00Z')
    expect(w.find('img').attributes('src')).toMatch(/^data:image\/png/)
    expect(w.find('img').attributes('alt')).toBe('QR code: Guest Wi-Fi')
  })

  it('presses go out as actions and nothing else', async () => {
    const w = mountWidgets(demo)
    await w.find('[role=switch]').trigger('click')
    const buttons = w.findAll('button').filter((b) => b.attributes('role') !== 'switch')
    for (const b of buttons) await b.trigger('click')
    expect(w.emitted('press')!.map((e) => e[0])).toEqual(['off', 'restart', 'off', 'restart'])
  })

  it('busy disables every control; readonly (the tile) has no switch and no buttons that act', async () => {
    const busy = mountWidgets(demo, { busy: true })
    expect(busy.findAll('button').every((b) => b.attributes('disabled') !== undefined)).toBe(true)
    const tile = mountWidgets(demo, { readonly: true })
    expect(tile.find('[role=switch]').exists()).toBe(false)
    expect(tile.text()).toContain('On')
    for (const b of tile.findAll('button')) await b.trigger('click')
    expect(tile.emitted('press')).toBeUndefined()
  })

  it('toggle: unknown state is mixed and offers the action; off shows Off', () => {
    const unknown = mountWidgets([{ type: 'toggle', label: 'Plug', actionId: 'on' }])
    expect(unknown.find('[role=switch]').attributes('aria-checked')).toBe('mixed')
    expect(unknown.text()).toContain('Unknown')
    const off = mountWidgets([{ type: 'toggle', label: 'Plug', checked: false, actionId: 'on' }])
    expect(off.find('[role=switch]').attributes('aria-checked')).toBe('false')
    expect(off.text()).toContain('Off')
    const none = mountWidgets([{ type: 'toggle', label: 'Plug', checked: true }])
    expect(none.find('[role=switch]').attributes('disabled')).toBeDefined()
  })

  it('shows text from a box or device as plain text, never as markup', async () => {
    const w = mountWidgets([
      { type: 'status', label: 'S', value: EVIL },
      { type: 'value', label: 'V', value: EVIL },
      { type: 'text', label: '', text: EVIL },
      { type: 'list', label: 'L', rows: [{ label: EVIL, value: EVIL }] },
      { type: 'table', label: '', head: [EVIL], body: [[EVIL]] },
      { type: 'chips', label: '', chips: [{ label: EVIL, value: EVIL }] },
      { type: 'timeline', label: '', entries: [{ at: '2026-10-27T11:59:00Z', label: EVIL, value: EVIL }] },
      { type: 'buttons', label: '', buttons: [{ actionId: 'a', label: EVIL }] },
    ])
    await flushPromises()
    expect(w.find('img').exists()).toBe(false)
    expect(w.find('a').exists()).toBe(false)
    expect(w.html()).not.toContain('<img')
    expect(w.text()).toContain('<img src=x onerror=alert(1)>')
  })

  it('marks a last known value and says how old it is', () => {
    const w = mountWidgets([
      { type: 'value', label: 'Power', value: '12', unit: 'W', stale: true, age: 300 },
      { type: 'status', label: 'S', value: '', tone: 'bad', stale: true, age: 0 },
    ])
    expect(w.text()).toContain('Last known value, 5 minutes ago')
    expect(w.text()).toContain("Can't be reached right now.")
    expect(w.findAll('[role=status]')).toHaveLength(2)
    expect(w.find('.opacity-70').exists()).toBe(true)
  })

  it('shows a dash for a value that was never read', () => {
    const w = mountWidgets([{ type: 'value', label: 'Power', unit: 'W' }, { type: 'table', label: '', head: ['A'], body: [['']] }])
    expect(w.text()).toContain('–')
    expect(w.text()).not.toContain('W')
  })

  it('skips a type it does not know instead of breaking', () => {
    const w = mountWidgets([{ type: 'hologram', label: 'Future' } as unknown as ExtensionWidget, { type: 'text', label: '', text: 'still here' }])
    expect(w.text()).toBe('still here')
  })

  it('empty timeline says so; QR without a text draws nothing', async () => {
    const w = mountWidgets([{ type: 'timeline', label: 'Recent' }, { type: 'qr', label: 'Code', text: '' }])
    await flushPromises()
    expect(w.text()).toContain('Nothing happened yet.')
    expect(w.text()).toContain("The code couldn't be made.")
    expect(w.find('img').exists()).toBe(false)
  })

  it('grid follows columns and collapses on narrow screens', () => {
    expect(mountWidgets(demo).find('.grid').classes()).toContain('grid-cols-1')
    const two = mountWidgets(demo, { columns: 2 }).find('.grid').classes()
    expect(two).toEqual(expect.arrayContaining(['grid-cols-2', 'below-sm:grid-cols-1']))
    const three = mountWidgets(demo, { columns: 3 }).find('.grid').classes()
    expect(three).toEqual(expect.arrayContaining(['grid-cols-3', 'below-md:grid-cols-2', 'below-sm:grid-cols-1']))
    expect(mountWidgets(demo, { columns: 9 }).find('.grid').classes()).toContain('grid-cols-3')
  })

  it('meter uses its lower end', () => {
    const w = mountWidgets([{ type: 'meter', label: 'T', current: 30, min: 20, max: 40, unit: '°' }])
    expect(w.find('[role=meter] > div').attributes('style')).toContain('width: 50%')
  })

  // Light/dark and RTL are CSS: the component must use only design tokens and
  // logical properties, so the theme and `dir` can do their work.
  it('uses design tokens and logical properties only (light/dark, RTL)', async () => {
    const w = mountWidgets(demo, { columns: 3 })
    await flushPromises()
    // The QR code keeps a white ground on purpose: a code needs contrast in dark mode too.
    const html = w.html().replace('rounded-sm bg-white p-1.5', '')
    expect(html).not.toMatch(/\b(?:ml|mr|pl|pr|left|right)-/)
    expect(html).not.toMatch(/\b(?:text-left|text-right|inset-l|inset-r|border-l|border-r|rounded-l|rounded-r)\b/)
    expect(html).not.toMatch(/#[0-9a-f]{3,8}\b|rgb\(|hsl\(/i)
    expect(html).not.toMatch(/\b(?:text|bg)-(?:black|white|gray|red|green|blue)/)
    expect(html).toMatch(/\bms-auto\b/)
    expect(html).toContain('text-start')
  })

  it('has strings in every language', () => {
    for (const locale of ['de', 'it']) {
      const w = mountWidgets([{ type: 'toggle', label: 'P', checked: true, actionId: 'a' }, { type: 'timeline', label: '' }], {}, locale)
      expect(w.text()).not.toContain('extensions.widgets')
    }
    for (const m of [de, it_]) expect(Object.keys(m.extensions.widgets).sort()).toEqual(Object.keys(en.extensions.widgets).sort())
  })
})
