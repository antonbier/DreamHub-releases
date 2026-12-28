import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import AskTab from './AskTab.vue'

const { FakeApiError } = vi.hoisted(() => ({
  FakeApiError: class extends Error {
    status: number
    code: string
    constructor(status: number, code: string) {
      super(code)
      this.status = status
      this.code = code
    }
  },
}))

let status: unknown = { configured: true, budgetUsed: 1200, budgetLimit: 200000, busy: false, capabilities: 12 }
let statusFails: unknown = null
let reply: (q: string, history: unknown[], lang: string) => Promise<unknown>
let openProposals: Record<string, unknown>[] = []
let listFails = false
let openCall: (id: number, pin?: string) => Promise<unknown> = async () => ({})
const discarded: number[] = []
const applied: string[] = []
const asked: { q: string; history: unknown[]; lang: string }[] = []

vi.mock('@/api/client', () => ({
  ApiError: FakeApiError,
  api: {
    proposals: {
      list: async () => {
        if (listFails) throw new Error('offline')
        return { proposals: openProposals }
      },
      open: async (id: number, pin?: string) => openCall(id, pin),
      discard: async (id: number) => {
        discarded.push(id)
        openProposals = openProposals.filter((p) => p.id !== id)
      },
    },
    plans: {
      apply: async (id: string) => {
        applied.push(id)
      },
    },
    assistant: {
      status: async () => {
        if (statusFails) throw statusFails
        return status
      },
      ask: async (q: string, history: unknown[], lang: string) => {
        asked.push({ q, history, lang })
        return reply(q, history, lang)
      },
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'Europe/Berlin' } }) }))

const answer = (over: Record<string, unknown> = {}) => ({
  state: 'answered',
  text: 'You have two timers tomorrow.',
  steps: [{ capability: 'timers.next', title: 'Next timers', kind: 'read', ok: true }],
  sources: [{ capability: 'timers.next', kind: 'timer', title: 'Tatort', detail: 'Das Erste', time: 1792000000 }],
  proposals: [],
  tokensUsed: 900,
  ...over,
})

async function mountTab(locale = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/discovery', component: { template: '<div/>' } }] })
  const w = mount(AskTab, { global: { plugins: [i18n, router, createPinia()] }, attachTo: document.body })
  await flushPromises()
  ;(w as unknown as { router: typeof router }).router = router
  return w
}

async function ask(w: Awaited<ReturnType<typeof mountTab>>, text: string) {
  await w.find('textarea').setValue(text)
  await w.find('form').trigger('submit')
  await flushPromises()
}

describe('Ask tab', () => {
  // W42: a Help example that arrives while the tab is open fills an empty box, and never replaces a draft.
  it('fills the empty question box when a help link adds ?q= to the open tab, without sending', async () => {
    const w = await mountTab()
    const router = (w as unknown as { router: { push: (p: unknown) => Promise<unknown> } }).router
    await router.push({ path: '/discovery', query: { q: 'What did I miss this week?' } })
    await flushPromises()
    expect((w.find('textarea').element as HTMLTextAreaElement).value).toBe('What did I miss this week?')
    expect(asked).toHaveLength(0)
  })

  it('keeps a question being typed and offers the example instead', async () => {
    const w = await mountTab()
    await w.find('textarea').setValue('my own question')
    const router = (w as unknown as { router: { push: (p: unknown) => Promise<unknown> } }).router
    await router.push({ path: '/discovery', query: { q: 'What did I miss this week?' } })
    await flushPromises()
    expect((w.find('textarea').element as HTMLTextAreaElement).value).toBe('my own question')
    await w.get('[data-test="ask-offered-use"]').trigger('click')
    expect((w.find('textarea').element as HTMLTextAreaElement).value).toBe('What did I miss this week?')
    expect(asked).toHaveLength(0)
  })

  beforeEach(() => {
    sessionStorage.clear()
    asked.length = 0
    openProposals = []
    listFails = false
    discarded.length = 0
    applied.length = 0
    statusFails = null
    status = { configured: true, budgetUsed: 1200, budgetLimit: 200000, busy: false, capabilities: 12 }
    reply = async () => answer()
    document.body.innerHTML = ''
  })

  it('has no axe-core violations', async () => {
    const w = await mountTab()
    expect(await axeViolations(w.element)).toEqual([])
  })

  it('says in one line that nothing is stored on the box', async () => {
    const w = await mountTab()
    expect(w.text()).toContain('kept only in this browser tab')
    expect(w.text()).toContain('1,200 of 200,000 tokens')
  })

  it('shows the answer, steps and sources as plain text with a live region', async () => {
    reply = async () => answer({ text: '<b>bold</b> <img src=x onerror=alert(1)>', sources: [{ capability: 'x', kind: 'recording', title: '<script>x</script>', time: 1792000000 }] })
    const w = await mountTab()
    await ask(w, 'What is on tomorrow?')
    expect(w.find('[data-test="answer-text"]').text()).toBe('<b>bold</b> <img src=x onerror=alert(1)>')
    expect(w.find('[data-test="sources"]').text()).toContain('<script>x</script>')
    expect(w.find('[data-test="steps"]').text()).toContain('Next timers')
    expect(w.find('img').exists()).toBe(false)
    const live = w.find('[role="status"]')
    expect(live.attributes('aria-live')).toBe('polite')
    expect(live.text()).toContain('The answer is ready')
  })

  it('shows a plain working state while the request is open', async () => {
    let release!: (a: unknown) => void
    reply = () => new Promise((r) => (release = r))
    const w = await mountTab()
    await w.find('textarea').setValue('hello')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(w.find('[data-test="live"]').text()).toContain('Working on it')
    expect(w.find('button[type="submit"]').attributes('disabled')).toBeDefined()
    release(answer())
    await flushPromises()
    expect(w.find('[data-test="live"]').text()).not.toContain('Working on it')
  })

  const prop = (id: number, capability: string, over: Record<string, unknown> = {}) => ({
    id,
    origin: 'Ask assistant',
    capability,
    input: {},
    reason: 'You asked for it',
    createdAt: '2026-10-27T10:00:00Z',
    expiresAt: '2026-11-03T10:00:00Z',
    ...over,
  })
  const plan = { id: 'pl1', action: 'timer.create', createdAt: '', expiresAt: '', warnings: [], changes: [{ type: 'timer.create', after: { name: 'Tatort', channel: 'Das Erste' } }] }

  it('folds the "what it can do" box on a phone so the question field is on the first screen', async () => {
    const original = window.matchMedia
    window.matchMedia = ((q: string) => ({ matches: q.includes('max-width'), media: q, addEventListener() {}, removeEventListener() {} })) as never
    try {
      const narrow = await mountTab()
      expect((narrow.find('details[data-test="can-do"]').element as HTMLDetailsElement).open).toBe(false)
    } finally {
      window.matchMedia = original
    }
    const wide = await mountTab()
    expect((wide.find('details[data-test="can-do"]').element as HTMLDetailsElement).open).toBe(true)
  })

  it('says up front what it can do, with starter questions that fill the box without sending', async () => {
    const w = await mountTab()
    const can = w.find('[data-test="can-do"]')
    expect(can.text()).toContain('What the assistant can do')
    expect(can.text()).toContain('Look things up')
    expect(can.text()).toContain('Suggest, you approve')
    expect(can.text()).toContain('Automations (rules)')
    expect(w.find('[data-test="extensions-note"]').text()).toContain('Apps → Extensions')
    const starters = w.findAll('[data-test="starters"] button')
    expect(starters).toHaveLength(4)
    await starters[0].trigger('click')
    expect((w.find('textarea').element as HTMLTextAreaElement).value).toBe("What's on tonight?")
    expect(asked).toHaveLength(0)
    await ask(w, 'hi')
    expect(w.find('[data-test="starters"]').exists()).toBe(false)
    expect(w.find('details[data-test="can-do"]').exists()).toBe(true) // still one click away
  })

  it('shows a proposal as a card in the conversation, reviewed and applied there', async () => {
    openProposals = [prop(4, 'timer.create')]
    reply = async () => answer({ proposals: [{ id: 4, capability: 'timer.create', title: 'Create timer' }] })
    openCall = async () => ({ proposal: openProposals[0], plan })
    const w = await mountTab()
    await ask(w, 'record tatort')
    const card = w.find('[data-test="proposed"] [data-test="proposal-card"]')
    expect(card.text()).toContain('nothing has changed yet')
    expect(card.text()).toContain('You asked for it')
    expect(applied).toEqual([])
    await card.find('[data-test="card-review"]').trigger('click')
    await flushPromises()
    expect(card.text()).toContain('Tatort')
    expect(applied).toEqual([]) // nothing is applied by reviewing
    await card.findAll('button').find((b) => b.text() === 'Apply')!.trigger('click')
    await flushPromises()
    expect(applied).toEqual(['pl1'])
  })

  it('does not call a proposal settled when the open list could not be read', async () => {
    reply = async () => {
      openProposals = [prop(4, 'timer.create')]
      listFails = true
      return answer({ proposals: [{ id: 4, capability: 'timer.create', title: 'Create timer' }] })
    }
    const w = await mountTab()
    await ask(w, 'record tatort')
    expect(w.find('[data-test="card-settled"]').exists()).toBe(false)
    expect(w.find('[data-test="card-review"]').exists()).toBe(true)
  })

  it('asks for the PIN where the proposal needs it', async () => {
    openProposals = [prop(4, 'recordings.trash')]
    reply = async () => answer({ proposals: [{ id: 4, capability: 'recordings.trash', title: 'Trash' }] })
    openCall = async (_id, pin) => {
      if (!pin) throw new FakeApiError(403, 'pin_required')
      return { proposal: openProposals[0], plan }
    }
    const w = await mountTab()
    await ask(w, 'clean up')
    const card = w.find('[data-test="proposal-card"]')
    await card.find('[data-test="card-review"]').trigger('click')
    await flushPromises()
    await card.find('input[type="password"]').setValue('1234')
    await card.find('form').trigger('submit')
    await flushPromises()
    expect(card.text()).toContain('Tatort')
  })

  it('discards from the card after a second click, and the list updates', async () => {
    openProposals = [prop(4, 'timer.create')]
    reply = async () => answer({ proposals: [{ id: 4, capability: 'timer.create', title: 'Create timer' }] })
    const w = await mountTab()
    await ask(w, 'record tatort')
    expect(w.findAll('[data-test="waiting-item"]')).toHaveLength(1)
    await w.find('[data-test="card-discard"]').trigger('click')
    expect(discarded).toEqual([])
    await w.find('[data-test="card-discard"]').trigger('click')
    await flushPromises()
    expect(discarded).toEqual([4])
    expect(w.find('[data-test="waiting-empty"]').exists()).toBe(true)
    expect(w.find('[data-test="card-settled"]').exists()).toBe(true)
  })

  it('a rule proposal is a card that opens the confirmation in the Inbox, not an apply button', async () => {
    openProposals = [prop(7, 'rule', { reason: 'You asked for a message' })]
    reply = async () => answer({ proposals: [{ id: 7, capability: 'rule', title: 'Propose an automation rule' }] })
    const w = await mountTab()
    await ask(w, 'tell me when a recording ends too early')
    const card = w.find('[data-test="proposal-card"]')
    expect(card.text()).toContain('Automation proposal')
    expect(card.text()).toContain('not active yet')
    expect(card.find('[data-test="card-review"]').exists()).toBe(false)
    const link = card.find('[data-test="card-open-inbox"]')
    expect(link.attributes('href')).toBe('/discovery?tab=inbox')
    await link.trigger('click')
    expect(w.emitted('openProposals')).toBeTruthy()
  })

  it('"Waiting for you" lists every open proposal, whoever made it, and links to the Inbox', async () => {
    openProposals = [prop(1, 'timer.create'), prop(2, 'recordings.trash', { origin: 'Claude Code (laptop)' }), prop(3, 'rule', { origin: 'rule:5' })]
    const w = await mountTab()
    const items = w.findAll('[data-test="waiting-item"]')
    expect(items).toHaveLength(3)
    expect(items[1].text()).toContain('Claude Code (laptop)')
    const link = w.find('[data-test="waiting"] a')
    expect(link.attributes('href')).toBe('/discovery?tab=inbox')
    await link.trigger('click')
    expect(w.emitted('openProposals')).toBeTruthy()
  })

  it('sends the language and the history of answered turns only, at most 10 turns', async () => {
    const w = await mountTab('de')
    for (let i = 0; i < 7; i++) await ask(w, `q${i}`)
    expect(asked[0]).toEqual({ q: 'q0', history: [], lang: 'de' })
    expect(asked[1].history).toEqual([
      { role: 'user', text: 'q0' },
      { role: 'assistant', text: 'You have two timers tomorrow.' },
    ])
    expect(asked[6].history).toHaveLength(10)
    expect((asked[6].history[0] as { text: string }).text).toBe('q1')
  })

  it('keeps the conversation in sessionStorage only and clears it', async () => {
    const w = await mountTab()
    await ask(w, 'first')
    expect(sessionStorage.getItem('dreamhub.ask.turns')).toContain('first')
    expect(localStorage.getItem('dreamhub.ask.turns')).toBeNull()
    const again = await mountTab()
    expect(again.text()).toContain('first')
    await again.findAll('button').find((b) => b.text() === 'Clear conversation')!.trigger('click')
    expect(JSON.parse(sessionStorage.getItem('dreamhub.ask.turns')!)).toEqual([])
    expect(again.text()).not.toContain('first')
  })

  it.each([
    ['refused', 'declined to answer'],
    ['empty', 'did not come back with an answer'],
    ['bad_tool_call', 'got confused'],
    ['step_limit', 'too many steps'],
    ['question_budget', 'used up its allowance'],
    ['daily_budget', 'daily AI budget is used up'],
    ['timeout', 'longer than a minute'],
    ['cancelled', 'cancelled'],
    ['unavailable', 'cannot be reached'],
  ])('state %s gets its own message', async (state, text) => {
    reply = async () => answer({ state, text: '' })
    const w = await mountTab()
    await ask(w, 'hi')
    expect(w.find(`[data-test="state-${state}"]`).text()).toContain(text)
    expect(w.find('[data-test="live"]').text()).toContain(text)
  })

  it('keeps what a stopped question already proposed', async () => {
    reply = async () => answer({ state: 'timeout', text: '', proposals: [{ id: 1, capability: 'timer.create', title: 'Create timer' }] })
    const w = await mountTab()
    await ask(w, 'hi')
    expect(w.find('[data-test="proposed"]').exists()).toBe(true)
  })

  it('not configured from status: box disabled, no ask possible', async () => {
    status = { configured: false, budgetUsed: 0, budgetLimit: 0, busy: false, capabilities: 0 }
    const w = await mountTab()
    expect(w.find('[data-test="not-configured"]').exists()).toBe(true)
    expect(w.find('textarea').attributes('disabled')).toBeDefined()
  })

  it('not configured: the page links to where the provider is set up', async () => {
    status = { configured: false, budgetUsed: 0, budgetLimit: 0, busy: false, capabilities: 0 }
    const w = await mountTab()
    expect(w.find('[data-test="not-configured-link"]').attributes('href')).toBe('/settings/ai')
  })

  it('drops the status error once a later status read succeeds (F-044)', async () => {
    statusFails = new Error('offline')
    reply = async () => answer()
    const w = await mountTab()
    expect(w.find('[role="alert"]').text()).toContain(en.ask.statusError)
    statusFails = null
    await ask(w, 'hi')
    expect(w.text()).not.toContain(en.ask.statusError)
    expect(w.find('[data-test="budget"]').exists()).toBe(true)
  })

  it('not configured from a 503 on status or on ask', async () => {
    statusFails = new FakeApiError(503, 'assistant_not_configured')
    const w = await mountTab()
    expect(w.find('[data-test="not-configured"]').exists()).toBe(true)
    statusFails = null
    reply = async () => {
      throw new FakeApiError(503, 'assistant_not_configured')
    }
    const w2 = await mountTab()
    await ask(w2, 'hi')
    expect(w2.find('[data-test="failure-notConfigured"]').exists()).toBe(true)
    expect(w2.find('textarea').attributes('disabled')).toBeDefined()
  })

  it('busy (409) asks to wait', async () => {
    reply = async () => {
      throw new FakeApiError(409, 'assistant_busy')
    }
    const w = await mountTab()
    await ask(w, 'hi')
    expect(w.find('[data-test="failure-busy"]').text()).toContain('already being answered')
    expect(w.find('[data-test="live"]').text()).toContain('already being answered')
  })

  it('any other failure is a plain retry message', async () => {
    reply = async () => {
      throw new FakeApiError(500, 'internal')
    }
    const w = await mountTab()
    await ask(w, 'hi')
    expect(w.find('[data-test="failure-error"]').exists()).toBe(true)
  })

  it('a question that got no answer goes back into the box instead of piling up as a turn', async () => {
    reply = async () => {
      throw new FakeApiError(500, 'internal')
    }
    const w = await mountTab()
    await ask(w, 'Was läuft heute?')
    await ask(w, 'Was läuft heute?')
    expect(w.findAll('[data-test^="turn-"]')).toHaveLength(0)
    expect((w.find('textarea').element as HTMLTextAreaElement).value).toBe('Was läuft heute?')
    expect(w.find('[data-test="failure-error"]').text()).toContain('Your question is still in the box.')
  })

  it('the question box is labelled and does not send an empty question', async () => {
    const w = await mountTab()
    expect(w.find('label[for="ask-question"]').exists()).toBe(true)
    expect(w.find('button[type="submit"]').attributes('disabled')).toBeDefined()
    await w.find('form').trigger('submit')
    expect(asked).toHaveLength(0)
  })

  it('has strings in every language and no physical left/right classes', async () => {
    const keys = (o: object, p = ''): string[] => Object.entries(o).flatMap(([k, v]) => (typeof v === 'object' ? keys(v, `${p}${k}.`) : [`${p}${k}`]))
    const base = keys(en.ask).sort()
    expect(keys(de.ask).sort()).toEqual(base)
    expect(keys(it_.ask).sort()).toEqual(base)
    const w = await mountTab()
    expect(w.html()).not.toMatch(/\b(ml|mr|pl|pr|left|right)-/)
  })
})
