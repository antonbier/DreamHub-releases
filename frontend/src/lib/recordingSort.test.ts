import { afterEach, describe, expect, it, vi } from 'vitest'
import { loadRecordingSort, saveRecordingSort, sortRecordings } from './recordingSort'
import type { Movie } from '@/api/types'

const m = (title: string, time: number, filename = `/media/hdd/movie/${title}.ts`): Movie => ({
  serviceReference: '', title, description: '', descriptionExtended: '', serviceName: '', time, length: '', filename, fileSize: 0, isRecording: true,
})

describe('sortRecordings', () => {
  const list = [m('Zorro', 100), m('ärger', 300), m('Folge 10', 200), m('Folge 2', 50)]
  const titles = (by: Parameters<typeof sortRecordings>[1]) => sortRecordings(list, by, 'de').map((x) => x.title)

  it('newest first, oldest first', () => {
    expect(titles('newest')).toEqual(['ärger', 'Folge 10', 'Zorro', 'Folge 2'])
    expect(titles('oldest')).toEqual(['Folge 2', 'Zorro', 'Folge 10', 'ärger'])
  })

  it('by title as the language sorts, numbers as numbers, both ways', () => {
    expect(titles('title')).toEqual(['ärger', 'Folge 2', 'Folge 10', 'Zorro'])
    expect(titles('titleDesc')).toEqual(['Zorro', 'Folge 10', 'Folge 2', 'ärger'])
  })

  it('a missing title sorts by its file name; equal titles newest first; equal times keep their order', () => {
    const l = [m('', 1, '/m/b.ts'), m('A', 1, '/m/a1.ts'), m('A', 5, '/m/a2.ts'), m('C', 7, '/m/c1.ts'), m('C', 7, '/m/c2.ts')]
    expect(sortRecordings(l, 'title', 'de').map((x) => x.filename)).toEqual(['/m/a2.ts', '/m/a1.ts', '/m/b.ts', '/m/c1.ts', '/m/c2.ts'])
    expect(sortRecordings(l, 'newest', 'de').map((x) => x.filename).slice(0, 2)).toEqual(['/m/c1.ts', '/m/c2.ts'])
  })

  it('sorts by the title the row shows when the box reports a file name as the title', () => {
    const l = [m('20260101 1200 - ARD - Zebra', 1), m('20260102 1200 - ARD - Alpha', 2)]
    expect(sortRecordings(l, 'title', 'de').map((x) => x.title)).toEqual(['20260102 1200 - ARD - Alpha', '20260101 1200 - ARD - Zebra'])
  })

  it('leaves the given list as it was', () => {
    sortRecordings(list, 'title', 'de')
    expect(list[0].title).toBe('Zorro')
  })
})

describe('the kept order', () => {
  afterEach(() => {
    vi.restoreAllMocks()
    localStorage.clear()
  })

  it('is newest first until another is chosen', () => {
    expect(loadRecordingSort()).toBe('newest')
    saveRecordingSort('titleDesc')
    expect(loadRecordingSort()).toBe('titleDesc')
  })

  it("maps the first build's values: box and date to newest, title stays", () => {
    localStorage.setItem('dreamhub.media.sort', 'box')
    expect(loadRecordingSort()).toBe('newest')
    localStorage.setItem('dreamhub.media.sort', 'date')
    expect(loadRecordingSort()).toBe('newest')
    localStorage.setItem('dreamhub.media.sort', 'title')
    expect(loadRecordingSort()).toBe('title')
  })

  it('falls back to newest when the storage throws', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('blocked')
    })
    expect(loadRecordingSort()).toBe('newest')
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('blocked')
    })
    expect(() => saveRecordingSort('title')).not.toThrow()
  })
})
