import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import AiSettingsPanel from './AiSettingsPanel.vue'
import { useSettingsForm } from '@/composables/useSettingsForm'
import type { SettingField, SettingSection } from '@/api/types'

const f = (key: string, type: SettingField['type'], value: unknown, extra: Partial<SettingField> = {}): SettingField => ({
  key,
  type,
  scope: 'global',
  label: `settings.${key}`,
  default: type === 'int' ? 0 : '',
  value,
  hasValue: false,
  isDefault: true,
  ...extra,
})

let values: Record<string, unknown>
let testCode: string
const updates: Record<string, unknown>[] = []
const calls: string[] = []

function section(): SettingSection {
  return {
    id: 'ai',
    label: 'settings.ai',
    tab: 'ai',
    fields: [
      f('ai.chat.provider', 'enum', values['ai.chat.provider'], { options: ['openai', 'claude', 'compatible'], default: 'openai' }),
      f('ai.openai.apiKey', 'secret', undefined, { hasValue: values['ai.openai.apiKey'] === 'set' }),
      f('ai.claude.apiKey', 'secret', undefined),
      f('ai.chat.baseUrl', 'string', values['ai.chat.baseUrl'] ?? ''),
      f('ai.chat.model', 'string', values['ai.chat.model'] ?? ''),
      f('ai.dailyTokens', 'int', values['ai.dailyTokens'] ?? 200000, { default: 200000 }),
      f('ai.agent.allowed', 'string', ''),
      f('ai.agent.questionTokens', 'int', 30000, { default: 30000 }),
    ],
  }
}

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    settings: {
      get: async () => ({ sections: [section()] }),
      update: async (v: Record<string, unknown>) => {
        updates.push(v)
        calls.push('save')
        Object.assign(values, v)
        return { sections: [section()] }
      },
    },
    ai: {
      status: async () => ({ provider: values['ai.chat.provider'], configured: true, usedToday: 24310, dailyTokens: 200000 }),
      test: async () => {
        calls.push('test')
        return { ok: testCode === 'ok', code: testCode }
      },
    },
  },
}))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))

async function mountPanel() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const form = useSettingsForm()
  await form.load()
  const w = mount(AiSettingsPanel, {
    props: { section: form.sections.value[0]!, form },
    global: { plugins: [i18n], stubs: { RouterLink: { template: '<a><slot /></a>' } } },
  })
  await flushPromises()
  return { w, form }
}

describe('AI settings panel', () => {
  beforeEach(() => {
    values = { 'ai.chat.provider': 'openai', 'ai.openai.apiKey': 'set' }
    testCode = 'ok'
    updates.length = 0
    calls.length = 0
  })

  it('has no axe-core violations', async () => {
    const { w } = await mountPanel()
    expect(await axeViolations(w.element.parentElement ?? w.element)).toEqual([])
  })

  it('an install with only an OpenAI key shows OpenAI, its key set, and none of the other providers\' fields', async () => {
    const { w } = await mountPanel()
    expect(w.find('#setting-ai\\.openai\\.apiKey').exists()).toBe(true)
    expect(w.find('#setting-ai\\.claude\\.apiKey').exists()).toBe(false)
    expect(w.find('#setting-ai\\.chat\\.baseUrl').exists()).toBe(false)
    expect(w.text()).toContain(en.settings.page.isSet)
  })

  it('shows only the fields of the chosen provider', async () => {
    const { w } = await mountPanel()
    await w.find('input[value="claude"]').setValue()
    expect(w.find('#setting-ai\\.claude\\.apiKey').exists()).toBe(true)
    expect(w.find('#setting-ai\\.openai\\.apiKey').exists()).toBe(false)
    await w.find('input[value="compatible"]').setValue()
    expect(w.find('#setting-ai\\.chat\\.baseUrl').exists()).toBe(true)
    expect(w.find('#setting-ai\\.chat\\.model').exists()).toBe(true)
    expect(w.find('#setting-ai\\.openai\\.apiKey').exists()).toBe(true) // optional key of an own server
    expect(w.find('#setting-ai\\.claude\\.apiKey').exists()).toBe(false)
  })

  it('has one model field and one budget, and no request limit or second provider', async () => {
    const { w } = await mountPanel()
    expect(w.findAll('[id^="setting-ai.chat.model"]').length + w.findAll('[id^="setting-ai.openai.model"]').length).toBeLessThanOrEqual(1)
    expect(w.find('#setting-ai\\.dailyTokens').exists()).toBe(true)
    expect(w.text()).not.toContain('request limit')
    expect(w.find('#setting-ai\\.provider').exists()).toBe(false)
    expect(w.find('#setting-ai\\.dailyLimit').exists()).toBe(false)
  })

  it("shows today's use against the daily limit", async () => {
    const { w } = await mountPanel()
    expect(w.text()).toContain('24,310')
    expect(w.text()).toContain('200,000')
    expect(w.text()).toContain('12%')
  })

  it('keeps the advanced fields collapsed', async () => {
    const { w } = await mountPanel()
    const details = w.find('details')
    expect(details.exists()).toBe(true)
    expect(details.attributes('open')).toBeUndefined()
    expect(details.find('#setting-ai\\.agent\\.questionTokens').exists()).toBe(true)
    expect(details.find('#setting-ai\\.agent\\.allowed').exists()).toBe(true)
  })

  it('saves unsaved changes first, then tests the saved settings', async () => {
    const { w } = await mountPanel()
    await w.find('input[value="claude"]').setValue()
    await w.find('[data-test="ai-test"]').trigger('click')
    await flushPromises()
    expect(calls).toEqual(['save', 'test'])
    expect(updates[0]).toEqual({ 'ai.chat.provider': 'claude' })
    expect(w.find('[role="status"]').text()).toContain('Works')
  })

  it('says "Save and test" when there is something to save, and drops a stale answer when a field changes', async () => {
    const { w } = await mountPanel()
    expect(w.find('[data-test="ai-test"]').text()).toBe('Test connection')
    await w.find('input[value="claude"]').setValue()
    expect(w.find('[data-test="ai-test"]').text()).toBe('Save and test connection')
    await w.find('[data-test="ai-test"]').trigger('click')
    await flushPromises()
    expect(w.find('[role="status"]').text()).toContain('Works')
    await w.find('input[value="openai"]').setValue()
    await flushPromises()
    expect(w.find('[role="status"]').text()).toBe('')
  })

  it.each([
    ['auth', 'rejected the key'],
    ['unreachable', 'could not be reached'],
    ['budget', "today's budget"],
    ['not_configured', 'Fill in'],
    ['provider_error', 'reported an error'],
    ['provider_down', 'problem on its side'],
    ['rate_limited', 'turned the request down'],
  ])('explains a %s result', async (code, text) => {
    testCode = code
    const { w } = await mountPanel()
    await w.find('[data-test="ai-test"]').trigger('click')
    await flushPromises()
    expect(w.find('[role="status"]').text()).toContain(text)
  })

  it('names the profile permission and the places the AI is used', async () => {
    const { w } = await mountPanel()
    expect(w.text()).toContain('Recommendations')
    expect(w.text()).toContain('Assistant')
    expect(w.text()).toContain('Recording name suggestions')
    expect(w.text()).toContain('Profiles')
  })
})
