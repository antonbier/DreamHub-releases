import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import IptvStarNote from './IptvStarNote.vue'

const mountNote = (folders: { id: number; name: string }[]) =>
  mount(IptvStarNote, { props: { name: 'Das Erste', folders }, global: { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en } })] } })

describe('IptvStarNote', () => {
  it('offers the folders in the same gesture as the star', async () => {
    const w = mountNote([{ id: 1, name: 'Kids' }, { id: 2, name: 'News' }])
    expect(w.text()).toContain('Saved “Das Erste” to your favourites.')
    await w.findAll('button').find((b) => b.text() === 'News')!.trigger('click')
    expect(w.emitted('folder')).toEqual([[2]])
  })

  it('starts a folder when there is none, and can be closed', async () => {
    const w = mountNote([])
    expect(w.text()).toContain('no folders yet')
    await w.findAll('button').find((b) => b.text() === 'New folder…')!.trigger('click')
    await w.find('input').setValue('  Sport ')
    await w.find('form').trigger('submit')
    expect(w.emitted('create')).toEqual([['Sport']])
    await w.findAll('button').find((b) => b.text() === 'Not now')!.trigger('click')
    expect(w.emitted('close')).toHaveLength(1)
  })
})
