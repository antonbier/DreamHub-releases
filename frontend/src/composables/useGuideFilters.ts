// GuideHub's filters across every view (docs/design/guide-layout-mock.html):
//
//   - search in the titles, running now, a start time of the day ("from
//     18:00"), with / without a timer, HD only — from what the box's guide
//     and timers already say;
//   - kind (films, series) and a minimum rating — from enrichment
//     (useEnrichStore), which only knows some programmes.
//
// All but the search are remembered per browser (the old "films only" and
// "rated 7+" choices carry over). passes() takes the programme; a filter
// that needs enrichment asks it the first time a title is checked, and until
// the answer is in (or when nothing is known) the programme does not pass —
// a filter shows what it can vouch for. With no filter on, everything
// passes and nothing is looked up.
import { computed, reactive, watch, type Ref } from 'vue'
import { useEnrichStore } from '@/stores/enrich'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { timerCovers } from '@/lib/timerCovers'
import { unixToLocalInput } from '@/lib/zonedTime'
import type { Timer } from '@/api/types'

const KEY = 'dreamhub.guideFilters'
const MIN_VOTES = 5

export const FROM_TIMES = ['12:00', '18:00', '20:15', '22:00'] as const
export const RATINGS = [5, 6, 7, 7.5, 8] as const

export interface GuideFilterState {
  query: string // not remembered
  running: boolean // airs right now
  from: '' | (typeof FROM_TIMES)[number] // starts at or after this time of day
  timer: '' | 'with' | 'without'
  hd: boolean
  kind: '' | 'movie' | 'tv'
  rating: number // minimum, 0 = off
}

// What passes() looks at — an EPGEvent has all of it.
export interface Programme {
  title: string
  start: number
  duration: number
  serviceReference: string
  serviceName: string
}

function read(): Omit<GuideFilterState, 'query'> {
  const none = { running: false, from: '' as const, timer: '' as const, hd: false, kind: '' as const, rating: 0 }
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? '{}')
    return {
      running: !!v.running,
      from: FROM_TIMES.includes(v.from) ? v.from : '',
      timer: v.timer === 'with' || v.timer === 'without' ? v.timer : '',
      hd: !!v.hd,
      // The first version stored "movies" and "rated" (7+).
      kind: v.kind === 'movie' || v.kind === 'tv' ? v.kind : v.movies ? 'movie' : '',
      rating: RATINGS.includes(v.rating) ? v.rating : v.rated ? 7 : 0,
    }
  } catch {
    return none
  }
}

// HD by what the channel says: the service type in its reference (11 = MPEG-2
// HD, 19 = H.264 HD, 1F = UHD, all hex) or HD / UHD / 4K in its name — an
// internet channel has no type.
export function isHD(serviceReference: string, serviceName: string): boolean {
  const type = serviceReference.split(':')[2]?.toLowerCase()
  if (type === '11' || type === '19' || type === '1f') return true
  return /\b(u?hd|4k)\b/i.test(serviceName)
}

export function useGuideFilters(timers?: Ref<Timer[]>) {
  const enrich = useEnrichStore()
  const { timeZone } = useDisplayTimeZone()
  const f = reactive<GuideFilterState>({ query: '', ...read() })
  watch(
    () => ({ ...f }),
    ({ query: _query, ...rest }) => {
      try {
        localStorage.setItem(KEY, JSON.stringify(rest))
      } catch {
        // Not remembered; still applies now.
      }
    },
  )

  // Enrichment is what kind and rating need; without it they are not offered
  // and a choice remembered from before must not hide everything.
  const needsEnrich = computed(() => f.kind !== '' || f.rating > 0)
  const count = computed(() => {
    let n = 0
    if (f.query.trim()) n++
    if (f.running) n++
    if (f.from) n++
    if (f.timer) n++
    if (f.hd) n++
    if (enrich.enabled) {
      if (f.kind) n++
      if (f.rating) n++
    }
    return n
  })
  const active = computed(() => count.value > 0)

  function reset() {
    f.query = ''
    f.running = false
    f.from = ''
    f.timer = ''
    f.hd = false
    f.kind = ''
    f.rating = 0
  }

  function minuteOfDay(unix: number): number {
    const [h, m] = unixToLocalInput(unix, timeZone.value).slice(11, 16).split(':').map(Number)
    return h * 60 + m
  }

  function passes(p: Programme): boolean {
    if (!active.value) return true
    const q = f.query.trim().toLowerCase()
    if (q && !p.title.toLowerCase().includes(q)) return false
    if (f.running) {
      const now = Date.now() / 1000
      if (!(p.start <= now && now < p.start + p.duration)) return false
    }
    if (f.from) {
      const [h, m] = f.from.split(':').map(Number)
      if (minuteOfDay(p.start) < h * 60 + m) return false
    }
    if (f.hd && !isHD(p.serviceReference, p.serviceName)) return false
    if (f.timer) {
      const has = !!timerCovers(timers?.value ?? [], p)
      if (f.timer === 'with' ? !has : has) return false
    }
    if (enrich.enabled && needsEnrich.value) {
      const info = enrich.info(p.title)
      if (!info) return false
      if (f.kind && info.kind !== f.kind) return false
      if (f.rating && !((info.rating ?? 0) >= f.rating && (info.votes ?? 0) >= MIN_VOTES)) return false
    }
    return true
  }

  return { f, count, active, reset, passes }
}
