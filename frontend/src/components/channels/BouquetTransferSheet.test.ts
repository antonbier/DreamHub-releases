import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import BouquetTransferSheet from './BouquetTransferSheet.vue'
import { ApiError } from '@/api/client'

const exportBouquet = vi.fn()
const planImport = vi.fn()
const apply = vi.fn()
vi.mock('@/api/client', () => {
  class ApiError extends Error {
    code = ''
    details: unknown
    constructor(_status: number, code: string, message: string, _id?: string, details?: unknown) {
      super(message)
      this.code = code
      this.details = details
    }
  }
  return {
    ApiError,
    api: { channels: { exportBouquet: (...a: unknown[]) => exportBouquet(...a), planImport: (...a: unknown[]) => planImport(...a) }, plans: { apply: (...a: unknown[]) => apply(...a) } },
  }
})
vi.mock('@/composables/usePlanError', () => ({ usePlanError: () => ({ planErrorMessage: (e: { code?: string }) => `E:${e.code}` }) }))

const bouquets = [
  { ref: 'b1', name: 'Free TV', kind: 'tv' as const, count: 4 },
  { ref: 'b2', name: 'Kids', kind: 'tv' as const, count: 2 },
]
const exported = { filename: 'free_tv.m3u', mime: 'audio/x-mpegurl', content: '#EXTM3U\n', format: 'm3u', entries: 3, headings: 1, left: 2, streams: 3, masked: 2, unchecked: 1, full: false }
const plan = { id: 'p1', action: 'channels.import', summary: 's', changes: [{ type: 'channel.add', after: { name: 'Alpha', to: 5 } }], warnings: [], expiresAt: '2026-11-30T12:10:00Z' }
const counts = { total: 9, new: 4, already: 2, unknown: 1, invalid: 1, twice: 1, headings: 0, masked: 1, streams: 4 }

function mountSheet(props: Record<string, unknown>, locale = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  return mount(BouquetTransferSheet, {
    props: { bouquets, ...props } as never,
    global: { plugins: [i18n], stubs: { PlanPreview: { props: ['plan'], template: '<div data-test="preview"><slot /><button data-test="confirm" @click="$emit(\'confirm\')">go</button></div>' } } },
  })
}

async function pickFile(w: ReturnType<typeof mountSheet>, name: string, text: string) {
  const input = w.get('[data-test="import-file"]')
  Object.defineProperty(input.element, 'files', { value: [new File([text], name, { type: 'text/plain' })], configurable: true })
  await input.trigger('change')
}

beforeEach(() => {
  vi.clearAllMocks()
  exportBouquet.mockResolvedValue(exported)
  planImport.mockResolvedValue({ plan, counts, skipped: [{ name: 'Nowhere', reason: 'unknown' }], format: 'm3u' })
  apply.mockResolvedValue(undefined)
})

describe('BouquetTransferSheet import help', () => {
  it('shows what each file type looks like before a file is picked, so nobody has to guess', () => {
    const w = mountSheet({ mode: 'import' })
    const help = w.get('[data-test="import-formats"]')
    expect(help.text()).toContain('header row')
    expect(help.text()).toContain('name,address,group')
    expect(help.text()).toContain('#EXTM3U')
    expect(help.text()).toContain('#NAME')
    expect(help.text()).toContain('Export a bouquet first')
  })
})

describe('BouquetTransferSheet export', () => {
  it('masks the logins by default, says what it hid and what it left, and asks for the full file only on purpose', async () => {
    const w = mountSheet({ mode: 'export', bouquet: bouquets[0] })
    expect(w.get('[data-test="export-full-note"]').text()).toContain('USER and PASS')
    await w.get('[data-test="format-m3u"]').setValue(true)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(exportBouquet).toHaveBeenCalledWith('b1', 'm3u', false)
    expect(w.get('[data-test="export-masked"]').text()).toContain('2 addresses')
    expect(w.get('[data-test="export-unchecked"]').text()).toContain('1 address')
    expect(w.get('[data-test="export-left"]').text()).toContain('2 tuner channels')
    expect(w.find('[data-test="export-unmasked"]').exists()).toBe(false)

    // the choice changes: the file is made again, with the warning on screen
    await w.get('[data-test="export-full"]').setValue(true)
    expect(w.find('[data-test="export-result"]').exists()).toBe(false)
    expect(w.get('[data-test="export-full-note"]').text()).toContain('with their logins')
    exportBouquet.mockResolvedValue({ ...exported, full: true, masked: 0, unchecked: 0 })
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(exportBouquet).toHaveBeenLastCalledWith('b1', 'm3u', true)
    expect(w.find('[data-test="export-unmasked"]').exists()).toBe(true)
    expect(w.find('[data-test="export-masked"]').exists()).toBe(false)
  })
})

describe('BouquetTransferSheet import', () => {
  it('shows the counts first and writes only after the preview is confirmed', async () => {
    const w = mountSheet({ mode: 'import' })
    expect((w.get('[data-test="import-review"]').element as HTMLButtonElement).disabled).toBe(true)
    await pickFile(w, 'userbouquet.my_list.tv', '#NAME x')
    expect((w.get('[data-test="import-name"]').element as HTMLInputElement).value).toBe('my list')
    await w.get('[data-test="import-headings"]').setValue(true)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(planImport).toHaveBeenCalledTimes(1)
    const [blob, target] = planImport.mock.calls[0]
    expect(await (blob as Blob).text()).toBe('#NAME x')
    expect(target).toEqual({ newName: 'my list', kind: 'tv', headings: true })
    expect(apply).not.toHaveBeenCalled()
    expect(w.get('[data-test="import-counts"]').text()).toBe('4 of 9 will be added.')
    expect(w.get('[data-test="import-detected"]').text()).toBe('Read as: M3U list')
    expect(w.get('[data-test="import-unknown"]').text()).toContain('1 tuner channel is not known to this box')
    expect(w.get('[data-test="import-masked"]').text()).toContain('USER and PASS')
    expect(w.text()).toContain('“Nowhere”: not on this box')
    expect(w.get('[data-test="preview"]').text()).toContain('"Alpha" is added')

    await w.get('[data-test="confirm"]').trigger('click')
    await flushPromises()
    expect(apply).toHaveBeenCalledWith('p1')
    expect(w.emitted('done')?.[0]).toEqual(['4 entries imported.'])
  })

  it('goes into the chosen existing bouquet', async () => {
    const w = mountSheet({ mode: 'import', bouquet: bouquets[1] })
    await w.get('[data-test="target-existing"]').setValue(true)
    expect((w.get('[data-test="import-existing"]').element as HTMLSelectElement).value).toBe('b2')
    await pickFile(w, 'a.csv', 'name;address\n')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(planImport.mock.calls[0][1]).toEqual({ bouquet: 'b2', headings: false })
  })

  it('picks the first bouquet when the list arrives after the sheet opened (Tools)', async () => {
    const w = mountSheet({ mode: 'import', bouquets: [] })
    await w.get('[data-test="target-existing"]').setValue(true)
    await w.setProps({ bouquets })
    await pickFile(w, 'a.csv', 'name;address\n')
    expect((w.get('[data-test="import-existing"]').element as HTMLSelectElement).value).toBe(bouquets[0].ref)
    expect(w.get('[data-test="import-review"]').attributes('disabled')).toBeUndefined()
  })

  it('says why nothing can be added and lists what was left out', async () => {
    planImport.mockRejectedValue(new ApiError(409, 'channels_import_empty', 'x', undefined, { skipped: [{ name: 'Nowhere', reason: 'unknown' }] } as never))
    const w = mountSheet({ mode: 'import', bouquet: bouquets[0] })
    await pickFile(w, 'a.m3u', '#EXTM3U')
    await w.get('[data-test="target-new"]').setValue(true)
    await w.get('form').trigger('submit')
    await flushPromises()
    // A note, not an error: the file is fine, it only has nothing new.
    expect(w.get('[data-test="import-note"]').text()).toBe('E:channels_import_empty')
    expect(w.find('[data-test="import-error"]').exists()).toBe(false)
    expect(w.text()).toContain('“Nowhere”: not on this box')
    expect(w.find('[data-test="preview"]').exists()).toBe(false)
  })

  it('is written in German and Italian too', () => {
    for (const [locale, word] of [['de', 'Bouquet importieren'], ['it', 'Importa un bouquet']] as const) {
      const w = mountSheet({ mode: 'import' }, locale)
      expect(w.text()).toContain(word)
    }
  })
})
