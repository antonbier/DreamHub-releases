import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import MovePreview from './MovePreview.vue'

const planCalls: [string[], string][] = []
const applied: string[] = []

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    media: {
      folders: async () => ({
        roots: ['/media/hdd/movie/'],
        folders: ['/media/hdd/movie', '/media/hdd/movie/Serien', '/media/hdd/movie/Serien/Bones'],
        complete: true,
      }),
      movePlan: async (paths: string[], dir: string) => {
        planCalls.push([paths, dir])
        return {
          dir,
          folders: dir.endsWith('Krimi') ? [dir] : [],
          items: [
            { path: '/media/hdd/movie/a.ts', name: 'a', status: 'move', files: 3 },
            { path: '/media/hdd/movie/b.ts', name: 'b', status: 'skipped', reason: 'media_in_use' },
          ],
          plan: { id: 'p1', changes: [] },
        }
      },
    },
    plans: {
      apply: async (id: string) => {
        applied.push(id)
        return { planId: id, action: 'media.move' }
      },
    },
  },
}))

async function mountIt() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(MovePreview, {
    props: { paths: ['/media/hdd/movie/a.ts', '/media/hdd/movie/b.ts'], current: '/media/hdd/movie/' },
    global: { plugins: [i18n], stubs: { Icon: true } },
  })
  await flushPromises()
  return w
}

describe('MovePreview', () => {
  beforeEach(() => {
    planCalls.length = 0
    applied.length = 0
  })

  it('lists the folders by their own names and starts on the current one', async () => {
    const w = await mountIt()
    const options = w.findAll('[data-testid="move-folders"] [role="option"]')
    expect(options.map((o) => o.text())).toEqual(['Recordingshere', 'Serien', 'Bones'])
    expect(options[0].attributes('aria-selected')).toBe('true')
  })

  it('moves into a new folder inside the chosen one, after the preview', async () => {
    const w = await mountIt()
    await w.findAll('[data-testid="move-folders"] [role="option"]')[1].trigger('click')
    await w.find('[data-testid="move-new-folder"]').setValue(' Krimi ')
    expect(w.text()).toContain('Recordings/Serien/Krimi')
    await w.find('[data-testid="move-preview"]').trigger('click')
    await flushPromises()
    expect(planCalls[0]).toEqual([['/media/hdd/movie/a.ts', '/media/hdd/movie/b.ts'], '/media/hdd/movie/Serien/Krimi'])
    expect(w.find('[data-testid="move-items"]').text()).toContain('3 files')
    expect(w.text()).toContain('The recording is in use right now.') // the skip reason, from error.media
    expect(w.text()).toContain('New folders: Recordings/Serien/Krimi')
    await w.find('[data-testid="move-confirm"]').trigger('click')
    await flushPromises()
    expect(applied).toEqual(['p1'])
    expect(w.emitted('done')![0]).toEqual([1, '/media/hdd/movie/Serien/Krimi'])
  })

  it('refuses a folder name the box would refuse, before asking', async () => {
    const w = await mountIt()
    await w.find('[data-testid="move-new-folder"]').setValue('a/b')
    expect(w.text()).toContain('must not start with a dot')
    expect(w.find('[data-testid="move-preview"]').attributes('disabled')).toBeDefined()
  })

  it('goes back from the preview to choose again', async () => {
    const w = await mountIt()
    await w.find('[data-testid="move-preview"]').trigger('click')
    await flushPromises()
    await w.findAll('button').find((b) => b.text() === 'Back')!.trigger('click')
    expect(w.find('[data-testid="move-folders"]').exists()).toBe(true)
  })
})
