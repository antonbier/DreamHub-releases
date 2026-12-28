import { describe, expect, it } from 'vitest'
import { secureAddress } from './secureAddress'

describe('secureAddress', () => {
  it('keeps the path and swaps scheme and port', () => {
    expect(secureAddress({ hostname: '192.168.1.20', pathname: '/stream', search: '?x=1', hash: '' }, '8766')).toBe('https://192.168.1.20:8766/stream?x=1')
  })
  it('keeps an IPv6 address in brackets', () => {
    expect(secureAddress({ hostname: '[fd00::1]', pathname: '/', search: '', hash: '' }, '8766')).toBe('https://[fd00::1]:8766/')
  })
})
