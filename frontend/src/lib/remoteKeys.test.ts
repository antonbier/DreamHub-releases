import { describe, expect, it } from 'vitest'
import { KEY, keyForKeyboardEvent } from './remoteKeys'

const ev = (key: string, mods: Partial<KeyboardEvent> = {}) => ({ key, ...mods }) as KeyboardEvent

describe('keyForKeyboardEvent', () => {
  it('maps the video and mark shortcuts', () => {
    expect(keyForKeyboardEvent(ev('v'))).toBe(KEY.VIDEO)
    expect(keyForKeyboardEvent(ev(','))).toBe(KEY.PREVIOUS_MARK)
    expect(keyForKeyboardEvent(ev('.'))).toBe(KEY.NEXT_MARK)
  })
  it('ignores keys with a modifier', () => {
    expect(keyForKeyboardEvent(ev('v', { ctrlKey: true }))).toBeUndefined()
  })
  it('uses the kernel codes the box knows', () => {
    expect([KEY.VIDEO, KEY.NEXT_MARK, KEY.PREVIOUS_MARK]).toEqual([393, 407, 412])
  })
})
