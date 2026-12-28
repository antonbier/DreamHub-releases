import { describe, expect, it } from 'vitest'
import { eventFromQuery } from './guideLink'

describe('eventFromQuery', () => {
  it('reads the programme a search result names', () => {
    expect(eventFromQuery({ at: '1793733300', ref: '1:0:19:2B66:3F3:1:C00000:0:0:0:', ch: 'ZDF HD', title: 'Tatort', dur: '5400', id: '42', desc: 'Krimi' })).toEqual({
      id: 42, start: 1793733300, duration: 5400, title: 'Tatort', description: 'Krimi', serviceReference: '1:0:19:2B66:3F3:1:C00000:0:0:0:', serviceName: 'ZDF HD',
    })
  })
  it('is nothing for a plain time link or nonsense', () => {
    expect(eventFromQuery({ at: '1793733300' })).toBeNull()
    expect(eventFromQuery({ at: 'x', ref: 'r', title: 't' })).toBeNull()
  })
})
