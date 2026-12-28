import { describe, expect, it } from 'vitest'
import { bouquetNameClash, kindOf } from './iptvBouquet'

describe('bouquet names', () => {
  const have = [{ name: 'Kids (TV)' }, { name: 'News' }, { name: 'Musik (Radio)' }]
  it('clashes with the name as typed or with the ending the box adds, ignoring case', () => {
    expect(bouquetNameClash(have, 'kids', 'tv')).toBe(true)
    expect(bouquetNameClash(have, ' NEWS ', 'tv')).toBe(true)
    expect(bouquetNameClash(have, 'Musik', 'radio')).toBe(true)
    expect(bouquetNameClash(have, 'Musik', 'tv')).toBe(false) // the TV one would be "Musik (TV)"
    expect(bouquetNameClash(have, 'Sport', 'tv')).toBe(false)
    expect(bouquetNameClash(have, '  ', 'tv')).toBe(false)
  })

  it('calls a set of channels radio only when all are', () => {
    expect(kindOf([{ radio: true }, { radio: true }])).toBe('radio')
    expect(kindOf([{ radio: true }, {}])).toBe('tv')
    expect(kindOf([])).toBe('tv')
  })
})
