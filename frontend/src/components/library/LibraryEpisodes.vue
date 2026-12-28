<!--
  The episodes of a series, one row for every episode whatever has it: a server,
  the box, both or neither (docs/archive/PLAN_LIBRARY_UX2.md). A row is the same for a
  copy on a server and a copy on the box: number, title, date and length, which
  sources have it (P / J / E / B), whether it was seen, and the buttons of the
  best copy (a server's first, then the box's). The details list every copy
  with its own buttons, so two copies are never two unlabelled pairs.

  The list shows the chosen season, narrowed by the series' filter (the bar
  above the season tiles, lib/episodeFilters.ts). Nothing here changes
  anything: the buttons tell the page, which opens the usual preview for a
  server and keeps the household's own note for the box.
-->
<template>
  <div data-testid="series-episode-list">
    <p v-if="shown.length === 0" class="mt-3 text-[13.5px] text-muted" data-testid="episode-none">{{ filter === 'all' ? t('library.series.noEpisodes') : t('library.episodes.noneMatch') }}</p>
    <template v-for="g in groups" :key="g.season">
      <h3 v-if="groups.length > 1" class="mt-4 text-[14px] font-semibold" :data-testid="`episode-group-${g.season}`">
        {{ g.season === 0 ? t('library.series.specials') : t('library.series.season', { n: g.season }) }}
        <span class="ms-1 text-[12.5px] font-normal text-muted">{{ g.rows.length }}</span>
      </h3>
      <ul class="mt-2 grid list-none gap-1.5 p-0">
        <li
          v-for="r in g.rows"
          :key="r.key"
          class="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-lg border bg-tile px-3 py-2"
          :class="[r.copies.length === 0 ? 'border-dashed border-line' : r.key === focusKey ? 'border-accent' : 'border-line']"
          :data-testid="`episode-${r.index}`"
          :data-season="r.season"
        >
          <span class="w-[3.9em] shrink-0 text-[13px] tabular-nums text-muted">{{ code(r) }}</span>
          <button type="button" class="min-w-0 flex-1 text-start" :aria-expanded="open === r.key" :data-testid="`episode-open-${r.index}`" @click="open = open === r.key ? '' : r.key">
            <span class="block truncate text-[14.5px] font-medium" :class="r.copies.length === 0 ? 'text-muted' : ''">{{ r.title || t('library.chain.untitled') }} <span class="text-[12px] font-normal text-muted" aria-hidden="true">{{ open === r.key ? '▾' : '▸' }}</span></span>
            <span class="block text-[12.5px] text-muted">{{ meta(r) }}</span>
          </button>

          <span v-if="sourceMarks.length > 1" class="flex items-center gap-1" role="group" :aria-label="t('library.episodes.label')" :data-testid="`episode-boxes-${r.index}`">
            <span
              v-for="s in sourceMarks"
              :key="s.instance"
              class="inline-flex h-5 min-w-5 items-center justify-center rounded-xs border px-1 text-[11px] font-semibold"
              :class="has(r, s) === 'has' ? 'border-accent bg-accent/15 text-text' : 'border-dashed border-line text-muted'"
              :title="markTitle(r, s)"
              :data-state="has(r, s)"
            >{{ s.mark }}<span class="sr-only"> {{ markTitle(r, s) }}</span></span>
          </span>

          <template v-if="r.copies.length === 0">
            <span class="text-[12.5px]" :class="r.missing ? 'text-warn' : 'text-muted'" :data-testid="`guide-episode-${r.index}`">{{ r.missing ? t('library.chain.missing') : t('library.chain.notAired') }}</span>
          </template>
          <template v-else>
            <span v-if="seen(r)" class="flex items-center gap-1 text-[12.5px] text-ok"><span class="h-1.5 w-1.5 rounded-full bg-ok" />{{ t('library.film.watched') }}</span>
            <span v-else-if="r.viewOffset" class="text-[12.5px] text-muted">{{ t('library.film.startedAt', { minutes: Math.round(r.viewOffset / 60000) }) }}</span>
            <template v-if="primary(r)">
              <button v-if="offersTv(primary(r)!)" type="button" class="rounded-md border border-line px-2.5 py-1 text-[13.5px] hover:bg-tile-2 disabled:opacity-60" :title="primary(r)!.name" :disabled="!canPlay(primary(r)!)" :data-testid="`episode-play-${r.index}`" @click="emit('play-tv', primary(r)!, r)">{{ busy.playing === primary(r)!.ref ? t('library.film.starting') : t('library.film.playTv') }}</button>
              <button v-if="primary(r)!.kind === 'server'" type="button" class="rounded-md border border-line px-2.5 py-1 text-[13.5px] hover:bg-tile-2 disabled:opacity-60" :title="primary(r)!.name" :disabled="!online || busy.web !== ''" :data-testid="`episode-web-${r.index}`" @click="emit('play-web', primary(r)!, r)">{{ busy.web === primary(r)!.ref ? t('library.film.starting') : t('library.webPlay.button') }}</button>
              <RouterLink v-else :to="streamLink(primary(r)!, r)" class="rounded-md border border-line px-2.5 py-1 text-[13.5px] hover:bg-tile-2" :title="primary(r)!.name" :data-testid="`episode-web-${r.index}`">{{ t('library.webPlay.button') }}</RouterLink>
              <button type="button" class="rounded-md border border-line px-2.5 py-1 text-[13.5px] hover:bg-tile-2 disabled:opacity-60" :title="primary(r)!.name" :disabled="busy.planning || (primary(r)!.kind === 'server' && !online)" :data-testid="`episode-mark-${r.index}`" @click="emit('mark', primary(r)!, r, !primary(r)!.watched)">{{ primary(r)!.watched ? t('library.film.markUnwatched') : t('library.film.markWatched') }}</button>
            </template>
          </template>

          <div v-if="open === r.key" class="basis-full border-t border-line-soft pt-2 text-[13.5px]" :data-testid="`episode-details-${r.index}`">
            <div class="grid grid-cols-[160px_minmax(0,1fr)] gap-3 below-sm:grid-cols-1">
              <div v-if="r.poster || r.still" class="aspect-video w-[160px] overflow-hidden rounded-sm bg-tile-2 below-sm:hidden">
                <PosterImage v-if="r.poster" :library="{ instance: r.poster.instance, kind: 'poster', ref: r.poster.ref }" :plex-width="240" fill lazy class="!h-full w-full" alt="" />
                <PosterImage v-else :path="r.still" size="w342" fill lazy class="!h-full w-full" alt="" />
              </div>
              <div class="min-w-0" :class="r.poster || r.still ? '' : 'col-span-2 below-sm:col-span-1'">
                <p class="whitespace-pre-line">{{ r.summary || r.overview || t('library.series.noSummary') }}</p>
                <ul v-if="r.copies.length" class="mt-2 grid list-none gap-1.5 p-0" :aria-label="t('library.episodes.copies')">
                  <li v-for="c in r.copies" :key="c.instance + c.ref" class="flex flex-wrap items-center gap-x-2 gap-y-1 rounded-md bg-tile-2 px-2 py-1.5 text-[12.5px]" data-testid="episode-copy">
                    <span class="inline-flex h-5 min-w-5 items-center justify-center rounded-xs border border-accent bg-accent/15 px-1 text-[11px] font-semibold">{{ markOf(c) }}</span>
                    <span class="font-medium text-text">{{ c.name }}</span>
                    <span class="text-muted">{{ copyMeta(c) }}</span>
                    <span v-if="c.watched" class="text-ok">{{ t('library.film.watched') }}</span>
                    <span class="ms-auto flex flex-wrap gap-1.5">
                      <button v-if="offersTv(c)" type="button" class="rounded-md border border-line px-2 py-0.5 hover:bg-bg disabled:opacity-60" :disabled="!canPlay(c)" @click="emit('play-tv', c, r)">{{ t('library.film.playTv') }}</button>
                      <button v-if="c.kind === 'server'" type="button" class="rounded-md border border-line px-2 py-0.5 hover:bg-bg disabled:opacity-60" :disabled="!online || busy.web !== ''" @click="emit('play-web', c, r)">{{ t('library.webPlay.button') }}</button>
                      <RouterLink v-else :to="streamLink(c, r)" class="rounded-md border border-line px-2 py-0.5 hover:bg-bg">{{ t('library.webPlay.button') }}</RouterLink>
                      <button type="button" class="rounded-md border border-line px-2 py-0.5 hover:bg-bg disabled:opacity-60" :disabled="busy.planning || (c.kind === 'server' && !online)" @click="emit('mark', c, r, !c.watched)">{{ c.watched ? t('library.film.markUnwatched') : t('library.film.markWatched') }}</button>
                    </span>
                  </li>
                </ul>
              </div>
            </div>
          </div>
        </li>
      </ul>
    </template>
    <button v-if="hidden > 0" type="button" class="mt-3 rounded-md border border-line px-3 py-1.5 text-[13.5px] hover:bg-tile-2" data-testid="episode-more" @click="limit += PAGE">
      {{ t('library.episodes.more', { n: hidden }, hidden) }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import PosterImage from '@/components/enrich/PosterImage.vue'
import { formatBytes, formatWhen } from '@/lib/format'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { epMatches, type EpFilter } from '@/lib/episodeFilters'

export interface EpCopy {
  kind: 'server' | 'box'
  instance: string
  /** A server's episode ref, or the box recording's path. */
  ref: string
  name: string
  watched: boolean
  size?: number
  resolution?: string
  /** A box recording's broadcast time (UTC seconds) and length (seconds). */
  time?: number
  duration?: number
  /** Where it was left, in ms (0 or absent: not started, or seen). */
  viewOffset?: number
}
export interface EpRow {
  key: string
  season: number
  index: number
  title: string
  aired?: string
  minutes?: number
  summary?: string
  overview?: string
  still?: string
  poster?: { instance: string; ref: string }
  viewOffset?: number
  missing?: boolean
  copies: EpCopy[]
}
export interface SourceMark {
  instance: string
  mark: string
  name: string
  status: string
}

const PAGE = 100

const props = defineProps<{
  rows: EpRow[]
  /** The chosen season: the list shows it alone (all rows when absent). */
  seasonNumber?: number
  /** The series' filter; the list shows what it matches. */
  filter?: EpFilter
  sourceMarks: SourceMark[]
  online: boolean
  canPlayTv: boolean
  focusKey?: string
  busy: { playing: string; web: string; planning: boolean }
}>()
const emit = defineEmits<{
  'play-tv': [copy: EpCopy, row: EpRow]
  'play-web': [copy: EpCopy, row: EpRow]
  mark: [copy: EpCopy, row: EpRow, watched: boolean]
}>()
const { t, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()

const open = ref('')
const limit = ref(PAGE)

const seen = (r: EpRow) => r.copies.some((c) => c.watched)
const filter = computed<EpFilter>(() => props.filter ?? 'all')
const matching = computed(() => {
  const inSeason = props.seasonNumber === undefined ? props.rows : props.rows.filter((r) => r.season === props.seasonNumber)
  return inSeason.filter(epMatches[filter.value])
})
const shown = computed(() => matching.value.slice(0, limit.value))
const hidden = computed(() => Math.max(0, matching.value.length - shown.value.length))
const groups = computed(() => {
  const by = new Map<number, EpRow[]>()
  for (const r of shown.value) by.set(r.season, [...(by.get(r.season) ?? []), r])
  return [...by.entries()].sort((a, b) => a[0] - b[0]).map(([season, rows]) => ({ season, rows: [...rows].sort((a, b) => a.index - b.index) }))
})

watch(
  () => [props.seasonNumber, props.filter],
  () => (limit.value = PAGE),
)

const pad = (n: number) => String(n).padStart(2, '0')
const code = (r: EpRow) => `S${pad(r.season)}E${pad(r.index)}`
const markOf = (c: EpCopy) => props.sourceMarks.find((s) => s.instance === c.instance)?.mark ?? (c.kind === 'box' ? 'B' : '?')
function has(r: EpRow, s: SourceMark): 'has' | 'missing' | 'unknown' {
  if (s.status !== 'ok') return 'unknown'
  return r.copies.some((c) => c.instance === s.instance) ? 'has' : 'missing'
}
function markTitle(r: EpRow, s: SourceMark): string {
  if (s.status === 'offline') return t('library.episodes.offline', { server: s.name })
  if (s.status === 'no_right') return t('library.episodes.noRight', { server: s.name })
  if (s.status === 'error') return t('library.episodes.error', { server: s.name })
  return t(has(r, s) === 'has' ? 'library.episodes.has' : 'library.episodes.missing', { server: s.name })
}
// The best copy: a server's first (it knows what was seen), else the box's.
const primary = (r: EpRow): EpCopy | undefined => r.copies.find((c) => c.kind === 'server') ?? r.copies[0]
// A recording on the box plays on the TV whatever the server allows; a server's
// copy only where that server has "play on the box" on (the film page hides the
// button then too, rather than showing it greyed out without a reason).
const offersTv = (c: EpCopy) => c.kind === 'box' || props.canPlayTv
const canPlay = (c: EpCopy) => (c.kind === 'box' || (props.canPlayTv && props.online)) && props.busy.playing === ''
const streamLink = (c: EpCopy, r: EpRow) => ({ path: '/stream', query: { recording: c.ref, title: r.title } })
function meta(r: EpRow): string {
  const parts: string[] = []
  if (r.aired) parts.push(new Intl.DateTimeFormat(locale.value, { dateStyle: 'medium', timeZone: 'UTC' }).format(new Date(`${r.aired}T00:00:00Z`)))
  if (r.minutes) parts.push(t('library.film.minutes', { n: r.minutes }))
  return parts.join(' · ')
}
function copyMeta(c: EpCopy): string {
  const parts: string[] = []
  if (c.resolution) parts.push(/^\d+$/.test(c.resolution) ? `${c.resolution}p` : c.resolution)
  if (c.time) parts.push(formatWhen(c.time, locale.value, timeZone.value))
  if (c.duration) parts.push(t('library.film.minutes', { n: Math.round(c.duration / 60) }))
  if (c.size) parts.push(formatBytes(c.size, locale.value))
  return parts.join(' · ')
}
</script>
