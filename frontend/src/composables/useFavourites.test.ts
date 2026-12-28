import { describe, expect, it } from 'vitest'
import { seriesKey } from './useFavourites'

describe('seriesKey', () => {
  it('takes the series of an episode file name, colons and all', () => {
    expect(seriesKey('Hafenallee - S00E8635 - Auf Echo')).toBe('Hafenallee')
    expect(seriesKey('FBI: Special Crime Unit - S01E08 - Der Schüler')).toBe('FBI: Special Crime Unit')
    expect(seriesKey('FBI: Most Wanted - S05E01 - Anfang')).toBe('FBI: Most Wanted')
    expect(seriesKey('Law & Order: Special Victims Unit - S24E01 - Neu')).toBe('Law & Order: Special Victims Unit')
  })

  it('takes a short head before a colon', () => {
    expect(seriesKey('Tatort: Borowski und das Haus am Meer')).toBe('Tatort')
    expect(seriesKey('Polizeiruf 110: Der Tote im Wald')).toBe('Polizeiruf 110')
  })

  it('leaves a film its whole title', () => {
    expect(seriesKey('Holly Kisses - Der Winter wird bunt')).toBe('Holly Kisses - Der Winter wird bunt')
    expect(seriesKey('Die Reise nach Rom: Der lange Weg zurück')).toBe('Die Reise nach Rom: Der lange Weg zurück')
    expect(seriesKey('Heat')).toBe('Heat')
  })
})
