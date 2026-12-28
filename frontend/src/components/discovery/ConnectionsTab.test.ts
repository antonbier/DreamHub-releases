import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import ConnectionsTab from './ConnectionsTab.vue'

let tokens: Record<string, unknown>[] = []
let agentAllowed = ''
let failSave = false
let mcpOn = true
const saved: { id: number; allowed: string[] }[] = []
const revoked: number[] = []

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    capabilities: {
      list: async () => ({
        capabilities: [
          { id: 'timers.next', kind: 'read', hub: 'timer', title: 'Next timers', description: '', sensitive: false },
          { id: 'timer.create', kind: 'plan', hub: 'timer', title: 'Propose a timer', description: '', sensitive: false },
          { id: 'recordings.continue', kind: 'read', hub: 'media', title: 'Continue watching', description: '', sensitive: true },
          { id: 'recording.finished', kind: 'event', hub: 'media', title: 'Recording finished', description: '', sensitive: false },
        ],
      }),
    },
    ai: { status: async () => ({ provider: 'openai', configured: true, usedToday: 24000, dailyTokens: 200000 }) },
    settings: {
      get: async () => ({
        sections: [
          {
            id: 'x',
            label: 'x',
            tab: 'ai',
            fields: [
              { key: 'mcp.enabled', value: mcpOn },
              { key: 'ai.agent.allowed', value: agentAllowed },
            ],
          },
        ],
      }),
    },
    tokens: {
      list: async () => ({ tokens }),
      create: async (name: string, kind: string) => {
        const tk = { id: 9, name, kind, allowed: ['timers.next'], createdAt: '2026-10-27T10:00:00Z' }
        tokens = [...tokens, tk]
        return { ...tk, token: 'dh_secret' }
      },
      setAllowed: async (id: number, allowed: string[]) => {
        if (failSave) throw new Error('save failed')
        saved.push({ id, allowed })
        // Like the box: the list a reload returns is the one last saved.
        tokens = tokens.map((x) => (x.id === id ? { ...x, allowed } : x))
        return {}
      },
      setNotifyProposals: async () => {
        if (failSave) throw new Error('save failed')
        return {}
      },
      revoke: async (id: number) => {
        revoked.push(id)
      },
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'Europe/Berlin' } }) }))

async function mountTab() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(ConnectionsTab, { global: { plugins: [i18n], stubs: { RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } } })
  await flushPromises()
  return w
}
const btn = (w: Awaited<ReturnType<typeof mountTab>>, text: string) => w.findAll('button').find((b) => b.text() === text)!

describe('Connect tab', () => {
  beforeEach(() => {
    saved.length = 0
    revoked.length = 0
    agentAllowed = ''
    failSave = false
    mcpOn = true
    tokens = [
      { id: 1, name: 'My phone', kind: 'api', allowed: [], createdAt: '2026-10-01T10:00:00Z' },
      { id: 2, name: 'Claude Code', kind: 'mcp', allowed: ['timers.next'], createdAt: '2026-10-01T10:00:00Z', lastUsedAt: '2026-10-25T10:00:00Z' },
    ]
  })

  it('has no axe-core violations', async () => {
    const w = await mountTab()
    expect(await axeViolations(w.element)).toEqual([])
  })

  it('puts the missing switch first and links to that very setting, not just the page', async () => {
    mcpOn = false
    const w = await mountTab()
    const off = w.find('[data-test="endpoint-off"]')
    expect(off.text()).toContain('switched off')
    expect(off.find('a').attributes('href')).toBe('/settings/ai#setting-mcp.enabled')
    expect(off.text()).toContain('Back button')
    // first in the tab: before the introduction and the comparison of the two ways
    const html = w.html()
    expect(html.indexOf('data-test="endpoint-off"')).toBeLessThan(html.indexOf('data-test="card-builtin"'))
  })

  it('shows no warning when the endpoint is on', async () => {
    mcpOn = true
    const w = await mountTab()
    expect(w.find('[data-test="endpoint-off"]').exists()).toBe(false)
  })

  it('compares the two ways with their status', async () => {
    const w = await mountTab()
    expect(w.find('[data-test="builtin-status"]').text()).toContain('OpenAI')
    expect(w.find('[data-test="builtin-status"]').text()).toContain('12%')
    expect(w.find('[data-test="external-status"]').text()).toContain('Claude Code')
  })

  it('lists assistant tokens only', async () => {
    const w = await mountTab()
    expect(w.text()).toContain('Claude Code')
    expect(w.text()).not.toContain('My phone')
  })

  it('groups the toggles and leaves out event capabilities', async () => {
    const w = await mountTab()
    expect(w.find('[data-test="group-read"]').text()).toContain('timers.next')
    expect(w.find('[data-test="group-plan"]').text()).toContain('timer.create')
    expect(w.find('[data-test="group-sensitive"]').text()).toContain('recordings.continue')
    expect(w.text()).not.toContain('recording.finished')
  })

  it('creates the command from the real token and url, shown once', async () => {
    const w = await mountTab()
    expect(w.find('[data-test="snippet"]').exists()).toBe(false)
    await w.find('input[type="text"]').setValue('Laptop')
    await w.find('form').trigger('submit')
    await flushPromises()
    const text = w.find('[data-test="snippet-text"]').text()
    expect(text).toContain('claude mcp add')
    expect(text).toContain(`${window.location.origin}/mcp`)
    expect(text).toContain('Bearer dh_secret')
    await w.find('[data-test="client-cursor"]').trigger('click')
    expect(JSON.parse(w.find('[data-test="snippet-text"]').text()).mcpServers.dreamhub.headers.Authorization).toBe('Bearer dh_secret')
    await w.find('[data-test="dismiss"]').trigger('click')
    expect(w.text()).not.toContain('dh_secret')
  })

  it('the test button reflects a call made with the new token', async () => {
    const w = await mountTab()
    expect(w.find('[data-test="test"]').attributes('disabled')).toBeDefined()
    await w.find('input[type="text"]').setValue('Laptop')
    await w.find('form').trigger('submit')
    await flushPromises()
    await w.find('[data-test="test"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="test-result"]').text()).toContain('No requests received yet')
    // The client calls /mcp with the token: the box records its last use.
    tokens = tokens.map((x) => (x.id === 9 ? { ...x, lastUsedAt: '2026-10-27T10:05:00Z' } : x))
    await w.find('[data-test="test"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="test-result"]').text()).toContain('Connected')
    expect(w.find('[data-test="test-result"]').text()).toContain('Laptop')
  })

  it('saves each toggle at once and keeps the list across a reload', async () => {
    let w = await mountTab()
    const row = () => w.find('[data-test="token-2"]')
    await row().find('[data-test="group-sensitive"] input').setValue(true)
    await flushPromises()
    expect(saved).toEqual([{ id: 2, allowed: ['timers.next', 'recordings.continue'] }])
    await row().find('[data-test="group-read"] input').setValue(false)
    await flushPromises()
    expect(saved[1]).toEqual({ id: 2, allowed: ['recordings.continue'] })
    w = await mountTab()
    const checked = w.findAll('[data-test="token-2"] input[type="checkbox"]').map((b) => (b.element as HTMLInputElement).checked)
    expect(checked.filter(Boolean)).toHaveLength(1) // only the sensitive read (the first is the notify box)
    expect((w.find('[data-test="token-2"] [data-test="group-sensitive"] input').element as HTMLInputElement).checked).toBe(true)
  })

  it('puts a checkbox back when its save fails', async () => {
    const w = await mountTab()
    failSave = true
    const sensitive = w.find('[data-test="token-2"] [data-test="group-sensitive"] input')
    await sensitive.setValue(true)
    await flushPromises()
    expect((sensitive.element as HTMLInputElement).checked).toBe(false)
    const notify = w.find('[data-test="token-2"] input[type="checkbox"]')
    await notify.setValue(true)
    await flushPromises()
    expect((notify.element as HTMLInputElement).checked).toBe(false)
  })

  it('works the same for the built-in agent token', async () => {
    tokens = [{ id: 3, name: 'Ask assistant', kind: 'agent', allowed: ['timers.next'], createdAt: '2026-10-01T10:00:00Z' }]
    const w = await mountTab()
    await w.find('[data-test="token-3"] [data-test="group-plan"] input').setValue(true)
    await flushPromises()
    expect(saved).toEqual([{ id: 3, allowed: ['timers.next', 'timer.create'] }])
  })

  it('drops ids the catalog no longer knows and can save an empty list', async () => {
    tokens = [{ id: 3, name: 'T', kind: 'mcp', allowed: ['timers.next', 'old.removed'], createdAt: '2026-10-01T10:00:00Z' }]
    const w = await mountTab()
    await w.find('[data-test="token-3"] [data-test="group-read"] input').setValue(false)
    await flushPromises()
    expect(saved).toEqual([{ id: 3, allowed: [] }])
  })

  it('shows "set in AI settings" instead of toggles while the agent list is pinned', async () => {
    agentAllowed = 'timers.next'
    tokens = [{ id: 3, name: 'Ask assistant', kind: 'agent', allowed: ['timers.next'], createdAt: '2026-10-01T10:00:00Z' }]
    const w = await mountTab()
    expect(w.find('[data-test="pinned"]').exists()).toBe(true)
    expect(w.find('[data-test="token-3"] [data-test="group-read"]').exists()).toBe(false)
  })

  it('needs a second click to revoke', async () => {
    const w = await mountTab()
    await w.find('[data-test="revoke"]').trigger('click')
    expect(revoked).toEqual([])
    await btn(w, 'Really revoke?').trigger('click')
    expect(revoked).toEqual([2])
  })
})
