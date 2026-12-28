<!--
  The Series tab of the TimerHub (docs/PLAN_TIMERS_UX.md, D2–D4): the
  SerienRecorder markers only — "what is recorded automatically". A search
  field at the top makes a marker (preview and confirm), each marker row says
  what it is, where, and its next episode (GET /api/v1/series/upcoming, the
  earliest per series), and opens its detail page. The library's follow list
  and the upcoming episodes are not here (the latter are timers); the
  SerienRecorder iframe is gone, a link to its own page stays for admins.
-->
<template>
  <div>
    <!-- The search field and, right beside it, the way into the plugin's own page. -->
    <div class="flex items-start gap-3 below-sm:flex-wrap">
      <SeriesMarkerMake inline :initial-query="initialQuery" class="min-w-0 flex-1" @created="reload" />
      <a v-if="serienRecorderUrl" :href="serienRecorderUrl" target="_blank" rel="noopener" class="btn-secondary mt-1 shrink-0" data-test="open-serienrecorder">{{ t('series.webInterface.openTab') }}</a>
    </div>

    <p class="mt-3 text-[13.5px] text-muted" data-test="series-purpose">{{ t('series.purpose') }}</p>

    <p v-if="loading" class="mt-5 text-[14px] text-muted">{{ t('common.loading') }}</p>
    <p v-else-if="loadFailed" class="mt-5 flex flex-wrap items-center gap-3 text-[14px] text-muted">
      <ErrorText />
      <button type="button" class="btn-secondary" data-test="markers-retry" @click="loadMarkers">{{ t('common.retry') }}</button>
    </p>
    <template v-else>
      <!-- The markers stand on their own; only their next-episode lines are missing (W61). -->
      <p v-if="upcomingFailed" class="mt-5 flex flex-wrap items-center gap-3 text-[13px] text-muted" role="status" data-test="upcoming-failed">
        {{ t('series.upcomingFailed') }}
        <button type="button" class="btn-secondary" data-test="upcoming-retry" @click="loadUpcoming">{{ t('common.retry') }}</button>
      </p>
      <p v-if="markers.length === 0" class="mt-5 text-[14px] text-muted" data-test="markers-empty">{{ t('series.trackedEmpty') }}</p>
      <ul v-else class="mt-4 flex flex-col" data-test="markers">
        <li v-for="m in markers" :key="m.id" class="border-b border-line-soft last:border-none">
          <RouterLink
            :to="`/timers/series/${m.id}`"
            class="-mx-2 flex items-center gap-3 rounded-sm px-2 py-2.5 hover:bg-tile-2"
            :class="{ 'opacity-60': !m.active }"
          >
            <PosterImage v-if="enrich.enabled" :path="enrich.info(m.name, 'tv')?.poster" :alt="m.name" />
            <span class="min-w-0 flex-1">
              <span class="block truncate text-[14px] text-text">{{ m.name }}</span>
              <span class="block truncate text-[12.5px] text-muted">{{ [m.info, m.channels].filter(Boolean).join(' · ') }}</span>
              <span v-if="nextByFsid[m.fsid]" class="block truncate text-[12.5px] text-muted" data-test="marker-next">
                {{ t('series.next', { when: formatTime(nextByFsid[m.fsid].startTime), episode: t('series.episode', { season: nextByFsid[m.fsid].season, episode: nextByFsid[m.fsid].episode, title: nextByFsid[m.fsid].title }) }) }}
              </span>
            </span>
            <span v-if="!m.active" class="shrink-0 text-[12.5px] text-faint">{{ t('series.inactive') }}</span>
            <Icon name="chevron-right" :size="16" class="shrink-0 text-faint rtl:rotate-180" />
          </RouterLink>
        </li>
      </ul>
    </template>

  </div>
</template>

<script setup lang="ts">
import { formatMoment } from '@/lib/format'
import SeriesMarkerMake from '@/components/series/SeriesMarkerMake.vue'
import ErrorText from '@/components/ErrorText.vue'
import { computed, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import Icon from '@/components/Icon.vue'
import PosterImage from '@/components/enrich/PosterImage.vue'
import { useEnrichStore } from '@/stores/enrich'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import type { SeriesMarker, UpcomingEpisode } from '@/api/types'
import { useBoxWeb } from '@/composables/useBoxWeb'
import { useAuth } from '@/composables/useAuth'

// The Library's "Set up recording" lands here with the series' title in the search field.
defineProps<{ initialQuery?: string }>()
const { t, locale } = useI18n()
const enrich = useEnrichStore()
const { timeZone } = useDisplayTimeZone()

const markers = ref<SeriesMarker[]>([])
const upcoming = ref<UpcomingEpisode[]>([])
const loading = ref(true)
const loadFailed = ref(false)
const upcomingFailed = ref(false)

// The earliest planned episode of each series.
const nextByFsid = computed(() => {
  const out: Record<string, UpcomingEpisode> = {}
  for (const ep of upcoming.value) {
    if (!out[ep.fsID] || ep.startTime < out[ep.fsID].startTime) out[ep.fsID] = ep
  }
  return out
})

// SerienRecorder's own web GUI is on the box's web interface (WebControl,
// port 80, plain http): at the selected box's address (lib/boxWeb.ts). Only
// for admins: it changes markers and timers without asking DreamHub's
// permissions. DreamHub does not rebuild it (PRINCIPLES.md) — this just gets
// the user to it.
const { can } = useAuth()
const boxWeb = useBoxWeb()
const serienRecorderUrl = computed(() => (can('settings.global') ? boxWeb('/serienrecorderui/') : ''))

function formatTime(unixSeconds: number): string {
  return formatMoment(unixSeconds * 1000, 'dayTime', locale.value, timeZone.value)
}

// Two independent reads: only the newest of each may set its result (W61).
let markersSeq = 0
let upcomingSeq = 0
async function loadMarkers() {
  const mine = ++markersSeq
  loading.value = true
  loadFailed.value = false
  try {
    const res = await api.series.markers()
    if (mine !== markersSeq) return
    markers.value = res.markers
  } catch {
    if (mine === markersSeq) loadFailed.value = true
  } finally {
    if (mine === markersSeq) loading.value = false
  }
}
async function loadUpcoming() {
  const mine = ++upcomingSeq
  upcomingFailed.value = false
  try {
    const res = await api.series.upcoming()
    if (mine !== upcomingSeq) return
    upcoming.value = res.episodes
  } catch {
    if (mine === upcomingSeq) upcomingFailed.value = true
  }
}

// A marker was made: read both again; the list keeps what it had meanwhile.
async function reload() {
  await Promise.all([loadQuiet(), loadUpcoming()])
}
async function loadQuiet() {
  const mine = ++markersSeq
  try {
    const res = await api.series.markers()
    if (mine !== markersSeq) return
    markers.value = res.markers
    loading.value = false // an older first read is replaced by this answer
    loadFailed.value = false
  } catch {
    /* the list keeps what it had */
  }
}

onMounted(() => {
  void loadMarkers()
  void loadUpcoming()
})
</script>
