import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import { isHD, useGuideFilters } from './useGuideFilters'
import { zonedUnix } from '@/lib/zonedTime'
import type { Timer } from '@/api/types'

vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: ref('Europe/Berlin') }) }))
let infos: Record<string, { kind: 'movie' | 'tv'; rating?: number; votes?: number }> = {}
vi.mock('@/stores/enrich', () => ({ useEnrichStore: () => ({ enabled: true, info: (t: string) => infos[t] }) }))

const REF = '1:0:19:283D:3FB:1:C00000:0:0:0:'
const at = (h: number, m: number) => zonedUnix('Europe/Berlin', 0, h, m)
const prog = (title: string, start: number, extra = {}) => ({ title, start, duration: 3600, serviceReference: REF, serviceName: 'Das Erste HD', ...extra })

describe('useGuideFilters', () => {
  beforeEach(() => {
    localStorage.clear()
    infos = {}
    setActivePinia(createPinia())
  })

  it('passes everything with no filter on', () => {
    const { passes, active } = useGuideFilters()
    expect(active.value).toBe(false)
    expect(passes(prog('Anything', at(12, 0)))).toBe(true)
  })

  it('searches the title, from a time of day, and counts what is on', () => {
    const { f, passes, count } = useGuideFilters()
    f.query = 'tat'
    f.from = '20:15'
    expect(count.value).toBe(2)
    expect(passes(prog('Tatort', at(20, 15)))).toBe(true)
    expect(passes(prog('Tatort', at(19, 0)))).toBe(false)
    expect(passes(prog('Quiz', at(21, 0)))).toBe(false)
  })

  it('"now" means airing at this moment', () => {
    const { f, passes } = useGuideFilters()
    f.running = true
    const now = Date.now() / 1000
    expect(passes(prog('A', now - 600))).toBe(true)
    expect(passes(prog('B', now + 600))).toBe(false)
  })

  it('with / without timer uses the box timers', () => {
    const start = at(20, 15)
    const timers = ref([{ serviceReference: REF, begin: start - 300, end: start + 3900, disabled: false, justPlay: false }] as Timer[])
    const { f, passes } = useGuideFilters(timers)
    f.timer = 'with'
    expect(passes(prog('A', start))).toBe(true)
    expect(passes(prog('B', start + 7200))).toBe(false)
    f.timer = 'without'
    expect(passes(prog('A', start))).toBe(false)
    expect(passes(prog('B', start + 7200))).toBe(true)
  })

  it('HD by service type or name', () => {
    expect(isHD(REF, 'Das Erste')).toBe(true)
    expect(isHD('1:0:1:1:1:1:C00000:0:0:0:', 'RTL')).toBe(false)
    expect(isHD('4097:0:1:0:0:0:0:0:0:0:http%3a//x:Foo', 'Foo UHD')).toBe(true)
    const { f, passes } = useGuideFilters()
    f.hd = true
    expect(passes(prog('A', at(20, 0), { serviceReference: '1:0:1:1:1:1:C00000:0:0:0:', serviceName: 'RTL' }))).toBe(false)
  })

  it('kind and rating need enrichment, unknown titles do not pass', () => {
    infos = { Film: { kind: 'movie', rating: 7.6, votes: 100 }, Show: { kind: 'tv', rating: 6.2, votes: 100 } }
    const { f, passes } = useGuideFilters()
    f.kind = 'movie'
    expect(passes(prog('Film', at(20, 0)))).toBe(true)
    expect(passes(prog('Show', at(20, 0)))).toBe(false)
    expect(passes(prog('Unknown', at(20, 0)))).toBe(false)
    f.kind = ''
    f.rating = 7.5
    expect(passes(prog('Film', at(20, 0)))).toBe(true)
    f.rating = 8
    expect(passes(prog('Film', at(20, 0)))).toBe(false)
  })

  it('carries over the old "films only" / "rated 7+" choices', () => {
    localStorage.setItem('dreamhub.guideFilters', JSON.stringify({ movies: true, rated: true }))
    const { f } = useGuideFilters()
    expect(f.kind).toBe('movie')
    expect(f.rating).toBe(7)
  })
})
