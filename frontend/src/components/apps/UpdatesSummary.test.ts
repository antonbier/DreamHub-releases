import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { computed, ref } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createRouter, createMemoryHistory } from 'vue-router'
import en from '@/locales/en.json'
import UpdatesSummary from './UpdatesSummary.vue'
import type { UpdatesView } from '@/api/types'

const summary = ref<UpdatesView | null>({
  packages: [{ name: 'enigma2-plugin-x', from: '1', to: '2' }],
  containers: [],
  count: 1,
  selfUpdate: false,
  window: { closed: false },
  auto: { containers: false, packages: false },
})
vi.mock('@/composables/useUpdates', () => ({ useUpdates: () => ({ summary, reload: async () => {} }) }))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: computed(() => 'UTC') }) }))
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    apps: {
      updatesPlan: async () => ({
        plan: { id: 'p1', action: 'updates.all', createdAt: '', expiresAt: '', changes: [], warnings: [] },
        steps: [{ kind: 'package', name: 'enigma2-plugin-x', change: 'upgrade', from: '1', to: '2' }],
        skipped: [],
        order: [],
      }),
    },
    plans: { apply: async () => ({}) },
  },
}))

// R3-5-02: before "Update all" runs, the preview says where to back up.
describe('UpdatesSummary', () => {
  it('names Settings → System → Backup & restore in the preview, as a link', async () => {
    setActivePinia(createPinia())
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<i/>' } }] })
    const w = mount(UpdatesSummary, { global: { plugins: [i18n, router] } })
    await flushPromises()
    expect(w.find('[data-test="backup-first"]').exists()).toBe(false)
    await w.findAll('button').find((b) => b.text() === en.updates.all)!.trigger('click')
    await flushPromises()
    const line = w.find('[data-test="backup-first"]')
    expect(line.text()).toContain(`${en.nav.settings} → ${en.settings.group.system.title} → ${en.system.backup.title}`)
    expect(line.find('a').attributes('href')).toBe('/settings/system')
  })
})
