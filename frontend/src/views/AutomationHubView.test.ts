import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { routeLocationKey, routerKey } from 'vue-router'
import { reactive } from 'vue'
import { createPinia } from 'pinia'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import AutomationHubView from './AutomationHubView.vue'

const { FakeApiError, state } = vi.hoisted(() => ({
  FakeApiError: class extends Error {
    constructor(
      public status: number,
      public code: string,
      message = '',
      public requestId?: string,
      public details?: unknown,
    ) {
      super(message || code)
    }
  },
  state: { envelope: null as unknown, confirmed: [] as unknown[], confirmError: '' as string, canManage: true, rules: [] as unknown[], saved: [] as unknown[], enabled: [] as unknown[], stages: [] as unknown[], reject: null as null | { code: string; details: unknown } },
}))

const catalog = [
  { id: 'recording.finished', kind: 'event', hub: 'timer', title: 'Recording finished', description: 'A recording is done.', output: { type: 'object', properties: { name: { type: 'string' }, service: { type: 'string' } } } },
  { id: 'disk.low', kind: 'event', hub: 'media', title: 'Disk almost full', description: '', output: { type: 'object', properties: { model: { type: 'string' } } } },
  { id: 'disk.free', kind: 'read', hub: 'media', title: 'Free disk space', description: '', output: { type: 'object', properties: { rows: { type: 'array', items: { type: 'object', properties: { usedPercent: { type: 'number' } } } } } } },
  { id: 'extension.list', kind: 'read', hub: 'apps', title: 'List declarative extensions', description: '', output: { type: 'object', properties: { rows: { type: 'array', items: { type: 'object', properties: { id: { type: 'string' } } } } } } },
  { id: 'timer.create', kind: 'plan', hub: 'timer', title: 'Create a timer', description: '', input: { type: 'object', required: ['name'], properties: { name: { type: 'string', maxLength: 80 } } } },
]

const stored = (over: Record<string, unknown> = {}) => ({
  id: 1,
  rule: {
    name: 'Tell me',
    trigger: { event: 'recording.finished' },
    conditions: [],
    actions: [{ notify: 'Done: $trigger.name' }],
    stage: 'propose',
    limits: { perDay: 5, maxChanges: 2 },
  },
  enabled: true,
  failures: 0,
  createdAt: '2026-10-26T10:00:00Z',
  updatedAt: '2026-10-26T10:00:00Z',
  runsToday: 2,
  lastRun: { id: 9, at: '2026-10-27T08:00:00Z', result: 'proposed', changes: 0 },
  ...over,
})

vi.mock('@/api/client', () => ({
  ApiError: FakeApiError,
  api: {
    rules: {
      catalog: async () => ({ capabilities: catalog }),
      list: async () => ({ rules: state.rules }),
      runs: async () => ({ runs: [{ id: 9, at: '2026-10-27T08:00:00Z', result: 'proposed', changes: 0 }] }),
      dryRunDraft: async (rule: unknown) => {
        if (state.reject) throw new FakeApiError(422, state.reject.code, 'bad', undefined, state.reject.details)
        state.saved.push({ dry: rule })
        return { matched: 1, conditionsHold: true, wouldTrigger: true, events: [{ at: '2026-10-27T08:00:00Z', matched: true, params: { name: 'Film' } }] }
      },
      create: async (rule: unknown) => {
        state.saved.push({ create: rule })
        return { rule: stored() }
      },
      setEnabled: async (id: number, enabled: boolean) => {
        state.enabled.push({ id, enabled })
        return { rule: stored({ enabled, pausedReason: enabled ? '' : 'paused by a person' }) }
      },
      envelope: async () => state.envelope,
      confirmRun: async (id: number, hash: string, pin?: string) => {
        if (state.confirmError) throw new FakeApiError(409, state.confirmError)
        state.confirmed.push({ id, hash, pin })
        return { rule: stored({ rule: { ...stored().rule, stage: 'run' } }) }
      },
      setStage: async (id: number, stage: string) => {
        state.stages.push({ id, stage })
        return { rule: stored() }
      },
    },
  },
}))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => state.canManage }) }))
vi.mock('@/composables/useDisplayTimeZone', async () => {
  const { ref } = await import('vue')
  return { useDisplayTimeZone: () => ({ timeZone: ref('Europe/Berlin') }) }
})

// a rule that prepares a change: the only kind that can run by itself
const planRule = () => stored({ rule: { ...stored().rule, actions: [{ plan: 'timer.create', input: { name: 'Film' } }] } })

const envelopeView = (over: Record<string, unknown> = {}) => ({
  hash: 'abc123',
  confirmed: false,
  runEnabled: false,
  issues: [],
  envelope: {
    rule: { ...stored().rule, stage: 'run', actions: [{ plan: 'timer.create', input: { name: 'Film' } }] },
    capabilities: [{ id: 'timer.create', title: 'Create a timer', types: ['timer.create'], perm: 'timers.plan' }],
    ceilings: { perDay: 5, maxChanges: 2, maxItems: 2, perHour: 4, minIntervalSeconds: 300, extensionPerHour: 6, extensionPerDay: 24 },
  },
  ...over,
})

// The address the page sees; `replace` drops what the page asked to change, like the router does.
let route = reactive<{ query: Record<string, string> }>({ query: {} })
const replace = vi.fn(async (to: { query: Record<string, string> }) => {
  route.query = to.query
})

async function mountView(attach = false, query: Record<string, string> = {}) {
  route = reactive({ query })
  replace.mockClear()
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(AutomationHubView, { attachTo: attach ? document.body : undefined, global: { plugins: [i18n, createPinia()], provide: { [routeLocationKey as symbol]: route, [routerKey as symbol]: { replace } }, stubs: { RouterLink: { props: ['to'], template: '<a :href="`${to.path}?tab=${to.query.tab}`"><slot /></a>' } } } })
  await flushPromises()
  return w
}
const button = (w: ReturnType<typeof mount>, label: string) => w.findAll('button').find((b) => b.text().includes(label))!

const next = async (w: ReturnType<typeof mount>) => {
  await w.find('[data-test="wizard-next"]').trigger('click')
  await flushPromises()
}

describe('AutomationHub', () => {
  beforeEach(() => {
    state.canManage = true
    state.rules = [stored()]
    state.saved = []
    state.enabled = []
    state.stages = []
    state.reject = null
    state.confirmed = []
    state.confirmError = ''
    state.envelope = envelopeView()
    localStorage.clear()
  })

  it('has no axe-core violations', async () => {
    const w = await mountView()
    expect(await axeViolations(w.element)).toEqual([])
  })

  it('lists rules in words with stage, last run and runs today', async () => {
    const w = await mountView()
    expect(w.text()).toContain('Tell me')
    expect(w.find('[data-test="stage"]').text()).toBe('Only tell me')
    expect(w.text()).toContain('When “Recording finished” happens')
    expect(w.text()).toContain('then tell you “Done: ‹Title›”')
    expect(w.text()).toContain('Last run: Left a proposal')
    expect(w.text()).toContain('Runs today: 2 of 5')
  })

  it('explains the three stages while there is no rule, and remembers what the person chose', async () => {
    state.rules = []
    const w = await mountView()
    expect(w.text()).toContain('Only tell me')
    expect(w.text()).toContain('applies changes automatically')
    await button(w, 'Hide').trigger('click')
    expect(localStorage.getItem('dreamhub.automation.introHidden')).toBe('1')
    expect(w.text()).not.toContain('applies changes automatically')
  })

  it('keeps the intro folded once there are rules, so they are not pushed down', async () => {
    const w = await mountView()
    expect(w.text()).not.toContain('applies changes automatically')
    await button(w, 'Show').trigger('click')
    expect(w.text()).toContain('applies changes automatically')
    expect(localStorage.getItem('dreamhub.automation.introHidden')).toBe('0')
  })

  it('names each rule on its buttons for screen readers', async () => {
    const w = await mountView()
    const labels = w.findAll('button, input[role="switch"]').map((b) => b.attributes('aria-label')).filter(Boolean)
    expect(labels).toContain('Open “Tell me”')
    expect(labels).toContain('Active: “Tell me”')
  })

  it('pauses a rule and lowers its stage with one click each', async () => {
    const w = await mountView()
    await w.find('input[role="switch"]').setValue(false)
    await flushPromises()
    expect(state.enabled).toEqual([{ id: 1, enabled: false }])
    expect(w.text()).toContain('Paused by you.')
    await button(w, 'Only tell me').trigger('click')
    await flushPromises()
    expect(state.stages).toEqual([{ id: 1, stage: 'notify' }])
  })

  it('shows nothing but a notice to a profile without the permission', async () => {
    state.canManage = false
    const w = await mountView()
    expect(w.text()).toContain('managed by an administrator')
    expect(w.text()).not.toContain('Tell me')
  })

  it('lists the templates as cards with what they do, in words', async () => {
    const w = await mountView()
    const card = w.find('[data-test="tpl-recordingFinished"]')
    expect(card.text()).toContain('Message me when a recording finishes')
    expect(card.text()).toContain('When “Recording finished” happens')
    expect(card.text()).toContain('then tell you')
    // Only templates the catalog can serve are offered.
    expect(w.find('[data-test="tpl-diskLow"]').exists()).toBe(true)
    expect(w.find('[data-test="tpl-serviceFailed"]').exists()).toBe(false)
    expect(w.find('[data-test="tpl-dailyDiskCheck"]').text()).toContain('Every day at 08:00')
  })

  // W31: a Help example works on the page it points to, not only after a reload.
  it('opens the wizard when the template link arrives while the page is open, and consumes the link', async () => {
    const w = await mountView()
    expect(w.find('[data-test="wizard-steps"]').exists()).toBe(false)
    route.query = { template: 'recordingFinished' }
    await flushPromises()
    expect(w.find('[data-test="wizard-steps"]').exists()).toBe(true)
    expect(replace).toHaveBeenCalledWith({ query: {} })
  })

  it('opens the wizard on arrival with the template in the address', async () => {
    const w = await mountView(false, { template: 'diskLow' })
    expect(w.find('[data-test="wizard-steps"]').exists()).toBe(true)
  })

  it('does not replace a rule that is being written, and says so', async () => {
    const w = await mountView()
    await w.find('[data-test="tpl-recordingFinished"]').trigger('click')
    expect(w.find('[data-test="wizard-steps"]').exists()).toBe(true)
    route.query = { template: 'diskLow' }
    await flushPromises()
    expect(w.text()).toContain('A rule is open right now.')
    expect(w.find('[data-test="wizard-steps"]').exists()).toBe(true)
  })

  it('creates a rule from a template through the guided steps, and only after the review', async () => {
    state.rules = []
    const w = await mountView()
    expect(w.text()).toContain('No automations yet')
    await w.find('[data-test="tpl-recordingFinished"]').trigger('click')
    await flushPromises()
    const steps = w.find('[data-test="wizard-steps"]')
    expect(steps.text()).toContain('When')
    expect(steps.text()).toContain('Then')
    expect(steps.text()).toContain('Review')
    expect(steps.find('[aria-current="step"]').text()).toContain('When')
    expect(w.find('[data-test="sentence-live"]').text()).toContain('It only tells you')
    expect(w.find('#rule-name').element).toHaveProperty('value', 'Message me when a recording finishes')

    await next(w)
    expect(steps.find('[aria-current="step"]').text()).toContain('Then')
    await w.find('form').trigger('submit')
    await flushPromises()
    // Checked on the server, restated beside the dry run, nothing stored yet.
    expect(w.text()).toContain('Nothing is saved yet')
    expect(w.text()).toContain('It would run now.')
    expect(w.find('[data-test="wizard-steps"] [aria-current="step"]').text()).toContain('Review')
    expect(state.saved.some((s) => 'create' in (s as object))).toBe(false)

    await button(w, 'Save automation').trigger('click')
    await flushPromises()
    const created = (state.saved.find((s) => 'create' in (s as object)) as { create: { stage: string; trigger: unknown } }).create
    expect(created.stage).toBe('notify')
    expect(created.trigger).toEqual({ event: 'recording.finished' })
  })

  it('shows the same sentence in the review as the list shows for the stored rule', async () => {
    const w = await mountView()
    await w.find('[data-test="tpl-recordingFinished"]').trigger('click')
    await flushPromises()
    await next(w)
    await w.find('form').trigger('submit')
    await flushPromises()
    const review = w.findAll('[data-test="sentence"] li').map((l) => l.text())
    expect(review[0]).toBe('When “Recording finished” happens')
    expect(review[1]).toContain('then tell you “Recording finished: ‹Title› (‹Channel›)”')
    await button(w, 'Save automation').trigger('click')
    await flushPromises()
    // The list renders the stored rule (the mock returns its own fixture); the
    // sentence builder is the same one, so the words follow the rule, not the page.
    expect(w.text()).toContain('When “Recording finished” happens')
  })

  it('starts empty and does not let you leave the first step without a trigger', async () => {
    const w = await mountView()
    await button(w, 'New automation').trigger('click')
    await next(w)
    expect(w.find('[data-test="wizard-error"]').text()).toContain('Choose when')
    expect(w.find('[data-test="wizard-steps"] [aria-current="step"]').text()).toContain('When')
    await w.find('#rule-event').setValue('disk.low')
    await next(w)
    expect(w.find('[data-test="wizard-error"]').exists()).toBe(false)
    expect(w.find('[data-test="wizard-steps"] [aria-current="step"]').text()).toContain('Then')
    // Back keeps what was entered.
    await w.find('[data-test="wizard-back"]').trigger('click')
    expect(w.find('#rule-event').element).toHaveProperty('value', 'disk.low')
  })

  it('says in words that a name and the message are missing, before the server answers with "$.name"', async () => {
    const w = await mountView()
    await button(w, 'New automation').trigger('click')
    await w.find('#rule-event').setValue('disk.low')
    await next(w)
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(w.text()).toContain('Give the automation a name.')
    expect(w.text()).not.toContain('$.')
    expect(state.saved).toEqual([])
    await w.find('#rule-name').setValue('Disk')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(w.text()).toContain('Write the message it should send you')
    expect(state.saved).toEqual([])
  })

  it('explains each step and shows the sentence while you build', async () => {
    const w = await mountView()
    await button(w, 'New automation').trigger('click')
    expect(w.find('[data-test="step-help"]').text()).toContain('Choose when the rule should run')
    await w.find('#rule-event').setValue('recording.finished')
    expect(w.find('[data-test="sentence-live"]').text()).toContain('When “Recording finished” happens')
    await next(w)
    expect(w.find('[data-test="step-help"]').text()).toContain('Choose what DreamHub should do')
  })

  it('opens a saved rule as one plain form, not as a wizard', async () => {
    const w = await mountView()
    await button(w, 'Open').trigger('click')
    expect(w.find('[data-test="wizard-steps"]').exists()).toBe(false)
    expect(w.find('[data-test="wizard-next"]').exists()).toBe(false)
    expect(button(w, 'Review and save')).toBeTruthy()
  })

  it('does not pin maxItems to the old maxChanges when the limit is raised in the form', async () => {
    // The server stores maxItems (it defaults to maxChanges); the form has no
    // field for it, so resending it would keep the old, lower ceiling.
    state.rules = [stored({ rule: { ...stored().rule, actions: [{ plan: 'timer.create', input: {} }], limits: { perDay: 5, maxChanges: 2, maxItems: 2 } } })]
    const w = await mountView()
    await button(w, 'Open').trigger('click')
    const inputs = w.findAll('input[type="number"]')
    await inputs[1].setValue(10)
    await w.find('form').trigger('submit')
    await flushPromises()
    const sent = (state.saved.find((s) => 'dry' in (s as object)) as { dry: { limits: Record<string, number> } }).dry
    expect(sent.limits.maxChanges).toBe(10)
    expect(sent.limits.maxItems).toBeUndefined()
  })

  it('offers a fixed choice as a list and yes/no as a box in a prepared change', async () => {
    const rename = { id: 'recordings.rename', kind: 'plan', hub: 'media', title: 'Plan renaming recordings', description: '', input: { type: 'object', properties: { path: { type: 'string', maxLength: 1024 }, source: { type: 'string', enum: ['metadata', 'tmdb'] }, folders: { type: 'boolean' } } } }
    catalog.push(rename as unknown as (typeof catalog)[number])
    try {
      state.rules = [stored({ rule: { ...stored().rule, actions: [{ plan: 'recordings.rename', input: { path: '$trigger.path' } }] } })]
      const w = await mountView()
      await button(w, 'Open').trigger('click')
      const source = w.find('select#a0-source')
      expect(source.findAll('option').map((o) => o.text())).toEqual(['by default', "the recording's details", 'TMDB (needs a key)'])
      await source.setValue('tmdb')
      await w.find('input#a0-folders[type="checkbox"]').setValue(true)
      // A value taken from the event stays a reference in a text field.
      expect((w.find('input#a0-path').element as HTMLInputElement).value).toBe('$trigger.path')
      await w.find('form').trigger('submit')
      await flushPromises()
      const sent = (state.saved.find((s) => 'dry' in (s as object)) as { dry: { actions: { input: Record<string, unknown> }[] } }).dry
      expect(sent.actions[0].input).toEqual({ path: '$trigger.path', source: 'tmdb', folders: true })
    } finally {
      catalog.pop()
    }
  })

  it('keeps a deliberately lower maxItems when the form is saved', async () => {
    state.rules = [stored({ rule: { ...stored().rule, actions: [{ plan: 'timer.create', input: {} }], limits: { perDay: 5, maxChanges: 10, maxItems: 3 } } })]
    const w = await mountView()
    await button(w, 'Open').trigger('click')
    await w.find('form').trigger('submit')
    await flushPromises()
    const sent = (state.saved.find((s) => 'dry' in (s as object)) as { dry: { limits: Record<string, number> } }).dry
    expect(sent.limits.maxItems).toBe(3)
  })

  it('points to the assistant for describing a rule in words', async () => {
    const w = await mountView()
    expect(w.find('[data-test="describe-assistant"]').attributes('href')).toContain('tab=assistant')
  })

  it('shows the server’s reasons when a rule is refused and keeps the form', async () => {
    const w = await mountView()
    await button(w, 'New automation').trigger('click')
    state.reject = { code: 'invalid_rule', details: { issues: [{ path: '$.trigger.event', message: 'unknown event' }] } }
    await w.find('#rule-event').setValue('disk.low')
    await next(w)
    await w.find('#rule-name').setValue('Broken')
    await w.find('input[aria-label="Message (row 1)"]').setValue('Disk full')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(w.text()).toContain('When: unknown event')
    expect(w.text()).not.toContain('Nothing is saved yet')
    expect(w.find('form').exists()).toBe(true)
  })

  it('offers the run stage only for a saved rule, and only through its own view', async () => {
    const w = await mountView()
    await button(w, 'New automation').trigger('click')
    const run = w.find('[data-test="stage-run"]')
    expect(run.exists()).toBe(true)
    expect(run.attributes('disabled')).toBeDefined()
    expect(w.text()).toContain('Save the rule first')
    // The form's stage choice never becomes "run": saving cannot reach it.
    expect(w.findAll('input[type="radio"][value="notify"], input[type="radio"][value="propose"]')).toHaveLength(2)
  })

  it('shows the whole envelope and confirms exactly the hash it showed, with the PIN', async () => {
    state.rules = [planRule()]
    const w = await mountView()
    await button(w, 'Open').trigger('click')
    await w.find('[data-test="stage-run"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="env-caps"]').text()).toContain('Create a timer')
    expect(w.find('[data-test="env-caps"]').text()).toContain('create a timer')
    expect(w.find('[data-test="env-bounds"]').text()).toContain('At most 5 runs a day.')
    expect(w.find('[data-test="env-bounds"]').text()).toContain('At most 4 runs an hour.')
    expect(w.find('[data-test="env-bounds"]').text()).toContain('At least 5 minutes')
    expect(w.find('[data-test="env-stops"]').text()).toContain('first failed run pauses the rule')
    expect(w.find('[data-test="env-switch-off"]').exists()).toBe(true)

    // Nothing happens until the person has ticked the acknowledgement.
    const confirm = w.find('[data-test="env-confirm"]')
    expect(confirm.attributes('disabled')).toBeDefined()
    await w.find('[data-test="env-understood"]').setValue(true)
    await w.find('#env-pin').setValue('1234')
    await confirm.trigger('click')
    await flushPromises()
    expect(state.confirmed).toEqual([{ id: 1, hash: 'abc123', pin: '1234' }])
  })

  it('still shows the envelope when the server sends no issues list (null)', async () => {
    state.rules = [planRule()]
    state.envelope = envelopeView({ issues: null })
    const w = await mountView()
    await button(w, 'Open').trigger('click')
    await w.find('[data-test="stage-run"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="env-caps"]').exists()).toBe(true)
    expect(w.find('[data-test="env-confirm"]').exists()).toBe(true)
  })

  it('says why a rule cannot run by itself and offers no confirm button', async () => {
    state.rules = [planRule()]
    state.envelope = envelopeView({ issues: [{ path: '$.actions[0]', message: 'adscan.run is not marked safe to run on its own' }] })
    const w = await mountView()
    await button(w, 'Open').trigger('click')
    await w.find('[data-test="stage-run"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="env-issues"]').text()).toContain('is not marked safe to run on its own')
    expect(w.find('[data-test="env-confirm"]').exists()).toBe(false)
    expect(w.find('[data-test="env-caps"]').exists()).toBe(false)
  })

  it('reloads and asks again when the rule changed while it was open', async () => {
    state.rules = [planRule()]
    state.confirmError = 'envelope_changed'
    const w = await mountView()
    await button(w, 'Open').trigger('click')
    await w.find('[data-test="stage-run"]').trigger('click')
    await flushPromises()
    await w.find('[data-test="env-understood"]').setValue(true)
    await w.find('[data-test="env-confirm"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('changed while you were reading')
    expect((w.find('[data-test="env-understood"]').element as HTMLInputElement).checked).toBe(false)
    expect(state.confirmed).toEqual([])
  })

  it('lowers a rule that runs by itself with one click', async () => {
    state.rules = [stored({ rule: { ...stored().rule, stage: 'run' } })]
    const w = await mountView()
    expect(w.find('[data-test="stage"]').text()).toBe('Run by itself')
    // The link names where it goes: a proposal, not "Only tell me".
    expect(w.find('[data-test="lower-run"]').text()).toBe('Leave a proposal instead')
    await w.find('[data-test="lower-run"]').trigger('click')
    await flushPromises()
    expect(state.stages).toEqual([{ id: 1, stage: 'propose' }])
  })

  it('does not offer the run stage for a rule that only tells', async () => {
    const w = await mountView()
    await button(w, 'Open').trigger('click')
    expect(w.find('[data-test="stage-run"]').attributes('disabled')).toBeDefined()
    expect(w.text()).toContain('cannot run by itself')
  })

  it('shows the rule number in the list and in the envelope', async () => {
    state.rules = [planRule()]
    const w = await mountView()
    expect(w.find('[data-test="number"]').text()).toBe('Automation #1')
    await button(w, 'Open').trigger('click')
    await w.find('[data-test="stage-run"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="env-number"]').text()).toBe('Automation #1')
  })

  it('says what happened after a save, where the list is', async () => {
    state.rules = []
    const w = await mountView()
    await w.find('[data-test="tpl-recordingFinished"]').trigger('click')
    await next(w)
    await w.find('form').trigger('submit')
    await flushPromises()
    await button(w, 'Save automation').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="notice"]').text()).toContain('Saved “')
  })

  it('offers no extension or rule reads as a condition source, and numbers the rows of a condition', async () => {
    const w = await mountView()
    await button(w, 'New automation').trigger('click')
    await button(w, 'Add a condition').trigger('click')
    const source = w.find('select[aria-label="Value (row 1)"]')
    expect(source.exists()).toBe(true)
    expect(source.text()).toContain('Free disk space')
    expect(source.text()).not.toContain('List declarative extensions')
    expect(w.find('button[aria-label="Remove (row 1)"]').exists()).toBe(true)
  })

  it('announces the guided step and offers a jump to the history of a saved rule', async () => {
    const w = await mountView()
    await w.find('[data-test="tpl-recordingFinished"]').trigger('click')
    expect(w.find('[data-test="step-live"]').text()).toBe('Step 1 of 3: When')
    await next(w)
    expect(w.find('[data-test="step-live"]').text()).toBe('Step 2 of 3: Then')
    await button(w, 'All automations').trigger('click')
    await button(w, 'Open').trigger('click')
    expect(w.find('[data-test="to-history"]').exists()).toBe(true)
    expect(w.find('[data-test="step-live"]').exists()).toBe(false)
  })

  it('puts the focus on the wizard heading, and back on New automation when leaving (F-075)', async () => {
    const w = await mountView(true)
    await button(w, 'New automation').trigger('click')
    await flushPromises()
    expect(document.activeElement?.tagName).toBe('H2')
    expect(document.activeElement?.textContent).toContain('New automation')
    await button(w, 'All automations').trigger('click')
    await flushPromises()
    expect((document.activeElement as HTMLElement).dataset.focusKey).toBe('new')
    w.unmount()
  })
})
