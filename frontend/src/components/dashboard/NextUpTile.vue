<!--
  Start page tile "Next up": the next timers (GET /api/v1/timers) and the
  episodes SerienRecorder will record (GET /api/v1/series/upcoming) in one
  list, soonest first, each marked Timer or Episode. Times are formatted from
  Unix seconds in the display zone (PRINCIPLES.md). A timer recording right now
  says so with TimerHub's dot. One of the two sources failing leaves the other.
-->
<template>
  <p v-if="loading" class="text-[13px] text-faint">{{ t('common.loading') }}</p>
  <p v-else-if="unavailable" class="text-[13px] text-faint">{{ t('dashboard.timersTile.unavailable') }}</p>
  <p v-else-if="rows.length === 0 && !partial.length" class="text-[13px] text-faint">
    {{ t('dashboard.timersTile.empty') }}
    <RouterLink to="/guide" class="text-accent hover:underline" data-test="timers-empty-link">{{ t('dashboard.timersTile.emptyLink') }}</RouterLink>
  </p>
  <ul v-if="!loading && !unavailable && rows.length" class="flex flex-col">
    <li v-for="r in rows" :key="r.key" class="flex items-center gap-3 border-b border-line-soft py-2 last:border-none">
      <span class="w-32 shrink-0 whitespace-nowrap text-[12.5px] font-mono tabular-nums text-faint">{{ formatTime(r.at) }}</span>
      <span class="min-w-0 flex-1">
        <span class="flex items-center gap-1.5">
          <span class="truncate text-[14px] text-text">{{ r.title }}</span>
          <span class="shrink-0 rounded-full border border-line px-1.5 text-[11px] text-muted">{{ r.kind === 'timer' ? t('dashboard.nextUp.timer') : t('dashboard.nextUp.episode') }}</span>
        </span>
        <span class="block truncate text-[12.5px] text-muted">{{ r.channel }}</span>
      </span>
      <span v-if="r.recording" class="flex shrink-0 items-center gap-1.5 text-[12.5px] text-onair">
        <span class="h-1.5 w-1.5 rounded-full bg-onair" />{{ t('timers.state.recording') }}
      </span>
    </li>
  </ul>
  <!-- One source failing is said, not shown as "nothing planned" (W15). -->
  <p v-if="!loading && !unavailable && partial.length" class="mt-2 flex flex-wrap items-center gap-x-2 text-[12.5px] text-warn" role="status" data-test="next-up-partial">
    <span>{{ partial.join(' ') }}</span>
    <button type="button" class="text-accent hover:underline" data-test="next-up-retry" @click="load">{{ t('common.retry') }}</button>
  </p>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { formatWhen } from '@/lib/format'
import type { Timer, UpcomingEpisode } from '@/api/types'

const MAX_ROWS = 6
const { t, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const timers = ref<Timer[]>([])
const episodes = ref<UpcomingEpisode[]>([])
const loading = ref(true)
const unavailable = ref(false)
const timersFailed = ref(false)
const episodesFailed = ref(false)
const partial = computed(() => {
  if (unavailable.value) return []
  return [timersFailed.value ? t('dashboard.nextUp.timersFailed') : '', episodesFailed.value ? t('dashboard.nextUp.episodesFailed') : ''].filter(Boolean)
})

const rows = computed(() => {
  const nowSec = Date.now() / 1000
  const list = [
    ...timers.value.filter((x) => !x.disabled && x.end > nowSec).map((x) => ({ key: `t${x.serviceReference}${x.begin}`, kind: 'timer' as const, at: x.begin, title: x.name, channel: x.serviceName, recording: x.state === 2 })),
    // An episode that already has a timer is in the list once: as the timer.
    ...episodes.value.filter((e) => !timers.value.some((x) => !x.disabled && x.serviceName === e.channel && e.startTime >= x.begin - 900 && e.startTime <= x.end)).map((e, i) => ({ key: `e${i}${e.startTime}`, kind: 'episode' as const, at: e.startTime, title: e.series, channel: e.channel, recording: false })),
  ]
  return list.sort((a, b) => a.at - b.at).slice(0, MAX_ROWS)
})

const formatTime = (unix: number) => formatWhen(unix, locale.value, timeZone.value)

// Without SerienRecorder (not installed or not set up) the episode read fails
// for good, which is no news: only a box that has it is told it is missing.
async function serienRecorderExpected(): Promise<boolean> {
  try {
    const state = (await api.connectors()).connectors.find((c) => c.id === 'serienrecorder')?.state
    return state === 'ok' || state === 'unreachable'
  } catch {
    return false
  }
}

async function load() {
  const [a, b] = await Promise.allSettled([api.timers(), api.series.upcoming()])
  timers.value = a.status === 'fulfilled' ? a.value.timers : []
  episodes.value = b.status === 'fulfilled' ? b.value.episodes : []
  timersFailed.value = a.status === 'rejected'
  episodesFailed.value = b.status === 'rejected' && (await serienRecorderExpected())
  unavailable.value = a.status === 'rejected' && b.status === 'rejected'
  loading.value = false
}
onMounted(load)
</script>
