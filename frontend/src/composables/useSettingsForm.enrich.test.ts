import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { useSettingsForm } from './useSettingsForm'
import { useEnrichStore } from '@/stores/enrich'
import type { SettingSection } from '@/api/types'

// Saving a TMDB setting or the plugin-data switch makes the web interface forget what it was told about titles:
// the answers were true for the old settings.

const f = (key: string, value: unknown) => ({ key, type: 'string', scope: 'global', label: key, hasValue: true, isDefault: false, value }) as never
let server: Record<string, string>
const view = () => ({
  sections: [
    { id: 'tmdb', label: 'tmdb', tab: 'library', fields: [f('tmdb.apiKey', server['tmdb.apiKey'])] },
    { id: 'library', label: 'library', tab: 'library', fields: [f('library.pluginData', server['library.pluginData'])] },
    { id: 'other', label: 'other', tab: 'general', fields: [f('general.x', server['general.x'])] },
  ] as unknown as SettingSection[],
})

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    settings: {
      get: async () => view(),
      update: async (values: Record<string, string>) => {
        Object.assign(server, values)
        return view()
      },
    },
  },
}))

beforeEach(() => {
  setActivePinia(createPinia())
  server = { 'tmdb.apiKey': 'a', 'library.pluginData': 'true', 'general.x': '1' }
})

describe('saving settings that change what a title lookup says', () => {
  it.each([
    ['a TMDB setting', 0, 'tmdb.apiKey', true],
    ['the plugin-data switch', 1, 'library.pluginData', true],
    ['an unrelated setting', 2, 'general.x', false],
  ])('%s', async (_name, index, key, resets) => {
    const form = useSettingsForm()
    await form.load()
    const spy = vi.spyOn(useEnrichStore(), 'reset')
    form.setValue(key, 'changed')
    await form.saveSection(form.sections.value[index])
    expect(spy).toHaveBeenCalledTimes(resets ? 1 : 0)
  })
})
