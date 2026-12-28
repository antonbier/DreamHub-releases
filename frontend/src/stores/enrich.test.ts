import { describe, it, expect, vi, beforeEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'

const lookup = vi.fn()
vi.mock('@/api/client', () => ({ api: { enrich: { lookup: (...a: unknown[]) => lookup(...a) } } }))

import { useEnrichStore } from './enrich'

describe('enrich store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    lookup.mockReset()
    vi.useFakeTimers()
  })

  it('asks once per title and asks again after a reset (a key or switch changed)', async () => {
    lookup.mockResolvedValue({ enabled: true, results: [{ id: 1, title: 'Tatort' }] })
    const s = useEnrichStore()
    expect(s.info('Tatort', 'tv')).toBeUndefined()
    s.info('Tatort', 'tv')
    await vi.advanceTimersByTimeAsync(50)
    expect(lookup).toHaveBeenCalledTimes(1)
    expect(s.info('Tatort', 'tv')?.id).toBe(1)

    lookup.mockResolvedValue({ enabled: false, results: [null] })
    s.reset()
    expect(s.info('Tatort', 'tv')).toBeUndefined() // forgotten, asked again
    await vi.advanceTimersByTimeAsync(50)
    expect(lookup).toHaveBeenCalledTimes(2)
    expect(s.info('Tatort', 'tv')).toBeNull()
    expect(s.enabled).toBe(false)
  })

  it('drops an answer that was asked for before a reset', async () => {
    let release: (v: unknown) => void = () => {}
    lookup.mockImplementationOnce(() => new Promise((r) => (release = r)))
    const s = useEnrichStore()
    s.info('Tatort', 'tv')
    await vi.advanceTimersByTimeAsync(50) // the request is on its way
    s.reset() // the key changed
    release({ enabled: true, results: [{ id: 1, title: 'Tatort' }] })
    await vi.advanceTimersByTimeAsync(10)
    lookup.mockResolvedValue({ enabled: true, results: [{ id: 2, title: 'Tatort' }] })
    expect(s.info('Tatort', 'tv')).toBeUndefined() // the old answer was not kept
    await vi.advanceTimersByTimeAsync(50)
    expect(s.info('Tatort', 'tv')?.id).toBe(2)
  })
})
