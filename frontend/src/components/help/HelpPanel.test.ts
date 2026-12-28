import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import HelpPanel from './HelpPanel.vue'
import { useHelp } from '@/composables/useHelp'

const push = vi.fn()
let path = '/automation'
let query: Record<string, string> = {}
let guideLang = 'en'

vi.mock('vue-router', () => ({
  useRoute: () => ({ path, query }),
  useRouter: () => ({ push }),
}))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/api/client', () => ({
  api: {
    help: async () => ({
      lang: guideLang,
      title: 'Guide',
      chapters: [
        {
          id: 'whats-where',
          title: "What's where",
          sections: [
            { id: 'recordings', title: 'Recordings', body: 'Every **finished** recording, newest first.' },
            { id: 'automations', title: 'Automations', body: 'Rules that run **by themselves**.\n\n- Only tell me\n- Leave a proposal' },
            { id: 'iptv', title: 'IPTV', body: 'Internet channels from playlists. [Docs](../README.md) and [site](https://example.test). Watch TV on phone with a playlist.' },
            { id: 'live-tv', title: 'Live TV', body: 'Stream your channels.' },
          ],
        },
      ],
    }),
  },
}))

async function open(section?: string) {
  setActivePinia(createPinia())
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(HelpPanel, { attachTo: document.body, global: { plugins: [i18n], stubs: { Icon: true } } })
  useHelp().open(section)
  await flushPromises()
  return w
}

describe('Help panel', () => {
  beforeEach(() => {
    push.mockClear()
    path = '/automation'
    query = {}
    guideLang = 'en'
    useHelp().close()
    document.body.innerHTML = ''
  })

  it('opens at the section of the page it is on', async () => {
    const w = await open()
    expect(w.find('h3').text()).toBe('Automations')
    expect(w.text()).toContain('Rules that run by themselves.')
    expect(w.findAll('li').map((l) => l.text())).toEqual(['Only tell me', 'Leave a proposal'])
  })

  it('offers "Try it" examples that open an existing page with the start filled in', async () => {
    const w = await open()
    await w.findAll('button').find((b) => b.text() === 'A rule: tell me when a recording is done')!.trigger('click')
    expect(push).toHaveBeenCalledWith({ path: '/automation', query: { template: 'recordingFinished' } })
  })

  it('searches the whole guide and opens a hit', async () => {
    const w = await open()
    await w.find('#help-search').setValue('internet')
    expect(w.find('ul[aria-label="Search results"]').text()).toContain('IPTV')
    await w.find('ul[aria-label="Search results"] button').trigger('click')
    expect(w.find('h3').text()).toBe('IPTV')
    await w.find('#help-search').setValue('zzzz')
    expect(w.text()).toContain('No help article for “zzzz”.')
  })

  // W25 / F-084: the aliases come from the real locale file (help.aliases), so "watch TV on phone" finds Live TV first.
  it('finds Live TV first for the alias, not only articles that mention the words', async () => {
    const w = await open()
    await w.find('#help-search').setValue('watch TV on phone')
    const hits = w.findAll('ul[aria-label="Search results"] li')
    expect(hits.length).toBe(2)
    expect(hits[0].text()).toContain('Live TV')
  })

  it('draws a web link as a link and any other link as plain text', async () => {
    const w = await open('iptv')
    const links = w.findAll('a')
    expect(links.map((a) => a.attributes('href'))).toEqual(['https://example.test'])
    expect(links[0].attributes('rel')).toContain('noopener')
    expect(w.text()).toContain('Docs and site')
  })

  it('asks the assistant about the section, typed into its question box', async () => {
    const w = await open('recordings')
    await w.findAll('button').find((b) => b.text() === 'Ask the assistant about this')!.trigger('click')
    expect(push).toHaveBeenCalledWith({ path: '/discovery', query: { tab: 'assistant', q: 'Explain “Recordings” in DreamHub and show me how to use it.' } })
  })

  it('says when the guide is not in the language yet', async () => {
    guideLang = 'de'
    const w = await open()
    expect(w.text()).toContain('There is no guide in your language yet')
  })

  it('closes on Escape', async () => {
    const w = await open()
    await w.find('#help-panel').trigger('keydown', { key: 'Escape' })
    expect(useHelp().isOpen.value).toBe(false)
  })

  it('offers the tour and What\'s new on the index, for installs without a profile menu', async () => {
    const { useTour, useWhatsNew } = await import('@/composables/useTour')
    path = '/' // no section for this page: the index
    const w = await open()
    expect(w.find('[data-test="help-tour"]').exists()).toBe(true)
    await w.find('[data-test="help-tour"]').trigger('click')
    expect(useTour().state.active).toBe(true)
    expect(useHelp().isOpen.value).toBe(false)
    useTour().end()
    const before = useWhatsNew().state.requested
    useHelp().open()
    await flushPromises()
    await w.find('[data-test="help-whatsnew"]').trigger('click')
    expect(useWhatsNew().state.requested).toBe(before + 1)
  })

  it('moves focus to the article heading when a result opens, and Escape still closes (F-086)', async () => {
    const w = await open()
    await w.find('#help-search').setValue('Rules')
    await w.find('ul[aria-label] button').trigger('click')
    await flushPromises()
    expect(document.activeElement?.tagName).toBe('H3')
    await w.find('aside').trigger('keydown', { key: 'Escape' })
    expect(useHelp().isOpen.value).toBe(false)
    w.unmount()
  })
})
