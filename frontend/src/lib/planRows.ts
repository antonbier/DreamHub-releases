import type { PlanChange } from '@/api/types'

// Fields of a plan's change that hold Unix seconds (UTC inside, local only on
// screen — PRINCIPLES.md).
const TIME_FIELDS = new Set(['begin', 'end', 'recordBegin', 'recordEnd'])

// Fields that only make sense to the box (ids, a status code): a person
// cannot judge a change by them, and the name beside them says it better.
const TECHNICAL = new Set(['serviceReference', 'eventId', 'state'])
// Fields where the empty value (0, false) is just "nothing special".
const QUIET_WHEN_EMPTY = new Set(['repeated', 'justPlay'])

// One row per field of the change's after (or before) side, for the preview of
// a proposal. Times are shown as local clock times, yes/no as words, technical ids left out and known fields by name;
// nested values are compact JSON, nothing else is interpreted.
export function planRows(
  c: PlanChange,
  time: (unixSeconds: number) => string,
  label: (key: string) => string,
  yesNo: (on: boolean) => string = String,
): { key: string; value: string }[] {
  // A file moved or renamed: both sides are paths, and the person needs both.
  if (typeof c.before === 'string' && typeof c.after === 'string' && c.before !== c.after) {
    return [
      { key: label('before'), value: c.before },
      { key: label('after'), value: c.after },
    ]
  }
  const side = (c.after ?? c.before) as unknown
  if (side === null || side === undefined) return []
  if (typeof side !== 'object') return [{ key: '', value: String(side) }]
  return Object.entries(side as Record<string, unknown>)
    .filter(([key, v]) => v !== '' && v !== null && v !== undefined && !TECHNICAL.has(key) && !(QUIET_WHEN_EMPTY.has(key) && (v === 0 || v === false)))
    .map(([key, v]) => ({
      key: label(key),
      value:
        TIME_FIELDS.has(key) && typeof v === 'number' ? time(v) : typeof v === 'boolean' ? yesNo(v) : typeof v === 'object' ? JSON.stringify(v) : String(v),
    }))
}
