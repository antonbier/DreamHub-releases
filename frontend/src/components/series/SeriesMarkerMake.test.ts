import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import SeriesMarkerMake from './SeriesMarkerMake.vue'

const markerSearch = vi.fn()
const markerCreatePlan = vi.fn()
const apply = vi.fn()
const markerChannels = vi.fn()
const markerRemovePlan = vi.fn()
let mayPlan = true
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: (p: string) => p !== 'timers.plan' || mayPlan }) }))
vi.mock('@/components/PlanPreview.vue', () => ({
  default: {
    props: ['plan', 'confirmLabel'],
    emits: ['confirm', 'cancel'],
    template: '<div data-testid="plan-preview"><slot /><button data-testid="confirm" @click="$emit(\'confirm\')">{{ confirmLabel }}</button></div>',
  },
}))
vi.mock('@/api/client', () => ({
  ApiError: class ApiError extends Error {
    code = 'library_marker_exists'
    constructor(code?: string) {
      super(code)
      if (code) this.code = code
    }
    details = {}
  },
  api: {
    library: {
      markerSearch: (...a: unknown[]) => markerSearch(...a),
      markerCreatePlan: (...a: unknown[]) => markerCreatePlan(...a),
      markerChannels: () => markerChannels(),
      markerRemovePlan: (...a: unknown[]) => markerRemovePlan(...a),
    },
    plans: { apply: (...a: unknown[]) => apply(...a) },
  },
}))

const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
const hit = (over: object = {}) => ({ name: 'Dark', info: 'D 2017-2020', wlid: '21034', fsid: 'dark', marker: 0, ...over })
const answer = (over: object = {}) => ({ available: true, writable: true, hits: [hit()], next: 0, ...over })

async function typeAndWait(w: ReturnType<typeof mount>, text: string) {
  await w.get('[data-testid=marker-make-open]').trigger('click')
  await w.get('[data-testid=marker-make-q]').setValue(text)
  await new Promise((r) => setTimeout(r, 520)) // the search waits for a pause in the typing
  await flushPromises()
}
const mountIt = () => mount(SeriesMarkerMake, { global: { plugins: [i18n] } })

describe('SeriesMarkerMake', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mayPlan = true
    markerChannels.mockResolvedValue({ available: true, channels: ['ZDF', 'arte', 'Das Erste'] })
  })

  // W26: while the answer to a new text is outstanding, the old hits cannot start a marker.
  it('disables the previous hits as soon as the text changes, until the new answer is in', async () => {
    markerSearch.mockResolvedValueOnce(answer({ hits: [hit({ name: 'Tatort Ukraine', fsid: 'tatort' })] }))
    const w = mountIt()
    await typeAndWait(w, 'Tatort')
    expect(w.get('[data-testid=marker-make-tatort]').attributes('disabled')).toBeUndefined()
    let release: (v: unknown) => void = () => {}
    markerSearch.mockReturnValueOnce(new Promise((r) => (release = r)))
    await w.get('[data-testid=marker-make-q]').setValue('XYZXYZ')
    expect(w.get('[data-testid=marker-make-tatort]').attributes('disabled')).toBeDefined() // during the debounce
    await new Promise((r) => setTimeout(r, 520))
    expect(w.get('[data-testid=marker-make-tatort]').attributes('disabled')).toBeDefined() // while loading
    release(answer({ hits: [] }))
    await flushPromises()
    expect(w.find('[data-testid=marker-make-tatort]').exists()).toBe(false)
    expect(w.find('[data-testid=marker-make-none]').exists()).toBe(true)
  })

  it('searches only for two letters or more, after a pause', async () => {
    markerSearch.mockResolvedValue(answer())
    const w = mountIt()
    await typeAndWait(w, 'd')
    expect(markerSearch).not.toHaveBeenCalled()
    await w.get('[data-testid=marker-make-q]').setValue('dark')
    await new Promise((r) => setTimeout(r, 520))
    await flushPromises()
    expect(markerSearch).toHaveBeenCalledOnce()
    expect(markerSearch).toHaveBeenCalledWith('dark', 0)
    expect(w.findAll('[data-testid=marker-make-hits] li')).toHaveLength(1)
  })

  it('shows eight results and the rest on request', async () => {
    markerSearch.mockResolvedValue(answer({ hits: Array.from({ length: 20 }, (_, i) => hit({ name: `Show ${i}`, fsid: `s${i}` })) }))
    const w = mountIt()
    await typeAndWait(w, 'show')
    expect(w.findAll('[data-testid=marker-make-hits] li')).toHaveLength(8)
    await w.get('[data-testid=marker-make-more]').trigger('click')
    expect(w.findAll('[data-testid=marker-make-hits] li')).toHaveLength(16)
    await w.get('[data-testid=marker-make-more]').trigger('click')
    expect(w.findAll('[data-testid=marker-make-hits] li')).toHaveLength(20)
    expect(w.find('[data-testid=marker-make-more]').exists()).toBe(false)
  })

  it('previews, confirms, and shows the series as tracked afterwards', async () => {
    markerSearch.mockResolvedValue(answer())
    markerCreatePlan.mockResolvedValue({ plan: { id: 'p1' } })
    apply.mockResolvedValue({})
    const w = mountIt()
    await typeAndWait(w, 'dark')
    await w.get('[data-testid=marker-make-dark]').trigger('click')
    await flushPromises()
    expect(markerCreatePlan).not.toHaveBeenCalled() // first the choice of seasons and channels
    await w.get('[data-testid=marker-make-preview]').trigger('click')
    await flushPromises()
    expect(markerCreatePlan).toHaveBeenCalledWith({ fsid: 'dark', wlid: '21034', name: 'Dark', info: 'D 2017-2020' })
    expect(apply).not.toHaveBeenCalled() // the preview made nothing
    expect(w.get('[data-testid=plan-preview]').text()).toContain('Seasons: All seasons. Channels: All channels.')
    await w.get('[data-testid=confirm]').trigger('click')
    await flushPromises()
    expect(apply).toHaveBeenCalledWith('p1')
    expect(w.emitted('created')).toHaveLength(1)
    expect(w.get('[data-testid=marker-make-notice]').text()).toContain('Dark')
    expect(w.find('[data-testid=marker-make-dark]').exists()).toBe(false)
    expect(w.get('[data-testid=marker-make-has-dark]').text()).toBe('Tracked')
  })

  it('offers no button for a series that has a marker, and none when the version is read-only', async () => {
    markerSearch.mockResolvedValue(answer({ hits: [hit({ marker: 2 })] }))
    const w = mountIt()
    await typeAndWait(w, 'dark')
    expect(w.get('[data-testid=marker-make-has-dark]').text()).toBe('Tracked, paused')
    expect(w.find('[data-testid=marker-make-dark]').exists()).toBe(false)
    markerSearch.mockResolvedValue(answer({ writable: false }))
    const ro = mountIt()
    await typeAndWait(ro, 'dark')
    expect(ro.find('[data-testid=marker-make-readonly]').exists()).toBe(true)
    expect(ro.find('[data-testid=marker-make-dark]').exists()).toBe(false)
  })

  it('says so when nothing is found or SerienRecorder does not answer, and hides without the right', async () => {
    markerSearch.mockResolvedValue(answer({ hits: [] }))
    const w = mountIt()
    await typeAndWait(w, 'zzz')
    expect(w.get('[data-testid=marker-make-none]').text()).toContain('zzz')
    markerSearch.mockResolvedValue(answer({ available: false, hits: [] }))
    const down = mountIt()
    await typeAndWait(down, 'dark')
    expect(down.find('[data-testid=marker-make-failed]').exists()).toBe(true)
    mayPlan = false
    expect(mountIt().find('[data-testid=marker-make]').exists()).toBe(false)
  })

  it('shows the plan error of a marker that exists meanwhile', async () => {
    markerSearch.mockResolvedValue(answer())
    const { ApiError } = await import('@/api/client')
    markerCreatePlan.mockRejectedValue(new (ApiError as unknown as new () => Error)())
    const w = mountIt()
    await typeAndWait(w, 'dark')
    await w.get('[data-testid=marker-make-dark]').trigger('click')
    await w.get('[data-testid=marker-make-preview]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid=plan-preview]').exists()).toBe(false)
    expect(w.find('[data-testid=marker-make-error]').exists()).toBe(true)
  })

  // T3: seasons from season 2 and two channels go with the plan.
  it('sends the chosen seasons and channels', async () => {
    markerSearch.mockResolvedValue(answer())
    markerCreatePlan.mockResolvedValue({ plan: { id: 'p2' } })
    const w = mountIt()
    await typeAndWait(w, 'dark')
    await w.get('[data-testid=marker-make-dark]').trigger('click')
    await flushPromises()
    await w.get('[data-test=season-specials]').trigger('change')
    await w.get('[data-test=channels-pick]').trigger('change')
    const boxes = w.findAll('[data-test=channel-list] input')
    await boxes[0].setValue(true)
    await boxes[1].setValue(true)
    await w.get('[data-testid=marker-make-preview]').trigger('click')
    await flushPromises()
    expect(markerCreatePlan).toHaveBeenCalledWith({ fsid: 'dark', wlid: '21034', name: 'Dark', info: 'D 2017-2020', seasons: { mode: 'specials' }, channels: ['arte', 'Das Erste'] })
  })

  // A marker made but the second call failed: say so and offer Delete marker.
  it('offers to delete a marker that was made only half', async () => {
    markerSearch.mockResolvedValue(answer())
    markerCreatePlan.mockResolvedValue({ plan: { id: 'p3' } })
    const { ApiError } = await import('@/api/client')
    apply.mockRejectedValueOnce(new (ApiError as unknown as new (c: string) => Error)('library_marker_partial'))
    markerRemovePlan.mockResolvedValue({ plan: { id: 'p4' } })
    apply.mockResolvedValueOnce({})
    const w = mountIt()
    await typeAndWait(w, 'dark')
    await w.get('[data-testid=marker-make-dark]').trigger('click')
    await w.get('[data-testid=marker-make-preview]').trigger('click')
    await flushPromises()
    await w.get('[data-testid=confirm]').trigger('click')
    await flushPromises()
    await w.get('[data-testid=marker-make-delete]').trigger('click')
    await flushPromises()
    expect(markerRemovePlan).toHaveBeenCalledWith('dark', true)
    await w.get('[data-testid=confirm]').trigger('click')
    await flushPromises()
    expect(apply).toHaveBeenLastCalledWith('p4')
    expect(w.get('[data-testid=marker-make-notice]').text()).toContain('deleted')
  })
})
