import { describe, expect, it } from 'vitest'
import { groupOfSection, legacyGroup, settingsTabFor } from './settingsTabs'

describe('settingsTabFor', () => {
  const viewer = ['general', 'access'] as const
  it('keeps a group the profile has', () => {
    expect(settingsTabFor('access', viewer)).toBe('access')
  })
  it('maps an old tab id to its group', () => {
    expect(settingsTabFor('profiles', viewer)).toBe('access')
  })
  it('sends a viewer who opens a group they lack to their first group', () => {
    expect(settingsTabFor('system', viewer)).toBe('general')
    expect(settingsTabFor('nonsense', viewer)).toBe('general')
  })
  it('opens the first group for a bare /settings, and waits while there are none yet', () => {
    expect(settingsTabFor(undefined, viewer)).toBe('general')
    expect(settingsTabFor('system', [])).toBeNull()
  })
})

describe('the old tabs', () => {
  it('map to the six groups', () => {
    expect(
      ['general', 'hubs', 'recordings', 'library', 'notifications', 'ai', 'tv', 'profiles', 'access', 'boxes', 'system'].map((t) => legacyGroup(t)),
    ).toEqual(['general', 'general', 'media', 'media', 'services', 'services', 'tv', 'access', 'access', 'boxes', 'system'])
    expect(legacyGroup('nonsense')).toBeUndefined()
  })
  it('give the TV and the photo server a group of their own', () => {
    expect(groupOfSection({ id: 'tv', tab: 'tv' })).toBe('tv')
    expect(groupOfSection({ id: 'immich', tab: 'tv' })).toBe('tv')
  })
  it('place a section by its schema tab, the box login with the boxes', () => {
    expect(groupOfSection({ id: 'tmdb', tab: 'library' })).toBe('media')
    expect(groupOfSection({ id: 'webcontrol', tab: 'general' })).toBe('boxes')
    expect(groupOfSection({ id: 'channels', tab: 'hubs' })).toBe('general')
  })
})
