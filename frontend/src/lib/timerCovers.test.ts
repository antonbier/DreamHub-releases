import { describe, expect, it } from 'vitest'
import { timerCovers } from './timerCovers'
import type { Timer } from '@/api/types'

const t = (over: Partial<Timer>) => ({ serviceReference: 'A', begin: 1000, end: 5000, disabled: false, justPlay: false, ...over }) as Timer
const p = { serviceReference: 'A', start: 1300, duration: 3300 } // 1300–4600, inside 1000–5000

describe('timerCovers', () => {
  it('finds the timer whose margins surround the programme', () => {
    expect(timerCovers([t({})], p)).toBeTruthy()
  })
  it('allows a few minutes of slack for a hand-made timer', () => {
    expect(timerCovers([t({ begin: 1500, end: 4400 })], p)).toBeTruthy()
  })
  it('ignores another channel, a disabled timer, a zap timer and one that misses the programme', () => {
    expect(timerCovers([t({ serviceReference: 'B' })], p)).toBeUndefined()
    expect(timerCovers([t({ disabled: true })], p)).toBeUndefined()
    expect(timerCovers([t({ justPlay: true })], p)).toBeUndefined()
    expect(timerCovers([t({ begin: 9000, end: 12000 })], p)).toBeUndefined()
    expect(timerCovers([t({ begin: 2000, end: 3000 })], p)).toBeUndefined()
  })
})
