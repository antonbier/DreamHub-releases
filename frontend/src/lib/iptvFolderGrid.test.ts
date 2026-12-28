import { describe, expect, it } from 'vitest'
import { hourMarks, inBatches, nowPlace, placeInWindow } from './iptvFolderGrid'

describe('folder grid', () => {
  const from = 3600 * 10
  const to = from + 4 * 3600
  it('places a programme and clips it to the window', () => {
    expect(placeInWindow({ title: 'a', start: from + 3600, end: from + 7200 }, from, to)).toEqual({ start: 25, width: 25 })
    expect(placeInWindow({ title: 'b', start: from - 3600, end: from + 3600 }, from, to)).toEqual({ start: 0, width: 25 })
    expect(placeInWindow({ title: 'c', start: to - 3600, end: to + 7200 }, from, to)).toEqual({ start: 75, width: 25 })
  })
  it('leaves out what is outside, and gives a sliver a width', () => {
    expect(placeInWindow({ title: 'x', start: to, end: to + 60 }, from, to)).toBeNull()
    expect(placeInWindow({ title: 'x', start: from - 60, end: from }, from, to)).toBeNull()
    expect(placeInWindow({ title: 's', start: from + 10, end: from + 20 }, from, to)?.width).toBe(1)
  })
  it('marks the hours and now', () => {
    expect(hourMarks(from, to).map((m) => m.percent)).toEqual([0, 25, 50, 75])
    expect(nowPlace(from + 7200, from, to)).toBe(50)
    expect(nowPlace(to + 1, from, to)).toBeNull()
  })
  it('runs in batches and survives a failure', async () => {
    const done: number[] = []
    let live = 0
    let peak = 0
    await inBatches([1, 2, 3, 4, 5, 6], 2, async (x) => {
      live++
      peak = Math.max(peak, live)
      await Promise.resolve()
      live--
      if (x === 3) throw new Error('no')
      done.push(x)
    })
    expect(done.sort()).toEqual([1, 2, 4, 5, 6])
    expect(peak).toBeLessThanOrEqual(2)
  })
})
