// The settings menu's groups in display order (the TV has a group of its own, as it had a tab) (the list on the left of
// /settings, DESIGN.md "Settings"). The address is /settings/<group>.
//
// The backend's schema still names the old ten tabs (backend/internal/settings,
// Section.Tab); groupOfTab() maps them, and legacyGroup() maps the old
// addresses (/settings/library, /settings/ai …) so every old link, search
// result and bookmark keeps working. Shared by SettingsView.vue and the
// search palette.
export const SETTINGS_TABS = ['general', 'media', 'services', 'tv', 'access', 'boxes', 'system'] as const

export type SettingsTab = (typeof SETTINGS_TABS)[number]

// Old tab ids (before the groups) and the backend's schema tabs → group.
const LEGACY: Record<string, SettingsTab> = {
  general: 'general',
  hubs: 'general',
  recordings: 'media',
  library: 'media',
  notifications: 'services',
  ai: 'services',
  tv: 'tv',
  profiles: 'access',
  access: 'access',
  boxes: 'boxes',
  system: 'system',
}

// A section whose place differs from its schema tab: the box login is part of
// the box, not of "General".
const SECTION_GROUP: Record<string, SettingsTab> = { webcontrol: 'boxes' }

export function isSettingsTab(id: unknown): id is SettingsTab {
  return typeof id === 'string' && (SETTINGS_TABS as readonly string[]).includes(id)
}

/** The group an old tab id (or a group id) belongs to; undefined when unknown. */
export function legacyGroup(id: string | undefined): SettingsTab | undefined {
  if (id === undefined) return undefined
  return isSettingsTab(id) ? id : LEGACY[id]
}

/** The group a schema section shows in. */
export function groupOfSection(section: { id: string; tab: string }): SettingsTab {
  return SECTION_GROUP[section.id] ?? LEGACY[section.tab] ?? 'general'
}

// The group to show for the one in the address: itself when this profile has
// it, else the first group it has — a viewer who opens /settings/system (an
// old link, a typed address) lands on their own groups, not on an empty page.
// null while there is nothing to choose from.
export function settingsTabFor(wanted: string | undefined, visible: readonly SettingsTab[]): SettingsTab | null {
  if (visible.length === 0) return null
  const group = legacyGroup(wanted)
  if (group === undefined) return visible[0]
  return visible.includes(group) ? group : visible[0]
}
