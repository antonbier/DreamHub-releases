<!--
  GuideHub's real screen (ROADMAP.md, "v1 — hubs"): the box's EPG in four
  switchable views (components/guide) over one bouquet —

    - Grid: the TV-magazine timeline, several programmes per channel
      across a four-hour window — for planning on a large screen;
    - Now & next: per channel what runs now (with progress) and next, with
      "Switch" — for phones, where the grid is too wide;
    - Tonight: what starts in the evening's prime slot, as poster cards;
    - Channel: one channel's whole TV day as a list.

  The chosen view is remembered per browser; a phone starts on Now & next.
  The filters (search, running now, from a time, timer, HD, films / series,
  rating — GuideFilters, useGuideFilters) apply to every view; a click on a
  channel's name opens its panel (ChannelActions). Any programme opens the shared details dialog
  (ProgrammeDialog): what the data sources know, the EPG's text, other
  airings of it (GuideRepeats, each opening in the same dialog), "Record"
  through TimerHub's own plan → apply with the EPG event id (so the box
  links the timer to the programme), and "Switch now" while it airs.
  ?at=<unix seconds> (global search results) opens the grid at that time.
  Same status-banner-plus-content pattern as the other hubs.
-->
<template>
  <div class="mx-auto max-w-content p-6 below-md:p-4">
    <div class="flex items-center gap-3">
      <Icon name="guide" :size="24" class="text-muted" />
      <h1 class="text-[26px] font-bold">{{ hubTitle('guide', 'hub.guide') }}</h1>
    </div>
    <p class="mt-1 text-[13.5px] text-muted">{{ t('guide.intro') }}</p>

    <HubStatusBanner :item="item" />

    <template v-if="!item || item.status !== 'unavailable'">
      <div class="mt-5 flex flex-wrap items-center gap-x-3 gap-y-2.5">
        <div class="flex items-center gap-1 rounded-sm bg-field p-1 text-[15px]" role="radiogroup" :aria-label="t('guide.views.label')">
          <button
            v-for="v in VIEWS"
            :key="v"
            type="button"
            role="radio"
            :id="'guide-view-' + v"
            :aria-checked="view === v"
            :tabindex="view === v ? 0 : -1"
            class="tap rounded-sm px-3.5 py-1.5"
            :class="view === v ? 'bg-tile text-text' : 'text-muted hover:text-text'"
            @click="view = v"
            @keydown="onViewKey($event, v)"
          >
            {{ t(`guide.views.${v}`) }}
          </button>
        </div>
        <select
          v-if="bouquets.length > 1"
          v-model="selectedBouquet"
          class="rounded-sm border border-line bg-field px-3 py-2 text-[15px] text-text"
          :aria-label="t('guide.bouquet')"
        >
          <option v-for="b in bouquets" :key="b.serviceReference" :value="b.serviceReference">{{ b.serviceName }}</option>
        </select>
        <GuideFilters :f="f" :count="filterCount" :enrich-on="enrich.enabled" @reset="resetFilters" />
      </div>

      <p v-if="bouquetsFailed" class="mt-5 text-[14px] text-muted"><ErrorText /></p>
      <p v-else-if="!selectedBouquet && !bouquetsLoading" class="mt-5 text-[14px] text-muted">{{ t('guide.empty') }}</p>
      <div v-else-if="selectedBouquet" class="mt-4">
        <GuideGrid
          v-if="view === 'grid'"
          :bouquet="selectedBouquet"
          :at="at"
          :selected="selected"
          :filter-active="filterActive"
          :passes="passes"
          @select="select"
          @channel="openChannel"
        />
        <GuideNowNext v-else-if="view === 'nowNext'" :bouquet="selectedBouquet" :filter-active="filterActive" :passes="passes" @select="select" @channel="openChannel" />
        <GuideTonight v-else-if="view === 'tonight'" :bouquet="selectedBouquet" :timers="timers" :filter-active="filterActive" :passes="passes" @select="select" />
        <GuideChannel v-else :bouquet="selectedBouquet" :filter-active="filterActive" :passes="passes" @select="select" />
      </div>
    </template>

    <ProgrammeDialog
      v-if="selected"
      :title="selected.title"
      :service-name="selected.serviceName"
      :start="selected.start"
      :duration="selected.duration"
      :when="formatWhen(selected.start, selected.duration)"
      :now="Date.now() / 1000"
      :info="enrich.info(selected.title)"
      @close="closeSelected"
    >
      <section v-if="selected.description" class="mt-4 rounded-sm border border-line-soft bg-bg p-3">
        <h3 class="text-[12.5px] text-faint">{{ t('guide.epgText') }}</h3>
        <p class="mt-1 text-[14px] text-text">{{ selected.description }}</p>
      </section>
      <GuideRepeats :event="selected" :format="formatWhen" @select="select" />

      <template #actions>
        <p v-if="record.status === 'created'" class="flex items-center gap-1.5 text-[13.5px] text-ok" role="status">
          <span class="h-1.5 w-1.5 rounded-full bg-ok" />{{ t('guide.timerCreated') }}
        </p>
        <PlanPreview
          v-else-if="record.plan"
          :plan="record.plan"
          :confirm-label="t('guide.confirmRecord')"
          :busy="record.status === 'applying'"
          :error="record.error"
          @confirm="confirmRecord"
          @cancel="cancelRecord"
        >
          {{ t('guide.recordPreview', { name: selected.title, channel: selected.serviceName, when: recordWindow }) }}
        </PlanPreview>
        <template v-else>
          <p v-if="existingTimer && !selectedEnded" class="mb-2 flex items-center gap-1.5 text-[13.5px] text-ok" role="status" data-test="timer-exists">
            <span class="h-1.5 w-1.5 rounded-full bg-ok" />{{ t('guide.timerExists', { when: formatHour(existingTimer.begin) + ' – ' + formatHour(existingTimer.end) }) }}
          </p>
          <div class="flex flex-wrap items-center gap-2">
            <button
              v-if="!selectedEnded && !selectedIsStream"
              type="button"
              ref="recordButton"
              :class="existingTimer ? 'btn-secondary' : 'btn-primary'"
              :disabled="record.status === 'loading' || !canRecord"
              :title="canRecord ? undefined : t('guide.timerHubUnavailable')"
              @click="previewRecord"
            >
              {{ existingTimer ? t('guide.recordAgain') : t('guide.record') }}
            </button>
            <button
              v-if="selectedLive"
              type="button"
              class="btn-secondary"
              :disabled="zapping"
              @click="zapToSelected"
            >
              {{ zapped ? t('guide.switchedNow') : t('guide.switchNow') }}
            </button>
            <RouterLink
              v-if="selectedLive && streamHubOn"
              :to="{ path: '/stream', query: { ref: selected!.serviceReference } }"
              class="btn-secondary"
            >
              {{ t('media.detail.watchInBrowser') }}
            </RouterLink>
          </div>
          <p v-if="record.error" class="mt-2 text-[12.5px] text-warn">{{ record.error }}</p>
          <p v-if="zapError" class="mt-2 text-[12.5px] text-warn">{{ zapError }}</p>
        </template>
      </template>
    </ProgrammeDialog>
  </div>
</template>

<script setup lang="ts">
import { formatMoment } from '@/lib/format'
import HubStatusBanner from '@/components/HubStatusBanner.vue'
import { useHubLabel } from '@/composables/useHubLabel'
import ErrorText from '@/components/ErrorText.vue'
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute } from 'vue-router'
import { eventFromQuery } from '@/lib/guideLink'
import { api } from '@/api/client'
import { isInternetChannel } from '@/lib/internetChannel'
import Icon from '@/components/Icon.vue'
import PlanPreview from '@/components/PlanPreview.vue'
import { timerCovers } from '@/lib/timerCovers'
import ProgrammeDialog from '@/components/programme/ProgrammeDialog.vue'
import GuideGrid from '@/components/guide/GuideGrid.vue'
import GuideNowNext from '@/components/guide/GuideNowNext.vue'
import GuideTonight from '@/components/guide/GuideTonight.vue'
import GuideChannel from '@/components/guide/GuideChannel.vue'
import GuideFilters from '@/components/guide/GuideFilters.vue'
import GuideRepeats from '@/components/guide/GuideRepeats.vue'
import { useEnrichStore } from '@/stores/enrich'
import { usePlanError } from '@/composables/usePlanError'
import { useNavigationStore } from '@/stores/navigation'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { useGuideFilters } from '@/composables/useGuideFilters'
import type { Bouquet, EPGEvent, Plan, Timer } from '@/api/types'

const VIEWS = ['grid', 'nowNext', 'tonight', 'channel'] as const
type View = (typeof VIEWS)[number]
const VIEW_KEY = 'dreamhub.guideView'

const { t, locale } = useI18n()
const { hubTitle } = useHubLabel()
const navigation = useNavigationStore()
const enrich = useEnrichStore()
const { timeZone } = useDisplayTimeZone()
const { planErrorMessage } = usePlanError()
// The box's timers: the "with / without timer" filter and the details dialog.
const timers = ref<Timer[]>([])
const { f, count: filterCount, active: filterActive, reset: resetFilters, passes } = useGuideFilters(timers)
const route = useRoute()

const item = computed(() => navigation.navigation?.sections.flatMap((s) => s.items).find((i) => i.path === '/guide'))

// --- view: remembered per browser; phones start on now & next -------------

function initialView(): View {
  try {
    const saved = localStorage.getItem(VIEW_KEY) as View | null
    if (saved && VIEWS.includes(saved)) return saved
  } catch {
    // no memory
  }
  return window.matchMedia?.('(max-width: 900px)').matches ? 'nowNext' : 'grid'
}
const view = ref<View>(initialView())

// "Programme of this channel" from a channel's panel: the Channel view opens
// on it (that view remembers its channel under this key).
function openChannel(serviceReference: string) {
  try {
    localStorage.setItem('dreamhub.guideChannel', serviceReference)
  } catch {
    // Not remembered; the view opens on its last channel.
  }
  view.value = 'channel'
}
watch(view, (v) => {
  try {
    localStorage.setItem(VIEW_KEY, v)
  } catch {
    // Not remembered; still switched.
  }
})

// A search result (?at=) opens the grid at that time — and, when it names
// the programme (ref, title, …), its details too: the channel may be in
// none of the bouquets the grid shows.
const at = ref<number | undefined>(undefined)
function applyAt(value: unknown) {
  const n = Number(value)
  if (Number.isFinite(n) && n > 0) {
    at.value = n
    view.value = 'grid'
    const e = eventFromQuery(route.query)
    if (e) select(e)
  }
}
// The whole programme counts, not only its time: a second programme that starts at
// the same minute has the same ?at= and must still open (W41).
watch(
  () => [route.query.at, route.query.ref, route.query.id, route.query.title].join('|'),
  () => applyAt(route.query.at),
)

// --- bouquets ---------------------------------------------------------------

const bouquets = ref<Bouquet[]>([])
const selectedBouquet = ref('')
const bouquetsLoading = ref(true)
const bouquetsFailed = ref(false)

onMounted(async () => {
  void enrich.probe()
  void loadTimers()
  applyAt(route.query.at)
  try {
    const res = await api.guide.bouquets()
    bouquets.value = res.bouquets
    if (res.bouquets.length > 0) selectedBouquet.value = res.bouquets[0].serviceReference
  } catch {
    bouquetsFailed.value = true
  } finally {
    bouquetsLoading.value = false
  }
})

// --- the selected programme: details, record, switch ------------------------

// Recording needs TimerHub; GuideHub itself works without it.
// "Watch in the browser" is StreamHub's; offered while it's there.
const streamHubOn = computed(() => {
  const h = navigation.navigation?.sections.flatMap((x) => x.items).find((i) => i.id === 'stream')
  return !!h && h.status !== 'unavailable'
})
const canRecord = computed(() => navigation.navigation?.sections.flatMap((s) => s.items).find((i) => i.id === 'timer')?.status !== 'unavailable')

// A radio group: the arrow keys move the choice (and the focus), Home and End
// jump to the first and last; only the chosen one is in the Tab order.
function onViewKey(e: KeyboardEvent, v: (typeof VIEWS)[number]) {
  const i = VIEWS.indexOf(v)
  const step = e.key === 'ArrowRight' || e.key === 'ArrowDown' ? 1 : e.key === 'ArrowLeft' || e.key === 'ArrowUp' ? -1 : 0
  const next = e.key === 'Home' ? 0 : e.key === 'End' ? VIEWS.length - 1 : step ? (i + step + VIEWS.length) % VIEWS.length : null
  if (next === null) return
  e.preventDefault()
  view.value = VIEWS[next]
  document.getElementById('guide-view-' + VIEWS[next])?.focus()
}

const selected = ref<EPGEvent | null>(null)
// An internet channel has no tuner: nothing to record on it.
const selectedIsStream = computed(() => !!selected.value && isInternetChannel(selected.value.serviceReference))
type RecordState = { status: 'idle' | 'loading' | 'previewing' | 'applying' | 'created'; plan?: Plan; error?: string }
const record = ref<RecordState>({ status: 'idle' })

// Cancelling the preview brings the Record button back: focus goes there, so neither
// the Cancel button nor Escape leaves it on the page body (F-088).
const recordButton = ref<HTMLButtonElement | null>(null)
function cancelRecord() {
  record.value = { status: 'idle' }
  void nextTick(() => recordButton.value?.focus())
}

function formatHour(unixSeconds: number): string {
  return formatMoment(unixSeconds * 1000, 'time', locale.value, timeZone.value)
}
function formatWhen(start: number, duration: number): string {
  const day = formatMoment(start * 1000, 'dayChip', locale.value, timeZone.value)
  return `${day}, ${formatHour(start)} – ${formatHour(start + duration)}`
}

const selectedEnded = computed(() => (selected.value ? selected.value.start + selected.value.duration <= Date.now() / 1000 : false))
// "Switch now" only for a programme airing right now (ControlHub's zap).
const selectedLive = computed(() => {
  const e = selected.value
  if (!e) return false
  const now = Date.now() / 1000
  return e.start <= now && now < e.start + e.duration
})
const zapping = ref(false)
const zapError = ref('')
const zapped = ref(false)
async function zapToSelected() {
  const e = selected.value
  if (!e) return
  zapping.value = true
  zapError.value = ''
  try {
    await api.control.zap(e.serviceReference)
    zapped.value = true
  } catch (err) {
    zapError.value = planErrorMessage(err)
  } finally {
    zapping.value = false
  }
}

// The recording window as planned (margins included), from the plan itself.
const recordWindow = computed(() => {
  const after = record.value.plan?.changes[0]?.after as { recordBegin?: number; recordEnd?: number } | undefined
  if (!after?.recordBegin || !after?.recordEnd) return ''
  // The day of the start, and the day of the end when the window crosses midnight (F-089).
  const startDay = formatMoment(after.recordBegin * 1000, 'dayChip', locale.value, timeZone.value)
  const endDay = formatMoment(after.recordEnd * 1000, 'dayChip', locale.value, timeZone.value)
  const end = endDay === startDay ? formatHour(after.recordEnd) : `${endDay}, ${formatHour(after.recordEnd)}`
  return `${startDay}, ${formatHour(after.recordBegin)} – ${end}`
})

// The box's timers, read when a programme is opened, to say "a timer is set" and
// not offer a second one as if there were none. Failing to read them only means
// the line is missing; the preview still warns about a double.
const existingTimer = computed(() => (selected.value ? timerCovers(timers.value, selected.value) : undefined))
async function loadTimers() {
  try {
    timers.value = (await api.timers()).timers
  } catch {
    timers.value = []
  }
}

function select(e: EPGEvent) {
  selected.value = e
  void loadTimers()
  record.value = { status: 'idle' }
  zapped.value = false
  zapError.value = ''
}
function closeSelected() {
  selected.value = null
  record.value = { status: 'idle' }
}

async function previewRecord() {
  const e = selected.value
  if (!e) return
  record.value = { status: 'loading' }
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
    if (selected.value === e) record.value = { status: 'previewing', plan: res.plan }
  } catch (err) {
    if (selected.value === e) record.value = { status: 'idle', error: planErrorMessage(err) }
  }
}

async function confirmRecord() {
  const plan = record.value.plan
  if (!plan) return
  record.value = { status: 'applying', plan }
  try {
    await api.plans.apply(plan.id)
    record.value = { status: 'created' }
    void loadTimers()
  } catch (err) {
    // The plan is used up either way; "Record" starts a fresh preview.
    record.value = { status: 'idle', error: planErrorMessage(err) }
  }
}
</script>
