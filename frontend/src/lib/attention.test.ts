import { describe, expect, it } from 'vitest'
import { needsAttention, raisesAlarm, realProblems } from './attention'
import type { Problem } from '@/api/types'

const p = (code: string) => ({ code }) as Problem

describe('needsAttention', () => {
  it('is quiet for an available hub', () => {
    expect(needsAttention('available', [])).toBe(false)
    expect(needsAttention(undefined, undefined)).toBe(false)
  })

  it('does not count an optional integration that was never set up', () => {
    expect(needsAttention('degraded', [p('connector.notConfigured')])).toBe(false)
    expect(needsAttention('unavailable', [p('box.notFull')])).toBe(false)
  })

  it('counts real trouble, also next to a not-set-up reason', () => {
    expect(needsAttention('degraded', [p('connector.notConfigured'), p('box.unreachable')])).toBe(true)
    expect(realProblems([p('connector.notConfigured'), p('box.unreachable')])).toHaveLength(1)
  })

  it('counts a bad status with no reason given', () => {
    expect(needsAttention('degraded', [])).toBe(true)
  })
})

describe('raisesAlarm', () => {
  const plexOff = { code: 'connector.unreachable', params: { connector: 'Plex' } } as Problem
  it('stays quiet while a server that is not always on (Plex) sleeps', () => {
    expect(needsAttention('degraded', [plexOff])).toBe(true) // its own page still says so
    expect(raisesAlarm('degraded', [plexOff])).toBe(false)
  })
  it('treats a sleeping Jellyfin / Emby server the same', () => {
    expect(raisesAlarm('degraded', [{ code: 'connector.unreachable', params: { connector: 'Jellyfin / Emby' } } as Problem])).toBe(false)
  })
  it('raises it for the box or anything else that does not answer', () => {
    expect(raisesAlarm('degraded', [{ code: 'connector.unreachable', params: { connector: 'WebControl' } } as Problem])).toBe(true)
    expect(raisesAlarm('degraded', [plexOff, p('box.unreachable')])).toBe(true)
    expect(raisesAlarm('degraded', [])).toBe(true)
  })
})
