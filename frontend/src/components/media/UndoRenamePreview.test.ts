import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import UndoRenamePreview from './UndoRenamePreview.vue'

const applied: string[] = []
let refuse = false

vi.mock('@/api/client', () => {
  class ApiError extends Error {
    code: string
    details?: unknown
    constructor(code: string, details?: unknown) {
      super(code)
      this.code = code
      this.details = details
    }
  }
  return {
    ApiError,
    api: {
      media: {
        undoPlan: async (id: number) => {
          if (refuse) throw new ApiError('undo_changed', { problems: [{ path: '/m/Bones S03E07.ts', reason: 'changed' }] })
          return {
            plan: { id: `p${id}` },
            folders: ['/m/Bones'],
            items: [
              { from: '/m/Bones/Bones S03E07.ts', to: '/m/2015 - Bones.ts', before: 'Bones S03E07', after: '2015 - Bones', files: 3 },
              { from: '/m/Bones/Bones S03E08.ts', to: '/m/2016 - Bones.ts', before: 'Bones S03E08', after: '2016 - Bones', files: 2 },
            ],
          }
        },
      },
      plans: {
        apply: async (id: string) => {
          applied.push(id)
          return {}
        },
      },
    },
  }
})

function mountIt() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  return mount(UndoRenamePreview, { props: { id: 7 }, global: { plugins: [i18n] } })
}

describe('UndoRenamePreview', () => {
  beforeEach(() => {
    applied.length = 0
    refuse = false
  })

  it('previews every recording going back and applies on the yes', async () => {
    const w = mountIt()
    await flushPromises()
    expect(w.text()).toContain('2 recordings get their old names back')
    expect(w.text()).toContain('2015 - Bones')
    expect(w.text()).toContain('/m/Bones')
    expect(applied).toEqual([])
    await w.find('button.btn-primary').trigger('click')
    await flushPromises()
    expect(applied).toEqual(['p7'])
    expect(w.emitted('done')?.[0]).toEqual([2])
  })

  it('names the files that changed and offers no yes', async () => {
    refuse = true
    const w = mountIt()
    await flushPromises()
    expect(w.text()).toContain('Bones S03E07.ts — has been changed since')
    expect(w.find('button.btn-primary').attributes('disabled')).toBeDefined()
  })

  it('has its texts in German and Italian', () => {
    const keys = (o: Record<string, unknown>, p = ''): string[] =>
      Object.entries(o).flatMap(([k, v]) => (typeof v === 'object' && v ? keys(v as Record<string, unknown>, `${p}${k}.`) : [`${p}${k}`]))
    const want = keys((en as unknown as { media: { undo: Record<string, unknown> } }).media.undo)
    expect(keys((de as unknown as { media: { undo: Record<string, unknown> } }).media.undo)).toEqual(want)
    expect(keys((it_ as unknown as { media: { undo: Record<string, unknown> } }).media.undo)).toEqual(want)
  })
})
