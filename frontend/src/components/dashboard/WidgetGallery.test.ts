import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import WidgetGallery from './WidgetGallery.vue'
import type { DashboardTile } from '@/api/types'

const tiles = [
  { type: 'control.nowPlaying', label: 'dashboard.tile.nowPlaying', width: 2, hidden: false },
  { type: 'remote.keys', label: 'dashboard.tile.remote', width: 1, hidden: true },
  { type: 'timers.upcoming', label: 'dashboard.tile.timersUpcoming', width: 2, hidden: true },
  { type: 'custom', id: 'x', label: '', width: 2, hidden: false },
] as DashboardTile[]

function mountIt() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  return mount(WidgetGallery, { props: { tiles }, global: { plugins: [i18n] } })
}

describe('WidgetGallery', () => {
  it('groups tiles into tabs, says what is already on the dashboard and adds with one click', async () => {
    const w = mountIt()
    expect(w.find('[data-test="gallery-remote.keys"]').exists()).toBe(true)
    expect(w.find('[data-test="gallery-timers.upcoming"]').exists()).toBe(false)
    expect(w.find('[data-test="gallery-control.nowPlaying"]').text()).toContain('On the start page')
    await w.find('[data-test="gallery-remote.keys"] button').trigger('click')
    expect(w.emitted('toggle')![0][0]).toMatchObject({ type: 'remote.keys' })
    await w.find('[data-test="gallery-tab-plan"]').trigger('click')
    expect(w.find('[data-test="gallery-timers.upcoming"]').exists()).toBe(true)
    await w.find('[data-test="gallery-tab-own"]').trigger('click')
    await w.find('[data-test="gallery-custom"]').trigger('click')
    expect(w.emitted('custom')).toHaveLength(1)
  })

  it('offers no group that is empty for this profile (a viewer has no system widgets)', async () => {
    const w = mountIt()
    expect(w.find('[data-test="gallery-tab-system"]').exists()).toBe(false)
    expect(w.find('[data-test="gallery-tab-watch"]').exists()).toBe(true)
    expect(w.find('[data-test="gallery-tab-own"]').exists()).toBe(true)
  })

  it('says in a sentence what each tile shows, in every language', async () => {
    const w = mountIt()
    expect(w.find('[data-test="gallery-remote.keys"]').text()).toContain('Volume, mute, channel and exit keys')
  })

  it('draws a picture for every card and says plainly that a click on an added widget removes it', async () => {
    const w = mountIt()
    expect(w.find('[data-test="gallery-control.nowPlaying"] [data-preview="player"]').exists()).toBe(true)
    expect(w.find('[data-test="gallery-remote.keys"] [data-preview="keys"]').exists()).toBe(true)
    const added = w.find('[data-test="gallery-control.nowPlaying"]')
    expect(added.text()).toContain('Remove')
    await added.find('button').trigger('click')
    expect(w.emitted('toggle')![0][0]).toMatchObject({ type: 'control.nowPlaying' })
  })

  it('has a picture shape for every tile of the catalog', async () => {
    const { TILE_TAB, TILE_PREVIEW, previewOf } = await import('@/lib/widgetGallery')
    for (const type of Object.keys(TILE_TAB)) expect(TILE_PREVIEW[type], type).toBeTruthy()
    expect(previewOf('some.new.tile')).toBe('list')
  })

  it('has a description for every tile of the catalog in en, de and it', async () => {
    const { TILE_TAB } = await import('@/lib/widgetGallery')
    const de = (await import('@/locales/de.json')).default as unknown as { dashboard: { gallery: { desc: Record<string, string> } } }
    const it = (await import('@/locales/it.json')).default as unknown as { dashboard: { gallery: { desc: Record<string, string> } } }
    for (const type of Object.keys(TILE_TAB)) {
      const key = type.replace(/\./g, '_')
      for (const d of [(en as never as typeof de).dashboard.gallery.desc, de.dashboard.gallery.desc, it.dashboard.gallery.desc]) {
        expect(d[key], type).toBeTruthy()
      }
    }
  })

  it('moves between the tabs with the arrow keys and keeps only the selected tab in the Tab order', async () => {
    const w = mountIt()
    expect(w.find('[data-test="gallery-tab-watch"]').attributes('tabindex')).toBe('0')
    expect(w.find('[data-test="gallery-tab-plan"]').attributes('tabindex')).toBe('-1')
    await w.find('[data-test="gallery-tab-watch"]').trigger('keydown', { key: 'ArrowRight' })
    expect(w.find('[data-test="gallery-tab-plan"]').attributes('aria-selected')).toBe('true')
    await w.find('[data-test="gallery-tab-plan"]').trigger('keydown', { key: 'Home' })
    expect(w.find('[data-test="gallery-tab-watch"]').attributes('aria-selected')).toBe('true')
    await w.find('[data-test="gallery-tab-watch"]').trigger('keydown', { key: 'ArrowLeft' })
    expect(w.find('[data-test="gallery-tab-own"]').attributes('aria-selected')).toBe('true')
  })
})
