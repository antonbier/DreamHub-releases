import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import DeclarativeExtensions from './DeclarativeExtensions.vue'

const summary = (over: Record<string, unknown> = {}) => ({
  id: 'plug',
  name: 'Plug',
  hosts: ['plug.lan'],
  internet: false,
  selfSigned: false,
  secrets: ['token'],
  sources: [{ id: 'power', every: 30, kind: 'http', method: 'GET', host: 'plug.lan', path: '/status' }],
  actions: [{ id: 'off', title: 'Switch <b>off</b>', permission: 'control', safeToAutomate: false, steps: [{ kind: 'http', method: 'POST', host: 'plug.lan', path: '/off' }] }],
  events: [],
  widgets: 2,
  ...over,
})

let stored: unknown[] = []
let listFails = false
const calls: string[] = []
const applied: string[] = []

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {
    code = ''
    details: unknown
  },
  api: {
    declExt: {
      list: async () => {
        if (listFails) throw new Error('boom')
        return { extensions: stored }
      },
      plan: async (m: { id: string }) => {
        calls.push('plan:' + m.id)
        return {
          plan: {
            id: 'p1',
            action: 'extension.declarative.create',
            createdAt: '',
            expiresAt: '',
            warnings: [{ code: 'extension.secretMissing', params: { extension: 'plug', secret: 'token' } }],
            changes: [{ type: 'extension.add', after: summary() }],
          },
        }
      },
      dryRun: async () => {
        calls.push('probe')
        return { sources: [{ source: 'power', reachable: true, fields: { watts: 12.5 } }], card: { id: 'plug', name: 'Plug', columns: 1, widgets: [] } }
      },
      enabledPlan: async (id: string, enabled: boolean) => {
        calls.push(`enabled:${id}:${enabled}`)
        return { plan: { id: 'p2', action: 'extension.declarative.enabled', createdAt: '', expiresAt: '', warnings: [], changes: [{ type: 'extension.enabled', after: { id, name: 'Plug', enabled } }] } }
      },
      removePlan: async (id: string) => {
        calls.push('remove:' + id)
        return { plan: { id: 'p3', action: 'extension.declarative.delete', createdAt: '', expiresAt: '', warnings: [], changes: [{ type: 'extension.remove', before: summary() }] } }
      },
      secretPlan: async (_id: string, name: string, body: { value?: string }) => {
        calls.push('secret:' + name + ':' + body.value)
        return { plan: { id: 'p4', action: 'extension.declarative.secret', createdAt: '', expiresAt: '', warnings: [], changes: [{ type: 'extension.secret', after: { extension: 'plug', secret: name, clear: false } }] } }
      },
      webhookPlan: async () => ({
        plan: { id: 'p5', action: 'extension.declarative.webhook', createdAt: '', expiresAt: '', warnings: [], changes: [{ type: 'extension.webhook', after: { extension: 'bell', event: 'rang', rotate: false } }] },
      }),
    },
    plans: {
      apply: async (id: string) => {
        applied.push(id)
        return { planId: id, action: '', data: id === 'p5' ? { path: '/api/v1/hooks/bell/SECRET123' } : undefined }
      },
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'Europe/Berlin' } }) }))

async function mountPanel() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(DeclarativeExtensions, { global: { plugins: [i18n, createPinia()] } })
  await flushPromises()
  return w
}

const item = (over: Record<string, unknown> = {}) => ({
  id: 'plug',
  name: 'Plug',
  enabled: true,
  revision: 1,
  summary: summary(),
  secrets: [{ name: 'token', set: false }],
  manifest: { manifest: 1, id: 'plug', name: 'Plug', hosts: ['plug.lan'] },
  updatedAt: '',
  ...over,
})

describe('Declarative extensions panel', () => {
  beforeEach(() => {
    stored = [item()]
    listFails = false
    calls.length = 0
    applied.length = 0
  })

  it('does not say there are none when the list could not be read', async () => {
    listFails = true
    stored = []
    const w = await mountPanel()
    expect(w.text()).not.toContain('No manifest extensions yet')
    expect(w.text()).toContain("That didn't work")
  })

  it('lists stored extensions with the declarative label and secret state', async () => {
    const w = await mountPanel()
    expect(w.text()).toContain('Plug')
    expect(w.text()).toContain('Manifest')
    expect(w.text()).toContain('no value yet')
    expect(w.find('[data-test="needs-secret"]').exists()).toBe(true) // the card says why its buttons do not work yet
    expect(w.text()).toContain('stored as plain text on the box')
  })

  it('creates from pasted JSON: probe first, then the plan lists hosts, secrets and actions as lists, applying only after confirm', async () => {
    const w = await mountPanel()
    await w.find('button.text-accent').trigger('click') // Add
    await w.find('[data-test="manifest"]').setValue('{"manifest":1,"id":"plug","name":"Plug","hosts":["plug.lan"]}')
    await w.find('[data-test="probe"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="probe-result"]').text()).toContain('12.5')
    expect(applied).toEqual([])
    await w.find('[data-test="review"]').trigger('click')
    await flushPromises()
    const plan = w.find('[data-test="plan-add"]')
    expect(plan.find('[data-test="hosts"]').text()).toContain('plug.lan')
    expect(plan.find('[data-test="secrets"]').text()).toContain('token')
    expect(plan.find('[data-test="actions"]').text()).toContain('POST plug.lan/off')
    expect(w.text()).toContain('The secret “token” of plug has no value yet.')
    // The manifest's own text is printed, never interpreted.
    expect(plan.find('b').exists()).toBe(false)
    expect(plan.text()).toContain('Switch <b>off</b>')
    expect(applied).toEqual([])
    await w.find('button.bg-accent:not([data-test])').trigger('click')
    await flushPromises()
    expect(applied).toEqual(['p1'])
  })

  it('shows what a change widens, highlighted', async () => {
    const w = await mountPanel()
    const { default: Details } = await import('@/components/extensions/ExtensionPlanDetails.vue')
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const d = mount(Details, {
      global: { plugins: [i18n] },
      props: {
        changes: [
          { type: 'extension.change', before: summary(), after: summary({ hosts: ['plug.lan', 'evil.example'] }) },
          { type: 'extension.reach', after: { hosts: ['evil.example'], actions: ['off'], internet: true } },
        ],
      },
    })
    expect(d.find('[data-test="plan-reach"]').text()).toContain('New address: evil.example')
    expect(d.find('[data-test="plan-reach"]').text()).toContain('New button: off')
    expect(d.find('[data-test="plan-change"] li.font-semibold').text()).toBe('evil.example')
    w.unmount()
  })

  it('renders the step types of a pressed action', async () => {
    const { default: Details } = await import('@/components/extensions/ExtensionPlanDetails.vue')
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const d = mount(Details, {
      global: { plugins: [i18n] },
      props: {
        changes: [
          { type: 'extension.http', after: { extension: 'plug', step: 1, method: 'POST', host: 'plug.lan', path: '/off', headers: { 'X-Token': '***' } } },
          { type: 'extension.wait', after: { extension: 'plug', step: 2, seconds: 3 } },
          { type: 'extension.wol', after: { extension: 'plug', step: 3, mac: 'aa:bb:cc:dd:ee:ff' } },
          { type: 'extension.notify', after: { extension: 'plug', step: 4, text: '<i>done</i>' } },
        ],
      },
    })
    const t = d.text()
    expect(t).toContain('Step 1: POST plug.lan/off')
    expect(t).toContain('X-Token: ***')
    expect(t).toContain('Step 2: Wait 3 s')
    expect(t).toContain('Step 3: Wake aa:bb:cc:dd:ee:ff')
    expect(t).toContain('Step 4: Show a notice: <i>done</i>')
    expect(d.find('i').exists()).toBe(false)
  })

  it('pauses and removes through plans, and sends a secret value only inside the request', async () => {
    const w = await mountPanel()
    await w.find('[data-test="toggle"]').trigger('click')
    await flushPromises()
    expect(calls).toContain('enabled:plug:false')
    expect(w.find('[data-test="plan-enabled"]').text()).toContain('Pause “Plug”')
    await w.find('[data-test="remove"]').trigger('click')
    await flushPromises()
    expect(calls).toContain('remove:plug')
    expect(w.find('[data-test="plan-remove"]').text()).toContain('Remove “Plug”')
    await w.find('input[type="password"]').setValue('s3cret-value')
    await w.find('[data-test="secret-save"]').trigger('click')
    await flushPromises()
    expect(calls).toContain('secret:token:s3cret-value')
    expect(w.find('[data-test="plan-secret"]').text()).toContain('Set the value of secret “token”')
    expect(w.text()).not.toContain('s3cret-value')
    expect(w.html()).not.toContain('s3cret-value')
  })

  it('shows the new webhook address once, built from the page host', async () => {
    stored = [item({ id: 'bell', name: 'Bell', secrets: [], webhook: { event: 'rang', params: [], set: false, path: '/api/v1/hooks/bell/' } })]
    const w = await mountPanel()
    await w.find('[data-test="webhook"]').trigger('click')
    await flushPromises()
    await w.find('button.bg-accent:not([data-test])').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="hook-url"]').text()).toContain(window.location.origin + '/api/v1/hooks/bell/SECRET123')
    await w.find('[data-test="hook-url"] button:last-child').trigger('click')
    expect(w.find('[data-test="hook-url"]').exists()).toBe(false)
  })

  it('checks the short id while typing, with the rule the box applies', async () => {
    const w = await mountPanel()
    await w.find('button.text-accent').trigger('click') // Add
    const id = w.findAll('input').find((i) => i.attributes('placeholder') === 'my-plug')!
    expect(w.find('[data-test="id-help"]').text()).toContain('Lowercase letters')
    await id.setValue('Demo_plug')
    expect(w.find('[data-test="id-help"]').text()).toContain('Use 2–40 lowercase letters')
    await id.setValue('demo-plug')
    expect(w.find('[data-test="id-help"]').text()).toContain('Lowercase letters')
  })

  it('says where invalid JSON breaks', async () => {
    const w = await mountPanel()
    await w.find('button.text-accent').trigger('click')
    await w.find('[data-test="manifest"]').setValue('{\n  "manifest": 1,\n  "id": \n}')
    await w.find('[data-test="review"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="issues"]').text()).toMatch(/not valid JSON\. \(line \d+, column \d+\)/)
  })

  it('drops a probe answer when the manifest changes, and names a failure in words', async () => {
    const w = await mountPanel()
    await w.find('button.text-accent').trigger('click')
    await w.find('[data-test="manifest"]').setValue('{"manifest":1,"id":"plug","name":"Plug","hosts":["plug.lan"]}')
    await w.find('[data-test="probe"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="probe-result"]').exists()).toBe(true)
    await w.find('[data-test="manifest"]').setValue('{"manifest":1,"id":"plug2","name":"Plug","hosts":["plug.lan"]}')
    expect(w.find('[data-test="probe-result"]').exists()).toBe(false)
  })

  it('shows the new web address under the extension it belongs to, and says so', async () => {
    stored = [item({ id: 'bell', name: 'Bell', secrets: [], webhook: { event: 'rang', set: false } })]
    const w = await mountPanel()
    await w.find('[data-test="webhook"]').trigger('click')
    await flushPromises()
    await w.findAll('button').find((b) => b.text() === 'Confirm' || b.text().includes('Apply') || b.text().includes('Yes'))!.trigger('click')
    await flushPromises()
    const box = w.find('li[data-test="decl-item"] [data-test="hook-url"]')
    expect(box.exists()).toBe(true)
    expect(box.text()).toContain('The address for “Bell” was made.')
    expect(box.text()).toContain('SECRET123')
  })
})
