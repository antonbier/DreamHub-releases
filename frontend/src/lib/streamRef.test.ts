import { describe, expect, it } from 'vitest'
import { streamIdent, streamReference } from './streamRef'

describe('streamReference', () => {
  it('builds the reference exactly as the mock shows it', () => {
    expect(streamReference(4097, '1:0:19:283D:3FB:1:C00000:0:0:0:', 'rtsp://192.0.2.80/stream1', 'Teststream')).toBe(
      '4097:0:19:283D:3FB:1:C00000:0:0:0:rtsp%3a//192.0.2.80/stream1:Teststream',
    )
  })
  it('has no identity without a guide, and type 1 on request', () => {
    expect(streamReference(4097, '', 'http://a/b', 'X')).toBe('4097:0:1:0:0:0:0:0:0:0:http%3a//a/b:X')
    expect(streamReference(1, '', 'http://a/b', 'X')).toBe('1:0:1:0:0:0:0:0:0:0:http%3a//a/b:X')
    expect(streamIdent(1, '1:0:19:283D:3FB:1:C00000:0:0:0:')).toBe('1:0:19:283D:3FB:1:C00000:0:0:0')
  })
  it('escapes a percent sign before the colons', () => {
    expect(streamReference(4097, '', 'http://a/b%20c', 'X')).toContain('b%2520c')
  })
  it('refuses a guide that is not a DVB service', () => {
    expect(streamIdent(4097, '4097:0:1:0:0:0:0:0:0:0:x')).toBe('')
    expect(streamIdent(4097, '1:7:1:0:0:0:0:0:0:0:')).toBe('')
  })
})
