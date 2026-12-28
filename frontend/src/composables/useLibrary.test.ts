import { beforeEach, describe, expect, it } from 'vitest'
import { resetLibrary, useLibrary } from './useLibrary'

describe('useLibrary instanceLabel', () => {
  beforeEach(() => resetLibrary())

  it('keeps a name that is alone and tells servers with one name apart by kind, then by number', () => {
    const { instances, instanceLabel } = useLibrary()
    instances.value = [
      { id: 'a', kind: 'plex', name: 'Unraid' },
      { id: 'b', kind: 'jellyfin', name: 'unraid' },
      { id: 'c', kind: 'plex', name: 'Büro' },
      { id: 'd', kind: 'plex', name: 'Zwei' },
      { id: 'e', kind: 'plex', name: 'Zwei' },
    ] as never
    expect(instanceLabel('c')).toBe('Büro')
    expect(instanceLabel('a')).toBe('Unraid (Plex)')
    expect(instanceLabel('b')).toBe('unraid (Jellyfin)')
    expect(instanceLabel('d')).toBe('Zwei (Plex 1)')
    expect(instanceLabel('e')).toBe('Zwei (Plex 2)')
    expect(instanceLabel('gone')).toBe('gone')
  })
})
