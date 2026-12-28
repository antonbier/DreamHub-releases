import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import BoxSettingsPanel from './BoxSettingsPanel.vue'
import { useBoxesStore } from '@/stores/boxes'

const calls: { plan: unknown[][]; apply: string[]; restart: boolean[] } = { plan: [], apply: [], restart: [] }
let recordingRunning = false
let writes = true
let everydayOn = false
let planError: { code: string } | null = null
let sectionList: { key: string; title: string; count: number; hiddenByLevel: number; group?: string; menu?: string }[] = [{ key: 'usage', title: 'Customize', count: 3, hiddenByLevel: 0 }]

vi.mock('@/api/client', () => {
  class ApiError extends Error {
    code: string
    status = 403
    details?: Record<string, unknown>
    constructor(code: string, details?: Record<string, unknown>) {
      super(code)
      this.code = code
      this.details = details
    }
  }
  const items = [
    { path: 'config.recording.margin_before', label: 'Margin before', kind: 'number', value: 5, level: 0, levelKnown: true },
    { path: 'config.av.colorformat', label: 'Colour format', kind: 'choice', value: 'rgb', level: 0, levelKnown: true, risk: 'A', riskCategory: 'output',
      choices: [{ value: 'rgb', label: 'RGB' }, { value: 'yuv', label: 'YUV' }] },
    { path: 'config.parental.pin', label: 'PIN', kind: 'text', value: null, secret: true, isSet: true, level: 0, levelKnown: true },
  ]
  return {
    ApiError,
    api: {
      boxSettings: {
        overview: async () => ({ available: true, writes, boxLevel: 1, boxLevelName: 'Advanced', sections: sectionList }),
        section: async (key: string) => ({ section: sectionList.find((x) => x.key === key) ?? sectionList[0], items }),
        everyday: async () => {
          if (everydayOn) return { available: true, groups: [{ category: 'recording', items: [{ id: 'recMarginBefore', sectionKey: 'usage', item: items[0] }] }] }
          return { available: true, groups: [] }
        },
        compare: async (from: string) => ({
          available: true, same: 1,
          rows: from === 'b' ? [{ id: 'recMarginBefore', category: 'recording', sectionKey: 'usage', item: items[0], from: 9, fromText: '9' }] : [],
        }),
        search: async () => ({ available: true, hits: [] }),
        restartGui: async (confirm: boolean) => {
          calls.restart.push(confirm)
          if (recordingRunning && !confirm) throw new ApiError('gui_restart_recording', { names: 'Tatort' })
          return { plan: { id: 'r1', action: 'boxsettings.restartGui', createdAt: '', expiresAt: '', warnings: [], changes: [{ type: 'boxsettings.restartGui' }] } }
        },
        plan: async (...args: unknown[]) => {
          calls.plan.push(args)
          if (planError) {
            const e = planError
            planError = null
            throw new ApiError(e.code)
          }
          const req = (args[0] as { section: string; path: string; value: unknown }[])[0]
          const item = items.find((i) => i.path === req.path)!
          return { plan: { id: 'p1', action: 'boxsettings.set', createdAt: '', expiresAt: '', warnings: [],
            changes: [{ type: 'boxsettings.set', before: { section: req.section, path: req.path, label: item.label, value: item.value }, after: { section: req.section, path: req.path, label: item.label, value: req.value, risk: item.risk, riskCategory: item.riskCategory } }] } }
        },
      },
      plans: { apply: async (id: string) => { calls.apply.push(id); return { planId: id, action: 'boxsettings.set' } } },
    },
  }
})
vi.mock('vue-router', () => ({ useRoute: () => ({ query: {} }), useRouter: () => ({ push: vi.fn() }) }))

async function mountPanel() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(BoxSettingsPanel, { global: { plugins: [i18n, pinia], stubs: { Icon: true } } })
  await flushPromises()
  return w
}

const button = (w: Awaited<ReturnType<typeof mountPanel>>, text: string) => w.findAll('button').find((b) => b.text() === text)!

describe('BoxSettingsPanel changes', () => {
  beforeEach(() => {
    calls.plan = []
    calls.apply = []
    calls.restart = []
    recordingRunning = false
    writes = true
    everydayOn = false
    planError = null
    sectionList = [{ key: 'usage', title: 'Customize', count: 3, hiddenByLevel: 0 }]
  })

  it('shows the everyday list first, in DreamHub\'s words, and the box\'s own menus after "All settings"', async () => {
    everydayOn = true
    const w = await mountPanel()
    const list = w.find('[data-testid="boxsettings-everyday"]')
    expect(list.exists()).toBe(true)
    expect(list.text()).toContain('Recording & timers')
    expect(list.text()).toContain('Start recordings earlier')
    expect(list.text()).toContain('How many minutes before the programme starts')
    expect(list.text()).not.toContain('config.recording.margin_before') // no key name in the plain list
    // a change from the list is the same plan with preview as anywhere
    await w.find('button[aria-label="Change “Start recordings earlier”"]').trigger('click')
    await w.find('input[type="number"]').setValue(7)
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(calls.plan[0][0]).toEqual([{ section: 'usage', path: 'config.recording.margin_before', value: 7 }])
    expect(calls.apply).toEqual([])
    expect(w.find('[data-testid="boxsettings-experimental"]').text()).toBe('Experimental')
    await w.find('[data-testid="boxsettings-all"]').trigger('click')
    // "All settings" asks first and says they are untested; the list stays until the answer is yes
    expect(w.find('[data-testid="boxsettings-untested"]').text()).toContain('hasn’t tested them')
    expect(w.find('[data-testid="boxsettings-everyday"]').exists()).toBe(true)
    await w.find('[data-testid="boxsettings-all-yes"]').trigger('click')
    expect(w.find('[data-testid="boxsettings-everyday"]').exists()).toBe(false)
    expect(w.text()).toContain('Customize')
  })

  it('takes over the differing everyday settings of another box through the usual preview', async () => {
    everydayOn = true
    const pinia = createPinia()
    setActivePinia(pinia)
    const store = useBoxesStore()
    store.$patch({ boxes: [{ id: 'a', name: 'Living room', allowed: true }, { id: 'b', name: 'Bedroom', allowed: true }] as never, defaultId: 'a' })
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const w = mount(BoxSettingsPanel, { global: { plugins: [i18n, pinia], stubs: { Icon: true } } })
    await flushPromises()
    const copy = w.find('[data-testid="boxsettings-copy"]')
    expect(copy.exists()).toBe(true)
    await copy.find('select').setValue('b')
    await w.find('[data-testid="boxsettings-compare"]').trigger('click')
    await flushPromises()
    expect(copy.text()).toContain('Start recordings earlier')
    expect(copy.text()).toContain('now 5 → 9')
    await w.find('[data-testid="boxsettings-copy-preview"]').trigger('click')
    await flushPromises()
    expect(calls.plan[0][0]).toEqual([{ section: 'usage', path: 'config.recording.margin_before', value: 9 }])
    expect(calls.apply).toEqual([]) // a preview first, as for every change
  })

  it('previews a change and applies it only when confirmed', async () => {
    const w = await mountPanel()
    await w.find('button[aria-label="Change “Margin before”"]').trigger('click')
    await w.find('input[type="number"]').setValue(8)
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(calls.plan).toHaveLength(1)
    expect(calls.plan[0][0]).toEqual([{ section: 'usage', path: 'config.recording.margin_before', value: 8 }])
    expect(calls.apply).toEqual([]) // nothing happens before the confirm
    expect(w.text()).toContain('Margin before')
    await button(w, 'Change setting').trigger('click')
    await flushPromises()
    expect(calls.apply).toEqual(['p1'])
    expect(w.text()).toContain('1 setting changed.')
    expect(button(w, 'Undo')).toBeTruthy()
  })

  it('asks for the PIN of a risky change and sends it', async () => {
    planError = { code: 'pin_required' }
    const w = await mountPanel()
    await w.find('button[aria-label="Change “Colour format”"]').trigger('click')
    await w.find('form select').setValue('yuv')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(w.text()).toContain('This change can make the box unusable')
    const pin = w.find('#bs-pin')
    expect(pin.exists()).toBe(true)
    await pin.setValue('1234')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(calls.plan).toHaveLength(2)
    expect(calls.plan[1][1]).toEqual({ pin: '1234', confirmRisk: undefined })
    expect(w.find('[role="group"]').exists()).toBe(true) // the preview
  })

  it('asks "are you sure" for a profile without a PIN', async () => {
    planError = { code: 'boxsettings_risk_unconfirmed' }
    const w = await mountPanel()
    await w.find('button[aria-label="Change “Colour format”"]').trigger('click')
    await w.find('form select').setValue('yuv')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(w.text()).toContain('Are you sure?')
    await button(w, 'Yes, show the preview').trigger('click')
    await flushPromises()
    expect(calls.plan[1][1]).toEqual({ pin: undefined, confirmRisk: true })
  })

  it('offers no change on a box that cannot be changed, nor on a secret', async () => {
    const w = await mountPanel()
    expect(w.find('button[aria-label="Change “PIN”"]').exists()).toBe(false)
    writes = false
    const ro = await mountPanel()
    expect(ro.findAll('button').some((b) => b.text() === 'Change')).toBe(false)
  })

  it('restarts the GUI only after a preview, and names a running recording first', async () => {
    recordingRunning = true
    const w = await mountPanel()
    await button(w, 'Restart GUI…').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('A recording is in progress (Tatort)')
    expect(calls.apply).toEqual([])
    await button(w, 'Restart anyway').trigger('click')
    await flushPromises()
    expect(calls.restart).toEqual([false, true])
    expect(calls.apply).toEqual([]) // still only a preview
    await button(w, 'Restart GUI').trigger('click')
    await flushPromises()
    expect(calls.apply).toEqual(['r1'])
    expect(w.text()).toContain('The GUI is restarting')
  })

  // A box with a config tree: the menus, named like a VU+ box's; the tree's key names stay out of the list.
  it('lists the sections of a box with a config tree under menus', async () => {
    sectionList = [
      { key: 'avsetup', title: 'A/V settings', count: 8, hiddenByLevel: 0, menu: 'av' },
      { key: 'tree.settings.recording', title: 'recording', group: 'tree', count: 6, hiddenByLevel: 0, menu: 'recording' },
      { key: 'tree.settings.movielist', title: 'movielist', group: 'tree', count: 13, hiddenByLevel: 0, menu: 'recording' },
      { key: 'tree.gp.vavoo', title: 'Gemini · vavoo', group: 'tree', count: 19, hiddenByLevel: 0, menu: 'plugins' },
    ]
    const w = await mountPanel()
    const menus = w.findAll('[data-testid="boxsettings-menu"]').map((m) => m.text())
    expect(menus).toEqual(['A/V settings8', 'Recordings19', 'Plugins19'])
    expect(w.find('[data-testid="boxsettings-menu-sections"]').exists()).toBe(false) // A/V has one section
    await w.findAll('[data-testid="boxsettings-menu"]')[1].trigger('click')
    await flushPromises()
    expect(w.get('[data-testid="boxsettings-menu-sections"]').text()).toContain('movielist')
  })

  it('keeps the box\'s own list when it has no config tree', async () => {
    const w = await mountPanel()
    expect(w.find('[data-testid="boxsettings-menus"]').exists()).toBe(false)
    expect(w.text()).toContain('Customize')
  })
})
