import { describe, expect, it, vi } from 'vitest'

describe('withBox', () => {
  it('keeps a box a call names itself', async () => {
    window.history.replaceState({}, '', '/b/main/library')
    vi.resetModules()
    const { withBox } = await import('./box')
    expect(withBox('/api/v1/library/items')).toBe('/api/v1/library/items?box=main')
    expect(withBox('/api/v1/library/box/items/x?box=attic')).toBe('/api/v1/library/box/items/x?box=attic')
    window.history.replaceState({}, '', '/')
  })
})
