import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import RecordingRow from './RecordingRow.vue'
import type { Movie } from '@/api/types'

const info = vi.fn()
vi.mock('@/api/client', () => ({
  api: { media: { info: (...a: unknown[]) => info(...a) } },
  ApiError: class extends Error {
    code = ''
  },
}))

const movie = { serviceReference: '1:0:', title: 'Tatort', description: '', descriptionExtended: '', serviceName: 'ARD', time: 1780000000, length: '90:00', filename: '/media/hdd/movie/20260608 - ARD - Tatort.ts', fileSize: 1000, isRecording: true } as Movie

describe('RecordingRow', () => {
  it('closes the rename field with Escape', async () => {
    const w = mount(RecordingRow, {
      props: { movie, timeZone: undefined, actions: true, selectable: true, selected: false, state: { kind: 'rename', busy: false }, sources: { tmdb: false, ai: false } },
      global: { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en } }), createPinia()], stubs: { PosterImage: true, RatingBadge: true, Icon: true } },
    })
    await w.find('input[type=text]').trigger('keydown', { key: 'Escape' })
    expect(w.emitted('cancel')).toHaveLength(1)
  })

  it('an ordinary video file says what it is and offers Info, Rename, Move and the trash', async () => {
    const video = { ...movie, title: 'Urlaub.mp4', filename: '/media/hdd/movie/Urlaub.mp4', isRecording: false, kind: 'video', format: 'MP4' } as Movie
    const w = mount(RecordingRow, {
      props: { movie: video, timeZone: undefined, actions: true, selectable: false, selected: false, state: null, sources: { tmdb: false, ai: false } },
      global: { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en } }), createPinia()], stubs: { PosterImage: true, RatingBadge: true, Icon: true } },
    })
    expect(w.text()).toContain('Video file · MP4')
    expect(w.text()).not.toContain('Not a Dreambox recording')
    expect(w.find('[data-testid="row-move"]').exists()).toBe(true)
    const buttons = w.findAll('button').map((b) => b.text())
    expect(buttons).toEqual(['File info', 'Rename', 'Move', 'Move to trash'])
    expect(w.find('input[type=checkbox]').exists()).toBe(false)
  })

  it('any other file keeps the old note and no actions', async () => {
    const other = { ...movie, title: 'x.avi', filename: '/media/hdd/movie/x.avi', isRecording: false, kind: 'other' } as Movie
    const w = mount(RecordingRow, {
      props: { movie: other, timeZone: undefined, actions: false, selectable: false, selected: false, state: null, sources: { tmdb: false, ai: false } },
      global: { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en } }), createPinia()], stubs: { PosterImage: true, RatingBadge: true, Icon: true } },
    })
    expect(w.text()).toContain('Not a Dreambox recording')
    expect(w.findAll('button')).toHaveLength(0)
  })

  const video = { ...movie, title: 'Urlaub.mp4', filename: '/media/hdd/movie/Urlaub.mp4', isRecording: false, kind: 'video', format: 'MP4' } as Movie
  const mountVideo = (state: unknown = null) =>
    mount(RecordingRow, {
      props: { movie: video, timeZone: undefined, actions: true, selectable: false, selected: false, state: state as never, sources: { tmdb: true, ai: true } },
      global: { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en } }), createPinia()], stubs: { PosterImage: true, RatingBadge: true, Icon: true } },
    })

  it('renaming a video file keeps its ending, has no title field and no name suggestions', async () => {
    const w = mountVideo({ kind: 'rename', busy: false })
    const input = w.find('input[type=text]')
    expect((input.element as HTMLInputElement).value).toBe('Urlaub')
    expect(w.text()).toContain('.mp4')
    expect(w.findAll('input[type=text]')).toHaveLength(1)
    expect(w.findAll('button').map((b) => b.text())).toContain('From the file name')
    expect(w.text()).not.toContain('TMDB')
    expect(w.text()).not.toContain('AI')
    await input.setValue('Sommer 2026')
    await w.find('form').trigger('submit')
    expect(w.emitted('previewRename')).toEqual([['Sommer 2026', undefined]])
  })

  it('File info reads the file on request, and again when it is opened again', async () => {
    info.mockResolvedValue({ path: video.filename, size: 1, info: { container: 'matroska,webm', duration: 5421, bitRate: 3_900_000, streams: [
      { kind: 'video', codec: 'h264', width: 1280, height: 720 },
      { kind: 'audio', codec: 'ac3', language: 'ger', channels: 6 },
      { kind: 'subtitle', codec: 'subrip', language: 'eng' },
    ] } })
    const w = mountVideo()
    expect(info).not.toHaveBeenCalled()
    await w.find('[data-testid="row-info"]').trigger('click')
    await flushPromises()
    expect(info).toHaveBeenCalledTimes(1)
    const text = w.find('[data-testid="file-info"]').text()
    expect(text).toContain('1:30:21 · Matroska')
    expect(text).toContain('1280×720 h264')
    expect(text).toContain('ger ac3 5.1')
    expect(text).toContain('Subtitles: eng')
    await w.find('[data-testid="row-info"]').trigger('click') // hide
    await w.find('[data-testid="row-info"]').trigger('click') // show again: read again, the file may have changed
    await flushPromises()
    expect(info).toHaveBeenCalledTimes(2)
  })

  it('File info says so when the box cannot read files', async () => {
    const { ApiError } = await import('@/api/client')
    const err = new (ApiError as unknown as new () => Error & { code: string })()
    err.code = 'media_info_unavailable'
    info.mockRejectedValue(err)
    const w = mountVideo()
    await w.find('[data-testid="row-info"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="file-info"]').text()).toContain('ffprobe or ffmpeg')
  })

  it('a slow answer of a closed panel does not overwrite the newer one, and a changed file starts over', async () => {
    let slow!: (v: unknown) => void
    info.mockReset()
    info.mockImplementationOnce(() => new Promise((res) => (slow = res)))
    info.mockResolvedValueOnce({ path: video.filename, size: 1, info: { duration: 60, streams: [] } })
    const w = mountVideo()
    const btn = () => w.find('[data-testid="row-info"]')
    await btn().trigger('click') // asks, slowly
    await btn().trigger('click') // closes
    await btn().trigger('click') // opens again: asks again, answered at once
    await flushPromises()
    expect(info).toHaveBeenCalledTimes(2)
    expect(w.find('[data-testid="file-info"]').text()).toContain('1:00')
    slow({ path: video.filename, size: 1, info: { duration: 5400, streams: [] } }) // the old answer comes late
    await flushPromises()
    expect(w.find('[data-testid="file-info"]').text()).toContain('1:00')
    expect(w.find('[data-testid="file-info"]').text()).not.toContain('1:30:00')
    await w.setProps({ movie: { ...video, filename: '/media/hdd/movie/Neu.mp4' } })
    expect(w.find('[data-testid="file-info"]').exists()).toBe(false)
  })

  it('the info button names its row for a screen reader', () => {
    const w = mountVideo()
    expect(w.find('[data-testid="row-info"]').attributes('aria-label')).toBe('File info: Urlaub.mp4')
  })

  it('says when the recording is far shorter than announced, and only then', async () => {
    info.mockReset()
    info.mockResolvedValueOnce({ path: video.filename, size: 1, scheduled: 10800, short: true, info: { duration: 5400, streams: [] } })
    const w = mountVideo()
    await w.find('[data-testid="row-info"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="file-short"]').text()).toBe('Shorter than scheduled: 1:30:00 of 3:00:00')
    info.mockReset()
    info.mockResolvedValueOnce({ path: video.filename, size: 1, scheduled: 10800, short: false, info: { duration: 10700, streams: [] } })
    const w2 = mountVideo()
    await w2.find('[data-testid="row-info"]').trigger('click')
    await flushPromises()
    expect(w2.find('[data-testid="file-short"]').exists()).toBe(false)
  })
})
