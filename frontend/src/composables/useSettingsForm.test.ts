import { beforeEach, describe, expect, it, vi } from 'vitest'
import { useSettingsForm } from './useSettingsForm'
import type { SettingSection } from '@/api/types'

// Saving one section must not touch what is typed in the others (review of
// 2026-12-06: it used to overwrite every draft with the server's values, so a
// refused section lost its edits as soon as a later one saved).

const f = (key: string, value: unknown) => ({ key, type: 'string', scope: 'global', label: key, hasValue: true, isDefault: false, value }) as never
const sec = (id: string, fields: unknown[]) => ({ id, label: id, tab: 'general', fields }) as unknown as SettingSection

let server: Record<string, string>
const view = () => ({ sections: [sec('a', [f('a.x', server['a.x'])]), sec('b', [f('b.y', server['b.y'])]), sec('c', [f('c.z', server['c.z'])])] })
let failFor = ''

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    settings: {
      get: async () => view(),
      update: async (values: Record<string, string>) => {
        if (failFor && failFor in values) throw new Error('refused')
        Object.assign(server, values)
        return view()
      },
    },
  },
}))

beforeEach(() => {
  server = { 'a.x': '1', 'b.y': '2', 'c.z': '3' }
  failFor = ''
})

async function ready() {
  const form = useSettingsForm()
  await form.load()
  return form
}

describe('useSettingsForm saveSection', () => {
  it('keeps the unsaved edits of the other sections', async () => {
    const form = await ready()
    form.setValue('a.x', 'A')
    form.setValue('b.y', 'B')
    await form.saveSection(form.sections.value[0])
    expect(form.drafts['a.x']).toBe('A')
    expect(form.sectionDirty(form.sections.value[0])).toBe(false) // saved
    expect(form.drafts['b.y']).toBe('B') // untouched
    expect(form.sectionDirty(form.sections.value[1])).toBe(true) // still to save
  })

  it('does not lose the edits of a refused section when a later one is saved', async () => {
    failFor = 'a.x'
    const form = await ready()
    form.setValue('a.x', 'A')
    form.setValue('c.z', 'C')
    await expect(form.saveSection(form.sections.value[0])).rejects.toThrow()
    await form.saveSection(form.sections.value[2])
    expect(form.drafts['a.x']).toBe('A')
    expect(form.sectionDirty(form.sections.value[0])).toBe(true)
    expect(form.sectionDirty(form.sections.value[2])).toBe(false)
    expect(server['c.z']).toBe('C')
  })

  it('takes the values of untouched fields from the server', async () => {
    const form = await ready()
    form.setValue('a.x', 'A')
    server['b.y'] = 'changed elsewhere'
    await form.saveSection(form.sections.value[0])
    expect(form.drafts['b.y']).toBe('changed elsewhere')
    expect(form.sectionDirty(form.sections.value[1])).toBe(false)
  })
})
