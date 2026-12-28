// What a person sees once after an update ("What's new" dialog): a few plain
// sentences per release, written for people and not for developers, with the
// full list of changes one click away in Settings → About. A release without an
// entry here shows nothing. The texts are in the locale files under `whatsNew`.
export interface WhatsNewEntry {
  /** major.minor the entry is for; a release candidate or patch of it matches. */
  release: string
  /** Keys under `whatsNew.<release key>.<id>.title|text`, in the order shown. */
  groups: { id: string; items: string[] }[]
  /** How many items show in full; the rest sits behind "Show more". */
  open: number
}

/** The items of an entry, groups flattened in order. */
export const itemsOf = (e: WhatsNewEntry): { group: string; id: string }[] =>
  e.groups.flatMap((g) => g.items.map((id) => ({ group: g.id, id })))

export const WHATS_NEW: WhatsNewEntry[] = [
  {
    release: '0.15',
    open: 8,
    // Group titles are `whatsNew.groups.<id>`. What people see and use first comes first.
    groups: [
      { id: 'tv', items: ['tv', 'tvstart', 'tvtabs', 'tvrec', 'tvsetup', 'discover', 'tvmore', 'tvskins', 'recovery'] },
      { id: 'library', items: ['library', 'search', 'startpage', 'gallery', 'tour'] },
      { id: 'recordings', items: ['timers', 'quieter', 'remote', 'livetv', 'recordings'] },
      { id: 'advanced', items: ['boxsettings', 'assistant', 'channels', 'channels2', 'iptvmore', 'feeds', 'tuner', 'docker', 'netcast', 'logo', 'apiref'] },
    ],
  },
]

/** The entry for a version such as "0.15.0~rc5", or undefined. */
export function whatsNewFor(version: string): WhatsNewEntry | undefined {
  const m = /^(\d+)\.(\d+)/.exec(version)
  return m ? WHATS_NEW.find((e) => e.release === `${m[1]}.${m[2]}`) : undefined
}

export const SEEN_KEY = 'dreamhub.whatsnew.seen'
