import { describe, expect, it } from 'vitest'
import { jsonErrorPlace } from './jsonError'

describe('jsonErrorPlace', () => {
  it('is null for valid JSON', () => {
    expect(jsonErrorPlace('{"a":[1,2.5e3,{"b":null}],"c":"x\\n\\u00e4"}')).toBeNull()
    expect(jsonErrorPlace(' [ ] ')).toBeNull()
  })

  it('names the line and column of the first mistake', () => {
    expect(jsonErrorPlace('{\n  "manifest": 1,\n  "id": \n}')).toEqual({ line: 4, column: 1 })
    expect(jsonErrorPlace('{"a": 1,}')).toEqual({ line: 1, column: 9 })
    expect(jsonErrorPlace('{"a" 1}')).toEqual({ line: 1, column: 6 })
    expect(jsonErrorPlace('{"a": 1} x')).toEqual({ line: 1, column: 10 })
    expect(jsonErrorPlace("{'a': 1}")).toEqual({ line: 1, column: 2 })
  })

  it('catches an unfinished string and a bad escape', () => {
    expect(jsonErrorPlace('{"a": "open')?.line).toBe(1)
    expect(jsonErrorPlace('"a\\q"')).toEqual({ line: 1, column: 3 })
  })

  it('agrees with JSON.parse on what is valid', () => {
    for (const s of ['', '{', '[1,]', '01', '1.', '{"a":1}', 'true', 'nul', '"\u0001"', '[1 2]', '-', '{"a":{}}']) {
      let ok = true
      try {
        JSON.parse(s)
      } catch {
        ok = false
      }
      expect(jsonErrorPlace(s) === null).toBe(ok)
    }
  })
})
