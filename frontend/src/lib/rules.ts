// Helpers for AutomationHub's rule form (docs/assistant/RULES_PLAN.md): the
// form is generated from the capability catalog, so a new capability needs no
// change here; the sentence restates a rule in plain words before anyone
// confirms it. Nothing in this file talks to the server.
import type { CapSchema, RuleAction, RuleCapability, RuleCondition, RuleDoc, RuleMatch, RuleOp, RuleValue } from '@/api/types'

type Translate = (key: string, params?: Record<string, unknown>) => string

export const OPS: RuleOp[] = ['eq', 'ne', 'gt', 'lt', 'ge', 'le', 'in']
export const NUMERIC_OPS: RuleOp[] = ['gt', 'lt', 'ge', 'le']

// The comparisons a field of this type allows: above/below only for numbers
// (the server refuses them on text such as "263.9 GB").
export function opsFor(type: CapSchema['type'] | undefined): RuleOp[] {
  return type === 'integer' || type === 'number' ? OPS : OPS.filter((o) => !NUMERIC_OPS.includes(o))
}

export function emptyRule(): RuleDoc {
  return {
    name: '',
    trigger: { event: '' },
    conditions: [],
    actions: [{ notify: '' }],
    stage: 'propose',
    limits: { perDay: 10, maxChanges: 3 },
  }
}

export function byId(catalog: RuleCapability[], id: string | undefined): RuleCapability | undefined {
  return id ? catalog.find((c) => c.id === id) : undefined
}

// A field of a capability's input or output the form can show.
export interface FieldInfo {
  name: string
  type: CapSchema['type']
  description?: string
  enum?: string[]
  required: boolean
  maxLength?: number
}

function fields(s: CapSchema | undefined): FieldInfo[] {
  if (!s || s.type !== 'object' || !s.properties) return []
  return Object.entries(s.properties)
    .map(([name, p]) => ({
      name,
      type: p.type,
      description: p.description,
      enum: p.enum,
      required: (s.required ?? []).includes(name),
      maxLength: p.maxLength,
    }))
    .sort((a, b) => a.name.localeCompare(b.name))
}

// Inputs a plan or read capability takes.
export const inputFields = (c: RuleCapability | undefined): FieldInfo[] => fields(c?.input)

// The parameters an event carries (what "$trigger.x" and "where" can name).
export const eventParams = (c: RuleCapability | undefined): FieldInfo[] => fields(c?.output)

// What a condition can compare: a property of the read's `data` object or of
// its `rows` (the output convention of internal/capability).
export function readFields(c: RuleCapability | undefined): FieldInfo[] {
  const out = c?.output
  if (!out?.properties) return []
  const rows = out.properties.rows?.items
  const data = out.properties.data
  return fields(rows ?? data)
}

// Parses the text of an input field into the value the schema wants. An
// empty string means "not set" (undefined).
export function parseValue(text: string, type: CapSchema['type']): RuleValue | unknown | undefined {
  const s = text.trim()
  if (s === '') return undefined
  if (type === 'integer' || type === 'number') {
    const n = Number(s)
    return Number.isFinite(n) && !s.startsWith('$') ? n : s
  }
  if (type === 'boolean') return s === 'true'
  if (type === 'array' || type === 'object') {
    try {
      return JSON.parse(s)
    } catch {
      return s
    }
  }
  return s
}

export function showValue(v: unknown): string {
  if (v === undefined || v === null) return ''
  if (typeof v === 'object') return JSON.stringify(v)
  return String(v)
}

export function isReference(v: unknown): boolean {
  return typeof v === 'string' && /^\$trigger\.[A-Za-z0-9_]+$/.test(v)
}

// ---- the sentence ----

// Names a field of an event or a read in the UI's words; an unknown field
// keeps its id.
export function fieldLabeller(t: (k: string) => string, te: (k: string) => boolean): (name: string) => string {
  return (name) => (te(`automation.field.${name}`) ? t(`automation.field.${name}`) : name)
}

// Names a capability: the UI's own translation when it has one, else the
// catalog's English title.
export type Labeller = (id: string, fallback: string) => string

function title(catalog: RuleCapability[], id: string, label: Labeller): string {
  return label(id, byId(catalog, id)?.title ?? id)
}

function matchText(m: RuleMatch, t: Translate): string {
  if (typeof m === 'object' && m !== null) {
    if ('in' in m) return t('automation.sentence.oneOf', { values: m.in.join(', ') })
    return t('automation.sentence.contains', { value: m.contains })
  }
  return String(m)
}

function valueText(v: RuleCondition['value']): string {
  return Array.isArray(v) ? v.join(', ') : String(v)
}

// The rule as one plain sentence (several short lines): when, if, then, and
// what the stage means. `locale` formats numbers.
export function ruleSentence(
  rule: RuleDoc,
  catalog: RuleCapability[],
  t: Translate,
  locale = 'en',
  label: Labeller = (_id, fallback) => fallback,
  // names a field of an event or a read ("usedPercent" → "Used (%)")
  fieldName: (name: string) => string = (n) => n,
): string[] {
  const lines: string[] = []
  const tr = rule.trigger
  if (tr.time) {
    lines.push(t('automation.sentence.atTime', { time: tr.time }))
  } else if (tr.event) {
    const filters = Object.entries(tr.where ?? {}).map(([k, m]) => t('automation.sentence.filter', { param: fieldName(k), match: matchText(m, t) }))
    lines.push(
      filters.length
        ? t('automation.sentence.whenWhere', { event: title(catalog, tr.event, label), filters: filters.join(', ') })
        : t('automation.sentence.when', { event: title(catalog, tr.event, label) }),
    )
  }
  for (const c of rule.conditions) {
    const num = typeof c.value === 'number' ? new Intl.NumberFormat(locale).format(c.value) : valueText(c.value)
    lines.push(
      t('automation.sentence.condition', {
        read: title(catalog, c.read, label),
        field: fieldName(c.field),
        op: t(`automation.op.${c.op}`),
        value: c.unit ? `${num} ${c.unit}` : num,
      }),
    )
  }
  rule.actions.forEach((a: RuleAction, i) => {
    let text = ''
    if (a.plan) text = t('automation.sentence.plan', { action: title(catalog, a.plan, label) })
    else if (a.notify) text = t('automation.sentence.notify', { text: a.notify.replace(/\$trigger\.([A-Za-z0-9_]+)/g, (_m, name: string) => `‹${fieldName(name)}›`) })
    else if (a.wait) text = t('automation.sentence.wait', { seconds: a.wait })
    if (text) lines.push(i === 0 ? t('automation.sentence.then', { action: text }) : t('automation.sentence.andThen', { action: text }))
  })
  // Nothing chosen yet: say so, rather than a stage line over an empty rule.
  if (lines.length === 0) lines.push(t('automation.sentence.empty'))
  // "It leaves a proposal for you to apply" is untrue of a rule that prepares
  // nothing: it only tells (a proposal needs a plan step).
  lines.push(t(`automation.sentence.stage.${shownStage(rule)}`))
  return lines
}

// The stage as it works, for the badge and the closing sentence alike: a
// rule on "propose" that prepares nothing only tells, so it is shown as such.
export function shownStage(rule: { stage: string; actions: RuleAction[] }): string {
  return rule.stage === 'run' || rule.actions.some((a) => a.plan) ? rule.stage : 'notify'
}

// What the rule can change: the plan capabilities it names (for the "what it
// can touch" line of the confirmation).
export function touches(rule: RuleDoc, catalog: RuleCapability[], label: Labeller = (_id, fallback) => fallback): string[] {
  return rule.actions.filter((a) => a.plan).map((a) => title(catalog, a.plan!, label))
}

// ---- templates ----

// The gallery groups templates by what they are about, in this order.
export const TEMPLATE_CATEGORIES = ['recordings', 'timers', 'library', 'box'] as const
export type TemplateCategory = (typeof TEMPLATE_CATEGORIES)[number]

export interface RuleTemplate {
  id: string
  category: TemplateCategory
  // The capability ids it needs; a template is offered only when all exist.
  needs: string[]
  build: (t: Translate) => RuleDoc
}

const notifyLimits = { perDay: 20, maxChanges: 1 }

export const TEMPLATES: RuleTemplate[] = [
  {
    id: 'recordingFinished',
    category: 'recordings',
    needs: ['recording.finished'],
    build: (t) => ({
      name: t('automation.templates.recordingFinished.name'),
      trigger: { event: 'recording.finished' },
      conditions: [],
      actions: [{ notify: t('automation.templates.recordingFinished.text') }],
      stage: 'notify',
      limits: { ...notifyLimits },
    }),
  },
  {
    // RENAME_PLAN.md, R8: the rename is a proposal in the inbox, never
    // applied by the rule (recordings.rename is not safe to automate). The
    // filter lets only events that name a file here start it: one of
    // another box, or one the box gave no file for, carries no path and
    // would otherwise count as a failed run.
    id: 'renameAfterRecording',
    category: 'recordings',
    needs: ['recording.finished', 'recordings.rename'],
    build: (t) => ({
      name: t('automation.templates.renameAfterRecording.name'),
      trigger: { event: 'recording.finished', where: { path: { contains: '.ts' } } },
      conditions: [],
      actions: [{ plan: 'recordings.rename', input: { path: '$trigger.path' } }],
      stage: 'propose',
      limits: { perDay: 20, maxChanges: 5 },
    }),
  },
  {
    // The target folder is a starting point: the guided steps ask for the
    // folder before the rule is saved. The rule only proposes (inbox).
    id: 'moveAfterRecording',
    category: 'recordings',
    needs: ['recording.finished', 'recordings.move'],
    build: (t) => ({
      name: t('automation.templates.moveAfterRecording.name'),
      trigger: { event: 'recording.finished', where: { path: { contains: '.ts' } } },
      conditions: [],
      actions: [{ plan: 'recordings.move', input: { path: '$trigger.path', dir: '/media/hdd/movie' } }],
      stage: 'propose',
      limits: { perDay: 20, maxChanges: 5 },
    }),
  },
  {
    // Overtime on a live broadcast: when a recording whose title has the
    // word starts, propose to end it 30 minutes later. The person decides in
    // the inbox; the word is meant to be edited.
    id: 'extendLiveRecording',
    category: 'timers',
    needs: ['recording.started', 'timer.change'],
    build: (t) => ({
      name: t('automation.templates.extendLiveRecording.name'),
      trigger: { event: 'recording.started', where: { name: { contains: t('automation.templates.extendLiveRecording.word') } } },
      conditions: [],
      actions: [{ plan: 'timer.change', input: { serviceReference: '$trigger.serviceReference', begin: '$trigger.begin', end: '$trigger.end', extendEnd: 1800 } }],
      stage: 'propose',
      limits: { perDay: 5, maxChanges: 1 },
    }),
  },
  {
    id: 'requestAvailable',
    category: 'library',
    needs: ['library.request_available'],
    build: (t) => ({
      name: t('automation.templates.requestAvailable.name'),
      trigger: { event: 'library.request_available' },
      conditions: [],
      actions: [{ notify: t('automation.templates.requestAvailable.text') }],
      stage: 'notify',
      limits: { perDay: 20, maxChanges: 1 },
    }),
  },
  {
    id: 'requestDeclined',
    category: 'library',
    needs: ['library.request_declined'],
    build: (t) => ({
      name: t('automation.templates.requestDeclined.name'),
      trigger: { event: 'library.request_declined' },
      conditions: [],
      actions: [{ notify: t('automation.templates.requestDeclined.text') }],
      stage: 'notify',
      limits: { perDay: 20, maxChanges: 1 },
    }),
  },
  {
    id: 'diskLow',
    category: 'box',
    needs: ['disk.low'],
    build: (t) => ({
      name: t('automation.templates.diskLow.name'),
      trigger: { event: 'disk.low' },
      conditions: [],
      actions: [{ notify: t('automation.templates.diskLow.text') }],
      stage: 'notify',
      limits: { perDay: 2, maxChanges: 1 },
    }),
  },
  {
    id: 'timerConflict',
    category: 'timers',
    needs: ['timer.conflict'],
    build: (t) => ({
      name: t('automation.templates.timerConflict.name'),
      trigger: { event: 'timer.conflict' },
      conditions: [],
      actions: [{ notify: t('automation.templates.timerConflict.text') }],
      stage: 'notify',
      limits: { perDay: 5, maxChanges: 1 },
    }),
  },
  {
    id: 'adsFound',
    category: 'recordings',
    needs: ['media.ads_found'],
    build: (t) => ({
      name: t('automation.templates.adsFound.name'),
      trigger: { event: 'media.ads_found' },
      conditions: [],
      actions: [{ notify: t('automation.templates.adsFound.text') }],
      stage: 'notify',
      limits: { ...notifyLimits },
    }),
  },
  {
    id: 'seriesMissing',
    category: 'timers',
    needs: ['series.missing_airing'],
    build: (t) => ({
      name: t('automation.templates.seriesMissing.name'),
      trigger: { event: 'series.missing_airing' },
      conditions: [],
      actions: [{ notify: t('automation.templates.seriesMissing.text') }],
      stage: 'notify',
      limits: { perDay: 5, maxChanges: 1 },
    }),
  },
  {
    id: 'serviceFailed',
    category: 'box',
    needs: ['service.failed'],
    build: (t) => ({
      name: t('automation.templates.serviceFailed.name'),
      trigger: { event: 'service.failed' },
      conditions: [],
      actions: [{ notify: t('automation.templates.serviceFailed.text') }],
      stage: 'notify',
      limits: { perDay: 5, maxChanges: 1 },
    }),
  },
  {
    id: 'updateFailed',
    category: 'box',
    needs: ['updates.failed'],
    build: (t) => ({
      name: t('automation.templates.updateFailed.name'),
      trigger: { event: 'updates.failed' },
      conditions: [],
      actions: [{ notify: t('automation.templates.updateFailed.text') }],
      stage: 'notify',
      limits: { perDay: 2, maxChanges: 1 },
    }),
  },
  {
    id: 'appCrashLoop',
    category: 'box',
    needs: ['app.crash_loop'],
    build: (t) => ({
      name: t('automation.templates.appCrashLoop.name'),
      trigger: { event: 'app.crash_loop' },
      conditions: [],
      actions: [{ notify: t('automation.templates.appCrashLoop.text') }],
      stage: 'notify',
      limits: { perDay: 5, maxChanges: 1 },
    }),
  },
  {
    id: 'dailyDiskCheck',
    category: 'box',
    needs: ['disk.free'],
    build: (t) => ({
      name: t('automation.templates.dailyDiskCheck.name'),
      trigger: { time: '08:00' },
      conditions: [{ read: 'disk.free', field: 'usedPercent', op: 'ge', value: 90, unit: '%' }],
      actions: [{ notify: t('automation.templates.dailyDiskCheck.text') }],
      stage: 'notify',
      limits: { perDay: 1, maxChanges: 1 },
    }),
  },
]

/** The available templates grouped by category, in the gallery's order; empty groups left out. */
export function templateGroups(catalog: RuleCapability[]): { category: TemplateCategory; templates: RuleTemplate[] }[] {
  const all = availableTemplates(catalog)
  return TEMPLATE_CATEGORIES.map((category) => ({ category, templates: all.filter((x) => x.category === category) })).filter((g) => g.templates.length > 0)
}

export function availableTemplates(catalog: RuleCapability[]): RuleTemplate[] {
  return TEMPLATES.filter((tpl) => tpl.needs.every((id) => byId(catalog, id)))
}

// The "when" and "then" lines of a rule, for the template gallery and the
// wizard's review: the sentence without the closing line about the stage.
export function templateSummary(rule: RuleDoc, catalog: RuleCapability[], t: Translate, locale = 'en', label: Labeller = (_id, fallback) => fallback, fieldName?: (name: string) => string): string[] {
  return ruleSentence(rule, catalog, t, locale, label, fieldName).slice(0, -1)
}

// A server refusal's path ("$.conditions[0].field") in the words of the form:
// "Condition 1", "Step 3", "When". An unknown path stays as it is.
export function issueWhere(path: string, t: (k: string, p?: Record<string, unknown>) => string): string {
  const m = /^\$\.(conditions|actions)\[(\d+)\]/.exec(path)
  if (m) return t(m[1] === 'conditions' ? 'automation.issue.condition' : 'automation.issue.step', { n: Number(m[2]) + 1 })
  // The form's own headings (R3-4-04): "When", "What may it do?" — not the
  // rule format's words "trigger" and "stage".
  const top = /^\$\.(trigger|name|limits|stage)\b/.exec(path)
  if (top) return t(`automation.form.${top[1] === 'trigger' ? 'when' : top[1]}`)
  return path
}
