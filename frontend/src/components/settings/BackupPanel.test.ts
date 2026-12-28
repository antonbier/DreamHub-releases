import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { computed } from 'vue'
import { createI18n } from 'vue-i18n'
import { createPinia, setActivePinia } from 'pinia'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import BackupPanel from './BackupPanel.vue'
import type { Plan } from '@/api/types'

const calls: { name: string; args: unknown[] }[] = []

const { ApiError } = vi.hoisted(() => ({
  ApiError: class extends Error {
    code: string
    constructor(code: string) {
      super(code)
      this.code = code
    }
  },
}))

const plan = (replace: boolean): Plan => ({
  id: replace ? 'p2' : 'p1',
  action: 'system.restore',
  createdAt: '',
  expiresAt: '',
  changes: [
    { type: 'settings.tmdb.enrich', before: false, after: true },
    ...(replace ? [{ type: 'settings.push.topic', before: 'a', after: 'b' }] : []),
    { type: 'dashboard' },
    { type: 'secret.setting.tmdb.apiKey' },
    { type: 'secret.profile.replace', after: 'Anna' },
    { type: 'secret.profile.add', after: 'Ben' },
    { type: 'secret.ca', before: 'aa', after: 'bb' },
  ],
  warnings: [
    ...(replace ? [] : [{ code: 'backup.kept', params: { settings: ['push.topic'] } }]),
    { code: 'backup.caReplaced' },
  ],
})

vi.mock('@/api/client', () => ({
  ApiError,
  api: {
    tls: async () => ({ enabled: true }),
    system: {
      backupSections: async () => ({ sections: [] }),
      storedBackups: async () => ({ dir: '/backups', files: [{ name: 'b.json', sizeBytes: 10, createdAt: '2026-11-10T10:00:00Z' }] }),
      backup: async (...args: unknown[]) => {
        calls.push({ name: 'backup', args })
        return { version: 1, exportedAt: '2026-11-10T10:00:00Z', settings: {}, dashboard: { tiles: [] } }
      },
      backupEncrypted: async (...args: unknown[]) => {
        calls.push({ name: 'backupEncrypted', args })
        return { version: 2, exportedAt: '2026-11-10T10:00:00Z', encrypted: {} }
      },
      restorePlan: async (...args: unknown[]) => {
        calls.push({ name: 'restorePlan', args })
        const opts = args[1] as { replaceInstallation?: boolean; password?: string }
        if (opts.password !== 'correct horse battery') throw new ApiError(opts.password ? 'backup_password_wrong' : 'backup_password_required')
        return { plan: plan(!!opts.replaceInstallation) }
      },
      restoreStoredPlan: async (...args: unknown[]) => {
        calls.push({ name: 'restoreStoredPlan', args })
        const opts = args[1] as { password?: string }
        if (!opts.password) throw new ApiError('backup_password_required')
        return { plan: plan(false) }
      },
    },
    plans: {
      apply: async (id: string) => {
        calls.push({ name: 'apply', args: [id] })
        return { planId: id }
      },
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: computed(() => 'UTC') }) }))
vi.mock('@/composables/usePlanError', () => ({ usePlanError: () => ({ planErrorMessage: (e: { code?: string }) => `error:${e.code}` }) }))

async function mountPanel() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(BackupPanel, { global: { plugins: [i18n] }, attachTo: document.body })
  await flushPromises()
  return w
}

const button = (w: VueWrapper, text: string) => w.findAll('button').find((b) => b.text() === text)!

async function upload(w: VueWrapper, content: unknown) {
  const input = w.find('input[type="file"]')
  const file = new File([JSON.stringify(content)], 'b.json', { type: 'application/json' })
  Object.defineProperty(input.element, 'files', { value: [file], configurable: true })
  await input.trigger('change')
  await flushPromises()
}

describe('Backup & restore', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    calls.length = 0
    URL.createObjectURL = () => 'blob:x'
    URL.revokeObjectURL = () => {}
  })
  afterEach(() => {
    document.body.innerHTML = ''
  })

  it('has no axe-core violations', async () => {
    const w = await mountPanel()
    expect(await axeViolations(w.element)).toEqual([])
  })

  it('offers secrets and the CA only with a good password, and seals the download with them', async () => {
    const w = await mountPanel()
    const [pw, repeat] = w.findAll('input[type="password"]')
    const secrets = w.find('#backup-include-secrets')
    expect((secrets.element as HTMLInputElement).disabled).toBe(true)

    await pw.setValue('short')
    expect(w.text()).toContain('At least 12 characters.')
    expect((button(w, 'Download backup').element as HTMLButtonElement).disabled).toBe(true)

    await pw.setValue('correct horse battery')
    await repeat.setValue('correct horse batter')
    expect(w.text()).toContain('The two passwords differ.')
    await repeat.setValue('correct horse battery')
    expect(w.text()).toContain('Strong.')
    expect((secrets.element as HTMLInputElement).disabled).toBe(false)

    await secrets.setValue(true)
    await w.find('#backup-include-ca').setValue(true)
    await button(w, 'Download backup').trigger('click')
    await flushPromises()
    expect(calls).toEqual([{ name: 'backupEncrypted', args: ['correct horse battery', undefined, undefined, { secrets: true, ca: true }] }])
  })

  it('downloads a plain backup without a password', async () => {
    const w = await mountPanel()
    await button(w, 'Download backup').trigger('click')
    await flushPromises()
    expect(calls.map((c) => c.name)).toEqual(['backup'])
  })

  it('asks for the password of an encrypted file and groups the preview', async () => {
    const w = await mountPanel()
    await upload(w, { version: 2, exportedAt: '2026-11-10T10:00:00Z', encrypted: { kdf: 'argon2id' } })
    expect(calls).toEqual([])
    expect(w.text()).toContain('This backup is encrypted. Enter its password.')

    const pw = w.find('form input[type="password"]')
    await pw.setValue('wrong password!!')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(w.text()).toContain('error:backup_password_wrong')

    await pw.setValue('correct horse battery')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(w.find('form').exists()).toBe(false)
    const text = w.text()
    expect(text).toContain('Kept here')
    expect(text).toContain('DreamHub keeps the current values for push topic')
    expect(text).toContain('Changed')
    expect(text).toContain('Settings: TMDB: Load pictures, ratings and overviews')
    expect(text).toContain("The start page's layout")
    expect(text).toContain('Taken over from the encrypted part')
    expect(text).toContain('Keys and passwords: TMDB: API key')
    expect(text).toContain('Profiles replaced: Anna')
    expect(text).toContain('Profiles added: Ben')
    expect(text).toContain('The certificate authority')
    expect(text).toContain('A profile whose PIN changes is signed out')
    // The kept note is in its group, not repeated as a warning.
    expect(text.split('keeps the current values for push topic').length).toBe(2)
    expect(text).toContain("will use the other installation's certificate authority")

    await w.find('#backup-replace-installation').setValue(true)
    await flushPromises()
    const last = calls[calls.length - 1]
    expect(last.name).toBe('restorePlan')
    expect(last.args[1]).toEqual({ replaceInstallation: true, password: 'correct horse battery' })
    expect(w.text()).not.toContain('Kept here')
    expect(w.text()).toContain('Settings: TMDB: Load pictures, ratings and overviews and Messages on your phone (ntfy): Topic')

    // The preview's confirm (the stored list has its own "Restore" links above).
    await w.findAll('button').filter((b) => b.text() === 'Restore').at(-1)!.trigger('click')
    await flushPromises()
    expect(calls[calls.length - 1]).toEqual({ name: 'apply', args: ['p2'] })
    expect(w.text()).toContain('Restored from the backup.')
  })

  it('asks for the password of a stored backup when the box says it needs one', async () => {
    const w = await mountPanel()
    await w.findAll('button').find((b) => b.text() === 'Restore')!.trigger('click')
    await flushPromises()
    expect(w.text()).toContain('This backup is encrypted. Enter its password.')
    await w.find('form input[type="password"]').setValue('correct horse battery')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(calls[calls.length - 1]).toEqual({ name: 'restoreStoredPlan', args: ['b.json', { replaceInstallation: false, password: 'correct horse battery' }] })
    expect(w.text()).toContain('Profiles replaced: Anna')
  })
})
