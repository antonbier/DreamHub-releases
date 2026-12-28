import { afterEach, describe, expect, it, vi } from 'vitest'
import { scrollBehavior } from './motion'

function prefer(reduce: boolean) {
  vi.stubGlobal('matchMedia', (q: string) => ({ matches: reduce && q.includes('reduce'), media: q }))
}

describe('scrollBehavior (R2-9-04)', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('glides by default and jumps when the system asks for less motion', () => {
    prefer(false)
    expect(scrollBehavior()).toBe('smooth')
    prefer(true)
    expect(scrollBehavior()).toBe('auto')
  })
})
