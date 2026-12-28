<!--
  A series of the library (docs/PLAN_LIBRARY.md, decision 7), one server: the
  header with *Continue*, an "at a glance" grid of the seasons (how many
  episodes are seen), the chosen season's episodes each with its own Play,
  and marking an episode, a season or the whole series as watched — always
  through a preview that names the server. The address also takes an
  episode's or season's ref (a *Continue* entry): the page opens its series on
  that season. While the server is off the page shows the index's copy.
-->
<template>
  <div class="mx-auto max-w-content p-6 below-md:p-4">
    <RouterLink to="/library" class="text-[13.5px] text-accent hover:underline"><span class="inline-block rtl:-scale-x-100" aria-hidden="true">←</span> {{ hubTitle('library', 'hub.library') }}</RouterLink>

    <p v-if="state === 'loading'" class="mt-4 text-[14px] text-muted" role="status">{{ t('library.loading') }}</p>
    <p v-else-if="state === 'missing'" class="mt-4 text-[14px] text-warn" role="alert">{{ t('library.series.missing') }}</p>
    <p v-else-if="state === 'failed'" class="mt-4 text-[14px] text-warn" role="alert">{{ t('library.series.failed') }}</p>

    <article v-else-if="show" class="mt-3" data-testid="library-series">
      <div v-if="show.backdrop" class="relative h-[220px] overflow-hidden rounded-lg border border-line below-sm:h-[160px]">
        <PosterImage :library="{ instance: show.instance, kind: 'backdrop', ref: show.backdrop.Ref }" :plex-width="1280" fill alt="" />
        <div class="absolute inset-0 bg-linear-to-t/srgb from-bg to-transparent" />
      </div>

      <div class="flex gap-5 below-sm:flex-col" :class="show.backdrop ? 'relative -mt-16 px-4 below-sm:mt-3 below-sm:px-0' : 'mt-2'">
        <!-- On a phone the backdrop stands for the poster: a poster hanging off
             the backdrop left a wide empty strip beside it (LQ-7). -->
        <div v-if="show.poster" class="w-[150px] shrink-0 below-sm:w-[110px]" :class="show.backdrop ? 'below-sm:hidden' : ''">
          <PosterImage :library="{ instance: show.instance, kind: 'poster', ref: show.poster.Ref }" :plex-width="360" fill class="aspect-[2/3] !h-auto" alt="" />
        </div>
        <div class="min-w-0 flex-1 pt-2">
          <h1 class="text-[26px] font-bold leading-tight">{{ show.title }}</h1>
          <p class="mt-1 flex flex-wrap items-center gap-x-2 text-[14px] text-muted" data-testid="series-facts">
            <span v-for="(f, i) in facts" :key="i">{{ f }}</span>
            <span v-if="show.rating" class="tabular-nums"><span class="text-warn" aria-hidden="true">★</span> <span class="text-text">{{ text.rating(show.rating) }}</span></span>
          </p>
          <p class="mt-1.5 text-[13.5px] text-muted" data-testid="series-progress">{{ t('library.series.progress', progress) }}</p>
          <p class="mt-3 max-w-[75ch] whitespace-pre-line text-[14.5px]">{{ show.summary || t('library.series.noShowSummary') }}</p>

          <p v-if="!online" class="mt-3 text-[13.5px] text-warn" role="status" data-testid="series-offline">
            {{ syncedAt ? t('library.film.offlineAsOf', { server: server?.name ?? '', when: formatSynced(syncedAt) }) : t('library.film.offline', { server: server?.name ?? '' }) }}
          </p>

          <div class="mt-4 flex flex-wrap items-center gap-3">
            <button
              v-if="canPlayTv && next"
              type="button"
              class="btn-primary"
              :disabled="!online || playingRef !== ''"
              data-testid="series-continue"
              @click="playEpisode(next)"
            >{{ next.viewOffset && (!next.watched || next.ref === resumeRef) ? t('library.series.continue', { code: code(next) }) : t('library.series.playNext', { code: code(next) }) }}</button>
            <a
              v-if="serverLink"
              :href="serverHref"
              target="_blank"
              rel="noopener"
              class="rounded-md border border-line px-3 py-1.5 text-[14px] font-medium hover:bg-tile-2"
              :class="online ? '' : 'pointer-events-none opacity-60'"
              :aria-disabled="!online"
              data-testid="series-open-server"
            >{{ t('library.film.openServer', { server: server?.name ?? '' }) }}</a>
            <button
              type="button"
              class="rounded-md border border-line px-3 py-1.5 text-[14px] hover:bg-tile-2 disabled:opacity-60"
              :disabled="!online || !!plan || planning"
              data-testid="series-mark-series"
              @click="preview('series', show.ref, !show.watched)"
            >{{ show.watched ? t('library.series.markSeriesUnwatched') : t('library.series.markSeriesWatched') }}</button>
            <LibraryWatchButton :instance="instanceId" :item-ref="showRef" :title="show?.title" mirror />
          </div>
          <p class="mt-1.5 text-[12.5px] text-faint" data-testid="heart-hint">{{ t('library.watch.heartHint') }}</p>
          <LibraryFollow :instance="instanceId" :item-ref="showRef" />
          <p v-if="!online" class="mt-2 text-[13px] text-faint">{{ t('library.film.offlineActions') }}</p>
          <p v-if="notice" class="mt-2 text-[13.5px]" :class="noticeBad ? 'text-warn' : 'text-ok'" role="status">{{ notice }}</p>

          <!-- Preview first: nothing is written until it is confirmed. -->
          <div v-if="plan" class="mt-3 max-w-[60ch]" data-testid="series-plan">
            <PlanPreview :plan="plan" :confirm-label="t('library.film.confirm')" :busy="applying" :error="planError" @confirm="applyPlan" @cancel="cancelPlan">
              <p>{{ planText }}</p>
              <p class="mt-1 text-[12.5px] text-muted">{{ t('library.series.previewHint') }}</p>
            </PlanPreview>
          </div>
          <p v-else-if="planError" class="mt-3 text-[13.5px] text-warn" role="alert">{{ planError }}</p>
        </div>
      </div>

      <LibraryProgramme :instance="instanceId" :item-ref="showRef" />
      <LibraryMarker :instance="instanceId" :item-ref="showRef" :title="show?.title" />

      <!-- At a glance: one tile per season. -->
      <details class="mt-8" :open="glanceFold.open.value" :aria-label="t('library.series.glance')" data-testid="series-glance" @toggle="glanceFold.onToggle">
        <summary class="cursor-pointer text-[16px] font-semibold">{{ t('library.series.glance') }} <span class="ms-1 text-[13px] font-normal text-muted">{{ t('library.series.seasonCount', { n: seasonTiles.length }, seasonTiles.length) }}</span></summary>
        <p v-if="seasonTiles.length === 0" class="mt-2 text-[13.5px] text-muted">{{ t('library.series.noSeasons') }}</p>
        <template v-else>
        <!-- The filter belongs to the whole series: its numbers count every season, the tiles show how many of each season match, the list below follows. -->
        <div class="mt-2 flex flex-wrap items-center gap-2" role="group" :aria-label="t('library.episodes.filters.label')" data-testid="episode-filters">
          <button
            v-for="f in EP_FILTERS"
            :key="f"
            type="button"
            class="rounded-full border px-3 py-1 text-[13px]"
            :class="epFilter === f ? 'border-accent bg-accent text-bg' : 'border-line hover:bg-tile-2'"
            :aria-pressed="epFilter === f"
            :data-testid="`episode-filter-${f}`"
            @click="setEpFilter(f)"
          >{{ t(`library.episodes.filters.${f}`) }} <span class="tabular-nums opacity-80">{{ filterCounts[f] }}</span></button>
        </div>
        <p v-if="gapNote" class="mt-2 text-[13.5px]" role="status" data-testid="series-gap-note">{{ gapNote }}</p>
        <ul class="mt-2 grid list-none gap-2 p-0 [grid-template-columns:repeat(auto-fill,minmax(110px,1fr))]">
          <li v-for="s in seasonTiles" :key="s.ref">
            <button
              type="button"
              class="w-full rounded-lg border bg-tile px-3 py-2 text-start hover:bg-tile-2"
              :class="[s.ref === seasonRef ? 'border-accent' : 'border-line', epFilter !== 'all' && matchIn(s) === 0 ? 'opacity-50' : '']"
              :aria-pressed="s.ref === seasonRef"
              :data-testid="`season-${s.index ?? 0}`"
              @click="selectSeason(s.ref)"
            >
              <span class="block text-[14px] font-medium">{{ seasonName(s) }}</span>
              <span v-if="epFilter !== 'all'" class="block text-[12.5px] font-semibold tabular-nums text-accent" :data-testid="`season-match-${s.index ?? 0}`">{{ t('library.episodes.matching', { n: matchIn(s) }, matchIn(s)) }}</span>
              <span v-if="!isBoxSeason(s)" class="block text-[12.5px] tabular-nums text-muted" :title="server?.name" :data-testid="`season-server-${s.index ?? 0}`"><span class="font-semibold">{{ serverMark }}</span> {{ t('library.series.seasonSeen', { seen: s.viewedLeafCount ?? 0, total: s.leafCount ?? 0 }) }}</span>
              <span v-if="boxCount(s)" class="block text-[12.5px] tabular-nums text-muted" :title="t('library.box.name')" :data-testid="`season-box-${s.index ?? 0}`"><span class="font-semibold">B</span> {{ t('library.series.seasonOnBox', { n: boxCount(s) }, boxCount(s)) }}</span>
              <span v-if="unseenIn(s)" class="block text-[12.5px] tabular-nums text-text" :data-testid="`season-unseen-${s.index ?? 0}`">{{ t('library.series.seasonUnseen', { n: unseenIn(s) }, unseenIn(s)) }}</span>
              <span v-if="seasonGaps(s)" class="block text-[12.5px] text-warn" :data-testid="`season-gaps-${s.index ?? 0}`">{{ t('library.chain.seasonMissing', { n: seasonGaps(s) }) }}</span>
              <span class="mt-1 block h-1 overflow-hidden rounded bg-line" aria-hidden="true"><span class="block h-full bg-ok" :style="{ width: seasonPercent(s) + '%' }" /></span>
            </button>
          </li>
        </ul>
        </template>
      </details>

      <details v-if="season" class="mt-8" :open="episodesFold.open.value" :aria-label="seasonName(season)" data-testid="series-episodes" @toggle="episodesFold.onToggle">
        <summary class="cursor-pointer text-[16px] font-semibold">{{ seasonName(season) }}</summary>
        <div class="mt-2 flex flex-wrap items-center justify-end gap-2">
          <button
            v-if="!isBoxSeason(season)"
            type="button"
            class="rounded-md border border-line px-3 py-1 text-[13.5px] hover:bg-tile-2 disabled:opacity-60"
            :disabled="!online || !!plan || planning"
            data-testid="series-mark-season"
            @click="preview('season', season.ref, !season.watched)"
          >{{ season.watched ? t('library.series.markSeasonUnwatched') : t('library.series.markSeasonWatched') }}</button>
        </div>
        <p v-if="chainLine" class="mt-2 text-[12.5px] text-muted" data-testid="series-chain">{{ chainLine }}</p>
        <p v-if="presence?.boxLoose" class="mt-2 text-[12.5px] text-muted" data-testid="series-box-loose">{{ t('library.episodes.boxLoose', { n: presence.boxLoose }, presence.boxLoose) }}</p>
        <p v-if="episodesLoading" class="mt-2 text-[13.5px] text-muted" role="status">{{ t('library.loading') }}</p>
        <!-- A failed episode read is not an empty season: it says so and can be tried again (W37). -->
        <p v-else-if="episodesFailed && epRows.length === 0" class="mt-2 text-[13.5px] text-warn" role="alert" data-testid="series-episodes-failed">
          {{ t('library.series.episodesFailed') }}
          <button type="button" class="text-accent hover:underline" data-testid="series-episodes-retry" @click="loadEpisodes">{{ t('common.retry') }}</button>
        </p>
        <p v-if="!episodesLoading && episodesFailed && epRows.length > 0" class="mt-2 text-[12.5px] text-muted" role="status" data-testid="series-episodes-incomplete">
          {{ t('library.series.episodesIncomplete') }}
          <button type="button" class="text-accent hover:underline" @click="loadEpisodes">{{ t('common.retry') }}</button>
        </p>
        <LibraryEpisodes
          v-if="!episodesLoading && !(episodesFailed && epRows.length === 0)"
          :rows="epRows"
          :season-number="season?.index"
          :filter="epFilter"
          :source-marks="sourceMarks"
          :online="online"
          :can-play-tv="canPlayTv"
          :focus-key="focusKey"
          :busy="{ playing: playingRef, web: webBusy, planning }"
          @play-tv="onPlayTv"
          @play-web="onPlayWeb"
          @mark="onMark"
        />
        <LibraryWebPlayer v-if="webPlayer" :url="webPlayer.url" :title="webPlayer.title" :start-ms="webPlayer.startMs" @close="webPlayer = null" />
      </details>

      <section class="mt-8" :aria-label="t('library.film.availableOn')" data-testid="series-available">
        <LibrarySources :instance="instanceId" :item-ref="showRef" :title="show.title" kind="series">
        <h2 class="text-[16px] font-semibold">{{ t('library.film.availableOn') }}</h2>
        <ul class="mt-2 grid list-none gap-2 p-0">
          <li class="flex flex-wrap items-center gap-x-4 gap-y-1 rounded-lg border border-line bg-tile px-4 py-3">
            <span class="flex items-center gap-2 font-medium">
              <span class="inline-block h-2 w-2 rounded-full" :class="online ? 'bg-ok' : 'bg-warn'" role="img" :aria-label="t(online ? 'library.servers.online' : 'library.servers.offline')" />
              {{ server ? instanceLabel(server.id) : show.instance }}
            </span>
            <span class="text-[13.5px] text-muted">{{ t('library.series.episodesOnServer', { n: totalCount }) }}</span>
          </li>
        </ul>
        </LibrarySources>
        <!-- Which way comes first only matters when there are two; a hint about a button that is not shown confuses. -->
        <p v-if="canPlayTv && serverLink" class="mt-2 text-[12.5px] text-faint" data-testid="source-hint">{{ t('library.film.sourceHint') }}</p>
      </section>
    </article>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import type { LibraryEpisodePresence, LibraryFilm, Plan } from '@/api/types'
import PlanPreview from '@/components/PlanPreview.vue'
import LibrarySources from '@/components/library/LibrarySources.vue'
import LibraryEpisodes, { type EpCopy, type EpRow, type SourceMark } from '@/components/library/LibraryEpisodes.vue'
import LibraryWebPlayer from '@/components/library/LibraryWebPlayer.vue'
import LibraryWatchButton from '@/components/library/LibraryWatchButton.vue'
import LibraryFollow from '@/components/library/LibraryFollow.vue'
import LibraryProgramme from '@/components/library/LibraryProgramme.vue'
import LibraryMarker from '@/components/library/LibraryMarker.vue'
import PosterImage from '@/components/enrich/PosterImage.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { useHubLabel } from '@/composables/useHubLabel'
import { useLibrary } from '@/composables/useLibrary'
import { useLibraryText } from '@/composables/useLibraryText'
import { usePlanError } from '@/composables/usePlanError'
import { formatWhen } from '@/lib/format'
import { EP_FILTERS, epMatches, type EpFilter } from '@/lib/episodeFilters'
import { useFold } from '@/composables/useFold'
import { normalisePreference, playWays, type SourcePreference } from '@/lib/libraryPlay'

const { t, locale } = useI18n()
const route = useRoute()
const { hubTitle } = useHubLabel()
const { timeZone } = useDisplayTimeZone()
const { planErrorMessage } = usePlanError()
const text = useLibraryText('plex')
const { instances, load, instanceLabel } = useLibrary()

const instanceId = computed(() => String(route.params.instance ?? ''))
const ref_ = computed(() => String(route.params.ref ?? ''))

const state = ref<'loading' | 'ready' | 'missing' | 'failed'>('loading')
const show = ref<LibraryFilm | null>(null)
const seasons = ref<LibraryFilm[]>([])
const seasonRef = ref('')
const episodes = ref<LibraryFilm[]>([])
const episodesLoading = ref(false)
const glanceFold = useFold('series-glance', true)
const episodesFold = useFold('series-episodes', true)
const presence = ref<LibraryEpisodePresence | null>(null)
const focusRef = ref('') // the episode the address named
const resumeRef = ref('') // the episode the server's *Continue watching* names
const online = ref(true)
const syncedAt = ref<number | undefined>()
const preference = ref<SourcePreference>('auto')
const serverUrl = ref('')
const machineId = ref('')

const server = computed(() => instances.value.find((i) => i.id === instanceId.value))
const showRef = computed(() => show.value?.ref ?? '')
const serverLinkKnown = computed(() => server.value?.kind === 'plex' && !!serverUrl.value && !!machineId.value)
const ways = computed(() => (server.value ? playWays(server.value, serverLinkKnown.value, preference.value) : []))
const canPlayTv = computed(() => ways.value.includes('tv'))
const serverLink = computed(() => ways.value.includes('server'))
const serverHref = computed(() => `${serverUrl.value}/web/index.html#!/server/${machineId.value}/details?key=${encodeURIComponent(`/library/metadata/${showRef.value}`)}`)

const MARKS = { plex: 'P', jellyfin: 'J', emby: 'E', box: 'B' } as const
const presenceServers = computed(() => (presence.value?.servers ?? []).map((s) => (s.kind === 'box' ? { ...s, name: t('library.box.name') } : s)))
// Seasons the servers do not have but the box does (recordings of S22 of a
// series whose server stops at S21) are tiles too; they list the box's episodes. A season the guide lists that has nothing anywhere is a tile as well, so the *On neither* filter can reach it.
const BOX_SEASON = 'box-season-'
const isBoxSeason = (s: LibraryFilm) => s.ref.startsWith(BOX_SEASON)
const hasBoxCopy = (on: { instance: string }[]) => on.some((o) => o.instance.startsWith('box-'))
const seasonTiles = computed<LibraryFilm[]>(() => {
  const have = new Set(seasons.value.map((s) => s.index ?? 0))
  const extra = new Set<number>()
  for (const ep of presence.value?.episodes ?? []) if ((hasBoxCopy(ep.on) || ep.missing) && !have.has(ep.season)) extra.add(ep.season)
  const synthetic: LibraryFilm[] = [...extra].map((n) => ({ instance: instanceId.value, ref: BOX_SEASON + n, type: 'season', title: '', index: n }))
  return [...seasons.value, ...synthetic].sort((a, b) => (a.index ?? 0) - (b.index ?? 0))
})
const serverMark = computed(() => MARKS[(server.value?.kind ?? 'plex') as 'plex' | 'jellyfin' | 'emby'] ?? 'P')
// Episodes that a source has and that were seen on none of them.
const unseenIn = (s: LibraryFilm) => epRows.value.filter((r) => r.season === (s.index ?? 0) && r.copies.length > 0 && !r.copies.some((c) => c.watched)).length
const boxCount = (s: LibraryFilm) => (presence.value?.episodes ?? []).filter((e) => e.season === (s.index ?? 0) && hasBoxCopy(e.on)).length
const season = computed(() => seasonTiles.value.find((s) => s.ref === seasonRef.value))
// Episodes a metadata source lists that no server has (the guide's own rows),
// for the chosen season; and what the chain of sources did.
function seasonGaps(s: LibraryFilm): number {
  return (presence.value?.episodes ?? []).filter((e) => e.season === (s.index ?? 0) && e.missing).length
}
const gapNote = computed(() => {
  const p = presence.value
  if (!p || p.daily) return ''
  const parts: string[] = []
  if (p.missing) parts.push(t('library.chain.noteMissing', { n: p.missing }, p.missing))
  if (p.fresh) parts.push(t('library.chain.noteFresh', { n: p.fresh }, p.fresh))
  return parts.join(' ')
})
const sourceName = (n: string) => (n === 'tmdb' ? 'TMDB' : n === 'tvmaze' ? 'TVmaze' : n)
// The one line that says where the list comes from, or what a connection would add.
const chainLine = computed(() => {
  const p = presence.value
  if (!p?.chain) return ''
  if (p.daily) return t('library.chain.daily')
  if (p.guide) return t('library.chain.from', { source: sourceName(p.guide) })
  const status = (n: string) => p.chain?.find((c) => c.name === n)?.status
  if (status('tmdb') === 'not_connected' && status('tvmaze') === 'not_connected') return t('library.chain.addBoth')
  if (status('tmdb') === 'not_connected') return t('library.chain.addTmdb')
  return t('library.chain.noneKnows')
})
const formatSynced = (unix: number) => formatWhen(unix, locale.value, timeZone.value)
const totalCount = computed(() => show.value?.leafCount ?? seasons.value.reduce((n, s) => n + (s.leafCount ?? 0), 0))
const seenCount = computed(() => show.value?.viewedLeafCount ?? seasons.value.reduce((n, s) => n + (s.viewedLeafCount ?? 0), 0))
// The line under the title counts what the episode list below shows: with the
// box's recordings among them, every episode that exists somewhere (a server's
// or the box's), not the server's own total alone ("12 of 20" over 17 unseen).
const progress = computed(() => {
  if (presence.value?.box && epRows.value.length) {
    const have = epRows.value.filter((r) => r.copies.length > 0)
    return { seen: have.filter((r) => r.copies.some((c) => c.watched)).length, total: have.length }
  }
  return { seen: seenCount.value, total: totalCount.value }
})
const facts = computed(() => {
  const s = show.value
  if (!s) return []
  return [
    s.year ? String(s.year) : '',
    seasonTiles.value.length ? t('library.series.seasons', { n: seasonTiles.value.length }) : '',
    s.genres?.slice(0, 3).join(', ') ?? '',
    s.contentRating?.replace(/^[a-z]{2}\//, 'FSK ') ?? '',
  ].filter(Boolean)
})

const pad = (n?: number) => String(n ?? 0).padStart(2, '0')
const code = (e: LibraryFilm) => `S${pad(e.parentIndex ?? season.value?.index)}E${pad(e.index)}`
function seasonName(s: LibraryFilm): string {
  return s.index === 0 ? t('library.series.specials') : t('library.series.season', { n: s.index ?? 0 })
}
function seasonPercent(s: LibraryFilm): number {
  return s.leafCount ? Math.min(100, Math.round(((s.viewedLeafCount ?? 0) / s.leafCount) * 100)) : 0
}

// *Continue*: the episode that was stopped halfway, else the first one not seen
// yet in the chosen season.
// The episode *Continue watching* names comes first, even when it was seen once
// before (a second viewing stopped halfway).
const next = computed<LibraryFilm | undefined>(
  () =>
    episodes.value.find((e) => e.ref === resumeRef.value && e.viewOffset) ??
    episodes.value.find((e) => e.viewOffset && !e.watched) ??
    episodes.value.find((e) => !e.watched),
)

// This series' entry in *Continue watching*, if it has one; never fails the page.
async function resumeOf(show: string): Promise<{ ref: string; seasonRef?: string } | undefined> {
  try {
    const res = await api.library.continue()
    return res.items.find((i) => i.instance === instanceId.value && i.type === 'episode' && i.showRef === show)
  } catch {
    return undefined
  }
}

// --- load ---
// Which series a late answer belongs to: only the one on screen may write (W32).
let loadSeq = 0
async function loadAll() {
  const mine = ++loadSeq
  episodeAsk++
  state.value = 'loading'
  show.value = null
  seasons.value = []
  episodes.value = []
  seasonRef.value = ''
  focusRef.value = ''
  resumeRef.value = ''
  presence.value = null
  plan.value = null
  notice.value = ''
  await load()
  if (mine !== loadSeq) return
  try {
    let res = await api.library.item(instanceId.value, ref_.value)
    if (mine !== loadSeq) return
    let focusSeason = ''
    if (res.item.type === 'episode' || res.item.type === 'season') {
      // An episode's or season's address opens its series on that season.
      if (res.item.type === 'episode') {
        focusRef.value = res.item.ref
        focusSeason = res.item.seasonRef ?? ''
      } else focusSeason = res.item.ref
      if (!res.item.showRef) throw Object.assign(new Error('no show'), { status: 404 })
      res = await api.library.item(instanceId.value, res.item.showRef)
      if (mine !== loadSeq) return
    } else if (res.item.type !== 'show') {
      throw Object.assign(new Error('not a series'), { status: 404 })
    }
    show.value = res.item
    online.value = res.meta.online
    syncedAt.value = res.meta.syncedAt
    // Without a season in the address, the series' own place in *Continue
    // watching* (a server's on-deck episode) picks the season, so the page does
    // not offer season 1 to someone halfway through season 19.
    const [kids, resume] = await Promise.all([
      api.library.children(instanceId.value, res.item.ref),
      focusSeason ? Promise.resolve(undefined) : resumeOf(res.item.ref),
    ])
    if (mine !== loadSeq) return
    seasons.value = kids.items
    if (resume?.seasonRef) {
      focusSeason = resume.seasonRef
      resumeRef.value = resume.ref
    }
    seasonRef.value = (focusSeason && seasons.value.some((s) => s.ref === focusSeason) ? focusSeason : defaultSeason())
    state.value = 'ready'
  } catch (err) {
    if (mine !== loadSeq) return
    state.value = (err as { status?: number }).status === 404 ? 'missing' : 'failed'
    return
  }
  // The rest decorates the page; its failure never hides the series.
  void loadEpisodes()
  void api.library.episodePresence(instanceId.value, showRef.value).then((r) => (mine === loadSeq ? (presence.value = r) : undefined)).catch(() => {})
  void api.settings.get().then((view) => {
    if (mine !== loadSeq) return
    const f = view.sections.flatMap((s) => s.fields).find((x) => x.key === 'library.sourcePreference')
    preference.value = normalisePreference(f?.value)
  }).catch(() => {})
  if (server.value?.kind === 'plex') {
    void api.library.link(instanceId.value).then((s) => {
      if (mine !== loadSeq) return
      serverUrl.value = s.url ?? ''
      machineId.value = s.machineId ?? ''
    }).catch(() => {})
  }
}

// The first real season with something left to watch; else the first real one.
function defaultSeason(): string {
  const real = seasons.value.filter((s) => (s.index ?? 0) > 0)
  const pool = real.length ? real : seasons.value
  return (pool.find((s) => !s.watched) ?? pool[0])?.ref ?? ''
}

let episodeAsk = 0
const episodesFailed = ref(false)
async function loadEpisodes() {
  const ask = ++episodeAsk
  episodesFailed.value = false
  const ref = seasonRef.value
  if (!ref || ref.startsWith(BOX_SEASON)) {
    episodes.value = []
    return
  }
  episodesLoading.value = true
  try {
    const res = await api.library.children(instanceId.value, ref)
    if (ask === episodeAsk) episodes.value = res.items
  } catch {
    if (ask === episodeAsk) {
      episodes.value = []
      episodesFailed.value = true
    }
  } finally {
    if (ask === episodeAsk) episodesLoading.value = false
  }
}
// The series' episode filter: counts over every season, the tiles and the
// list follow it. A filter that the chosen season has nothing for moves to the
// first season that has (the list would be empty, which reads as a failure).
const epFilter = ref<EpFilter>('all')
const filterCounts = computed(() => {
  const out = {} as Record<EpFilter, number>
  for (const f of EP_FILTERS) out[f] = epRows.value.filter(epMatches[f]).length
  return out
})
const matchIn = (s: LibraryFilm) => epRows.value.filter((r) => r.season === (s.index ?? 0) && epMatches[epFilter.value](r)).length
function setEpFilter(f: EpFilter) {
  epFilter.value = f
  if (f === 'all' || !season.value || matchIn(season.value) > 0) return
  const next = seasonTiles.value.find((s) => matchIn(s) > 0)
  if (next) selectSeason(next.ref)
}
function selectSeason(ref: string) {
  seasonRef.value = ref
  void loadEpisodes()
}

// --- mark as watched: preview, then apply ---
type Scope = 'episode' | 'season' | 'series'
const plan = ref<Plan | null>(null)
const planScope = ref<Scope>('episode')
const planWatched = ref(true)
const planTitle = ref('')
const planning = ref(false)
const applying = ref(false)
const planError = ref('')
// How many episodes a season or the series holds on the server (0: not known, then the text does not count).
const planCount = ref(0)
const planText = computed(() => {
  const w = planWatched.value ? 'watched' : 'unwatched'
  const base = `library.series.preview.${planScope.value}.${w}`
  const n = planCount.value
  return n > 0 && planScope.value !== 'episode' ? t(`${base}N`, { title: planTitle.value, server: server.value?.name ?? '', n }, n) : t(base, { title: planTitle.value, server: server.value?.name ?? '' })
})
async function preview(scope: Scope, ref: string, watched: boolean, instance = instanceId.value, episodeTitle = '') {
  planError.value = ''
  planning.value = true
  try {
    const title = scope === 'episode' ? (episodeTitle || (episodes.value.find((e) => e.ref === ref)?.title ?? '')) : scope === 'season' ? (season.value ? seasonName(season.value) : '') : (show.value?.title ?? '')
    const res = await api.library.watchedPlan(instance, ref, watched)
    planScope.value = scope
    planCount.value = scope === 'season' ? (season.value?.leafCount ?? 0) : scope === 'series' ? totalCount.value : 0
    planWatched.value = watched
    planTitle.value = scope === 'series' ? title : scope === 'season' ? `${show.value?.title ?? ''} – ${title}` : title
    plan.value = res.plan
  } catch (err) {
    planError.value = planErrorMessage(err)
  } finally {
    planning.value = false
  }
}
function cancelPlan() {
  plan.value = null
  planError.value = ''
}
async function applyPlan() {
  if (!plan.value) return
  applying.value = true
  planError.value = ''
  try {
    await api.plans.apply(plan.value.id)
    plan.value = null
    say(t(planWatched.value ? 'library.film.markedWatched' : 'library.film.markedUnwatched', { title: planTitle.value }), false)
    const [s, kids] = await Promise.all([api.library.item(instanceId.value, showRef.value), api.library.children(instanceId.value, showRef.value)])
    show.value = s.item
    seasons.value = kids.items
    await loadEpisodes()
    void api.library.episodePresence(instanceId.value, showRef.value).then((r) => (presence.value = r)).catch(() => {})
  } catch (err) {
    planError.value = planErrorMessage(err)
  } finally {
    applying.value = false
  }
}

// --- play on the box ---
const playingRef = ref('')
// --- the episode rows: one per episode, whichever source has it ---
const webPlayer = ref<{ url: string; title: string; startMs: number } | null>(null)
const webBusy = ref('')
const sourceMarks = computed<SourceMark[]>(() => presenceServers.value.map((s) => ({ instance: s.instance, mark: MARKS[s.kind as keyof typeof MARKS] ?? '?', name: s.name, status: s.status })))
const nameOfInstance = (id: string) => (id.startsWith('box-') ? t('library.box.name') : (instances.value.find((i) => i.id === id)?.name ?? id))
const focusKey = computed(() => {
  const e = episodes.value.find((x) => x.ref === focusRef.value)
  return e ? `${e.parentIndex ?? season.value?.index ?? 0}/${e.index ?? 0}` : ''
})
// The server's own record of an episode (summary, picture, length), for the chosen season.
const serverEps = computed(() => {
  const m = new Map<string, LibraryFilm>()
  for (const e of episodes.value) m.set(`${e.parentIndex ?? season.value?.index ?? 0}/${e.index ?? 0}`, e)
  return m
})
const epRows = computed<EpRow[]>(() => {
  const out = new Map<string, EpRow>()
  for (const p of presence.value?.episodes ?? []) {
    const key = `${p.season}/${p.index}`
    const sv = serverEps.value.get(key)
    const copies: EpCopy[] = p.on.map((c) =>
      c.instance.startsWith('box-')
        ? { kind: 'box', instance: c.instance, ref: c.ref, name: nameOfInstance(c.instance), watched: !!c.watched, size: c.size, time: c.time, duration: c.duration, viewOffset: c.viewOffset }
        : { kind: 'server', instance: c.instance, ref: c.ref, name: nameOfInstance(c.instance), watched: !!c.watched, size: c.size, resolution: c.resolution, viewOffset: c.viewOffset },
    )
    out.set(key, {
      key,
      season: p.season,
      index: p.index,
      title: sv?.title || p.title || '',
      aired: sv?.aired || p.airDate,
      minutes: sv?.duration ? Math.round(sv.duration / 60000) : p.minutes,
      summary: sv?.summary || p.summary,
      overview: p.overview,
      still: p.still,
      poster: sv?.poster ? { instance: sv.instance, ref: sv.poster.Ref } : undefined,
      // Left part-way on any copy (and seen on none): where.
      viewOffset: copies.some((c) => c.watched) ? undefined : Math.max(0, sv?.viewOffset ?? 0, ...copies.map((c) => c.viewOffset ?? 0)) || undefined,
      missing: p.missing,
      copies,
    })
  }
  // The chosen season's server episodes that the presence list does not carry
  // (it failed, or a server has no numbers) stay in the list.
  for (const e of episodes.value) {
    const key = `${e.parentIndex ?? season.value?.index ?? 0}/${e.index ?? 0}`
    if (out.has(key)) continue
    out.set(key, {
      key,
      season: e.parentIndex ?? season.value?.index ?? 0,
      index: e.index ?? 0,
      title: e.title,
      aired: e.aired,
      minutes: e.duration ? Math.round(e.duration / 60000) : undefined,
      summary: e.summary,
      poster: e.poster ? { instance: e.instance, ref: e.poster.Ref } : undefined,
      viewOffset: !e.watched ? e.viewOffset : undefined,
      copies: [{ kind: 'server', instance: e.instance, ref: e.ref, name: nameOfInstance(e.instance), watched: !!e.watched }],
    })
  }
  return [...out.values()]
})
async function onPlayTv(c: EpCopy, r: EpRow) {
  playingRef.value = c.ref
  try {
    const res = c.kind === 'box' ? await api.media.playOnTv(c.ref, r.title).then(() => ({ playing: r.title })) : await api.library.play(c.instance, c.ref, { media: 0, part: 0 })
    say(t('library.film.nowPlaying', { title: res.playing }), false)
  } catch (err) {
    say(planErrorMessage(err), true)
  } finally {
    playingRef.value = ''
  }
}
async function onPlayWeb(c: EpCopy) {
  webBusy.value = c.ref
  try {
    const r = await api.library.webPlay(c.instance, c.ref, { media: 0, part: 0 })
    webPlayer.value = { url: r.url, title: r.title, startMs: r.startMs }
  } catch (err) {
    say(planErrorMessage(err), true)
  } finally {
    webBusy.value = ''
  }
}
// A server's mark opens the usual preview; the box's is the household's own
// note (nothing on the box changes), so it is saved at once.
async function onMark(c: EpCopy, r: EpRow, watched: boolean) {
  if (c.kind === 'server') {
    await preview('episode', c.ref, watched, c.instance, r.title)
    return
  }
  try {
    await api.library.boxSeen(c.ref, watched)
    const p = presence.value?.episodes.find((x) => x.season === r.season && x.index === r.index)
    const copy = p?.on.find((x) => x.ref === c.ref)
    if (copy) copy.watched = watched
    say(t(watched ? 'library.film.markedWatched' : 'library.film.markedUnwatched', { title: r.title }), false)
  } catch (err) {
    say(planErrorMessage(err), true)
  }
}

async function playEpisode(e: LibraryFilm) {
  playingRef.value = e.ref
  try {
    const res = await api.library.play(instanceId.value, e.ref, { media: 0, part: 0 })
    say(t('library.film.nowPlaying', { title: res.playing }), false)
  } catch (err) {
    say(planErrorMessage(err), true)
  } finally {
    playingRef.value = ''
  }
}

const notice = ref('')
const noticeBad = ref(false)
function say(msg: string, bad: boolean) {
  notice.value = msg
  noticeBad.value = bad
}

onMounted(loadAll)
watch([instanceId, ref_], loadAll)
</script>
