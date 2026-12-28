<!--
  A film of the library (docs/PLAN_LIBRARY.md, decision 7): the backdrop, the
  poster, title, year, length, rating, genres and the description, and right
  under them *Available on* — one row per source with its quality, size and
  its own Play. Marking it watched always opens a preview first and names
  the server it will be written to; a favourite is a heart. While the server
  is off the page shows the index's copy "as of" a time and plays nothing.
-->
<template>
  <div class="mx-auto max-w-content p-6 below-md:p-4">
    <RouterLink to="/library" class="text-[13.5px] text-accent hover:underline"><span class="inline-block rtl:-scale-x-100" aria-hidden="true">←</span> {{ hubTitle('library', 'hub.library') }}</RouterLink>

    <p v-if="state === 'loading'" class="mt-4 text-[14px] text-muted" role="status">{{ t('library.loading') }}</p>
    <p v-else-if="state === 'missing'" class="mt-4 text-[14px] text-warn" role="alert">{{ t('library.film.missing') }}</p>
    <p v-else-if="state === 'failed'" class="mt-4 text-[14px] text-warn" role="alert">{{ t('library.film.failed') }}</p>

    <article v-else-if="film" class="mt-3" data-testid="library-film">
      <div v-if="film.backdrop" class="relative h-[240px] overflow-hidden rounded-lg border border-line below-sm:h-[170px]">
        <PosterImage :library="{ instance: film.instance, kind: 'backdrop', ref: film.backdrop.Ref }" :plex-width="1280" fill alt="" />
        <div class="absolute inset-0 bg-linear-to-t/srgb from-bg to-transparent" />
      </div>

      <div class="flex gap-5 below-sm:flex-col" :class="film.backdrop ? 'relative -mt-16 px-4 below-sm:mt-3 below-sm:px-0' : 'mt-2'">
        <!-- On a phone the backdrop stands for the poster: a poster hanging off
             the backdrop left a wide empty strip beside it (LQ-7). -->
        <div v-if="film.poster" class="w-[150px] shrink-0 below-sm:w-[110px]" :class="film.backdrop ? 'below-sm:hidden' : ''">
          <PosterImage :library="{ instance: film.instance, kind: 'poster', ref: film.poster.Ref }" :plex-width="360" fill class="aspect-[2/3] !h-auto" alt="" />
        </div>
        <div class="min-w-0 flex-1 pt-2">
          <h1 class="text-[26px] font-bold leading-tight">{{ film.title }}</h1>
          <p class="mt-1 flex flex-wrap items-center gap-x-2 text-[14px] text-muted" data-testid="film-facts">
            <span v-for="(f, i) in facts" :key="i">{{ f }}</span>
            <span v-if="film.rating" class="tabular-nums"><span class="text-warn" aria-hidden="true">★</span> <span class="text-text">{{ ratingText }}</span></span>
          </p>
          <p v-if="film.watched" class="mt-1.5 flex items-center gap-1.5 text-[13.5px] text-ok"><span class="h-1.5 w-1.5 rounded-full bg-ok" />{{ t('library.film.watched') }}</p>
          <p v-else-if="startedMinutes" class="mt-1.5 text-[13.5px] text-muted">{{ t('library.film.startedAt', { minutes: startedMinutes }) }}</p>
          <p class="mt-3 max-w-[75ch] whitespace-pre-line text-[14.5px]">{{ film.summary || t('library.film.noSummary') }}</p>

          <p v-if="!online" class="mt-3 text-[13.5px] text-warn" role="status" data-testid="film-offline">
            {{ syncedAt ? t('library.film.offlineAsOf', { server: server?.name ?? '', when: formatSynced(syncedAt) }) : t('library.film.offline', { server: server?.name ?? '' }) }}
          </p>

          <div class="mt-4 flex flex-wrap items-center gap-3">
            <template v-for="(way, i) in ways" :key="way">
              <button
                v-if="way === 'tv'"
                type="button"
                :class="i === 0 ? 'btn-primary' : 'rounded-md border border-line px-3 py-1.5 text-[14px] font-medium hover:bg-tile-2'"
                :disabled="!online || playing"
                data-testid="film-play-tv"
                @click="playOnBox()"
              >{{ playing ? t('library.film.starting') : t('library.film.playTv') }}</button>
              <a
                v-else
                :href="serverHref"
                target="_blank"
                rel="noopener"
                :class="[i === 0 ? 'btn-primary' : 'rounded-md border border-line px-3 py-1.5 text-[14px] font-medium hover:bg-tile-2', online ? '' : 'pointer-events-none opacity-60']"
                :aria-disabled="!online"
                data-testid="film-play-server"
              >{{ t('library.film.openServer', { server: server?.name ?? '' }) }}</a>
            </template>
            <button
              type="button"
              class="rounded-md border border-line px-3 py-1.5 text-[14px] font-medium hover:bg-tile-2 disabled:opacity-60"
              :disabled="!online || webBusy"
              data-testid="film-play-web"
              @click="playInBrowser()"
            >{{ webBusy ? t('library.film.starting') : t('library.webPlay.button') }}</button>
            <button
              type="button"
              class="rounded-md border border-line px-3 py-1.5 text-[14px] hover:bg-tile-2 disabled:opacity-60"
              :disabled="!online || !!plan || planning"
              data-testid="film-watched"
              @click="previewWatched(!film.watched)"
            >{{ film.watched ? t('library.film.markUnwatched') : t('library.film.markWatched') }}</button>
            <button
              v-if="otherServers.length"
              type="button"
              class="rounded-md border border-line px-3 py-1.5 text-[14px] hover:bg-tile-2 disabled:opacity-60"
              :disabled="!online || !!plan || planning"
              data-testid="film-watched-all"
              @click="previewWatched(!film.watched, true)"
            >{{ film.watched ? t('library.film.markUnwatchedAll', { n: otherServers.length + 1 }) : t('library.film.markWatchedAll', { n: otherServers.length + 1 }) }}</button>
            <LibraryWatchButton :instance="instanceId" :item-ref="ref_" :title="film?.title" mirror />
          </div>
          <p class="mt-1.5 text-[12.5px] text-faint" data-testid="heart-hint">{{ t('library.watch.heartHint') }}</p>
          <LibraryWebPlayer v-if="webPlayer" :url="webPlayer.url" :title="webPlayer.title" :start-ms="webPlayer.startMs" @close="webPlayer = null" />
          <p v-if="ways.length === 0" class="mt-2 text-[13px] text-muted">{{ t('library.film.noWay') }}</p>
          <p v-else-if="!online" class="mt-2 text-[13px] text-faint">{{ t('library.film.offlineActions') }}</p>
          <p v-if="notice" class="mt-2 text-[13.5px]" :class="noticeBad ? 'text-warn' : 'text-ok'" role="status">{{ notice }}</p>

          <!-- Another server has a later position: offered, never a silent jump. -->
          <div v-if="offer && ways.includes('tv') && online" class="mt-3 max-w-[60ch] rounded-lg border border-line bg-tile px-4 py-3 text-[13.5px]" data-testid="film-offer">
            <p>{{ t('library.film.offer', { server: offerServer, minutes: offerMinutes }) }}</p>
            <div class="mt-2 flex flex-wrap gap-2">
              <button type="button" class="rounded-md border border-line px-2.5 py-1 hover:bg-tile-2" :disabled="playing" data-testid="film-offer-there" @click="playOnBox(offer.viewOffset)">{{ t('library.film.offerThere', { minutes: offerMinutes }) }}</button>
              <button type="button" class="rounded-md border border-line px-2.5 py-1 hover:bg-tile-2" :disabled="playing" data-testid="film-offer-start" @click="playOnBox(0)">{{ t('library.film.offerStart') }}</button>
            </div>
          </div>

          <!-- Preview first: nothing is written until it is confirmed. -->
          <div v-if="plan" class="mt-3 max-w-[60ch]" data-testid="film-plan">
            <PlanPreview :plan="plan" :confirm-label="t('library.film.confirm')" :busy="applying" :error="planError" @confirm="applyPlan" @cancel="cancelPlan">
              <template v-if="planAll">
                <p>{{ t(film.watched ? 'library.film.previewUnwatchedAll' : 'library.film.previewWatchedAll', { title: film.title }) }}</p>
                <ul class="mt-1 list-none p-0 text-[13px]" data-testid="film-plan-servers">
                  <li v-for="g in planServers" :key="g.server">{{ g.server }}</li>
                  <li v-for="(sk, k) in planSkipped" :key="k" class="text-warn" data-testid="film-plan-skipped">{{ t('library.film.skipped', { server: sk.server, why: t(`library.film.skip.${sk.reason}`) }) }}</li>
                </ul>
              </template>
              <p v-else>{{ t(film.watched ? 'library.film.previewUnwatched' : 'library.film.previewWatched', { title: film.title, server: server?.name ?? '' }) }}</p>
              <p class="mt-1 text-[12.5px] text-muted">{{ t('library.film.previewHint') }}</p>
            </PlanPreview>
          </div>
          <p v-else-if="planError" class="mt-3 text-[13.5px] text-warn" role="alert">{{ planError }}</p>
        </div>
      </div>

      <section class="mt-8" :aria-label="t('library.film.availableOn')" data-testid="film-available">
        <LibrarySources :instance="instanceId" :item-ref="ref_" :title="film.title" kind="film" @loaded="members = $event">
        <h2 class="text-[16px] font-semibold">{{ t('library.film.availableOn') }}</h2>
        <ul class="mt-2 grid list-none gap-2 p-0">
          <li class="flex flex-wrap items-center gap-x-4 gap-y-1 rounded-lg border border-line bg-tile px-4 py-3">
            <span class="flex items-center gap-2 font-medium">
              <span class="inline-block h-2 w-2 rounded-full" :class="online ? 'bg-ok' : 'bg-warn'" role="img" :aria-label="t(online ? 'library.servers.online' : 'library.servers.offline')" />
              {{ server ? instanceLabel(server.id) : film.instance }}
            </span>
            <span class="text-[13.5px] text-muted">{{ quality || t('library.film.qualityUnknown') }}</span>
            <span v-if="size" class="text-[13.5px] text-muted">{{ size }}</span>
          </li>
        </ul>
        </LibrarySources>
        <!-- A film on a version or part choice: pick before playing. -->
        <div v-if="versions.length > 1 || parts.length > 1" class="mt-3 flex flex-wrap gap-3 text-[13.5px]">
          <label v-if="versions.length > 1" class="flex items-center gap-1.5 text-muted">
            {{ t('library.film.version') }}
            <select v-model.number="mediaIndex" class="rounded-md border border-line bg-field px-2 py-1 text-text">
              <option v-for="(v, i) in versions" :key="i" :value="i">{{ versionLabel(v) || t('library.film.version') }}</option>
            </select>
          </label>
          <label v-if="parts.length > 1" class="flex items-center gap-1.5 text-muted">
            {{ t('library.film.part') }}
            <select v-model.number="partIndex" class="rounded-md border border-line bg-field px-2 py-1 text-text">
              <option v-for="(_, i) in parts" :key="i" :value="i">{{ i + 1 }}</option>
            </select>
          </label>
        </div>
        <!-- Which way comes first only matters when there are two; a hint about a button that is not shown confuses. -->
        <p v-if="ways.length > 1" class="mt-2 text-[12.5px] text-faint" data-testid="source-hint">{{ t('library.film.sourceHint') }}</p>
      </section>
    </article>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import type { LibraryFilm, LibraryVersion, Plan } from '@/api/types'
import PlanPreview from '@/components/PlanPreview.vue'
import LibrarySources from '@/components/library/LibrarySources.vue'
import PosterImage from '@/components/enrich/PosterImage.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { useHubLabel } from '@/composables/useHubLabel'
import { useLibrary } from '@/composables/useLibrary'
import { useLibraryText } from '@/composables/useLibraryText'
import { usePlanError } from '@/composables/usePlanError'
import { formatBytes, formatWhen } from '@/lib/format'
import { normalisePreference, playWays, type SourcePreference } from '@/lib/libraryPlay'
import { isBoxInstance } from '@/lib/libraryLinks'
import type { LibraryRow } from '@/api/types'
import LibraryWebPlayer from '@/components/library/LibraryWebPlayer.vue'
import LibraryWatchButton from '@/components/library/LibraryWatchButton.vue'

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
const film = ref<LibraryFilm | null>(null)
const online = ref(true)
const syncedAt = ref<number | undefined>()
const preference = ref<SourcePreference>('auto')
const serverUrl = ref('')
const machineId = ref('')

const server = computed(() => instances.value.find((i) => i.id === instanceId.value))
const serverLink = computed(() => server.value?.kind === 'plex' && !!serverUrl.value && !!machineId.value)
const serverHref = computed(() => `${serverUrl.value}/web/index.html#!/server/${machineId.value}/details?key=${encodeURIComponent(`/library/metadata/${ref_.value}`)}`)
const ways = computed(() => (server.value ? playWays(server.value, serverLink.value, preference.value) : []))

const formatSynced = (unix: number) => formatWhen(unix, locale.value, timeZone.value)
const ratingText = computed(() => text.rating(film.value?.rating))
const startedMinutes = computed(() => (film.value?.viewOffset && !film.value.watched ? Math.round(film.value.viewOffset / 60000) : 0))
const facts = computed(() => {
  const f = film.value
  if (!f) return []
  return [
    f.year ? String(f.year) : '',
    f.duration ? t('library.film.minutes', { n: Math.round(f.duration / 60000) }) : '',
    f.genres?.slice(0, 3).join(', ') ?? '',
    f.contentRating?.replace(/^[a-z]{2}\//, 'FSK ') ?? '',
  ].filter(Boolean)
})

// --- the same title on other servers: watched on all, and the position there ---
const members = ref<LibraryRow[]>([])
const otherServers = computed(() => members.value.filter((r) => !isBoxInstance(r.instance) && r.instance !== instanceId.value))
const offer = computed(() => {
  const own = film.value?.viewOffset ?? 0
  if (film.value?.watched) return undefined
  const best = otherServers.value
    .filter((r) => !r.watched && (r.viewOffset ?? 0) > own + 120000)
    .sort((a, b) => (b.viewOffset ?? 0) - (a.viewOffset ?? 0))[0]
  return best ? { ...best, viewOffset: best.viewOffset ?? 0 } : undefined
})
const offerMinutes = computed(() => Math.round((offer.value?.viewOffset ?? 0) / 60000))
const offerServer = computed(() => instances.value.find((i) => i.id === offer.value?.instance)?.name ?? offer.value?.instance ?? '')

// --- versions and parts: pick before playing ---
const versions = computed<LibraryVersion[]>(() => film.value?.versions ?? [])
const mediaIndex = ref(0)
const parts = computed(() => versions.value[mediaIndex.value]?.Parts ?? [])
const partIndex = ref(0)
watch(mediaIndex, () => (partIndex.value = 0))
function versionLabel(v: LibraryVersion): string {
  return text.formats({ container: v.Container, videoCodec: v.VideoCodec, audioCodec: v.AudioCodec, audioChannels: v.AudioChannels, videoResolution: v.Resolution })
}
const quality = computed(() => versionLabel(versions.value[mediaIndex.value] ?? ({} as LibraryVersion)))
const size = computed(() => {
  const total = parts.value.reduce((n, p) => n + (p.Size ?? 0), 0)
  return total > 0 ? formatBytes(total, locale.value) : ''
})

// --- load ---
// Which film a late answer belongs to: only the one on screen may write (W32).
let loadSeq = 0
const idKey = () => `${instanceId.value}/${ref_.value}`
async function loadAll() {
  const mine = ++loadSeq
  state.value = 'loading'
  film.value = null
  plan.value = null
  notice.value = ''
  mediaIndex.value = 0
  partIndex.value = 0
  await load()
  if (mine !== loadSeq) return
  try {
    const res = await api.library.item(instanceId.value, ref_.value)
    if (mine !== loadSeq) return
    film.value = res.item
    online.value = res.meta.online
    syncedAt.value = res.meta.syncedAt
    state.value = 'ready'
  } catch (err) {
    if (mine !== loadSeq) return
    state.value = (err as { status?: number }).status === 404 ? 'missing' : 'failed'
    return
  }
  // The rest decorates the page; its failure never hides the film.
  void api.settings.get().then((view) => {
    if (mine !== loadSeq) return
    const f = view.sections.flatMap((s) => s.fields).find((x) => x.key === 'library.sourcePreference')
    preference.value = normalisePreference(f?.value)
  }).catch(() => {})
  members.value = []
  if (server.value?.kind === 'plex') {
    void api.library.link(instanceId.value).then((s) => {
      if (mine !== loadSeq) return
      serverUrl.value = s.url ?? ''
      machineId.value = s.machineId ?? ''
    }).catch(() => {})
  }
}

// --- mark as watched: preview, then apply ---
const plan = ref<Plan | null>(null)
const planning = ref(false)
const applying = ref(false)
const planError = ref('')
const planAll = ref(false)
const planServers = computed(() => {
  const seen = new Set<string>()
  for (const c of plan.value?.changes ?? []) {
    if (c.type === 'library.watched') seen.add(String((c.after as { server?: string } | undefined)?.server ?? ''))
  }
  return [...seen].map((server) => ({ server }))
})
const planSkipped = computed(() =>
  (plan.value?.changes ?? [])
    .filter((c) => c.type === 'library.watched.skipped')
    .map((c) => ({ server: String((c.before as { server?: string }).server ?? ''), reason: String((c.before as { reason?: string }).reason ?? 'error') })),
)
async function previewWatched(watched: boolean, all = false) {
  planError.value = ''
  planning.value = true
  planAll.value = all
  const key = idKey()
  try {
    const res = all ? await api.library.watchedAllPlan(instanceId.value, ref_.value, watched) : await api.library.watchedPlan(instanceId.value, ref_.value, watched)
    if (key === idKey()) plan.value = res.plan
  } catch (err) {
    if (key === idKey()) planError.value = planErrorMessage(err)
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
    const nowWatched = (plan.value.changes[0]?.after as { watched?: boolean } | undefined)?.watched ?? true
    plan.value = null
    say(t(nowWatched ? 'library.film.markedWatched' : 'library.film.markedUnwatched', { title: film.value?.title ?? '' }), false)
    const key = idKey()
    const res = await api.library.item(instanceId.value, ref_.value)
    if (key !== idKey()) return
    film.value = res.item
    void api.library.sources(instanceId.value, ref_.value).then((r) => (key === idKey() ? (members.value = r.sources) : undefined)).catch(() => {})
  } catch (err) {
    planError.value = planErrorMessage(err)
  } finally {
    applying.value = false
  }
}

// --- play on the box ---
const playing = ref(false)
async function playOnBox(start?: number) {
  playing.value = true
  try {
    const res = await api.library.play(instanceId.value, ref_.value, start === undefined ? { media: mediaIndex.value, part: partIndex.value } : { media: mediaIndex.value, part: partIndex.value, start })
    say(t('library.film.nowPlaying', { title: res.playing }), false)
  } catch (err) {
    say(planErrorMessage(err), true)
  } finally {
    playing.value = false
  }
}

// --- play in the browser (the file goes through DreamHub) ---
const webPlayer = ref<{ url: string; title: string; startMs: number } | null>(null)
const webBusy = ref(false)
async function playInBrowser() {
  webBusy.value = true
  try {
    const r = await api.library.webPlay(instanceId.value, ref_.value, { media: mediaIndex.value, part: partIndex.value })
    webPlayer.value = { url: r.url, title: r.title, startMs: r.startMs }
  } catch (err) {
    say(planErrorMessage(err), true)
  } finally {
    webBusy.value = false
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
