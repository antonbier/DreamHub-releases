// The recording rules of a SerienRecorder marker (docs/PLAN_TIMERS_UX.md, D7,
// T4), as the plugin's own `markersettings` gives them: every optional value
// is {enabled, value}, and `enabled: false` means the plugin's global setting
// applies ("Standard"). The backend always sends the whole set; this file
// only says which keys exist, how each is edited and what a change is worth
// in a preview.

export type RuleKind = 'number' | 'time' | 'text' | 'bool' | 'weekdays' | 'folder'

export interface RuleField {
  key: string
  kind: RuleKind
  // Where it is shown: the visible groups (where, when, how often) or the folded Advanced.
  group: 'where' | 'when' | 'often' | 'advanced'
}

export const RULE_FIELDS: RuleField[] = [
  { key: 'recordDir', kind: 'folder', group: 'where' },
  { key: 'recordFromTime', kind: 'time', group: 'when' },
  { key: 'recordToTime', kind: 'time', group: 'when' },
  { key: 'excludedWeekdays', kind: 'weekdays', group: 'when' },
  { key: 'numberOfRecordings', kind: 'number', group: 'often' },
  { key: 'leadTime', kind: 'number', group: 'advanced' },
  { key: 'followupTime', kind: 'number', group: 'advanced' },
  { key: 'forceRecording', kind: 'bool', group: 'advanced' },
  { key: 'updateFromEPG', kind: 'bool', group: 'advanced' },
  { key: 'skipSeriesServer', kind: 'bool', group: 'advanced' },
  { key: 'autoAdjust', kind: 'bool', group: 'advanced' },
  { key: 'epgSeriesName', kind: 'text', group: 'advanced' },
  { key: 'timerSeriesName', kind: 'text', group: 'advanced' },
]

// The plugin's weekday names, Monday first (its excludedWeekdays list uses them).
export const PLUGIN_WEEKDAYS = ['Montag', 'Dienstag', 'Mittwoch', 'Donnerstag', 'Freitag', 'Samstag', 'Sonntag']

// "20:5:00" (the plugin does not pad) -> "20:05" for an <input type="time">, and back.
export function toTimeInput(v: unknown): string {
  const [h, m] = String(v ?? '0:0:00').split(':')
  return `${String(Number(h) || 0).padStart(2, '0')}:${String(Number(m) || 0).padStart(2, '0')}`
}
export function fromTimeInput(v: string): string {
  const [h, m] = v.split(':')
  return `${Number(h) || 0}:${Number(m) || 0}:00`
}

// A rule can only be offered when the plugin has what it needs (VPS plugin, TV planer, AutoAdjust).
export function ruleAvailable(s: Record<string, any>, key: string): boolean {
  const v = s[key]
  return !(v && typeof v === 'object' && 'available' in v && v.available === false)
}

// Only the keys whose rule differs from the original make a patch; an object
// keeps just {enabled, value}, which the backend lays over the whole set.
export function rulePatch(orig: Record<string, any>, draft: Record<string, any>): Record<string, unknown> {
  const patch: Record<string, unknown> = {}
  const norm = (x: any) => JSON.stringify(x, (_, v) => (typeof v === 'number' ? String(v) : v))
  const keys = [...RULE_FIELDS.map((f) => f.key), 'tags', 'addToDatabase', 'preferredChannel', 'useAlternativeChannel', 'seasonDir']
  for (const k of keys) {
    const a = orig[k]
    const b = draft[k]
    if (a === undefined || b === undefined) continue
    const strip = (x: any) => (x && typeof x === 'object' && !Array.isArray(x) ? Object.fromEntries(Object.entries(x).filter(([kk]) => kk !== 'global' && kk !== 'available')) : x)
    if (norm(strip(a)) !== norm(strip(b))) patch[k] = strip(b)
  }
  return patch
}
