import { describe, expect, it } from 'vitest'
import { adsBatchText } from './adsBatchText'

const t = (key: string, named?: Record<string, unknown>) => `${key}:${JSON.stringify(named ?? {})}`

describe('adsBatchText', () => {
  it('says nothing about checked recordings when none finished', () => {
    const text = adsBatchText(t, { done: 0, active: 0, failed: 1, total: 1, skipped: 2 })
    expect(text).not.toContain('batchDone')
    expect(text).toContain('batchFailed')
    expect(text).toContain('batchSkipped')
  })

  it('says the checked count when some finished', () => {
    expect(adsBatchText(t, { done: 2, active: 0, failed: 0, total: 2, skipped: 0 })).toContain('batchDone:{"count":2}')
  })

  it('shows progress and why it waits while running', () => {
    const text = adsBatchText(t, { done: 1, active: 1, failed: 0, total: 2, skipped: 0 }, 'waiting')
    expect(text).toContain('batchRunning')
    expect(text).toContain('waiting')
  })
})
