import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import { fromJellyfin, type LibraryItem } from '@/lib/library'
import type { JellyfinItem } from '@/api/types'
import LibraryItemCard from './LibraryItemCard.vue'
import LibraryItemDialog from './LibraryItemDialog.vue'

const plexImage = vi.fn(async () => new Blob())
const jellyfinImage = vi.fn(async () => new Blob())
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: { plex: { image: (...a: unknown[]) => plexImage(...(a as [])) }, jellyfin: { image: (...a: unknown[]) => jellyfinImage(...(a as [])) } },
}))
URL.createObjectURL = () => 'blob:x'
// Posters load lazily, once they scroll into view; without an observer they load at once.
vi.stubGlobal('IntersectionObserver', undefined)

function i18n(locale = 'en') {
  return createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
}
const global = (locale = 'en') => ({ plugins: [i18n(locale)], stubs: { Icon: true } })

const plexFilm: LibraryItem = {
  ratingKey: '42',
  type: 'movie',
  title: 'Metropolis',
  year: 1927,
  duration: 9000000,
  viewOffset: 4500000,
  thumb: '/library/metadata/42/thumb/1',
  art: '/library/metadata/42/art/1',
  watched: false,
  media: [{ container: 'mkv', videoCodec: 'h264', videoResolution: '1080', audioCodec: 'ac3', audioChannels: 6 }],
}
const jfSeries: JellyfinItem = {
  id: 'a'.repeat(32),
  type: 'series',
  title: 'Dark',
  year: 2017,
  thumbId: 'a'.repeat(32),
  leafCount: 6,
  viewedLeafCount: 2,
  childCount: 2,
  watched: false,
}

describe('fromJellyfin', () => {
  it('gives a Jellyfin series the shape of a Plex show', () => {
    const it = fromJellyfin({ ...jfSeries, seasonId: 's1', seriesId: 'x', seriesTitle: 'Dark', media: [{ id: 'm', container: 'mkv', videoCodec: 'h264' }] })
    expect(it).toMatchObject({ ratingKey: jfSeries.id, type: 'show', thumb: jfSeries.thumbId, showKey: 'x', seasonKey: 's1', leafCount: 6 })
    expect(it.media?.[0]).toMatchObject({ container: 'mkv', videoCodec: 'h264' })
  })
})

describe('the shared library components', () => {
  it('a Plex card asks Plex for its poster and words itself in the Plex namespace', async () => {
    plexImage.mockClear()
    jellyfinImage.mockClear()
    const w = mount(LibraryItemCard, { props: { item: plexFilm, source: 'plex' }, global: global() })
    await flushPromises()
    await w.vm.$nextTick()
    await flushPromises()
    expect(w.attributes('aria-label')).toBe('Open Metropolis')
    expect(w.text()).toContain('1927 · 150 min')
    expect(plexImage).toHaveBeenCalledWith('/library/metadata/42/thumb/1', 240)
    expect(jellyfinImage).not.toHaveBeenCalled()
  })

  it('a Jellyfin card asks the Jellyfin picture call and counts the episodes', async () => {
    plexImage.mockClear()
    jellyfinImage.mockClear()
    const w = mount(LibraryItemCard, { props: { item: fromJellyfin(jfSeries), source: 'jellyfin' }, global: global() })
    await flushPromises()
    expect(jellyfinImage).toHaveBeenCalledWith(jfSeries.id, 240, 'primary')
    expect(plexImage).not.toHaveBeenCalled()
    expect(w.text()).toContain('2 of 6 episodes watched')
  })

  it('the dialog shows Plex’s link only for Plex, and the versions of a Jellyfin film', async () => {
    const server = { url: 'http://plex:32400', machineId: 'm1' }
    let w = mount(LibraryItemDialog, { props: { item: plexFilm, source: 'plex', online: true, canPlay: true, server }, global: global() })
    expect(w.text()).toContain('Open in Plex')
    w.unmount()
    const film = fromJellyfin({ id: 'b'.repeat(32), type: 'movie', title: 'M', watched: false, media: [{ id: 'v1', container: 'mkv', videoResolution: '1080p' }, { id: 'v2', container: 'mp4', videoResolution: '720p' }] })
    w = mount(LibraryItemDialog, { props: { item: film, source: 'jellyfin', online: true, canPlay: true, server }, global: global() })
    expect(w.text()).not.toContain('Open in Plex')
    expect(w.findAll('option')).toHaveLength(2)
    await w.find('select').setValue(w.findAll('option')[1].element.value)
    await w.find('button.btn-primary').trigger('click')
    expect(w.emitted('play')?.[0]).toEqual([{ media: 1, part: 0 }])
    w.unmount()
  })

  it.each(['en', 'de', 'it'])('the Jellyfin wording exists in %s', (locale) => {
    const w = mount(LibraryItemCard, { props: { item: fromJellyfin(jfSeries), source: 'jellyfin' }, global: global(locale) })
    expect(w.text()).not.toMatch(/jellyfin\./)
  })
})
