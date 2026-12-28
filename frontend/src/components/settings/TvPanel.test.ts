import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createPinia } from 'pinia'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import { axeViolations } from '@/test/axe'
import TvPanel from './TvPanel.vue'
import { useSettingsForm } from '@/composables/useSettingsForm'
import type { SettingField, SettingSection } from '@/api/types'

const DEFAULTS: Record<string, unknown> = {
  'tv.profile': 0,
  'tv.autoSignIn': true,
  'tv.pinRemember': 0,
  'tv.nextEpisode': true,
  'tv.nextEpisodeWait': 10,
  'tv.confirmExit': false,
  'tv.largeText': false,
  'tv.forYouAI': false,
  'tv.home.parts': 'continue,tiles,new',
  'tv.home.tiles': '',
  'tv.home.phoneUrl': '',
  'tv.mediathek.hidden': '',
}
const TYPES: Record<string, SettingField['type']> = {
  'tv.profile': 'int',
  'tv.autoSignIn': 'bool',
  'tv.pinRemember': 'int',
  'tv.nextEpisode': 'bool',
  'tv.nextEpisodeWait': 'int',
  'tv.confirmExit': 'bool',
  'tv.largeText': 'bool',
  'tv.forYouAI': 'bool',
  'tv.home.parts': 'string',
  'tv.home.tiles': 'string',
  'tv.home.phoneUrl': 'string',
  'tv.mediathek.hidden': 'string',
}

let values: Record<string, unknown>
const updates: Record<string, unknown>[] = []
let refuse = false
// what the server says to a refused address (HTTP 400, details by key)
let refuseUrl: string | null = null

function section(): SettingSection {
  return {
    id: 'tv',
    label: 'settings.tv',
    tab: 'hubs',
    fields: Object.keys(DEFAULTS).map((key) => ({
      key,
      type: TYPES[key]!,
      scope: 'global',
      label: key === 'tv.mediathek.hidden' ? 'settings.tv.mediathekHidden' : `settings.${key}`,
      default: DEFAULTS[key],
      value: values[key],
      hasValue: false,
      isDefault: values[key] === DEFAULTS[key],
      hidden: true,
    })) as SettingField[],
  }
}

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {
    details?: Record<string, unknown>
    constructor(message: string, details?: Record<string, unknown>) {
      super(message)
      this.details = details
    }
  },
  api: {
    profiles: {
      list: async () => ({ profiles: [{ id: 1, name: 'Anna' }, { id: 2, name: 'Ben' }], pickerNeeded: true, current: 1, colors: [] }),
    },
    tvStartTiles: async () => ({
      v: 1,
      tiles: [
        { id: 'recording', kind: 'recording' },
        { id: 'evening', kind: 'evening' },
        { id: 'app-plug', kind: 'app', titles: { en: 'Desk plug', de: 'Schreibtisch' } },
        { id: 'phone', kind: 'phone', optional: true },
        { id: 'mediathek:films', kind: 'target', available: true },
        { id: 'mediathek:recordings', kind: 'target', available: true },
        { id: 'mediathek:series', kind: 'target', available: true },
        { id: 'photos', kind: 'target', available: false },
      ],
      max: 6,
    }),
    settings: {
      get: async () => ({ sections: [section()] }),
      update: async (v: Record<string, unknown>) => {
        if (refuse) throw new Error('refused')
        if (refuseUrl !== null && 'tv.home.phoneUrl' in v && v['tv.home.phoneUrl'] === refuseUrl) {
          const { ApiError } = (await import('@/api/client')) as unknown as { ApiError: new (message: string, details: Record<string, unknown>) => Error }
          throw new ApiError('invalid', { 'tv.home.phoneUrl': { code: 'invalid_web_url', params: { maxBytes: 200 } } })
        }
        updates.push(v)
        Object.assign(values, v)
        return { sections: [section()] }
      },
    },
  },
}))

async function mountPanel(locale = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  const form = useSettingsForm()
  await form.load()
  const w = mount(TvPanel, { props: { section: form.sections.value[0]!, form }, global: { plugins: [i18n, createPinia()] } })
  await flushPromises()
  return { w, form }
}

describe('TvPanel', () => {
  beforeEach(() => {
    values = { ...DEFAULTS }
    updates.length = 0
    refuse = false
    refuseUrl = null
  })

  it('has no axe-core violations', async () => {
    const { w } = await mountPanel()
    expect(await axeViolations(w.element)).toEqual([])
  })

  it('shows the six settings with the profiles to choose from, and no button while nothing changed', async () => {
    const { w } = await mountPanel()
    expect(w.findAll('#tv-profile option').map((o) => o.text())).toEqual(['The only profile', 'Anna', 'Ben'])
    expect((w.find('[data-testid="tv-autoSignIn"]').element as HTMLInputElement).checked).toBe(true)
    expect((w.find('[data-testid="tv-forYouAI"]').element as HTMLInputElement).checked).toBe(false)
    expect(w.find('[data-testid="tv-review"]').exists()).toBe(false)
  })

  it('shows before and after in a preview first and saves only on confirm', async () => {
    const { w } = await mountPanel()
    await w.find('[data-testid="tv-profile"]').setValue('2')
    await w.find('[data-testid="tv-pinRemember"]').setValue('12')
    await w.find('[data-testid="tv-forYouAI"]').setValue(true)
    await w.find('[data-testid="tv-review"]').trigger('click')
    const rows = w.findAll('[data-testid="tv-change"]').map((r) => r.text())
    expect(rows).toEqual(['Profile on the TV: The only profile → Ben', 'Remember the PIN for (hours): always ask → 12 h', 'Write a short sentence for the evening on the start page: off → on'])
    expect(updates).toHaveLength(0)
    const confirm = w.find('[data-testid="tv-preview"]').findAll('button').at(-1)!
    await confirm.trigger('click')
    await flushPromises()
    expect(updates).toEqual([{ 'tv.profile': 2, 'tv.pinRemember': 12, 'tv.forYouAI': true }])
    expect(w.find('[data-testid="tv-preview"]').exists()).toBe(false)
  })

  it('cancel in the preview keeps the draft, Cancel on the card drops it', async () => {
    const { w, form } = await mountPanel()
    await w.find('[data-testid="tv-autoSignIn"]').setValue(false)
    await w.find('[data-testid="tv-review"]').trigger('click')
    await w.find('[data-testid="tv-preview"]').findAll('button')[0]!.trigger('click')
    expect(w.find('[data-testid="tv-preview"]').exists()).toBe(false)
    expect(form.drafts['tv.autoSignIn']).toBe(false)
    await w.find('[data-testid="tv-cancel"]').trigger('click')
    expect(form.drafts['tv.autoSignIn']).toBe(true)
    expect(updates).toHaveLength(0)
  })

  it('hides the wait while the next episode is off, and says when saving failed', async () => {
    const { w } = await mountPanel()
    expect(w.find('[data-testid="tv-nextEpisodeWait"]').exists()).toBe(true)
    await w.find('[data-testid="tv-nextEpisode"]').setValue(false)
    expect(w.find('[data-testid="tv-nextEpisodeWait"]').exists()).toBe(false)
    refuse = true
    await w.find('[data-testid="tv-review"]').trigger('click')
    await w.find('[data-testid="tv-preview"]').findAll('button').at(-1)!.trigger('click')
    await flushPromises()
    expect(w.text()).toContain('could not be saved')
  })

  it('sets the order and the on/off of the start page parts and tiles, and previews them', async () => {
    const { w, form } = await mountPanel()
    const order = () => w.findAll('[data-testid^="tv-part-"][type="checkbox"]').map((c) => c.attributes('data-testid'))
    expect(order()).toEqual(['tv-part-continue', 'tv-part-tiles', 'tv-part-new'])
    await w.find('[data-testid="tv-part-up-new"]').trigger('click')
    await w.find('[data-testid="tv-part-tiles"]').setValue(false)
    expect(form.drafts['tv.home.parts']).toBe('continue,new')
    expect(order()).toEqual(['tv-part-continue', 'tv-part-new', 'tv-part-tiles'])
    // tiles: every tile is on while the setting is empty; an app is named by the language
    expect(w.text()).toContain('App: Desk plug')
    expect((w.find('[data-testid="tv-tile-app-plug"]').element as HTMLInputElement).checked).toBe(true)
    await w.find('[data-testid="tv-tile-up-app-plug"]').trigger('click')
    await w.find('[data-testid="tv-tile-evening"]').setValue(false)
    expect(form.drafts['tv.home.tiles']).toBe('recording,app-plug')
    await w.find('[data-testid="tv-review"]').trigger('click')
    const rows = w.findAll('[data-testid="tv-change"]').map((r) => r.text())
    expect(rows).toEqual(['settings.tv.home.parts: Continue watching, Tiles, New → Continue watching, New', 'settings.tv.home.tiles: Default tiles → Next recording, plug'])
    await w.find('[data-testid="tv-preview"]').findAll('button').at(-1)!.trigger('click')
    await flushPromises()
    expect(updates).toEqual([{ 'tv.home.parts': 'continue,new', 'tv.home.tiles': 'recording,app-plug' }])
  })

  it('writes an empty tile setting again when every tile is back on in the default order', async () => {
    const { w, form } = await mountPanel()
    await w.find('[data-testid="tv-tile-app-plug"]').setValue(false)
    expect(form.drafts['tv.home.tiles']).toBe('recording,evening')
    await w.find('[data-testid="tv-tile-app-plug"]').setValue(true)
    expect(form.drafts['tv.home.tiles']).toBe('')
  })

  it('offers the phone tile off by default, as the TV has it; turning it on names the others and shows its address field', async () => {
    const { w, form } = await mountPanel()
    expect((w.find('[data-testid="tv-tile-phone"]').element as HTMLInputElement).checked).toBe(false)
    expect(w.find('[data-testid="tv-phone-url"]').exists()).toBe(false)
    await w.find('[data-testid="tv-tile-phone"]').setValue(true)
    expect(form.drafts['tv.home.tiles']).toBe('recording,evening,app-plug,phone')
    await w.find('[data-testid="tv-phone-url"]').setValue('https://dreamhub.example.org')
    expect(form.drafts['tv.home.phoneUrl']).toBe('https://dreamhub.example.org')
    await w.find('[data-testid="tv-tile-phone"]').setValue(false)
    expect(form.drafts['tv.home.tiles']).toBe('')
    expect(w.find('[data-testid="tv-phone-url"]').exists()).toBe(false)
  })

  it('toggling another tile alone never adds the phone tile', async () => {
    const { w, form } = await mountPanel()
    await w.find('[data-testid="tv-tile-evening"]').setValue(false)
    expect(form.drafts['tv.home.tiles']).toBe('recording,app-plug')
    await w.find('[data-testid="tv-tile-evening"]').setValue(true)
    expect(form.drafts['tv.home.tiles']).toBe('')
  })

  it('default, enable phone, save the address, reload, disable phone: both views agree', async () => {
    const { w, form } = await mountPanel()
    await w.find('[data-testid="tv-tile-phone"]').setValue(true)
    await w.find('[data-testid="tv-phone-url"]').setValue('https://dreamhub.example.org/dh')
    await w.find('[data-testid="tv-review"]').trigger('click')
    expect(w.findAll('[data-testid="tv-change"]').map((r) => r.text())).toEqual([
      'settings.tv.home.tiles: Default tiles → Next recording, This evening, plug, Open on your phone',
      'settings.tv.home.phoneUrl:  → https://dreamhub.example.org/dh',
    ])
    await w.find('[data-testid="tv-preview"]').findAll('button').at(-1)!.trigger('click')
    await flushPromises()
    expect(updates).toEqual([{ 'tv.home.tiles': 'recording,evening,app-plug,phone', 'tv.home.phoneUrl': 'https://dreamhub.example.org/dh' }])
    const again = await mountPanel() // a reload
    expect((again.w.find('[data-testid="tv-tile-phone"]').element as HTMLInputElement).checked).toBe(true)
    expect((again.w.find('[data-testid="tv-phone-url"]').element as HTMLInputElement).value).toBe('https://dreamhub.example.org/dh')
    await again.w.find('[data-testid="tv-tile-phone"]').setValue(false)
    expect(again.form.drafts['tv.home.tiles']).toBe('') // the default again
    expect(again.form.drafts['tv.home.phoneUrl']).toBe('https://dreamhub.example.org/dh') // the saved address stays
    expect(form.drafts['tv.home.phoneUrl']).toBe('https://dreamhub.example.org/dh')
  })

  it('shows why an address is refused, at the address, with the rule', async () => {
    refuseUrl = 'http://localhost:8765'
    const { w } = await mountPanel()
    await w.find('[data-testid="tv-tile-phone"]').setValue(true)
    await w.find('[data-testid="tv-phone-url"]').setValue('http://localhost:8765')
    await w.find('[data-testid="tv-review"]').trigger('click')
    await w.find('[data-testid="tv-preview"]').findAll('button').at(-1)!.trigger('click')
    await flushPromises()
    const msg = w.find('[data-testid="tv-phone-url-error"]')
    expect(msg.exists()).toBe(true)
    expect(msg.text()).toContain('200 bytes')
    expect(msg.text()).toContain('not localhost')
    expect(w.find('[data-testid="tv-phone-url"]').attributes('aria-invalid')).toBe('true')
    // typing again takes the message away
    await w.find('[data-testid="tv-phone-url"]').setValue('http://box.example.org')
    expect(w.find('[data-testid="tv-phone-url-error"]').exists()).toBe(false)
  })

  it('an unsaved address leaves with the tile: it is not in the preview or the save, so it cannot refuse other changes', async () => {
    refuseUrl = 'http://localhost:8765'
    const { w, form } = await mountPanel()
    await w.find('[data-testid="tv-tile-phone"]').setValue(true)
    await w.find('[data-testid="tv-phone-url"]').setValue('http://localhost:8765')
    await w.find('[data-testid="tv-tile-phone"]').setValue(false)
    expect(form.drafts['tv.home.phoneUrl']).toBe('')
    await w.find('[data-testid="tv-largeText"]').setValue(true)
    await w.find('[data-testid="tv-review"]').trigger('click')
    expect(w.findAll('[data-testid="tv-change"]').map((r) => r.text()).join('|')).not.toContain('phoneUrl')
    await w.find('[data-testid="tv-preview"]').findAll('button').at(-1)!.trigger('click')
    await flushPromises()
    expect(updates).toEqual([{ 'tv.largeText': true }])
  })

  it('an old invalid address does not block other edits, and can be corrected', async () => {
    values['tv.home.tiles'] = 'recording,phone'
    values['tv.home.phoneUrl'] = 'https://' // saved before the check existed
    const { w, form } = await mountPanel()
    await w.find('[data-testid="tv-largeText"]').setValue(true)
    await w.find('[data-testid="tv-review"]').trigger('click')
    await w.find('[data-testid="tv-preview"]').findAll('button').at(-1)!.trigger('click')
    await flushPromises()
    expect(updates).toEqual([{ 'tv.largeText': true }])
    await w.find('[data-testid="tv-phone-url"]').setValue('https://box.example.org')
    expect(form.drafts['tv.home.phoneUrl']).toBe('https://box.example.org')
  })

  // F-015: the address belongs to the phone tile of the start page; the TV's other QR codes use the box's own address.
  it('says the address is for the phone tile on the TV start page only', async () => {
    const { w } = await mountPanel()
    await w.find('[data-testid="tv-tile-phone"]').setValue(true)
    const label = w.find('[data-testid="tv-phone-url-label"]').text()
    expect(label).toContain('start page')
    expect(w.find('[data-testid="tv-phone-url-scope"]').text()).toContain("box's own address")
  })

  it('has its strings in German and Italian too', async () => {
    for (const [l, word] of [['de', 'Profil am Fernseher'], ['it', 'Profilo sul televisore']] as const) {
      const { w } = await mountPanel(l)
      expect(w.text()).toContain(word)
    }
  })

  it('offers shortcuts, off by default, named in the language, and a shortcut never changes the default', async () => {
    const { w, form } = await mountPanel()
    expect((w.find('[data-testid="tv-tile-mediathek:films"]').element as HTMLInputElement).checked).toBe(false)
    expect(w.text()).toContain('Films')
    expect(w.find('[data-testid="tv-tile-unavailable-photos"]').exists()).toBe(true)
    await w.find('[data-testid="tv-tile-mediathek:films"]').setValue(true)
    expect(form.drafts['tv.home.tiles']).toBe('recording,evening,app-plug,mediathek:films')
    await w.find('[data-testid="tv-tile-mediathek:films"]').setValue(false)
    expect(form.drafts['tv.home.tiles']).toBe('')
  })

  it('stops at six tiles and shows a schematic preview of the chosen ones', async () => {
    const { w, form } = await mountPanel()
    expect(w.findAll('[data-testid="tv-tile-preview-item"]').map((x) => x.text())).toEqual(['Next recording', 'This evening', 'App: Desk plug'])
    for (const id of ['phone', 'mediathek:films', 'mediathek:recordings']) await w.find(`[data-testid="tv-tile-${id}"]`).setValue(true)
    expect(w.findAll('[data-testid="tv-tile-preview-item"]')).toHaveLength(6)
    expect(w.find('[data-testid="tv-tile-preview"]').classes()).toContain('grid-cols-2')
    expect(w.find('[data-testid="tv-tiles-full"]').exists()).toBe(true)
    expect((w.find('[data-testid="tv-tile-mediathek:series"]').element as HTMLInputElement).disabled).toBe(true)
    expect((w.find('[data-testid="tv-tile-mediathek:films"]').element as HTMLInputElement).disabled).toBe(false)
    await w.find('[data-testid="tv-tile-phone"]').setValue(false)
    expect((w.find('[data-testid="tv-tile-mediathek:series"]').element as HTMLInputElement).disabled).toBe(false)
    expect(form.drafts['tv.home.tiles']).toBe('recording,evening,app-plug,mediathek:films,mediathek:recordings')
  })

  it('hides Mediathek tabs but never the last one, and warns when a tile still points at a hidden tab', async () => {
    const { w, form } = await mountPanel()
    for (const id of ['films', 'series', 'recordings', 'continue']) await w.find(`[data-testid="tv-tab-${id}"]`).setValue(false)
    expect(form.drafts['tv.mediathek.hidden']).toBe('films,series,recordings,continue')
    expect((w.find('[data-testid="tv-tab-watchlist"]').element as HTMLInputElement).disabled).toBe(true)
    expect(w.find('[data-testid="tv-tab-last"]').exists()).toBe(true)
    expect(w.find('[data-testid="tv-tab-warn-recordings"]').exists()).toBe(false)
    await w.find('[data-testid="tv-tile-mediathek:recordings"]').setValue(true)
    expect(w.find('[data-testid="tv-tab-warn-recordings"]').text()).toContain('Recordings')
    await w.find('[data-testid="tv-tab-films"]').setValue(true)
    expect(form.drafts['tv.mediathek.hidden']).toBe('series,recordings,continue')
    await w.find('[data-testid="tv-review"]').trigger('click')
    expect(w.findAll('[data-testid="tv-change"]').map((r) => r.text())).toContain('Hidden Library tabs on the TV: All tabs shown → Series, Recordings, Continue watching')
    await w.find('[data-testid="tv-preview"]').findAll('button').at(-1)!.trigger('click')
    await flushPromises()
    expect(updates).toEqual([{ 'tv.home.tiles': 'recording,evening,app-plug,mediathek:recordings', 'tv.mediathek.hidden': 'series,recordings,continue' }])
  })

  it('shows every tab as visible when all five are stored as hidden (the TV ignores that value)', async () => {
    values['tv.mediathek.hidden'] = 'films,series,recordings,continue,watchlist'
    const { w } = await mountPanel()
    for (const id of ['films', 'series', 'recordings', 'continue', 'watchlist'])
      expect((w.find(`[data-testid="tv-tab-${id}"]`).element as HTMLInputElement).checked).toBe(true)
  })

  it('reads the alias tonight as the evening tile and keeps unavailable tiles out of the preview (K-06)', async () => {
    values['tv.home.tiles'] = 'tonight,photos,mediathek:films'
    const { w } = await mountPanel()
    expect((w.find('[data-testid="tv-tile-evening"]').element as HTMLInputElement).checked).toBe(true)
    const names = w.findAll('[data-testid="tv-tile-preview-item"]').map((x) => x.text())
    expect(names).toHaveLength(2)
    expect(names).toContain('This evening')
    expect(names).not.toContain('Photos')
    expect((w.find('[data-testid="tv-tile-photos"]').element as HTMLInputElement).checked).toBe(true)
  })

  it('ignores unknown tab ids in the confirmation (K-10)', async () => {
    const { w, form } = await mountPanel()
    form.setValue('tv.mediathek.hidden', 'bogus,series')
    await flushPromises()
    await w.find('[data-testid="tv-review"]').trigger('click')
    expect(w.findAll('[data-testid="tv-change"]').map((r) => r.text()).join('|')).not.toContain('bogus')
  })

  it('restores the defaults for tiles and tabs', async () => {
    values['tv.home.tiles'] = 'mediathek:films,recording'
    values['tv.mediathek.hidden'] = 'series'
    const { w, form } = await mountPanel()
    await w.find('[data-testid="tv-home-defaults"]').trigger('click')
    expect(form.drafts['tv.home.tiles']).toBe('')
    expect(form.drafts['tv.mediathek.hidden']).toBe('')
  })
})
