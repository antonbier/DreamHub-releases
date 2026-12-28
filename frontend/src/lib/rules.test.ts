import { describe, expect, it } from 'vitest'
import en from '@/locales/en.json'
import { createI18n } from 'vue-i18n'
import { TEMPLATES, availableTemplates, opsFor, templateSummary, eventParams, inputFields, parseValue, readFields, issueWhere, ruleSentence, shownStage, touches } from './rules'
import type { RuleCapability, RuleDoc } from '@/api/types'

const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
const t = (k: string, p?: Record<string, unknown>) => i18n.global.t(k, p ?? {}) as string

const catalog: RuleCapability[] = [
  {
    id: 'recording.finished', kind: 'event', hub: 'timer', title: 'Recording finished', description: '',
    output: { type: 'object', properties: { name: { type: 'string' }, service: { type: 'string' } } },
  },
  {
    id: 'disk.free', kind: 'read', hub: 'media', title: 'Free disk space', description: '',
    output: { type: 'object', properties: { rows: { type: 'array', items: { type: 'object', properties: { usedPercent: { type: 'number' }, model: { type: 'string' } } } } } },
  },
  {
    id: 'timer.create', kind: 'plan', hub: 'timer', title: 'Create a timer', description: '',
    input: { type: 'object', required: ['name'], properties: { name: { type: 'string', maxLength: 80 }, begin: { type: 'integer' } } },
  },
]

const rule: RuleDoc = {
  name: 'x',
  trigger: { event: 'recording.finished', where: { service: { in: ['ZDF', 'RTL'] } } },
  conditions: [{ read: 'disk.free', field: 'usedPercent', op: 'lt', value: 90, unit: '%' }],
  actions: [{ plan: 'timer.create', input: { name: '$trigger.name' } }, { notify: 'done' }, { wait: 5 }],
  stage: 'propose',
  limits: { perDay: 3, maxChanges: 2 },
}

describe('rule helpers', () => {
  it('offers above/below only for numbers: a text such as "263.9 GB" cannot be compared that way', () => {
    expect(opsFor('number')).toContain('gt')
    expect(opsFor('integer')).toContain('le')
    for (const type of ['string', 'boolean', undefined] as const) {
      expect(opsFor(type)).toEqual(['eq', 'ne', 'in'])
    }
  })

  it('derives form fields from the schemas', () => {
    expect(eventParams(catalog[0]).map((f) => f.name)).toEqual(['name', 'service'])
    expect(readFields(catalog[1]).map((f) => f.name)).toEqual(['model', 'usedPercent'])
    const inputs = inputFields(catalog[2])
    expect(inputs.find((f) => f.name === 'name')?.required).toBe(true)
    expect(inputs.find((f) => f.name === 'begin')?.type).toBe('integer')
  })

  it('parses typed values and leaves references and empty text alone', () => {
    expect(parseValue('12', 'integer')).toBe(12)
    expect(parseValue('$trigger.begin', 'integer')).toBe('$trigger.begin')
    expect(parseValue('  ', 'string')).toBeUndefined()
    expect(parseValue('true', 'boolean')).toBe(true)
    expect(parseValue('[1,2]', 'array')).toEqual([1, 2])
  })

  it('restates a rule as plain lines, ending with what the stage means', () => {
    const lines = ruleSentence(rule, catalog, t)
    expect(lines[0]).toBe('When “Recording finished” happens and service one of ZDF, RTL')
    expect(lines[1]).toBe('only if Free disk space: usedPercent is below 90 %')
    expect(lines[2]).toBe('then prepare “Create a timer”')
    expect(lines[3]).toBe('and tell you “done”')
    expect(lines[4]).toBe('and wait 5 seconds')
    expect(lines[5]).toBe('It leaves a proposal for you to apply.')
  })

  it('shows a reference to the event as a placeholder in the sentence', () => {
    const lines = ruleSentence({ ...rule, conditions: [], actions: [{ notify: 'Done: $trigger.name' }] }, catalog, t)
    expect(lines[1]).toBe('then tell you “Done: ‹name›”')
  })

  it('names the placeholder as the insert buttons do', () => {
    const lines = ruleSentence({ ...rule, conditions: [], actions: [{ notify: 'Done: $trigger.name ($trigger.service)' }] }, catalog, t, 'en', undefined, (n) => ({ name: 'Title', service: 'Channel' })[n] ?? n)
    expect(lines[1]).toBe('then tell you “Done: ‹Title› (‹Channel›)”')
  })

  it('uses the field labels of the UI, not the field ids', () => {
    const names: Record<string, string> = { usedPercent: 'Used (%)', service: 'Channel' }
    const lines = ruleSentence(rule, catalog, t, 'en', undefined, (n) => names[n] ?? n)
    expect(lines[0]).toBe('When “Recording finished” happens and Channel one of ZDF, RTL')
    expect(lines[1]).toBe('only if Free disk space: Used (%) is below 90 %')
  })

  it('says "nothing chosen yet" for an empty rule and does not invent a notify step', () => {
    const empty: RuleDoc = { name: '', trigger: {}, conditions: [], actions: [{ notify: '' }], stage: 'propose', limits: { perDay: 1, maxChanges: 1 } }
    expect(ruleSentence(empty, catalog, t)).toEqual(['Nothing chosen yet.', 'It only tells you; nothing else happens.'])
  })

  it('does not promise a proposal from a rule that prepares nothing', () => {
    const tellOnly: RuleDoc = { ...rule, conditions: [], actions: [{ notify: 'hi' }], stage: 'propose' }
    expect(ruleSentence(tellOnly, catalog, t).at(-1)).toBe('It only tells you; nothing else happens.')
  })

  it('names a time trigger and lists what a rule can touch', () => {
    const lines = ruleSentence({ ...rule, trigger: { time: '03:00' }, conditions: [], actions: [{ notify: 'hi' }], stage: 'notify' }, catalog, t)
    expect(lines).toEqual(['Every day at 03:00', 'then tell you “hi”', 'It only tells you; nothing else happens.'])
    expect(touches(rule, catalog)).toEqual(['Create a timer'])
  })

  it('offers a template only when the catalog has what it needs', () => {
    expect(availableTemplates(catalog).map((x) => x.id)).toEqual(['recordingFinished', 'dailyDiskCheck'])
    const tpl = availableTemplates(catalog)[0].build(t)
    expect(tpl.stage).toBe('notify')
    expect(tpl.actions[0].notify).toContain('$trigger.name')
  })

  it('ships templates for the events and a daily check, each safe by default', () => {
    expect(TEMPLATES.map((x) => x.id)).toEqual([
      'recordingFinished', 'renameAfterRecording', 'moveAfterRecording', 'extendLiveRecording', 'requestAvailable', 'requestDeclined', 'diskLow', 'timerConflict', 'adsFound', 'seriesMissing', 'serviceFailed', 'updateFailed', 'appCrashLoop', 'dailyDiskCheck',
    ])
    for (const tpl of TEMPLATES) {
      const r = tpl.build(t)
      // Nothing a template builds changes anything or runs by itself: it
      // tells, or it leaves a proposal for the person to apply.
      const plans = r.actions.filter((a) => a.plan !== undefined)
      expect(r.stage).toBe(plans.length > 0 ? 'propose' : 'notify')
      expect(r.actions.every((a) => a.notify !== undefined || a.plan !== undefined)).toBe(true)
      expect(r.limits.perDay).toBeGreaterThan(0)
      expect(r.name).not.toBe('')
    }
  })

  it('only references event values the event really carries', () => {
    const events: Record<string, string[]> = {
      'recording.finished': ['name', 'service', 'path'], 'recording.started': ['name', 'service', 'serviceReference', 'begin', 'end'], 'library.request_available': ['title', 'kind', 'tmdb'], 'library.request_declined': ['title', 'kind', 'tmdb'], 'disk.low': ['model', 'percent'], 'timer.conflict': ['name', 'service', 'begin'],
      'media.ads_found': ['name', 'count', 'minutes', 'folder'], 'series.missing_airing': ['series', 'code', 'title', 'service', 'start'],
      'service.failed': ['name', 'unit'], 'updates.failed': ['name', 'reason'], 'app.crash_loop': ['appId', 'name'],
    }
    for (const tpl of TEMPLATES) {
      const r = tpl.build(t)
      const carried = events[r.trigger.event ?? ''] ?? []
      for (const a of r.actions) {
        const texts = [a.notify ?? '', ...Object.values(a.input ?? {}).filter((v): v is string => typeof v === 'string')]
        for (const text of texts) for (const m of text.matchAll(/\$trigger\.([A-Za-z0-9_]+)/g)) expect(carried).toContain(m[1])
      }
    }
  })

  it('proposes the rename of the recording that just finished (RENAME_PLAN.md, R8)', () => {
    const withRename: RuleCapability[] = [
      ...catalog,
      { id: 'recordings.rename', kind: 'plan', hub: 'media', title: 'Plan renaming recordings', description: '', input: { type: 'object', properties: { path: { type: 'string', maxLength: 1024 } } } },
    ]
    expect(availableTemplates(catalog).map((x) => x.id)).not.toContain('renameAfterRecording')
    expect(availableTemplates(withRename).map((x) => x.id)).toContain('renameAfterRecording')
    const r = TEMPLATES.find((x) => x.id === 'renameAfterRecording')!.build(t)
    expect(r.trigger).toEqual({ event: 'recording.finished', where: { path: { contains: '.ts' } } })
    expect(r.actions).toEqual([{ plan: 'recordings.rename', input: { path: '$trigger.path' } }])
    expect(r.stage).toBe('propose')
  })

  it('builds the daily check as a time trigger with one condition', () => {
    const r = TEMPLATES.find((x) => x.id === 'dailyDiskCheck')!.build(t)
    expect(r.trigger).toEqual({ time: '08:00' })
    expect(r.conditions).toEqual([{ read: 'disk.free', field: 'usedPercent', op: 'ge', value: 90, unit: '%' }])
  })

  it('describes the template as short when/then lines for the gallery', () => {
    const lines = templateSummary(TEMPLATES[0].build(t), catalog, t)
    expect(lines).toHaveLength(2)
    expect(lines[0]).toBe('When “Recording finished” happens')
  })

  it('shows a "propose" rule with no plan step as it works: it only tells', () => {
    expect(shownStage({ stage: 'propose', actions: [{ notify: 'x' }] })).toBe('notify')
    expect(shownStage({ stage: 'propose', actions: [{ plan: { capability: 'timer.create', input: {} } } as never] })).toBe('propose')
    expect(shownStage({ stage: 'run', actions: [{ notify: 'x' }] })).toBe('run')
  })

  it('names the place of a server refusal in the form\'s words', () => {
    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
    const t = (k: string, p?: Record<string, unknown>) => i18n.global.t(k, p ?? {}) as string
    expect(issueWhere('$.conditions[0].field', t)).toBe('Condition 1')
    expect(issueWhere('$.actions[2].plan.input', t)).toBe('Step 3')
    expect(issueWhere('$.trigger.event', t)).toBe(en.automation.form.when)
    expect(issueWhere('$.stage', t)).toBe(en.automation.form.stage)
    expect(issueWhere('$.something.else', t)).toBe('$.something.else')
  })
})
