import { describe, expect, it } from 'vitest'
import { groupRestorePlan, hasTaken, passwordStrength } from './backupRestore'

describe('passwordStrength', () => {
  it('is short below 12 characters, counting characters not bytes', () => {
    expect(passwordStrength('')).toBe('short')
    expect(passwordStrength('abcdefghijk')).toBe('short')
    expect(passwordStrength('äöüäöüäöüäö')).toBe('short')
  })
  it('is fair from 12 characters', () => {
    expect(passwordStrength('abcdefghijkl')).toBe('fair')
    expect(passwordStrength('abcdefghijklmnop')).toBe('fair')
  })
  it('is strong when long and mixed, or very long', () => {
    expect(passwordStrength('Abcdefghijklmn0p')).toBe('strong')
    expect(passwordStrength('correct horse battery')).toBe('strong')
  })
})

describe('groupRestorePlan', () => {
  const plan = {
    id: 'p',
    action: 'system.restore',
    createdAt: '',
    expiresAt: '',
    changes: [
      { type: 'settings.general.language', before: 'en', after: 'de' },
      { type: 'dashboard' },
      { type: 'backup.section.iptv', after: 'iptv' },
      { type: 'secret.setting.tmdb.apiKey' },
      { type: 'secret.password.auth.password' },
      { type: 'secret.profile.replace', after: 'Anna' },
      { type: 'secret.profile.add', after: 'Ben' },
      { type: 'secret.iptv.add', after: { name: 'My TV', address: 'http://tv.example' } },
      { type: 'secret.library.add', after: { name: 'Den', kind: 'jellyfin', address: 'http://nas:8096' } },
      { type: 'secret.ca', before: 'aa', after: 'bb' },
    ],
    warnings: [
      { code: 'backup.kept', params: { settings: ['push.topic'] } },
      { code: 'backup.caReplaced' },
      { code: 'backup.dropped', params: { settings: ['apps.autostartBoot'] } },
    ],
  }

  it('sorts changes into changed and taken, and the kept warnings apart', () => {
    const g = groupRestorePlan(plan)
    expect(g.changed).toEqual({ settings: ['general.language'], dashboard: true, sections: ['iptv'] })
    expect(g.taken).toEqual({
      settings: ['tmdb.apiKey', 'auth.password'],
      profilesReplaced: ['Anna'],
      profilesAdded: ['Ben'],
      iptv: [{ name: 'My TV', address: 'http://tv.example', replace: false }],
      library: [{ name: 'Den', address: 'http://nas:8096', replace: false }],
      ca: true,
    })
    expect(g.kept.map((w) => w.code)).toEqual(['backup.kept', 'backup.dropped'])
    expect(g.warnings.map((w) => w.code)).toEqual(['backup.caReplaced'])
    expect(hasTaken(g)).toBe(true)
  })

  it('takes nothing from a plain backup', () => {
    const g = groupRestorePlan({ ...plan, changes: plan.changes.slice(0, 3), warnings: [] })
    expect(hasTaken(g)).toBe(false)
  })
})
