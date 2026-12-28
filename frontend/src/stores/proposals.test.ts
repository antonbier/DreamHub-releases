import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { api as apiMock } from '@/api/client'

let fail = false
let hold: Promise<unknown>[] = []
vi.mock('@/api/client', () => ({
  api: {
    proposals: {
      list: async () => {
        const held = hold.shift()
        if (held) return held
        if (fail) throw new Error('403')
        return { proposals: [{ id: 1 }, { id: 2 }] }
      },
    },
  },
}))
import { resetProposalReads, useProposalsStore } from './proposals'

describe('proposals store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    fail = false
    hold = []
    resetProposalReads()
  })
  it('counts the open proposals', async () => {
    const s = useProposalsStore()
    await s.refresh()
    expect(s.count).toBe(2)
  })
  it('shows no badge when the list is not available', async () => {
    const s = useProposalsStore()
    s.set(3)
    fail = true
    await s.refresh(true)
    expect(s.count).toBe(0)
  })

  // Report L04: the newest word wins, whichever answer arrives last.
  const answer = (n: number) => ({ proposals: Array.from({ length: n }, (_, i) => ({ id: i })) })
  function later<T>() {
    let resolve!: (v: T) => void
    let reject!: (e: unknown) => void
    const promise = new Promise<T>((res, rej) => ((resolve = res), (reject = rej)))
    return { promise, resolve, reject }
  }
  it('an older refresh cannot restore a count the inbox has cleared', async () => {
    const d = later<ReturnType<typeof answer>>()
    hold = [d.promise]
    const s = useProposalsStore()
    const pending = s.refresh()
    s.set(0)
    d.resolve(answer(2))
    await pending
    expect(s.count).toBe(0)
  })
  it('an older failure cannot wipe a count the inbox has set', async () => {
    const d = later<never>()
    hold = [d.promise]
    const s = useProposalsStore()
    const pending = s.refresh()
    s.set(3)
    d.reject(new Error('403'))
    await pending
    expect(s.count).toBe(3)
  })
  it('of two forced refreshes the later one wins, in either order', async () => {
    const first = later<ReturnType<typeof answer>>()
    const second = later<ReturnType<typeof answer>>()
    hold = [first.promise, second.promise]
    const s = useProposalsStore()
    const a = s.refresh(true)
    const b = s.refresh(true)
    second.resolve(answer(1))
    await b
    first.resolve(answer(2))
    await a
    expect(s.count).toBe(1)
  })

  // Report E06: moving between pages must not ask every time.
  it('callers during one read share it', async () => {
    const d = later<ReturnType<typeof answer>>()
    hold = [d.promise]
    const list = vi.spyOn(apiMock.proposals, 'list')
    const s = useProposalsStore()
    const a = s.refresh()
    const b = s.refresh()
    d.resolve(answer(2))
    await Promise.all([a, b])
    expect(list).toHaveBeenCalledTimes(1)
    expect(s.count).toBe(2)
    list.mockRestore()
  })

  it('a page change within a minute does not read again, later one does, and force always does', async () => {
    vi.useFakeTimers()
    try {
      const list = vi.spyOn(apiMock.proposals, 'list')
      const s = useProposalsStore()
      await s.refresh()
      await s.refresh()
      expect(list).toHaveBeenCalledTimes(1)
      vi.advanceTimersByTime(61_000)
      await s.refresh()
      expect(list).toHaveBeenCalledTimes(2)
      await s.refresh(true)
      expect(list).toHaveBeenCalledTimes(3)
      list.mockRestore()
    } finally {
      vi.useRealTimers()
    }
  })

  it('a count pushed by the inbox counts as fresh', async () => {
    const list = vi.spyOn(apiMock.proposals, 'list')
    const s = useProposalsStore()
    s.set(4)
    await s.refresh()
    expect(list).not.toHaveBeenCalled()
    expect(s.count).toBe(4)
    list.mockRestore()
  })
})
