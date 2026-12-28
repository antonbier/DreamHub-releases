import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { computed } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import AboutPanel from './AboutPanel.vue'
import type { SelfUpdateView } from '@/api/types'

let running: string
let view: SelfUpdateView
const calls: string[] = []

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    health: async () => ({ version: running }),
    admin: {
      selfUpdate: async (check?: boolean) => {
        calls.push(check ? 'check' : 'view')
        return view
      },
      selfUpdatePlan: async () => {
        calls.push('plan')
        return {
          plan: { id: 'p1', action: 'dreamhub.update', createdAt: '', expiresAt: '', changes: [], warnings: [{ code: 'selfupdate.restart' }] },
          release: view.latest,
        }
      },
    },
    plans: {
      apply: async (id: string) => {
        calls.push(`apply ${id}`)
        return { planId: id, action: 'dreamhub.update' }
      },
    },
  },
}))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: computed(() => 'UTC') }) }))

async function mountPanel() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(AboutPanel, { global: { plugins: [i18n] }, attachTo: document.body })
  await flushPromises()
  return w
}

describe('About DreamHub', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    running = '0.12.1'
    calls.length = 0
    view = {
      available: true,
      current: '0.12.1',
      latest: { version: '0.13.0', source: 'github', page: 'https://example.org/v0.13.0', package: 'dreamhub', notes: '### Fixed\n\n- **Live TV**: smoother' },
      checkedAt: '2026-10-31T10:00:00Z',
      run: null,
    }
  })
  afterEach(() => {
    vi.useRealTimers()
    document.body.innerHTML = ''
  })

  it('has no axe-core violations', async () => {
    const w = await mountPanel()
    expect(await axeViolations(w.element)).toEqual([])
  })

  it('offers a newer version and installs it only after the preview is confirmed', async () => {
    const w = await mountPanel()
    expect(w.text()).toContain('DreamHub 0.13.0 is available.')
    expect(w.find('a[href="https://example.org/v0.13.0"]').exists()).toBe(true)

    await w.findAll('button').find((b) => b.text().includes('Install update'))!.trigger('click')
    await flushPromises()
    expect(w.text()).toContain('DreamHub will be updated from 0.12.1 to 0.13.0.')
    expect(w.text()).toContain('DreamHub restarts during the update')
    // R3-5-02: the preview says to back up first, and where (this tab, above).
    expect(w.find('[data-test="backup-first"]').text()).toContain(en.system.backup.title)
    expect(calls).not.toContain('apply p1')

    vi.useFakeTimers()
    await w.findAll('button').find((b) => b.text() === 'Update now')!.trigger('click')
    await flushPromises()
    expect(calls).toContain('apply p1')
    expect(w.text()).toContain('DreamHub is updating to 0.13.0')
  })

  it('in the container image says how to update instead of offering to install', async () => {
    view.available = false
    view.container = true
    const w = await mountPanel()
    expect(w.text()).toContain('DreamHub 0.13.0 is available.')
    expect(w.text()).toContain('Pull the new image instead')
    expect(w.findAll('button').some((b) => b.text().includes('Install update'))).toBe(false)
  })

  it('shows the release notes', async () => {
    const w = await mountPanel()
    const notes = w.find('[data-test="notes"]')
    expect(notes.text()).toContain("What's new?")
    expect(notes.find('strong').text()).toBe('Live TV')
    expect(notes.text()).toContain('smoother')
  })

  it('says it was updated once the new version runs, and when the TV plugin changed', async () => {
    view.current = '0.13.0'
    view.latest = null
    view.run = { from: '0.12.1', to: '0.13.0', source: 'feed', startedAt: new Date().toISOString(), finished: true, ok: true, pluginChanged: true }
    const w = await mountPanel()
    expect(w.find('[data-test="updated"]').text()).toContain('DreamHub was updated from 0.12.1 to 0.13.0.')
    expect(w.text()).toContain('The TV plugin changed')
  })

  it('says when it is up to date, and checks again on request', async () => {
    view.latest = null
    const w = await mountPanel()
    expect(w.text()).toContain('You have the newest version.')
    await w.findAll('button').find((b) => b.text() === 'Check now')!.trigger('click')
    await flushPromises()
    expect(calls).toContain('check')
  })

  it('shows a failed update with its output', async () => {
    view.latest = { version: '0.13.0', source: 'feed', page: 'https://example.org/v0.13.0', package: 'dreamhub' }
    view.run = { from: '0.12.1', to: '0.13.0', source: 'feed', startedAt: '2026-10-31T10:00:00Z', finished: true, ok: false, output: 'dpkg: error processing' }
    const w = await mountPanel()
    expect(w.text()).toContain("The update to 0.13.0 didn't work.")
    expect(w.text()).toContain('dpkg: error processing')
  })

  it('shows the version only, without an install button, when writes are off', async () => {
    view.available = false
    const w = await mountPanel()
    expect(w.text()).toContain('DreamHub 0.13.0 is available.')
    expect(w.findAll('button').some((b) => b.text().includes('Install update'))).toBe(false)
  })
})
