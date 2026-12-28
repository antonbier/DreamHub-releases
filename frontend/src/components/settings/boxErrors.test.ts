import { describe, expect, it } from 'vitest'
import { ApiError } from '@/api/client'
import { boxErrorKey } from './boxErrors'

describe('boxErrorKey', () => {
  it('names a taken box name, not the generic "give it a name" line', () => {
    const err = new ApiError(400, 'validation_failed', 'invalid box', undefined, { name: { code: 'taken' } })
    expect(boxErrorKey(err)).toBe('boxes.error.nameTaken')
  })
  it('still asks for a name when it is missing', () => {
    const err = new ApiError(400, 'validation_failed', 'invalid box', undefined, { name: { code: 'required' } })
    expect(boxErrorKey(err)).toBe('boxes.error.name')
  })
})
