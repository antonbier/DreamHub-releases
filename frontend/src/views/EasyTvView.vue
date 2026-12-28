<!--
  Simple view → TV (docs/SIMPLEVIEW_PLAN.md, E3): what is on right now, and
  what starts this evening, on the channels of one bouquet. A tap on a channel
  switches the TV to it; "Record" is the normal plan with its preview, in large
  type. No bouquet chosen by hand unless there is more than one. A profile
  with starred internet channels has a third tab, "Internet": the same tiles
  as on the IPTV page and the start page (docs/IPTV_REWORK.md §6).
-->
<template>
  <div class="mx-auto max-w-2xl px-4 pb-8 pt-4">
    <h1 class="text-[24px] font-semibold">{{ t('easy.tv.title') }}</h1>

    <div class="mt-3 grid gap-3" :class="modes.length > 2 ? 'grid-cols-3' : 'grid-cols-2'" role="group" :aria-label="t('easy.tv.title')">
      <button
        v-for="m in modes"
        :key="m"
        type="button"
        data-test="mode"
        :aria-pressed="mode === m"
        class="min-h-14 rounded-sm border text-[18px] font-semibold"
        :class="mode === m ? 'border-accent bg-accent text-bg' : 'border-line bg-tile text-text'"
        @click="mode = m"
      >
        {{ t(m === 'tonight' && dayOffset === 1 ? 'easy.tv.tomorrowEvening' : `easy.tv.${m}`) }}
      </button>
    </div>

    <label v-if="bouquets.length > 1 && mode !== 'internet'" class="mt-3 block">
      <span class="sr-only">{{ t('easy.tv.bouquet') }}</span>
      <select v-model="bouquet" class="min-h-14 w-full rounded-sm border border-line bg-field px-3 text-[18px] text-text">
        <option v-for="b in bouquets" :key="b.serviceReference" :value="b.serviceReference">{{ b.serviceName }}</option>
      </select>
    </label>

    <p v-if="status" class="mt-3 rounded-sm bg-tile px-4 py-3 text-[17px]" role="status">{{ status }}</p>
    <p v-if="problem" class="mt-3 rounded-sm bg-tile px-4 py-3 text-[17px] text-warn" role="alert">{{ problem }}</p>

    <EasyRecordCard
      v-if="rec.plan && rec.event"
      class="mt-4"
      :plan="rec.plan"
      :title="rec.event.title"
      :detail="detailOf(rec.event)"
      :busy="rec.busy"
      :error="rec.error"
      @confirm="confirmRecord"
      @cancel="cancelRecord"
    />

    <IptvFavouriteTiles v-if="mode === 'internet'" class="mt-4" large />
    <p v-else-if="loading" class="mt-6 text-[17px] text-muted">{{ t('common.loading') }}</p>
    <p v-else-if="failed" class="mt-6 text-[17px] text-muted">
      {{ t('easy.tv.failed') }}
      <button type="button" class="btn-secondary ms-2 min-h-12" @click="retry">{{ t('easy.tryAgain') }}</button>
    </p>

    <!-- On now -->
    <ul v-else-if="mode === 'now'" class="mt-4 flex flex-col">
      <li v-for="c in channels" :key="c.serviceReference" class="border-b border-line-soft py-3">
        <button type="button" class="flex min-h-16 w-full items-center gap-3 text-start" :aria-label="t('easy.tv.switchTo', { name: c.serviceName })" @click="zap(c)">
          <ChannelLogo :service-reference="c.serviceReference" :service-name="c.serviceName" :height="40" />
          <span class="min-w-0 flex-1">
            <span class="line-clamp-2 block break-words hyphens-auto text-[19px] text-text">{{ c.now?.title ?? c.serviceName }}</span>
            <span class="block truncate text-[15px] text-muted">{{ c.serviceName }}<template v-if="c.now"> · {{ until(c.now) }}</template></span>
            <span v-if="c.next" class="block truncate text-[15px] text-faint">{{ t('easy.tv.next', { time: clock(c.next.start), title: c.next.title }) }}</span>
          </span>
          <Icon name="play" :size="28" class="shrink-0 text-accent" />
        </button>
        <button v-if="canRecord && c.next" type="button" class="btn-secondary mt-1 min-h-12 text-[16px]" @click="previewRecord(c.next)">
          {{ t('easy.tv.recordNext') }}
        </button>
      </li>
      <li v-if="channels.length === 0" class="py-4 text-[17px] text-muted">{{ t('easy.tv.empty') }}</li>
    </ul>

    <!-- This evening -->
    <template v-else>
      <p class="mt-4 text-[16px] text-muted">{{ tonightLabel }}</p>
      <ul class="mt-2 flex flex-col">
        <li v-for="e in tonight" :key="e.serviceReference + e.start" class="border-b border-line-soft py-3">
          <p class="text-[19px] text-text">{{ e.title }}</p>
          <p class="text-[15px] text-muted">{{ clock(e.start) }} · {{ e.serviceName }} · {{ t('easy.tv.minutes', { n: Math.round(e.duration / 60) }) }}</p>
          <div class="mt-1 flex flex-wrap gap-2">
            <button v-if="canRecord" type="button" class="btn-primary min-h-12 text-[16px]" @click="previewRecord(e)">{{ t('easy.tv.record') }}</button>
            <button v-if="airing(e)" type="button" class="btn-secondary min-h-12 text-[16px]" @click="zapEvent(e)">{{ t('easy.tv.switchNow') }}</button>
          </div>
        </li>
        <li v-if="tonight.length === 0" class="py-4 text-[17px] text-muted">{{ t(dayOffset === 1 ? 'easy.tv.emptyTomorrow' : 'easy.tv.emptyTonight') }}</li>
      </ul>
    </template>
  </div>
</template>

<script setup lang="ts">
import { announceTvChange } from '@/lib/tvChange'
import { useNow } from '@/composables/useNow'
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import ChannelLogo from '@/components/guide/ChannelLogo.vue'
import Icon from '@/components/Icon.vue'
import EasyRecordCard from '@/components/easy/EasyRecordCard.vue'
import IptvFavouriteTiles from '@/components/channels/IptvFavouriteTiles.vue'
import { useAuth } from '@/composables/useAuth'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { usePlanError } from '@/composables/usePlanError'
import { formatMoment } from '@/lib/format'
import { zonedUnix } from '@/lib/zonedTime'
import type { Bouquet, EPGEvent, NowNext, Plan } from '@/api/types'

// The evening's main slot: what starts between 19:55 and 21:30 (as GuideHub's "Tonight").
const PRIME_FROM: [number, number] = [19, 55]
const PRIME_TO: [number, number] = [21, 30]
// After this the evening is over and "this evening" means tomorrow's.
const EVENING_OVER: [number, number] = [21, 30]

const hasInternet = ref(false)
const modes = computed(() => (hasInternet.value ? (['now', 'tonight', 'internet'] as const) : (['now', 'tonight'] as const)))
const { t, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const { planErrorMessage } = usePlanError()
const { can } = useAuth()
const canRecord = computed(() => can('timers.plan'))

const mode = ref<'now' | 'tonight' | 'internet'>('now')
const bouquets = ref<Bouquet[]>([])
const bouquet = ref('')
const channels = ref<NowNext[]>([])
const events = ref<EPGEvent[]>([])
const loading = ref(true)
const failed = ref(false)
const status = ref('')
const problem = ref('')
const { now: nowMs, tick: refreshNow } = useNow()
const nowSec = computed(() => nowMs.value / 1000)

const clock = (s: number) => formatMoment(s * 1000, 'time', locale.value, timeZone.value)
const until = (e: EPGEvent) => t('easy.tv.until', { time: clock(e.start + e.duration) })
const airing = (e: EPGEvent) => e.start <= nowSec.value && nowSec.value < e.start + e.duration
const detailOf = (e: EPGEvent) => `${e.serviceName} · ${formatMoment(e.start * 1000, 'weekdayTime', locale.value, timeZone.value)}–${clock(e.start + e.duration)}`

// Today's evening, or tomorrow's once today's is over.
const dayOffset = computed(() => (nowSec.value >= zonedUnix(timeZone.value, 0, ...EVENING_OVER) ? 1 : 0))
const from = computed(() => zonedUnix(timeZone.value, dayOffset.value, ...PRIME_FROM))
const to = computed(() => zonedUnix(timeZone.value, dayOffset.value, ...PRIME_TO))
const tonightLabel = computed(() => t(dayOffset.value === 0 ? 'easy.tv.tonightToday' : 'easy.tv.tonightTomorrow', { from: clock(from.value), to: clock(to.value) }))
// Long programmes first within the same start, without the news flashes.
const tonight = computed(() => events.value.filter((e) => e.duration >= 15 * 60).sort((a, b) => a.start - b.start || b.duration - a.duration))

let token = 0
async function load() {
  if (!bouquet.value || mode.value === 'internet') return
  const mine = ++token
  loading.value = true
  failed.value = false
  refreshNow()
  try {
    if (mode.value === 'now') {
      const res = await api.guide.nowNext(bouquet.value)
      if (mine === token) channels.value = res.channels
    } else {
      const res = await api.guide.grid(bouquet.value, from.value, to.value)
      if (mine === token) events.value = res.channels.flatMap((c) => c.events)
    }
  } catch {
    if (mine === token) failed.value = true
  } finally {
    if (mine === token) loading.value = false
  }
}
// The first list request may fail: "try again" then asks for the bouquets
// again instead of doing nothing (W01).
async function loadBouquets() {
  loading.value = true
  failed.value = false
  try {
    bouquets.value = (await api.guide.bouquets()).bouquets
    bouquet.value = bouquets.value[0]?.serviceReference ?? ''
    if (!bouquet.value) loading.value = false
  } catch {
    failed.value = true
    loading.value = false
  }
}
const retry = () => (bouquet.value ? load() : loadBouquets())
watch([bouquet, mode, dayOffset], load)
// A sentence about the other tab's channel or programme does not belong to this one.
watch(mode, () => {
  status.value = ''
  problem.value = ''
})

onMounted(async () => {
  // A profile with starred internet channels gets the tab for them.
  void (async () => {
    try {
      hasInternet.value = (await api.netcast.library()).favourites.length > 0
    } catch {
      /* no internet channels here: the tab stays away */
    }
  })()
  await loadBouquets()
})

// Switching the TV is a live input like the remote, so no preview.
async function zapTo(ref: string, name: string) {
  status.value = ''
  problem.value = ''
  try {
    await api.control.zap(ref)
    announceTvChange()
    status.value = t('easy.tv.switched', { name })
  } catch (err) {
    problem.value = t('easy.tv.switchFailed', { reason: planErrorMessage(err) })
  }
}
const zap = (c: NowNext) => zapTo(c.serviceReference, c.serviceName)
const zapEvent = (e: EPGEvent) => zapTo(e.serviceReference, e.serviceName)

// Recording is a plan: previewed here, applied only on the confirm.
const rec = reactive<{ event: EPGEvent | null; plan: Plan | null; busy: boolean; error: string }>({ event: null, plan: null, busy: false, error: '' })
// The button that opened the preview gets the focus back when it closes, so
// the keyboard and a screen reader stay where they were.
let opener: HTMLElement | null = null
function backToOpener() {
  const el = opener
  opener = null
  void nextTick(() => (el?.isConnected ? el.focus() : undefined))
}
async function previewRecord(e: EPGEvent) {
  opener = document.activeElement instanceof HTMLElement ? document.activeElement : null
  status.value = ''
  problem.value = ''
  rec.event = e
  rec.plan = null
  rec.error = ''
  try {
    const res = await api.timerPlan({
      serviceReference: e.serviceReference,
      serviceName: e.serviceName,
      name: e.title,
      description: e.description,
      begin: e.start,
      end: e.start + e.duration,
      eventId: e.id,
    })
    if (rec.event === e) rec.plan = res.plan
  } catch (err) {
    rec.event = null
    problem.value = planErrorMessage(err)
    // Refused as over by now (a page left open since): the list is out of date too.
    if (err instanceof ApiError && err.code === 'validation_failed') void load()
  }
}
async function confirmRecord() {
  if (!rec.plan || !rec.event) return
  rec.busy = true
  rec.error = ''
  try {
    await api.plans.apply(rec.plan.id)
    status.value = t('easy.tv.recorded', { title: rec.event.title })
    rec.event = null
    rec.plan = null
    backToOpener()
  } catch (err) {
    rec.error = planErrorMessage(err) // the plan is used up either way; "Record" starts a new one
    rec.plan = null
    rec.event = null
    problem.value = planErrorMessage(err)
  } finally {
    rec.busy = false
  }
}
function cancelRecord() {
  rec.event = null
  rec.plan = null
  backToOpener()
}
</script>
