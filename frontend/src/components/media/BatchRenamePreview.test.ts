import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import BatchRenamePreview from './BatchRenamePreview.vue'

const calls: unknown[][] = []
// A preview call waits for the next gate when one is queued (an answer that
// comes late).
const gates: Promise<void>[] = []
const applied: string[] = []
const matches: unknown[] = []
let scanAnswer: Record<string, unknown> | undefined = { libraries: [{ id: '2', title: 'Serien' }] }
let applyData: Record<string, unknown> | undefined
const items: Record<string, unknown>[] = [
  { path: '/m/a.ts', before: 'a', after: 'Bones - S03E07', status: 'rename', source: 'metadata', confidence: 'sure' },
  {
    path: '/m/b.ts',
    before: 'b',
    after: 'Serie (2020)',
    status: 'rename',
    source: 'tmdb',
    confidence: 'unclear',
    candidates: [{ name: 'Serie', source: 'filename' }],
    show: { source: 'tmdb', id: 7, name: 'Die Serie', title: 'Serie' },
  },
  { path: '/m/c.ts', before: 'c', status: 'skipped', reason: 'media_in_use' },
]

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    media: {
      batchRenamePlan: async (...args: unknown[]) => {
        calls.push(args)
        const n = calls.length
        const gate = gates.shift()
        if (gate) await gate
        return { plan: { id: `p${n}`, changes: [{ type: 'recording.rename', before: '/m/a.ts', after: '/m/Bones/a.ts' }, { type: 'folder.create', after: '/m/Bones' }] }, items, ...(args[5] ? { plexScan: scanAnswer } : {}), ...(args[6] ? { jellyfinScan: jfAnswer } : {}) }
      },
      searchShows: async () => ({ results: [{ source: 'tvmaze', id: 9, name: 'Andere Serie', year: 2001 }] }),
      setShowMatch: async (body: unknown) => {
        matches.push(body)
        return { ok: true }
      },
    },
    plans: {
      apply: async (id: string) => {
        applied.push(id)
        return { planId: id, action: 'media.batchRename', data: applyData }
      },
    },
  },
}))

let jfAnswer: Record<string, unknown> = { server: 'emby' }

async function mountIt(plex = false, ai?: boolean, jellyfin = false) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(BatchRenamePreview, { props: { paths: ['/m/a.ts', '/m/b.ts', '/m/c.ts'], tmdb: true, plex, jellyfin, ai }, global: { plugins: [i18n] } })
  await flushPromises()
  return w
}

describe('BatchRenamePreview', () => {
  beforeEach(() => {
    calls.length = 0
    matches.length = 0
  })

  it('offers the Plex scan only where Plex is connected, off by default', async () => {
    let w = await mountIt()
    expect(w.find('[data-testid="plex-scan"]').exists()).toBe(false)
    w = await mountIt(true)
    const toggle = w.find('[data-testid="plex-scan-toggle"]')
    expect((toggle.element as HTMLInputElement).checked).toBe(false)
    expect(calls[calls.length - 1][5]).toBe(false)
  })

  it('asks for the scan, lists the libraries, and reports how it went', async () => {
    applyData = { plexScan: 'done' }
    const w = await mountIt(true)
    await w.find('[data-testid="plex-scan-toggle"]').setValue(true)
    await flushPromises()
    expect(calls[calls.length - 1][5]).toBe(true)
    expect(w.find('[data-testid="plex-scan-libraries"]').text()).toBe('Plex will be asked to scan: Serien')
    await w.find('button.btn-primary').trigger('click')
    await flushPromises()
    expect(w.emitted('done')![0]).toEqual([2, 'done', ['/m/Bones/a.ts'], undefined]) // the new paths, for "Write Kodi files"
    applyData = undefined
  })

  it('offers the Jellyfin / Emby scan only where such a server is set up, off by default, and names the server', async () => {
    let w = await mountIt()
    expect(w.find('[data-testid="jellyfin-scan"]').exists()).toBe(false)
    w = await mountIt(false, false, true)
    expect((w.find('[data-testid="jellyfin-scan-toggle"]').element as HTMLInputElement).checked).toBe(false)
    expect(calls[calls.length - 1][6]).toBe(false)
    applyData = { jellyfinScan: 'done' }
    await w.find('[data-testid="jellyfin-scan-toggle"]').setValue(true)
    await flushPromises()
    expect(calls[calls.length - 1][6]).toBe(true)
    expect(w.find('[data-testid="jellyfin-scan-server"]').text()).toBe('Emby will be asked to scan its libraries.')
    await w.find('button.btn-primary').trigger('click')
    await flushPromises()
    expect(w.emitted('done')![0]).toEqual([2, undefined, ['/m/Bones/a.ts'], 'done'])
    applyData = undefined
  })

  it('says why no Jellyfin / Emby scan will happen', async () => {
    jfAnswer = { error: 'jellyfin_unauthorized' }
    const w = await mountIt(false, false, true)
    await w.find('[data-testid="jellyfin-scan-toggle"]').setValue(true)
    await flushPromises()
    expect(w.find('[data-testid="jellyfin-scan-error"]').text()).toContain('refused the saved API key')
    expect(w.find('button.btn-primary').attributes('disabled')).toBeUndefined()
    jfAnswer = { server: 'emby' }
  })

  it('says why no scan will happen when Plex does not answer', async () => {
    scanAnswer = { error: 'plex_offline' }
    const w = await mountIt(true)
    await w.find('[data-testid="plex-scan-toggle"]').setValue(true)
    await flushPromises()
    expect(w.find('[data-testid="plex-scan-error"]').text()).toContain('does not answer')
    expect(w.find('button.btn-primary').attributes('disabled')).toBeUndefined() // the rename itself still works
    scanAnswer = { libraries: [{ id: '2', title: 'Serien' }] }
  })

  it('shows where each name comes from and how sure it is', async () => {
    const w = await mountIt()
    expect(w.findAll('[data-testid="source"]').map((e) => e.text())).toEqual(['Recording details', 'TMDB'])
    expect(w.findAll('[data-testid="confidence"]').map((e) => e.text())).toEqual(['Sure', 'Unclear'])
  })

  it('filters to the unclear rows', async () => {
    const w = await mountIt()
    expect(w.findAll('li')).toHaveLength(3)
    const filter = w.findAll('input[type="checkbox"]')[1]
    await filter.setValue(true)
    expect(w.findAll('li')).toHaveLength(1)
    expect(w.text()).toContain('Serie (2020)')
  })

  it('sends a chosen candidate and a typed name, and plans again', async () => {
    const w = await mountIt()
    expect(calls).toHaveLength(1)
    await w.findAll('li')[1].findAll('button').find((b) => b.text() === 'Change')!.trigger('click')
    await w.find('input[type="radio"]').setValue(true)
    await flushPromises()
    expect(calls[1][3]).toEqual({ '/m/b.ts': 'Serie' })

    await w.findAll('li')[0].findAll('button').find((b) => b.text() === 'Change')!.trigger('click')
    await w.find('input[type="text"]').setValue('Mein Name')
    await w.find('input[type="text"]').trigger('keydown.enter')
    await flushPromises()
    expect(calls[2][3]).toEqual({ '/m/b.ts': 'Serie', '/m/a.ts': 'Mein Name' })
  })

  it('says which show a row was matched to and lets the person pick another', async () => {
    const w = await mountIt()
    expect(w.findAll('[data-testid="show"]').map((e) => e.text())).toEqual(['Show: Die Serie (TMDB) Change show'])
    await w.find('[data-testid="show"] button').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="show-panel"]').text()).toContain('Andere Serie (2001)')
    const pick = w.find('[data-testid="show-panel"] button')
    await pick.trigger('click')
    await flushPromises()
    expect(matches).toEqual([{ title: 'Serie', source: 'tvmaze', id: 9, name: 'Andere Serie' }])
    expect(calls).toHaveLength(2) // planned again with the remembered show
    expect(w.find('[data-testid="show-panel"]').exists()).toBe(false)
  })

  it('can say a title is no show on that source', async () => {
    const w = await mountIt()
    await w.find('[data-testid="show"] button').trigger('click')
    await flushPromises()
    const buttons = w.findAll('[data-testid="show-panel"] button')
    await buttons[buttons.length - 1].trigger('click')
    await flushPromises()
    expect(matches).toEqual([{ title: 'Serie', source: 'tmdb', id: 0, name: '' }])
  })

  it('lets the person look for the show of a bare title nothing was matched to', async () => {
    items.push({ path: '/m/d.ts', before: 'd', after: 'Fremd', status: 'rename', source: 'metadata', confidence: 'unclear', fields: { title: 'Fremd' } })
    try {
      const w = await mountIt()
      const find = w.find('[data-testid="find-show"]')
      expect(find.text()).toContain('The automatic search found no matching series.')
      await find.find('button').trigger('click')
      await flushPromises()
      expect(w.find('[data-testid="show-panel"]').text()).toContain('Which series is “Fremd”?')
      await w.find('[data-testid="show-panel"] button').trigger('click')
      await flushPromises()
      expect(matches).toEqual([{ title: 'Fremd', source: 'tvmaze', id: 9, name: 'Andere Serie' }])
      expect(calls).toHaveLength(2)
    } finally {
      items.pop()
    }
  })

  it('applies the plan of the latest preview, not one that answered late', async () => {
    const w = await mountIt()
    let release!: () => void
    gates.push(new Promise((r) => (release = r)))
    // Two quick choices: the first preview (p2) answers after the second (p3).
    await w.findAll('li')[0].findAll('button').find((b) => b.text() === 'Change')!.trigger('click')
    await w.find('input[type="text"]').setValue('Erst')
    await w.find('input[type="text"]').trigger('keydown.enter')
    await w.findAll('li')[0].findAll('button').find((b) => b.text() === 'Change')!.trigger('click')
    await w.find('input[type="text"]').setValue('Dann')
    await w.find('input[type="text"]').trigger('keydown.enter')
    await flushPromises()
    release()
    await flushPromises()
    applied.length = 0
    await w.find('button.btn-primary').trigger('click')
    await flushPromises()
    expect(applied).toEqual(['p3'])
  })

  it('does not offer the AI when none is set up, and says so', async () => {
    const w = await mountIt(false, false)
    expect(w.find('[data-testid="ask-ai"]').exists()).toBe(false)
    expect(w.find('[data-testid="no-ai"]').text()).toContain('With no AI set up')
  })

  it('asks the AI once for the unclear rows and sends the answers back', async () => {
    const w = await mountIt()
    const ask = w.find('[data-testid="ask-ai"]')
    expect(ask.text()).toBe('Ask the AI about 1 unclear row')
    items[1] = {
      ...items[1],
      after: 'Serie - S01E02',
      source: 'ai',
      confidence: 'likely',
      ai: { fields: { title: 'Serie', season: 1, episode: 2 }, reason: 'Folge 2 in the text' },
    }
    await ask.trigger('click')
    await flushPromises()
    expect(calls[1][4]).toEqual({ ask: true, answers: {} })
    expect(w.find('[data-testid="ai-reason"]').text()).toBe('AI: Folge 2 in the text')
    expect(w.findAll('[data-testid="source"]')[1].text()).toBe('AI')
    expect(w.find('[data-testid="ask-ai"]').exists()).toBe(false) // nothing left to ask
    // Planning again sends the answer back and does not ask.
    await w.findAll('li')[0].findAll('button').find((b) => b.text() === 'Change')!.trigger('click')
    await w.find('input[type="text"]').setValue('X')
    await w.find('input[type="text"]').trigger('keydown.enter')
    await flushPromises()
    expect(calls[2][4]).toEqual({ ask: false, answers: { '/m/b.ts': items[1].ai } })
  })

  it('has the texts in every language', () => {
    for (const m of [en, de, it_]) {
      const b = (m as unknown as { media: { batch: Record<string, unknown> } }).media.batch
      for (const k of ['colBefore', 'colAfter', 'colSource', 'colConfidence', 'onlyUnclear', 'change', 'reset', 'useName', 'typeName', 'show', 'changeShow', 'showHint', 'noShows', 'notThisShow', 'forgetShow', 'askAI', 'askAIHint', 'aiReason']) {
        expect(typeof b[k]).toBe('string')
      }
      expect(Object.keys(b.source as object).sort()).toEqual(['ai', 'filename', 'manual', 'metadata', 'tmdb', 'tvmaze'])
      expect(Object.keys(b.confidence as object).sort()).toEqual(['likely', 'sure', 'unclear'])
    }
  })
})
