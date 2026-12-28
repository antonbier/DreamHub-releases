// The engine writes a short English sentence next to each run's result
// (backend/internal/rules, `finish`). The sentences are fixed, so the known
// ones are shown in the person's language; anything else (a note from a read,
// an error from the box) is shown as it came, as plain text.
type Translate = (key: string, params?: Record<string, unknown>) => string

const PATTERNS: { re: RegExp; key: string; params?: (m: RegExpMatchArray) => Record<string, unknown> }[] = [
  { re: /^the event was caused by this rule's own chain$/, key: 'loop' },
  { re: /^the owner may no longer manage automations$/, key: 'ownerAutomations' },
  { re: /^the owner may no longer see this event$/, key: 'ownerEvent' },
  { re: /^perDay (\d+) reached$/, key: 'perDay', params: (m) => ({ n: Number(m[1]) }) },
  { re: /^condition (\d+) \([^)]*\) did not hold$/, key: 'conditionFailed', params: (m) => ({ n: Number(m[1]) }) },
  { re: /^the rule already ran (\d+) times in the last hour$/, key: 'perHour', params: (m) => ({ n: Number(m[1]) }) },
  {
    re: /^the extension (.+) would exceed its automatic cap \((\d+)\/hour, (\d+)\/day\)$/,
    key: 'extensionCap',
    params: (m) => ({ name: m[1], hour: Number(m[2]), day: Number(m[3]) }),
  },
  {
    re: /^the rule was paused or changed during the run; stopped before action (\d+) \(applied before: (\d+)\)$/,
    key: 'interrupted',
    params: (m) => ({ n: Number(m[1]), done: Number(m[2]) }),
  },
]

export function runDetail(detail: string, t: Translate, te: (key: string) => boolean): string {
  for (const p of PATTERNS) {
    const m = detail.match(p.re)
    if (m && te(`automation.detail.${p.key}`)) return t(`automation.detail.${p.key}`, p.params?.(m) ?? {})
  }
  return detail
}
