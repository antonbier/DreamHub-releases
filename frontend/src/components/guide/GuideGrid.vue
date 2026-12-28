<!--
  GuideHub's timeline grid: a TV-magazine layout — several events per
  channel across a switchable four-hour window (GET /api/v1/guide/grid).

  Layout: each row is a flex box (a fixed-width channel column plus a
  flex-1 timeline area); event blocks are positioned inside that timeline
  area with percentage start/width, computed from the event's
  start/duration relative to the visible window. The "now" line is a
  single absolutely positioned element on the outer wrapper, offset past
  the channel column via calc() on the --ch variable (11 rem, 6.5 rem on a
  phone), so it lines up with the timeline areas. On a phone the grid is
  wider than the screen and scrolls sideways, the channel column staying put. Positions use inset-inline-start, not left, so the
  time axis flips with the text direction (PRINCIPLES.md). With a filter
  on, programmes that don't pass are dimmed rather than removed, so the
  grid keeps its shape.
-->
<template>
  <div>
    <div class="flex flex-wrap items-center gap-3">
      <div class="flex items-center gap-1.5">
        <button type="button" class="rounded-sm border border-line px-2.5 py-1 text-[13px] text-text hover:bg-tile" :aria-label="t('guide.earlier')" @click="shiftWindow(-WINDOW_HOURS)">
          <span class="inline-block rtl:-scale-x-100" aria-hidden="true">←</span>
        </button>
        <button type="button" class="rounded-sm border border-line px-2.5 py-1 text-[13px] text-text hover:bg-tile" @click="jumpToNow">
          {{ t('guide.now') }}
        </button>
        <button type="button" class="rounded-sm border border-line px-2.5 py-1 text-[13px] text-text hover:bg-tile" :aria-label="t('guide.later')" @click="shiftWindow(WINDOW_HOURS)">
          <span class="inline-block rtl:-scale-x-100" aria-hidden="true">→</span>
        </button>
      </div>
      <span class="text-[13px] text-muted">{{ windowLabel }}</span>
    </div>

    <p v-if="loading" class="mt-5 text-[14px] text-muted">{{ t('common.loading') }}</p>
    <p v-else-if="loadFailed" class="mt-5 text-[14px] text-muted"><ErrorText /></p>
    <!-- The rows come from the programmes in the window: none there says nothing about the bouquet's channels. -->
    <p v-else-if="channels.length === 0" class="mt-5 text-[14px] text-muted">{{ t('guide.gridEmpty') }}</p>
    <div v-else class="mt-5 overflow-x-auto [--ch:11rem] below-sm:[--ch:6.5rem]">
    <div class="relative below-sm:min-w-[44rem]">
      <div v-if="nowPercent !== null" class="absolute top-0 bottom-0 z-10 w-0.5 bg-warn" :style="{ insetInlineStart: nowLeftStyle }" />

      <div class="flex">
        <div class="w-[var(--ch)] shrink-0" />
        <div class="relative h-8 flex-1 border-b border-line-soft">
          <span
            v-for="m in hourMarks"
            :key="m.label"
            class="absolute -translate-x-1/2 whitespace-nowrap text-[13px] tabular-nums text-muted rtl:translate-x-1/2"
            :style="{ insetInlineStart: m.leftPercent + '%' }"
          >
            {{ m.label }}
          </span>
        </div>
      </div>

      <div v-for="ch in channels" :key="ch.serviceReference" class="flex">
        <div class="sticky start-0 z-[5] flex w-[var(--ch)] shrink-0 items-center bg-bg py-1 pe-2">
          <ChannelActions
            :channel="ch"
            :now-title="nowTitle(ch)"
            show-programme
            trigger-class="flex w-full min-w-0 items-center gap-2.5 rounded-sm px-1 py-1.5 text-start hover:bg-tile"
            @programme="$emit('channel', ch.serviceReference)"
          >
            <ChannelLogo :service-reference="ch.serviceReference" :service-name="ch.serviceName" :height="26" class="below-sm:hidden" />
            <span class="truncate text-[15px] font-semibold text-text below-sm:text-[13.5px]">{{ ch.serviceName }}</span>
          </ChannelActions>
        </div>
        <div class="relative h-14 flex-1 border-b border-line-soft">
          <button
            v-for="(e, i) in ch.events"
            :key="i"
            type="button"
            class="absolute top-1 bottom-1 flex flex-col justify-center overflow-hidden rounded-sm px-2.5 text-start text-[15px] leading-tight text-text hover:bg-tile-2"
            :class="[isSelected(e) ? 'bg-tile-2 ring-1 ring-accent' : 'bg-tile', { 'opacity-30': filterActive && !passes(e) }, { 'ring-1 ring-accent/70': filterActive && passes(e) }]"
            :style="eventStyle(e)"
            :aria-label="`${e.title}, ${formatHour(e.start)} – ${formatHour(e.start + e.duration)}, ${ch.serviceName}`"
            :title="e.inLibrary ? `${e.title} · ${t('discovery.inLibrary')}` : e.title"
            @click="$emit('select', e)"
          >
            <span class="truncate">
              <span v-if="e.inLibrary" class="me-1 inline-block h-1.5 w-1.5 shrink-0 rounded-full bg-muted align-middle" aria-hidden="true" />
              {{ e.title }}
            </span>
            <span class="truncate text-[12.5px] tabular-nums text-muted">{{ formatHour(e.start) }} – {{ formatHour(e.start + e.duration) }}</span>
          </button>
        </div>
      </div>
    </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { formatMoment } from '@/lib/format'
import ErrorText from '@/components/ErrorText.vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import ChannelLogo from './ChannelLogo.vue'
import ChannelActions from './ChannelActions.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import type { ChannelSchedule, EPGEvent } from '@/api/types'

const WINDOW_HOURS = 4

const props = defineProps<{
  bouquet: string
  // Unix seconds to open at (a search result's ?at=); else now.
  at?: number
  selected: EPGEvent | null
  filterActive: boolean
  passes: (e: EPGEvent) => boolean
}>()
defineEmits<{ select: [e: EPGEvent]; channel: [serviceReference: string] }>()

const { t, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()

const hourOf = (s: number) => Math.floor(s / 3600) * 3600
const windowStart = ref(hourOf(props.at ?? Date.now() / 1000))
const windowEnd = computed(() => windowStart.value + WINDOW_HOURS * 3600)
const channels = ref<ChannelSchedule[]>([])
const loading = ref(true)
const loadFailed = ref(false)

watch(
  () => props.at,
  (at) => {
    if (at) windowStart.value = hourOf(at)
  },
)

function formatHour(unixSeconds: number): string {
  return formatMoment(unixSeconds * 1000, 'time', locale.value, timeZone.value)
}
const windowLabel = computed(() => `${formatHour(windowStart.value)} – ${formatHour(windowEnd.value)}`)

const hourMarks = computed(() => {
  const total = windowEnd.value - windowStart.value
  const marks: { label: string; leftPercent: number }[] = []
  for (let s = Math.ceil(windowStart.value / 3600) * 3600; s < windowEnd.value; s += 3600) {
    marks.push({ label: formatHour(s), leftPercent: ((s - windowStart.value) / total) * 100 })
  }
  return marks
})

const nowPercent = computed(() => {
  const now = Date.now() / 1000
  if (now < windowStart.value || now > windowEnd.value) return null
  return ((now - windowStart.value) / (windowEnd.value - windowStart.value)) * 100
})
const nowLeftStyle = computed(() => `calc(var(--ch) + (100% - var(--ch)) * ${(nowPercent.value ?? 0) / 100})`)

// What runs now on a channel, for the channel's panel.
function nowTitle(ch: ChannelSchedule): string | undefined {
  const now = Date.now() / 1000
  return ch.events.find((e) => e.start <= now && now < e.start + e.duration)?.title
}

function eventStyle(e: EPGEvent) {
  const total = windowEnd.value - windowStart.value
  const clampedStart = Math.max(e.start, windowStart.value)
  const clampedEnd = Math.min(e.start + e.duration, windowEnd.value)
  const left = ((clampedStart - windowStart.value) / total) * 100
  const width = Math.max(((clampedEnd - clampedStart) / total) * 100, 1)
  return { insetInlineStart: left + '%', width: width + '%' }
}

function isSelected(e: EPGEvent): boolean {
  return props.selected !== null && props.selected.id === e.id && props.selected.serviceReference === e.serviceReference
}

function shiftWindow(hours: number) {
  windowStart.value += hours * 3600
}
function jumpToNow() {
  windowStart.value = hourOf(Date.now() / 1000)
}

// Only the response to the latest request may update the grid: switching
// bouquet or window quickly can make an older answer arrive last.
let token = 0
async function load() {
  if (!props.bouquet) return
  const mine = ++token
  loading.value = true
  try {
    const res = await api.guide.grid(props.bouquet, windowStart.value, windowEnd.value)
    if (mine !== token) return
    channels.value = res.channels
    loadFailed.value = false
  } catch {
    if (mine === token) loadFailed.value = true
  } finally {
    if (mine === token) loading.value = false
  }
}
watch([() => props.bouquet, windowStart], load, { immediate: true })
</script>
