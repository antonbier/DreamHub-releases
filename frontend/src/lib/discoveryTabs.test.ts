import { describe, expect, it } from 'vitest'
import { resolveDiscoveryTab, type DiscoveryTab } from './discoveryTabs'

const all: DiscoveryTab[] = ['assistant', 'inbox', 'recommendations', 'connect']

describe('resolveDiscoveryTab', () => {
  it('keeps the old deep links working', () => {
    expect(resolveDiscoveryTab('proposals', all, 'recommendations')).toBe('inbox')
    expect(resolveDiscoveryTab('ask', all, 'recommendations')).toBe('assistant')
    expect(resolveDiscoveryTab('connections', all, 'recommendations')).toBe('connect')
  })
  it('knows the new names', () => {
    expect(resolveDiscoveryTab('inbox', all, 'recommendations')).toBe('inbox')
    expect(resolveDiscoveryTab(['connect'], all, 'recommendations')).toBe('connect')
  })
  it('falls back for a tab the profile cannot see, or an unknown one', () => {
    expect(resolveDiscoveryTab('ask', ['inbox', 'recommendations'], 'recommendations')).toBe('recommendations')
    expect(resolveDiscoveryTab('nope', all, 'recommendations')).toBe('recommendations')
    expect(resolveDiscoveryTab(undefined, all, 'inbox')).toBe('inbox')
    expect(resolveDiscoveryTab('__proto__', all, 'inbox')).toBe('inbox')
  })
})
