import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import FirstStepsTile from './FirstStepsTile.vue'
import { resetFirstSteps, useFirstSteps } from '@/composables/useFirstSteps'
import { useHelp } from '@/composables/useHelp'
import { useNavigationStore } from '@/stores/navigation'

vi.mock('@/api/client', () => ({
  api: {
    settings: { get: async () => ({ sections: [] }), update: vi.fn(async () => ({})) },
    profiles: { list: async () => ({ profiles: [{ id: 1 }] }) },
    boxes: { list: async () => ({ boxes: [{ id: 'a' }, { id: 'b' }] }) },
  },
}))

async function mountTile() {
  setActivePinia(createPinia())
  resetFirstSteps()
  useHelp().close()
  useNavigationStore().navigation = { labels: 'descriptive', sections: [] }
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  await useFirstSteps().load()
  const w = mount(FirstStepsTile, { global: { plugins: [i18n], stubs: { Icon: true, RouterLink: { props: ['to'], template: '<a :href="JSON.stringify(to)"><slot /></a>' } } } })
  await flushPromises()
  return w
}

describe('First steps tile', () => {
  beforeEach(() => localStorage.clear())

  it('lists the steps with the open ones linked and the done ones ticked', async () => {
    const w = await mountTile()
    await w.find('[data-test="steps-toggle"]').trigger('click')
    await w.find('[data-test="steps-more"]').trigger('click')
    const rows = w.findAll('[data-step]')
    expect(rows.map((r) => [r.attributes('data-step'), r.attributes('data-done')])).toEqual([
      ['profiles', 'false'],
      ['boxes', 'true'],
      ['help', 'false'],
    ])
    expect(w.find('[data-step="profiles"] a').attributes('href')).toBe('"/settings/profiles"')
    expect(w.find('[data-step="boxes"] a').exists()).toBe(false) // done: nothing to open
    expect(w.text()).toContain('1 of 3 done')
  })

  it('is one line until opened: how far, and the step that comes next', async () => {
    const w = await mountTile()
    expect(w.find('[data-step]').exists()).toBe(false)
    expect(w.find('[data-test="steps-bar"]').text()).toContain('1 of 3 done')
    expect(w.find('[data-test="steps-bar"]').text()).toContain('Next:')
    await w.find('[data-test="steps-toggle"]').trigger('click')
    expect(w.find('[data-step]').exists()).toBe(true)
  })

  it('opens the guide at the first steps from the guide line', async () => {
    const w = await mountTile()
    await w.find('[data-test="steps-toggle"]').trigger('click')
    await w.find('[data-step="help"] button').trigger('click')
    expect(useHelp().isOpen.value).toBe(true)
    expect(useHelp().request.value).toBe('first-steps')
  })
})
