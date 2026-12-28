import { describe, expect, it } from 'vitest'
import { isInternetChannel } from './internetChannel'

describe('isInternetChannel', () => {
  it('counts 4097 streams, not a recording from the disk', () => {
    expect(isInternetChannel('4097:0:1:0:0:0:0:0:0:0:http%3a//tv.example/a.m3u8:A')).toBe(true)
    expect(isInternetChannel('4097:0:1:0:0:0:0:0:0:0:/media/hdd/x.ts')).toBe(false)
  })
  it('counts a type 1 reference with a stream address, not an ordinary service or a recording (F-049)', () => {
    expect(isInternetChannel('1:0:1:0:0:0:0:0:0:0:rtsp%3a//cam.example/a:Cam')).toBe(true)
    expect(isInternetChannel('1:0:19:283D:3FB:1:C00000:0:0:0:')).toBe(false)
    expect(isInternetChannel('1:0:0:0:0:0:0:0:0:0:/media/hdd/x.ts')).toBe(false)
  })
})
