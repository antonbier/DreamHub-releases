import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import FolderActions from './FolderActions.vue'

const calls: unknown[][] = []
const applied: string[] = []

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    media: {
      folderCreatePlan: async (...a: unknown[]) => (calls.push(['create', ...a]), { plan: { id: 'c1' }, dir: '/m/Serien/Krimi' }),
      folderRenamePlan: async (...a: unknown[]) => (calls.push(['rename', ...a]), { plan: { id: 'r1' }, dir: '/m/Serien/Neu', files: 6, recordings: 2 }),
      folderDeletePlan: async (...a: unknown[]) => (
        calls.push(['delete', ...a]),
        {
          plan: { id: 'd1' },
          folders: [
            { path: '/m/Serien/Bones', name: 'Bones', recordings: ['a.ts', 'Staffel 1/b.ts'], recordingCount: 3, files: 6, folders: 1, bytes: 2048 },
            { path: '/m/Serien/Leer', name: 'Leer', recordings: [], recordingCount: 0, files: 0, folders: 0, bytes: 0 },
          ],
        }
      ),
    },
    plans: { apply: async (id: string) => (applied.push(id), { planId: id, action: 'x' }) },
  },
}))

function mountIt(mode: 'create' | 'rename' | 'delete', dirs: string[]) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  return mount(FolderActions, { props: { mode, dirs }, global: { plugins: [i18n], stubs: { Icon: true } } })
}

describe('FolderActions', () => {
  beforeEach(() => {
    calls.length = 0
    applied.length = 0
  })

  it('makes a folder: name, preview, confirm', async () => {
    const w = mountIt('create', ['/m/Serien/'])
    await w.find('[data-testid="folder-name"]').setValue(' Krimi ')
    await w.find('[data-testid="folder-preview"]').trigger('click')
    await flushPromises()
    expect(calls[0]).toEqual(['create', '/m/Serien/', 'Krimi'])
    expect(w.text()).toContain('An empty folder is made: /m/Serien/Krimi')
    await w.find('[data-testid="folder-confirm"]').trigger('click')
    await flushPromises()
    expect(applied).toEqual(['c1'])
    expect(w.emitted('done')![0]).toEqual(['create', 1])
  })

  it('renames a folder from its current name and says how much comes along', async () => {
    const w = mountIt('rename', ['/m/Serien/Bones/'])
    expect((w.find('[data-testid="folder-name"]').element as HTMLInputElement).value).toBe('Bones')
    expect(w.find('[data-testid="folder-preview"]').attributes('disabled')).toBeDefined() // the same name
    await w.find('[data-testid="folder-name"]').setValue('Neu')
    await w.find('[data-testid="folder-preview"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('2 recordings with 6 files')
    await w.find('[data-testid="folder-confirm"]').trigger('click')
    await flushPromises()
    expect(applied).toEqual(['r1'])
  })

  it('refuses a name with a slash before asking', async () => {
    const w = mountIt('create', ['/m/'])
    await w.find('[data-testid="folder-name"]').setValue('a/b')
    expect(w.find('[data-testid="folder-preview"]').attributes('disabled')).toBeDefined()
  })

  it('lists what a delete removes, warns it is for good, and deletes only on confirm', async () => {
    const w = mountIt('delete', ['/m/Serien/Bones', '/m/Serien/Leer'])
    await flushPromises()
    expect(calls[0]).toEqual(['delete', ['/m/Serien/Bones', '/m/Serien/Leer']])
    expect(applied).toEqual([])
    const list = w.find('[data-testid="folder-delete-list"]').text()
    expect(list).toContain('Bones')
    expect(list).toContain('3 recordings · 6 files · 1 sub-folder')
    expect(list).toContain('Staffel 1/b.ts')
    expect(list).toContain('… and 1 more recording') // 3 recordings, 2 named
    expect(list).toContain('empty folder')
    expect(w.find('[data-testid="folder-delete-warning"]').text()).toContain('for good')
    // Recordings go for good: the button waits for the tick.
    expect(w.find('[data-testid="folder-confirm"]').attributes('disabled')).toBeDefined()
    expect(w.find('[data-testid="folder-delete-ack"]').element.parentElement!.textContent).toContain('3 recordings will be deleted for good')
    await w.find('[data-testid="folder-confirm"]').trigger('click')
    await flushPromises()
    expect(applied).toEqual([])
    await w.find('[data-testid="folder-delete-ack"]').setValue(true)
    await w.find('[data-testid="folder-confirm"]').trigger('click')
    await flushPromises()
    expect(applied).toEqual(['d1'])
    expect(w.emitted('done')![0]).toEqual(['delete', 2])
  })
})
