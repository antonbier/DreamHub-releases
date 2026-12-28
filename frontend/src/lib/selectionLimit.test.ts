import { describe, expect, it } from 'vitest'
import { MAX_SELECTION, pickForSelectAll } from './selectionLimit'

const names = (n: number) => Array.from({ length: n }, (_, i) => `r${i}.ts`)

describe('pickForSelectAll', () => {
  it('takes everything while it fits', () => {
    expect(pickForSelectAll(names(5), new Set())).toEqual({ add: names(5), capped: false })
  })

  it('stops at the limit of one bulk request and says so', () => {
    const r = pickForSelectAll(names(350), new Set())
    expect(r.add).toHaveLength(MAX_SELECTION)
    expect(r.capped).toBe(true)
  })

  it('counts what is selected already', () => {
    const r = pickForSelectAll(names(10), new Set(['r0.ts', 'x.ts']), 5)
    expect(r.add).toEqual(['r1.ts', 'r2.ts', 'r3.ts'])
    expect(r.capped).toBe(true)
  })

  it('is not capped when the rest was selected already', () => {
    expect(pickForSelectAll(names(3), new Set(names(3)), 3)).toEqual({ add: [], capped: false })
  })
})
