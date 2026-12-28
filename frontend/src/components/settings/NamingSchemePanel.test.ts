import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import { axeViolations } from '@/test/axe'
import NamingSchemePanel from './NamingSchemePanel.vue'
import { useSettingsForm } from '@/composables/useSettingsForm'
import type { NamingSchemes, SettingField, SettingSection } from '@/api/types'

const DEFAULTS: Record<string, string> = {
  'media.naming.movie': '{title}[ ({year})]',
  'media.naming.episode': '{title} - S{season:02}E{episode:02}[ - {episodeTitle}]',
  'media.naming.folderMovie': '',
  'media.naming.folderEpisode': '',
}
const PLEX = {
  id: 'plex',
  movie: '{title}[ ({year})]',
  episode: '{title} - s{season:02}e{episode:02}[ - {episodeTitle}]',
  folderMovie: '{title}[ ({year})][ {tmdbId}]',
  folderEpisode: '{title}[ ({year})][ {tvdbId}]/Season {season:02}',
}
const KODI = { id: 'kodi', movie: '{title}[ ({year})]', episode: '{title} S{season:02}E{episode:02}[ - {episodeTitle}]', folderMovie: '{title}[ ({year})]', folderEpisode: '{title}[ ({year})]/Season {season:02}' }

const f = (key: string, value: unknown, extra: Partial<SettingField> = {}): SettingField => ({
  key,
  type: 'string',
  scope: 'global',
  label: `settings.${key.replace('naming.', '').replace('media.', 'media.naming')}`,
  default: DEFAULTS[key] ?? '',
  value,
  hasValue: false,
  isDefault: true,
  ...extra,
})

let values: Record<string, unknown>
const previews: NamingSchemes[] = []
const updates: Record<string, unknown>[] = []
let available = true

function section(): SettingSection {
  return {
    id: 'media',
    label: 'settings.media',
    tab: 'recordings',
    fields: [
      f('media.naming.movie', values['media.naming.movie'], { label: 'settings.media.namingMovie' }),
      f('media.naming.episode', values['media.naming.episode'], { label: 'settings.media.namingEpisode' }),
      f('media.naming.folderMovie', values['media.naming.folderMovie'], { label: 'settings.media.folderMovie' }),
      f('media.naming.folderEpisode', values['media.naming.folderEpisode'], { label: 'settings.media.folderEpisode' }),
      f('media.autoAds', 'off', { type: 'enum', options: ['off', 'suggest'], default: 'off', label: 'settings.media.autoAds' }),
    ],
  }
}

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    settings: {
      get: async () => ({ sections: [section()] }),
      update: async (v: Record<string, unknown>) => {
        updates.push(v)
        Object.assign(values, v)
        return { sections: [section()] }
      },
    },
    media: {
      namingPreview: async (s: NamingSchemes) => {
        previews.push(s)
        const errors: Record<string, string> = {}
        if (!s.movie.includes('{title}')) errors.movie = 'template_no_title'
        return {
          errors,
          presets: [{ id: 'default', movie: DEFAULTS['media.naming.movie'], episode: DEFAULTS['media.naming.episode'], folderMovie: '', folderEpisode: '' }, PLEX, KODI],
          examples: [{ kind: 'episode', after: 'Bones - s03e07', folder: s.folderEpisode ? 'Bones (2005)/Season 03' : '' }],
          available,
          samples: available ? [{ path: '/media/hdd/movie/a.ts', kind: 'episode', before: '20300105 2015 - RTL - Bones', after: s.episode.startsWith('{title} S') ? 'Bones S03E07' : 'Bones - S03E07', folder: '' }] : [],
        }
      },
    },
  },
}))

async function mountPanel(locale = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  const form = useSettingsForm()
  await form.load()
  const w = mount(NamingSchemePanel, { props: { section: form.sections.value[0]!, form }, global: { plugins: [i18n] } })
  await flushPromises()
  return { w, form }
}

async function settle() {
  await vi.advanceTimersByTimeAsync(400)
  await flushPromises()
}

describe('NamingSchemePanel', () => {
  beforeEach(() => {
    values = { ...DEFAULTS }
    previews.length = 0
    updates.length = 0
    available = true
    vi.useFakeTimers()
  })

  it('has no axe-core violations', async () => {
    vi.useRealTimers()
    const { w } = await mountPanel()
    expect(await axeViolations(w.element)).toEqual([])
  })

  it('previews the saved schemes over real recordings, with the active preset marked', async () => {
    const { w } = await mountPanel()
    expect(previews).toHaveLength(1)
    expect(w.findAll('[data-testid="sample"]')).toHaveLength(1)
    expect(w.text()).toContain('20300105 2015 - RTL - Bones')
    expect(w.find('[data-testid="preset-default"]').attributes('aria-pressed')).toBe('true')
    expect(w.find('[data-testid="preset-kodi"]').text()).toBe('Kodi')
  })

  it('keeps the schemes folded while a preset is in use, and open for a scheme of one\'s own', async () => {
    const { w } = await mountPanel()
    expect((w.find('[data-testid="naming-custom"]').element as HTMLDetailsElement).open).toBe(false)
    values = { ...DEFAULTS, 'media.naming.movie': '{title} mine' }
    const own = await mountPanel()
    expect((own.w.find('[data-testid="naming-custom"]').element as HTMLDetailsElement).open).toBe(true)
  })

  it('fills the four schemes with a preset, previews them, and saves only on Save', async () => {
    const { w, form } = await mountPanel()
    await w.find('[data-testid="preset-kodi"]').trigger('click')
    expect(form.drafts['media.naming.folderEpisode']).toBe(KODI.folderEpisode)
    expect(w.find('[data-testid="preset-kodi"]').attributes('aria-pressed')).toBe('true')
    expect(w.find('[data-testid="preset-hint"]').text()).toContain('tvshow.nfo')
    expect(updates).toHaveLength(0)
    await settle()
    expect(previews.at(-1)?.episode).toBe(KODI.episode)
    expect(w.text()).toContain('Bones S03E07')
    await w.find('[data-testid="naming-save"]').trigger('click')
    await flushPromises()
    expect(updates[0]).toEqual({ 'media.naming.episode': KODI.episode, 'media.naming.folderMovie': KODI.folderMovie, 'media.naming.folderEpisode': KODI.folderEpisode })
  })

  it('puts a chip at the cursor of the field last in focus, and wraps a selection in [ ]', async () => {
    const { w, form } = await mountPanel()
    const input = w.find('[data-testid="scheme-movie"]')
    await input.trigger('focus')
    const el = input.element as HTMLInputElement
    el.setSelectionRange(7, 7) // after "{title}"
    await w.find('[data-testid="chip-channel"]').trigger('click')
    expect(form.drafts['media.naming.movie']).toBe('{title}{channel}[ ({year})]')
    el.setSelectionRange(7, 16) // "{channel}"
    await w.find('[data-testid="chip-optional"]').trigger('click')
    expect(form.drafts['media.naming.movie']).toBe('{title}[{channel}][ ({year})]')
    // "/" is only offered for a folder scheme.
    expect(w.find('[data-testid="chip-folder"]').exists()).toBe(false)
    await w.find('[data-testid="scheme-folderEpisode"]').trigger('focus')
    expect(w.find('[data-testid="chip-folder"]').exists()).toBe(true)
    await w.find('[data-testid="chip-title"]').trigger('click')
    expect(form.drafts['media.naming.folderEpisode']).toBe('{title}')
  })

  it("shows what's wrong while typing", async () => {
    const { w } = await mountPanel()
    await w.find('[data-testid="scheme-movie"]').setValue('{year}')
    await settle()
    expect(w.find('#hint-media\\.naming\\.movie').text()).toContain('{title} has to appear')
    expect(w.find('[data-testid="scheme-movie"]').attributes('aria-invalid')).toBe('true')
  })

  it('says why there are no real recordings off the box, and still shows the examples', async () => {
    available = false
    const { w } = await mountPanel()
    expect(w.find('[data-testid="preview-off-box"]').exists()).toBe(true)
    expect(w.findAll('[data-testid="example"]')).toHaveLength(1)
  })

  it('has its texts in all three languages', () => {
    for (const l of [en, de, it_]) {
      const m = (l as unknown as { settings: { media: Record<string, unknown> } }).settings.media
      for (const k of ['editorIntro', 'presetTitle', 'presetBody', 'presetFilled', 'folderEmpty', 'chipsTitle', 'chipsInto', 'chipsHint', 'previewTitle', 'previewBody', 'previewOffBox', 'previewNone', 'previewFailed', 'examplesTitle', 'idsHint'])
        expect(m[k], k).toBeTruthy()
      for (const id of ['default', 'plex', 'jellyfin', 'kodi', 'ams']) {
        expect((m.presetName as Record<string, string>)[id]).toBeTruthy()
        expect((m.presetHint as Record<string, string>)[id]).toBeTruthy()
      }
      for (const id of ['title', 'year', 'season', 'episode', 'episodeTitle', 'channel', 'date', 'tmdbId', 'tvdbId', 'tmdbTag', 'tvdbTag', 'optional', 'folder'])
        expect((m.chip as Record<string, string>)[id], id).toBeTruthy()
    }
  })
})
