import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createPinia } from 'pinia'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import ProposalsTab from './ProposalsTab.vue'

const { FakeApiError } = vi.hoisted(() => ({
  FakeApiError: class extends Error {
    constructor(
      public status: number,
      public code: string,
    ) {
      super(code)
    }
  },
}))

let proposals: unknown[] = []
let listGate: Promise<void> | null = null
let review: unknown
let pinRequired = false
const applied: string[] = []
const discarded: number[] = []
const confirmed: number[] = []
const opened: { id: number; pin?: string }[] = []

vi.mock('@/api/client', () => ({
  ApiError: FakeApiError,
  api: {
    rules: {
      list: async () => ({ rules: [{ id: 7, rule: { name: 'Nightly check' } }] }),
      catalog: async () => ({ capabilities: [{ id: 'recording.finished', kind: 'event', hub: 'media', title: 'A recording finished', description: '', output: { type: 'object', properties: { name: { type: 'string' } } } }] }),
    },
    proposals: {
      list: async () => {
        if (listGate) await listGate
        return { proposals }
      },
      open: async (id: number, pin?: string) => {
        opened.push({ id, pin })
        if (pinRequired && !pin) throw new FakeApiError(403, 'pin_required')
        return review
      },
      confirmRule: async (id: number) => {
        confirmed.push(id)
        proposals = []
        return { rule: { id: 1 } }
      },
      discard: async (id: number) => {
        discarded.push(id)
        proposals = []
      },
    },
    plans: {
      apply: async (id: string) => {
        applied.push(id)
        proposals = []
        return { planId: id, action: 'x' }
      },
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'Europe/Berlin' } }) }))

const proposal = {
  id: 7,
  origin: 'Claude Code',
  capability: 'timer.create',
  input: {},
  reason: 'You like <b>this</b> series',
  createdAt: '2026-10-26T10:00:00Z',
  expiresAt: '2026-11-02T10:00:00Z',
}

async function mountTab(attach = false) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(ProposalsTab, { attachTo: attach ? document.body : undefined, global: { plugins: [i18n, createPinia()], stubs: { RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } } })
  await flushPromises()
  return w
}
const button = (w: ReturnType<typeof mount>, label: string) => w.findAll('button').find((b) => b.text() === label)!

describe('Proposals tab', () => {
  beforeEach(() => {
    applied.length = 0
    discarded.length = 0
    confirmed.length = 0
    opened.length = 0
    pinRequired = false
    listGate = null
    proposals = [proposal]
    review = {
      proposal,
      plan: { id: 'plan-1', action: 'timer.create', createdAt: '', expiresAt: '', warnings: [], changes: [{ type: 'timer.create', after: { name: 'Via the tab', begin: 1 } }] },
    }
  })

  it('has no axe-core violations', async () => {
    const w = await mountTab()
    expect(await axeViolations(w.element)).toEqual([])
  })

  it('names each card by its subject, for people and for screen readers', async () => {
    proposals = [
      { ...proposal, id: 1, input: { name: 'Tagesschau' } },
      { ...proposal, id: 2, input: { name: 'Tatort' } },
    ]
    const w = await mountTab()
    expect(w.findAll('[data-test="subject"]').map((x) => x.text())).toEqual(['Tagesschau', 'Tatort'])
    expect(w.findAll('button').map((b) => b.attributes('aria-label')).filter(Boolean)).toContain('Review: Tatort')
  })

  it('moves the keyboard focus to the result line when the card leaves the list', async () => {
    const w = await mountTab(true)
    await button(w, 'Review').trigger('click')
    await flushPromises()
    await button(w, 'Apply').trigger('click')
    await flushPromises()
    expect(document.activeElement?.getAttribute('data-test')).toBe('done')
    w.unmount()
  })

  it('shows the empty state', async () => {
    proposals = []
    const w = await mountTab()
    expect(w.text()).toContain('No open proposals')
  })

  it('shows origin and reason as plain text', async () => {
    const w = await mountTab()
    expect(w.text()).toContain('Create a timer')
    expect(w.text()).toContain('from Claude Code')
    expect(w.text()).toContain('You like <b>this</b> series')
    expect(w.find('b').exists()).toBe(false)
  })

  it('applies nothing until the person confirms the fresh preview', async () => {
    const w = await mountTab()
    await button(w, 'Review').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('Via the tab')
    expect(applied).toEqual([])
    await button(w, 'Apply').trigger('click')
    await flushPromises()
    expect(applied).toEqual(['plan-1'])
    expect(w.text()).toContain('No open proposals')
    expect(w.text()).toContain('Change applied.')
    // A timer proposal says where to see the timer.
    expect(w.get('[data-test="done-link"]').text()).toBe('Show the timers')
  })

  it('shows times as local clock times and fields by name, not as raw numbers', async () => {
    review = {
      proposal,
      plan: { id: 'plan-1', action: 'timer.create', createdAt: '', expiresAt: '', warnings: [], changes: [{ type: 'timer.create', after: { name: 'Tagesschau', begin: 1893456000, recordBegin: 1893455700, marginBefore: 5 } }] },
    }
    const w = await mountTab()
    await button(w, 'Review').trigger('click')
    await flushPromises()
    expect(w.text()).not.toContain('1893456000')
    expect(w.text()).not.toContain('recordBegin')
    expect(w.text()).toContain('Jan 1, 2030')
    expect(w.text()).toContain('Starts')
  })

  // What the box really puts in these plans (checked against the backend
  // fixture in internal/api/qafixture_test.go): the whole timer for a switch,
  // and a count of breaks for the ad marks.
  it.each([
    [
      'timer.set_enabled',
      { type: 'timer.disable', before: { serviceReference: '1:0:19:2EE3:441:1:C00000:0:0:0:', serviceName: 'RTL', name: 'Show', begin: 1893456000, end: 1893459600, disabled: false, justPlay: false, eventId: 0, repeated: 0, state: 0 } },
      ['timer.disable', 'justPlay', 'eventId', 'repeated', 'disabled', 'state'],
    ],
    [
      'recordings.mark_ads',
      { type: 'recording.mark', after: { path: '/media/hdd/movie/x.ts', blocks: 2, seconds: 300 } },
      ['recording.mark', 'blocks', 'seconds', 'path'],
    ],
  ])('names the change and its fields for %s, no raw ids', async (capability, change, raw) => {
    proposals = [{ ...proposal, capability }]
    review = { proposal, plan: { id: 'plan-1', action: 'x', createdAt: '', expiresAt: '', warnings: [], changes: [change] } }
    const w = await mountTab()
    await button(w, 'Review').trigger('click')
    await flushPromises()
    for (const word of raw) expect(w.text()).not.toContain(word)
  })

  it('keeps the list on screen while it reloads after a change', async () => {
    proposals = [proposal, { ...proposal, id: 8, capability: 'timer.delete' }]
    const w = await mountTab()
    await button(w, 'Review').trigger('click')
    await flushPromises()
    let release!: () => void
    listGate = new Promise<void>((r) => {
      release = () => {
        proposals = [{ ...proposal, id: 8, capability: 'timer.delete' }]
        r()
      }
    })
    await button(w, 'Apply').trigger('click')
    await flushPromises()
    expect(w.text()).not.toContain('Loading')
    expect(w.text()).toContain('Create a timer')
    release()
    await flushPromises()
    expect(w.text()).not.toContain('Create a timer')
    expect(w.text()).toContain('Delete a timer')
  })

  it('cancelling the preview applies nothing', async () => {
    const w = await mountTab()
    await button(w, 'Review').trigger('click')
    await flushPromises()
    await button(w, 'Cancel').trigger('click')
    expect(applied).toEqual([])
    expect(w.text()).toContain('Review')
  })

  it('asks for the PIN when the box wants one, then opens', async () => {
    pinRequired = true
    const w = await mountTab()
    await button(w, 'Review').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('needs your PIN')
    await w.find('input[type="password"]').setValue('1234')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(opened.at(-1)).toEqual({ id: 7, pin: '1234' })
    expect(w.text()).toContain('Via the tab')
  })

  it('reports a proposal that no longer fits instead of a preview', async () => {
    review = { proposal, plan: null, problem: { code: 'conflict', message: 'x' } }
    const w = await mountTab()
    await button(w, 'Review').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('now conflicts')
    expect(w.text()).not.toContain('Apply')
  })

  it('discards after a second click', async () => {
    const w = await mountTab()
    await button(w, 'Discard').trigger('click')
    expect(discarded).toEqual([])
    await button(w, 'Really discard?').trigger('click')
    await flushPromises()
    expect(discarded).toEqual([7])
  })

  it('shows the rule’s name for a proposal that a rule made', async () => {
    proposals = [{ ...proposal, origin: 'rule:7' }]
    const w = await mountTab()
    expect(w.text()).toContain('Proposed by the automation “Nightly check”')
  })

  it('shows a rule proposal as plain text and creates the rule only on confirmation', async () => {
    const ruleProposal = { ...proposal, capability: 'rule', input: {}, reason: '' }
    proposals = [ruleProposal]
    review = {
      proposal: ruleProposal,
      plan: null,
      rule: {
        name: 'Tell me <i>now</i>',
        trigger: { event: 'recording.finished' },
        conditions: [],
        actions: [{ notify: 'Done <b>x</b>' }],
        stage: 'notify',
        limits: { perDay: 5, maxChanges: 2, maxItems: 2 },
      },
      dryRun: { matched: 0, conditionsHold: true, wouldTrigger: false },
    }
    const w = await mountTab()
    expect(w.text()).toContain('An automation (rule)')
    await button(w, 'Review').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('Tell me <i>now</i>')
    expect(w.find('i').exists()).toBe(false)
    expect(w.find('b').exists()).toBe(false)
    expect(confirmed).toEqual([])
    await button(w, 'Create automation').trigger('click')
    await flushPromises()
    expect(confirmed).toEqual([7])
    expect(applied).toEqual([])
    expect(w.text()).toContain('Automation created. You can find it under Automations.')
  })

  it('says what came from the built-in assistant, an external one and a rule', async () => {
    proposals = [
      { ...proposal, id: 1, origin: 'Ask assistant' },
      { ...proposal, id: 2, origin: 'Claude Code' },
      { ...proposal, id: 3, origin: 'rule:7' },
    ]
    const w = await mountTab()
    expect(w.text()).toContain('from the built-in assistant')
    expect(w.text()).toContain('from Claude Code (external assistant)')
    expect(w.text()).toContain('Proposed by the automation “Nightly check”')
  })

  it('filters by origin and shows the counts', async () => {
    proposals = [
      { ...proposal, id: 1, origin: 'Ask assistant' },
      { ...proposal, id: 2, origin: 'Claude Code' },
      { ...proposal, id: 3, origin: 'rule:7' },
      { ...proposal, id: 4, origin: 'Cursor' },
    ]
    const w = await mountTab()
    const filter = (label: string) => w.findAll('[data-test="filter"] button').find((b) => b.text().startsWith(label))!
    expect(filter('All').text()).toBe('All (4)')
    expect(filter('Built-in assistant').text()).toBe('Built-in assistant (1)')
    expect(filter('External').text()).toBe('External (2)')
    expect(filter('From automations').text()).toBe('From automations (1)')
    await filter('External').trigger('click')
    expect(w.findAll('li[data-test="proposal"]')).toHaveLength(2)
    expect(filter('External').attributes('aria-pressed')).toBe('true')
    await filter('From automations').trigger('click')
    expect(w.findAll('li[data-test="proposal"]')).toHaveLength(1)
    await filter('All').trigger('click')
    expect(w.findAll('li[data-test="proposal"]')).toHaveLength(4)
  })

  it('shows no filter for an empty inbox, and explains the expiry', async () => {
    const w = await mountTab()
    expect(w.text()).toContain('Open proposals disappear')
    proposals = []
    const e = await mountTab()
    expect(e.find('[data-test="filter"]').exists()).toBe(false)
  })

  it('tells the menu badge how many wait', async () => {
    const { useProposalsStore } = await import('@/stores/proposals')
    const pinia = createPinia()
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    mount(ProposalsTab, { global: { plugins: [i18n, pinia] } })
    await flushPromises()
    expect(useProposalsStore(pinia).count).toBe(1)
  })
})

describe('ProposalsTab: review problems and long reasons (F-042, F-043)', () => {
  it('offers Try again for a passing problem and asks for a fresh preview, keeping the proposal', async () => {
    review = { proposal, plan: null, problem: { code: 'unavailable', message: 'x' } }
    const w = await mountTab()
    await button(w, 'Review').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="review-retry"]').exists()).toBe(true)
    const before = opened.length
    review = { proposal, plan: { id: 'p9', action: 'x', summary: 's', changes: [], warnings: [], expiresAt: '2026-12-31T00:00:00Z' } }
    await w.get('[data-test="review-retry"]').trigger('click')
    await flushPromises()
    expect(opened.length).toBe(before + 1)
    expect(w.find('[data-test="review-retry"]').exists()).toBe(false)
    expect(w.text()).toContain('Apply')
  })

  it('does not offer it for a conflict, which only discarding resolves', async () => {
    review = { proposal, plan: null, problem: { code: 'conflict', message: 'x' } }
    const w = await mountTab()
    await button(w, 'Review').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="review-retry"]').exists()).toBe(false)
  })

  it('lets a long unbroken reason wrap inside the card', async () => {
    proposals = [{ ...proposal, reason: 'https://example.com/' + 'a'.repeat(160) }]
    const w = await mountTab()
    expect(w.get('[data-test="reason"]').classes().join(' ')).toContain('overflow-wrap:anywhere')
  })
})
