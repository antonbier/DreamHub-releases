import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { useNotificationsStore } from './notifications'
import type { Notification } from '@/api/types'

const calls: string[] = []
let serverFails = false

vi.mock('@/api/client', () => ({
  api: {
    notifications: {
      dismiss: async (id: number) => {
        calls.push(`dismiss ${id}`)
        if (serverFails) throw new Error('offline')
        return { id }
      },
      clear: async () => {
        calls.push('clear')
        if (serverFails) throw new Error('offline')
        return { unread: 0 }
      },
    },
  },
}))

const note = (id: number, read = false): Notification => ({ id, at: '2026-10-31T10:00:00Z', key: 'recording.started', params: {}, read })

describe('notifications store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    calls.length = 0
    serverFails = false
  })

  it('pushes one entry out and counts down only an unread one', async () => {
    const s = useNotificationsStore()
    s.items = [note(3), note(2, true), note(1)]
    s.unread = 2
    await s.dismiss(2)
    expect(s.items.map((n) => n.id)).toEqual([3, 1])
    expect(s.unread).toBe(2)
    await s.dismiss(3)
    expect(s.items.map((n) => n.id)).toEqual([1])
    expect(s.unread).toBe(1)
    expect(calls).toEqual(['dismiss 2', 'dismiss 3'])
  })

  it('clears the list and the count', async () => {
    const s = useNotificationsStore()
    s.items = [note(2), note(1)]
    s.unread = 2
    await s.clear()
    expect(s.items).toEqual([])
    expect(s.unread).toBe(0)
    expect(calls).toEqual(['clear'])
  })

  it('keeps the screen tidy when the box does not answer', async () => {
    serverFails = true
    const s = useNotificationsStore()
    s.items = [note(1)]
    s.unread = 1
    await s.dismiss(1)
    expect(s.items).toEqual([])
  })
})
