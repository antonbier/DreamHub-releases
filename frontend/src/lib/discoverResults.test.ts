import { describe, expect, it, vi } from 'vitest'
import { discoverResults, ownedTitles } from './discoverResults'

const discover = vi.fn()
vi.mock('@/api/client', () => ({ api: { library: { discover: (...a: unknown[]) => discover(...a) } } }))
const t = (k: string) => k

describe('discoverResults', () => {
  it('turns titles into one search group that opens the library search', async () => {
    discover.mockResolvedValue({ configured: true, available: true, stale: false, page: 1, totalPages: 1, items: [{ kind: 'film', tmdb: 1, title: 'A & B', year: 2001, state: 'none', key: 'k', ids: [] }] })
    const r = await discoverResults('a b', t)
    expect(r).toHaveLength(1)
    expect(r[0]).toMatchObject({ hubLabel: 'library.discover.title', title: 'A & B', path: '/library?q=A%20%26%20B' })
    expect(r[0].subtitle).toBe('library.kind.film · 2001 · library.discover.notRequested')
  })
  it('is empty when not set up, down, too short, or failing', async () => {
    discover.mockResolvedValue({ configured: false, available: false, stale: false, items: [] })
    expect(await discoverResults('matrix', t)).toEqual([])
    discover.mockResolvedValue({ configured: true, available: false, stale: false, items: [{}] })
    expect(await discoverResults('matrix', t)).toEqual([])
    discover.mockClear()
    expect(await discoverResults('m', t)).toEqual([])
    expect(discover).not.toHaveBeenCalled()
    discover.mockRejectedValue(new Error('x'))
    expect(await discoverResults('matrix', t)).toEqual([])
  })
  // F-068: a title the household already has is not offered as a catalogue hit.
  it('leaves out titles a recording or library row already has', async () => {
    discover.mockResolvedValue({ configured: true, available: true, stale: false, items: [
      { kind: 'film', tmdb: 1, title: 'Mias Mantel', year: 2022, state: 'none', key: 'a', ids: [] },
      { kind: 'film', tmdb: 2, title: 'Other', year: 2020, state: 'none', key: 'b', ids: [] },
    ] })
    const owned = ownedTitles([{ hubId: 'recordings', kind: 'recording', title: 'Mias Mantel (2022)' }, { hubId: 'guide', title: 'Other' }])
    const r = await discoverResults('mias', t, 6, () => owned)
    expect(r.map((x) => x.title)).toEqual(['Other'])
  })
})
