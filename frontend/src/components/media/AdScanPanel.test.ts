import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import de from '@/locales/de.json'
import italian from '@/locales/it.json'
import { useJobsStore } from '@/stores/jobs'
import { api } from '@/api/client'
import AdScanPanel from './AdScanPanel.vue'

vi.mock('@/api/client', () => ({ ApiError: class extends Error {}, api: { media: { adScanResult: vi.fn() } } }))
enableAutoUnmount(afterEach)

const path = '/movie/Film.ts'
async function openPanel(locale: 'de' | 'it') {
  const pinia = createPinia()
  const jobs = useJobsStore(pinia)
  jobs.loaded = true
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: false, messages: { de, it: italian } })
  const w = mount(AdScanPanel, {
    props: { path, title: 'Film', channel: '', length: '', canPlay: false, canStart: true, canTrim: true },
    global: { plugins: [pinia, i18n, createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: { template: '<div />' } }] })] },
  })
  await flushPromises()
  return { w, jobs }
}

describe.each([
  { locale: 'de', kept: 'Das Original ließ sich nicht in den Papierkorb legen und liegt noch daneben als „Film - original.ts“.', changed: de.media.ads.cut.error.trim_recording_changed },
  { locale: 'it', kept: "Non è stato possibile spostare l'originale nel cestino. Si trova ancora nella stessa cartella della versione tagliata con il nome «Film - original.ts».", changed: italian.media.ads.cut.error.trim_recording_changed },
] as const)('cut feedback ($locale)', ({ locale, kept, changed }) => {
  it('names the retained original beside the cut recording', async () => {
    vi.mocked(api.media.adScanResult).mockResolvedValueOnce({
      path, analyzedAt: '2026-01-01T00:00:00Z', result: { duration: 60, blocks: [], probes: 0, trimmed: true, originalKept: '/movie/Film - original.ts' },
    })
    const { w } = await openPanel(locale)
    expect(w.text()).toContain(kept)
  })

  it('announces why the cut stopped after a replacement', async () => {
    vi.mocked(api.media.adScanResult).mockRejectedValueOnce(new Error('no analysis'))
    const { w, jobs } = await openPanel(locale)
    jobs.apply({ id: 1, kind: 'media.trim', key: path, ownerId: 1, state: 'failed', error: 'trim_recording_changed', done: 0, total: 0, createdAt: '2026-01-01T00:00:00Z' })
    await flushPromises()
    expect(w.get('[role="alert"]').text()).toBe(changed)
  })
})
