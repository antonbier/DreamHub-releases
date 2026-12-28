import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { useNotificationsStore } from './notifications'
import type { Notification } from '@/api/types'

// W49: the shell and the bell both read the inbox on the first page; answers
// come in any order, and the stream may push while a read is outstanding.
type Answer = { notifications: Notification[]; unread: number }
let asked: Array<{ resolve: (a: Answer) => void; reject: (e: Error) => void }> = []
let push: (e: { event: string; data: string }) => void = () => {}

vi.mock('@/api/client', () => ({
  api: { notifications: { list: () => new Promise((resolve, reject) => asked.push({ resolve, reject })) } },
}))
vi.mock('@/composables/useEventStream', () => ({
  openEventStream: (_url: string, on: typeof push) => ((push = on), () => {}),
}))

const note = (id: number, read = false): Notification => ({ id, at: '2026-12-12T10:00:00Z', key: 'recording.started', params: {}, read })
const event = (n: Notification) => push({ event: 'notification', data: JSON.stringify(n) })

beforeEach(() => {
  setActivePinia(createPinia())
  asked = []
})

describe('notifications store: loading', () => {
  it('shares the read under way, so a slow empty answer cannot wipe out a newer one', async () => {
    const s = useNotificationsStore()
    const a = s.load() // App.vue
    const b = s.load() // the bell, on the first page
    expect(asked).toHaveLength(1)
    asked[0].resolve({ notifications: [note(5)], unread: 1 })
    await Promise.all([a, b])
    expect(s.items.map((n) => n.id)).toEqual([5])
    expect(s.unread).toBe(1)
    expect(s.loaded).toBe(true)
  })

  it('a late empty answer arriving after the list was loaded again does not clear it', async () => {
    const s = useNotificationsStore()
    const first = s.load()
    asked[0].resolve({ notifications: [], unread: 0 })
    await first
    const second = s.load() // opened again later
    asked[1].resolve({ notifications: [note(7)], unread: 1 })
    await second
    expect(s.items.map((n) => n.id)).toEqual([7])
  })

  it('keeps an event the stream pushed before the initial list came back', async () => {
    const s = useNotificationsStore()
    s.connect()
    const p = s.load()
    event(note(9))
    expect(s.items.map((n) => n.id)).toEqual([9])
    asked[0].resolve({ notifications: [note(4, true)], unread: 0 }) // answered before the event was stored
    await p
    expect(s.items.map((n) => n.id)).toEqual([9, 4])
    expect(s.unread).toBe(1)
    s.disconnect()
  })

  it('does not count an event twice when the answer already holds it', async () => {
    const s = useNotificationsStore()
    s.connect()
    const p = s.load()
    event(note(9))
    asked[0].resolve({ notifications: [note(9), note(4, true)], unread: 1 })
    await p
    expect(s.items.map((n) => n.id)).toEqual([9, 4])
    expect(s.unread).toBe(1)
    s.disconnect()
  })

  it('a failed read leaves what the bell had and a later read works again', async () => {
    const s = useNotificationsStore()
    s.items = [note(1)]
    const p = s.load()
    asked[0].reject(new Error('503'))
    await p
    expect(s.items.map((n) => n.id)).toEqual([1])
    const q = s.load()
    expect(asked).toHaveLength(2)
    asked[1].resolve({ notifications: [note(2)], unread: 1 })
    await q
    expect(s.items.map((n) => n.id)).toEqual([2])
  })
})
