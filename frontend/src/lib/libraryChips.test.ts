import { beforeEach, describe, expect, it } from 'vitest'
import { loadChip, saveChip } from './libraryChips'

beforeEach(() => localStorage.clear())

describe('libraryChips', () => {
  it('remembers the chip per profile', () => {
    expect(loadChip('anna')).toBeNull()
    saveChip('anna', 'box-attic')
    saveChip('ben', '')
    expect(loadChip('anna')).toBe('box-attic')
    expect(loadChip('ben')).toBe('')
    expect(loadChip('cleo')).toBeNull()
  })
  it('ignores what it cannot read', () => {
    localStorage.setItem('dreamhub.libraryChips.anna', '{nope')
    expect(loadChip('anna')).toBeNull()
  })
})
