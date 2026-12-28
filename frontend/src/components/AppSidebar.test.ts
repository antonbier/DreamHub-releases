import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createRouter, createMemoryHistory } from 'vue-router'
import en from '@/locales/en.json'
import AppSidebar from './AppSidebar.vue'
import type { NavSection } from '@/api/types'

vi.mock('@/api/client', () => ({ api: { proposals: { list: async () => ({ proposals: [] }) } } }))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))

const sections: NavSection[] = [
  { id: 'media', label: 'nav.group.media', items: [{ id: 'media', kind: 'hub', label: 'hub.media', icon: 'recordings', path: '/media', status: 'available' }] },
  { id: 'device', label: 'nav.group.device', items: [{ id: 'channels', kind: 'hub', label: 'hub.channels', icon: 'list', path: '/channels', status: 'available' }] },
  {
    id: 'bottom',
    items: [
      { id: 'device', kind: 'hub', label: 'hub.device', icon: 'admin', path: '/device', status: 'available' },
      { id: 'settings', kind: 'core', label: 'nav.settings', icon: 'settings', path: '/settings' },
    ],
  },
]

async function mountIt() {
  setActivePinia(createPinia())
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<i/>' } }] })
  const w = mount(AppSidebar, { props: { sections }, global: { plugins: [i18n, router, createPinia()] } })
  await flushPromises()
  return w
}

// R3-1-04: Box admin, Settings and the Channel list (alone in the group
// "Box") cannot be told apart by name; each says under it what it holds.
describe('AppSidebar', () => {
  it('says under Box admin, Settings and Channel list what they hold', async () => {
    const text = (await mountIt()).text()
    expect(text).toContain(`${en.hub.device}${en.sidebar.hint.device}`)
    expect(text).toContain(`${en.nav.settings}${en.sidebar.hint.settings}`)
    expect(text).toContain(`${en.hub.channels}${en.sidebar.hint.channels}`)
    expect(text).not.toContain(`${en.hub.media}${en.sidebar.notSetUp}`)
  })
})
