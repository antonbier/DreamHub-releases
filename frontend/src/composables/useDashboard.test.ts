import { beforeEach, describe, expect, it, vi } from 'vitest'
import { tileKey, useDashboard } from './useDashboard'
import type { DashboardLayout } from '@/api/types'

const tile = (type: string, hidden = true) => ({ type, label: type, width: 2, hidden })
let stored: DashboardLayout
const saves: DashboardLayout[] = []
const release: Array<() => void> = []

vi.mock('@/api/client', () => ({
  api: {
    dashboard: {
      get: async () => JSON.parse(JSON.stringify(stored)),
      // A slow box: each answer comes when the test lets it.
      save: (l: DashboardLayout) =>
        new Promise<DashboardLayout>((resolve) => {
          const sent = JSON.parse(JSON.stringify(l)) // what the request carried
          saves.push(sent)
          release.push(() => {
            stored = sent
            resolve(JSON.parse(JSON.stringify(sent)))
          })
        }),
    },
  },
}))

beforeEach(() => {
  stored = { tiles: [tile('a'), tile('b'), tile('c')] }
  saves.length = 0
  release.length = 0
})

describe('useDashboard', () => {
  it('keeps every quick change when the box answers slowly (adding several widgets in a row)', async () => {
    const d = useDashboard()
    await d.load()
    const tick = () => new Promise((r) => setTimeout(r, 0))
    d.toggleHidden('a')
    d.toggleHidden('b')
    await tick()
    release.shift()!() // the first answer arrives after the second click
    await tick()
    d.toggleHidden('c') // a third click while the second save is on its way
    release.shift()!()
    await tick()
    release.shift()!()
    await tick()
    expect(saves.at(-1)!.tiles.map((t) => t.hidden)).toEqual([false, false, false])
    expect(d.layout.value.tiles.map((t) => tileKey(t) + ':' + t.hidden)).toEqual(['a:false', 'b:false', 'c:false'])
  })
})
