// Backup & restore helpers for BackupPanel.vue (docs/archive/PLAN_TAKEOVER.md, T4):
// how strong a backup password is, and a restore plan sorted into what this
// installation keeps, what changes, and what the encrypted part takes over.
// Names only — a plan never carries a secret's value (T3).
import type { Plan, Problem } from '@/api/types'

// The backend refuses shorter ones (backup_password_short).
export const BACKUP_PASSWORD_MIN = 12

export type PasswordStrength = 'short' | 'fair' | 'strong'

// A hint, not a rule: 12 characters is the floor; 16 or more with at least
// three kinds of character (lower, upper, digits, others), or 20 or more of
// anything (a passphrase), counts as strong.
export function passwordStrength(pw: string): PasswordStrength {
  const n = [...pw].length
  if (n < BACKUP_PASSWORD_MIN) return 'short'
  const kinds = [/\p{Ll}/u, /\p{Lu}/u, /\p{Nd}/u, /[^\p{Ll}\p{Lu}\p{Nd}]/u].filter((re) => re.test(pw)).length
  if (n >= 20 || (n >= 16 && kinds >= 3)) return 'strong'
  return 'fair'
}

export interface RestoreGroups {
  // The backup.kept / backup.dropped warnings: what stays as it is here.
  kept: Problem[]
  // Every other warning, shown by PlanPreview as usual.
  warnings: Problem[]
  changed: { settings: string[]; dashboard: boolean; sections: string[] }
  taken: {
    settings: string[] // secret settings and password hashes, by key
    profilesReplaced: string[]
    profilesAdded: string[]
    iptv: { name: string; address: string; replace: boolean }[]
    library: { name: string; address: string; replace: boolean }[]
    ca: boolean
  }
}

export function groupRestorePlan(plan: Plan): RestoreGroups {
  const g: RestoreGroups = {
    kept: [],
    warnings: [],
    changed: { settings: [], dashboard: false, sections: [] },
    taken: { settings: [], profilesReplaced: [], profilesAdded: [], iptv: [], library: [], ca: false },
  }
  for (const w of plan.warnings) (w.code === 'backup.kept' || w.code === 'backup.dropped' ? g.kept : g.warnings).push(w)
  for (const c of plan.changes) {
    const type = c.type
    if (type.startsWith('settings.')) g.changed.settings.push(type.slice('settings.'.length))
    else if (type === 'dashboard') g.changed.dashboard = true
    else if (type.startsWith('backup.section.')) g.changed.sections.push(type.slice('backup.section.'.length))
    else if (type.startsWith('secret.setting.')) g.taken.settings.push(type.slice('secret.setting.'.length))
    else if (type.startsWith('secret.password.')) g.taken.settings.push(type.slice('secret.password.'.length))
    else if (type === 'secret.profile.replace') g.taken.profilesReplaced.push(String(c.after ?? ''))
    else if (type === 'secret.profile.add') g.taken.profilesAdded.push(String(c.after ?? ''))
    else if (type === 'secret.iptv.replace' || type === 'secret.iptv.add') {
      const a = (c.after ?? {}) as { name?: string; address?: string }
      g.taken.iptv.push({ name: a.name ?? '', address: a.address ?? '', replace: type === 'secret.iptv.replace' })
    } else if (type === 'secret.library.replace' || type === 'secret.library.add') {
      const a = (c.after ?? {}) as { name?: string; address?: string }
      g.taken.library.push({ name: a.name ?? '', address: a.address ?? '', replace: type === 'secret.library.replace' })
    } else if (type === 'secret.ca') g.taken.ca = true
  }
  // The backend's order of sections is not fixed; a re-plan must not reshuffle them.
  g.changed.sections.sort()
  return g
}

export function hasTaken(g: RestoreGroups): boolean {
  const t = g.taken
  return t.settings.length + t.profilesReplaced.length + t.profilesAdded.length + t.iptv.length + t.library.length > 0 || t.ca
}

// A setting by its key, as the settings page calls it: "TMDB: API key".
// t and te are vue-i18n's.
export function settingLabel(key: string, t: (k: string, p?: Record<string, unknown>) => string, te: (k: string) => boolean): string {
  const dot = key.lastIndexOf('.')
  const field = `settings.${key}`
  const section = `settings.${key.slice(0, dot)}.title`
  const name = te(field) ? t(field) : key
  return dot > 0 && te(section) ? t('system.backup.settingName', { section: t(section), name }) : name
}

// What a takeover hands over (docs/archive/PLAN_TAKEOVER.md, T6), from the giving
// box's plan: names only, as the backend lists them.
export interface TakeoverLeaving {
  to: { hub: string; address: string }
  settings: number
  dashboard: boolean
  sections: string[]
  secrets: string[]
  profiles: string[]
  iptv: { name: string; address: string }[]
  library: string[]
  ca: boolean
}

export function takeoverLeaving(plan: Plan): TakeoverLeaving {
  const out: TakeoverLeaving = { to: { hub: '', address: '' }, settings: 0, dashboard: false, sections: [], secrets: [], profiles: [], iptv: [], library: [], ca: false }
  for (const c of plan.changes) {
    const type = c.type
    if (type === 'takeover.to') out.to = { hub: '', address: '', ...(c.after as { hub?: string; address?: string }) }
    else if (type === 'takeover.settings') out.settings = Number(c.after ?? 0)
    else if (type === 'takeover.dashboard') out.dashboard = true
    else if (type.startsWith('takeover.section.')) out.sections.push(type.slice('takeover.section.'.length))
    else if (type.startsWith('takeover.secret.')) out.secrets.push(type.slice('takeover.secret.'.length))
    else if (type === 'takeover.profile') out.profiles.push(String(c.after ?? ''))
    else if (type === 'takeover.iptv') {
      const a = (c.after ?? {}) as { name?: string; address?: string }
      out.iptv.push({ name: a.name ?? '', address: a.address ?? '' })
    } else if (type === 'takeover.library') out.library.push(String(c.after ?? ''))
    else if (type === 'takeover.ca') out.ca = true
  }
  return out
}
