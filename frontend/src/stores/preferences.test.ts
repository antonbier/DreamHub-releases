import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {
    status = 0
  },
  api: {
    settings: {
      get: vi.fn(async () => ({ sections: [{ id: 'general', fields: [{ key: 'general.appearance', value: 'light' }] }] })),
      update: vi.fn(),
    },
  },
}))

import { usePreferencesStore } from './preferences'
import { api } from '@/api/client'
import { i18n } from '@/i18n'

describe('appearance', () => {
  beforeEach(() => {
    localStorage.clear()
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  it('follows the setting on the server until this device picks one', async () => {
    const p = usePreferencesStore()
    await p.load()
    expect(p.appearance).toBe('light')
    expect(document.documentElement.getAttribute('data-theme')).toBe('light')
  })

  it('a device’s own pick wins and is not sent to the server', async () => {
    const p = usePreferencesStore()
    p.setAppearance('dark')
    expect(api.settings.update).not.toHaveBeenCalled()
    setActivePinia(createPinia()) // a reload
    const again = usePreferencesStore()
    await again.load()
    expect(again.appearance).toBe('dark')
  })
})

describe('language on a fresh install', () => {
  const general = (fields: Record<string, unknown>) => ({
    sections: [{ id: 'general', fields: Object.entries(fields).map(([key, value]) => ({ key, value })) }],
  })
  beforeEach(() => {
    localStorage.clear()
    setActivePinia(createPinia())
    vi.clearAllMocks()
    i18n.global.locale.value = 'de' // the browser speaks German
  })

  it('keeps the browser language until setup is done, and saves it', async () => {
    vi.mocked(api.settings.get).mockResolvedValueOnce(general({ 'general.language': 'en', 'general.setupDone': false }) as never)
    const p = usePreferencesStore()
    await p.load()
    expect(p.language).toBe('de')
    expect(i18n.global.locale.value).toBe('de')
    expect(api.settings.update).toHaveBeenCalledWith({ 'general.language': 'de' })
  })

  it('the server setting wins once setup is done', async () => {
    vi.mocked(api.settings.get).mockResolvedValueOnce(general({ 'general.language': 'it', 'general.setupDone': true }) as never)
    const p = usePreferencesStore()
    await p.load()
    expect(p.language).toBe('it')
    expect(api.settings.update).not.toHaveBeenCalled()
  })
})
