<!--
  TimerHub's real screen (ROADMAP.md, "v1 — hubs"; docs/archive/V1_PLAN.md, WP3;
  tabs and the slimmer rows: docs/PLAN_TIMERS_UX.md, T1). Two tabs, in the
  address as ?tab= — Timers (default) and Series (the SerienRecorder markers).
  Timers: one summary line, a conflict banner, every timer on the box with
  today and tomorrow open and the rest folded under "Later", finished ones
  folded away below, the AutoTimer as one folded line at the bottom. Each row shows its state, where it
  came from (SerienRecorder/AutoTimer, read from the box's tags) and whether
  it likely clashes with another timer on this box's tuners — an estimate
  the box double-checks, so it's worded as "likely".

  Deleting goes through preview-and-confirm (POST /api/v1/timers/delete/plan
  → PlanPreview → POST /api/v1/plans/{id}/apply); the preview warns when the
  timer is recording right now, because the box stops the recording.

  The AutoTimer section is read-only (decision D3): the plugin's own
  configuration, a dry run of what it would create, and a link to its own
  editor. The plugin is optional — without it the section is one quiet
  line, and TimerHub itself stays fully available (docs/archive/V1_PLAN.md, rule 1).
-->
<template>
  <div class="mx-auto max-w-content p-6 below-md:p-4">
    <div class="flex items-center gap-3">
      <Icon name="timers" :size="24" class="text-muted" />
      <h1 class="text-[26px] font-bold">{{ hubTitle('timer', 'hub.timer') }}</h1>
    </div>

    <HubStatusBanner :item="item" />

    <template v-if="!item || item.status !== 'unavailable'">
      <div role="tablist" :aria-label="t('timers.tabs.label')" class="mt-4 flex gap-1 border-b border-line">
        <button
          v-for="tb in TABS"
          :key="tb"
          type="button"
          role="tab"
          :aria-selected="tab === tb"
          class="-mb-px border-b-2 px-3 py-1.5 text-[14px]"
          :class="tab === tb ? 'border-accent font-semibold' : 'border-transparent text-muted hover:text-text'"
          :data-test="`tab-${tb}`"
          @click="setTab(tb)"
        >{{ t(`timers.tabs.${tb}`) }}</button>
      </div>

      <SeriesMarkers v-if="tab === 'series'" class="mt-4" :initial-query="typeof route.query.q === 'string' ? route.query.q : ''" />

      <template v-else>
      <p v-if="summary" class="mt-4 text-[13.5px] text-muted" data-test="summary">{{ summary }}</p>
      <p v-if="notice" class="mt-3 text-[13.5px] text-ok" role="status">{{ notice }}</p>
      <p v-if="missingTimer" class="mt-3 text-[13.5px] text-muted" role="status" data-test="timer-missing">{{ t('timers.notFound') }}</p>

      <!-- R3-2-03: what a conflict means and what to do about it; links to the row. -->
      <div v-if="hasConflict" class="mt-4 rounded-sm border border-warn px-3 py-2 text-[13px] text-warn" role="status" data-test="conflict-hint">
        {{ t('timers.conflictHint', { label: t('timers.likelyConflict'), guide: t('hub.guide') }) }}
        <button type="button" class="ms-1 text-accent hover:underline" data-test="conflict-jump" @click="jumpToConflict">{{ t('timers.conflictShow') }}</button>
      </div>

      <div v-if="timers.length > 0 && !loadFailed" class="mt-4 flex gap-1" role="group" :aria-label="t('timers.filter.label')">
        <button
          v-for="f in FILTERS"
          :key="f"
          type="button"
          class="rounded-sm px-2.5 py-1 text-[13px]"
          :class="filter === f ? 'bg-tile-2 font-semibold text-text' : 'text-muted hover:text-text'"
          :aria-pressed="filter === f"
          :data-test="`filter-${f}`"
          @click="filter = f"
        >{{ t(`timers.filter.${f}`) }}</button>
      </div>

      <p v-if="loading" class="mt-5 text-[14px] text-muted">{{ t('common.loading') }}</p>
      <!-- A failed read says so and offers to try again; the rows of an earlier read are not shown as if they were current. -->
      <div v-else-if="loadFailed" class="mt-5 flex flex-wrap items-center gap-3 text-[14px] text-muted" data-test="load-failed">
        <p><ErrorText /></p>
        <button type="button" class="rounded-sm border border-line px-2.5 py-1 text-[13px] hover:bg-tile-2" data-test="retry" @click="retryLoad">{{ t('common.retry') }}</button>
      </div>
      <p v-else-if="upcomingDays.length === 0" class="mt-5 text-[14px] text-muted">
        <template v-if="filter !== 'all' && upcomingAll.length > 0">
          {{ t('timers.emptySeries') }}
          <button type="button" class="text-accent hover:underline" data-test="show-all" @click="filter = 'all'">{{ t('timers.showAllTimers', { count: upcomingAll.length }, upcomingAll.length) }}</button>
        </template>
        <template v-else>{{ t('timers.empty') }}</template>
        {{ ' ' }}
        <RouterLink v-if="upcomingAll.length === 0" to="/guide" class="text-accent hover:underline">{{ t('timers.emptyGuide') }}</RouterLink>
      </p>

      <section v-for="day in openDays" :key="day.key" class="mt-6">
        <h2 class="mb-1 text-[15px] font-semibold text-text">{{ day.label }}</h2>
        <ul class="flex flex-col">
          <TimerRow
            v-for="timer in day.timers"
            :id="`timer-${rowKey(timer)}`"
            :key="rowKey(timer)"
            :class="{ 'rounded-sm ring-2 ring-accent': highlighted === rowKey(timer) }"
            :timer="timer"
            :time-zone="timeZone"
            :deleting="deleting?.key === rowKey(timer) ? deleting : null"
            :editing="editing?.key === rowKey(timer) ? editing : null"
            :locations="locations"
            @edit="startEdit(timer)"
            @preview-edit="(c) => previewEdit(timer, c)"
            @confirm-edit="confirmEdit"
            @cancel-edit="editing = null"
            @back-edit="backToForm"
            @delete="previewDelete(timer)"
            @toggle="previewToggle(timer)"
            @confirm="confirmDelete"
            @cancel="deleting = null"
          />
        </ul>
      </section>

      <section v-if="laterDays.length > 0" class="mt-6" data-test="later">
        <button type="button" class="text-[13.5px] text-accent hover:underline" :aria-expanded="showLater" data-test="later-toggle" @click="showLater = !showLater">
          {{ showLater ? t('timers.hideLater') : t('timers.later', { count: laterCount }, laterCount) }}
        </button>
        <template v-if="showLater">
          <section v-for="day in laterDays" :key="day.key" class="mt-4">
            <h2 class="mb-1 text-[15px] font-semibold text-text">{{ day.label }}</h2>
            <ul class="flex flex-col">
              <TimerRow
                v-for="timer in day.timers"
                :id="`timer-${rowKey(timer)}`"
                :key="rowKey(timer)"
                :class="{ 'rounded-sm ring-2 ring-accent': highlighted === rowKey(timer) }"
                :timer="timer"
                :time-zone="timeZone"
                :deleting="deleting?.key === rowKey(timer) ? deleting : null"
                :editing="editing?.key === rowKey(timer) ? editing : null"
                :locations="locations"
                @edit="startEdit(timer)"
                @preview-edit="(c) => previewEdit(timer, c)"
                @confirm-edit="confirmEdit"
                @cancel-edit="editing = null"
                @back-edit="backToForm"
                @delete="previewDelete(timer)"
                @toggle="previewToggle(timer)"
                @confirm="confirmDelete"
                @cancel="deleting = null"
              />
            </ul>
          </section>
        </template>
      </section>

      <section v-if="finished.length > 0" class="mt-6">
        <div class="flex flex-wrap items-center gap-x-4 gap-y-1">
          <button type="button" class="text-[13.5px] text-accent hover:underline" :aria-expanded="showFinished" data-test="finished-toggle" @click="showFinished = !showFinished">
            {{ showFinished ? t('timers.hideFinished') : t('timers.showFinished', { count: finished.length }) }}
          </button>
          <button v-if="cleanable > 0 && !cleanup" type="button" class="text-[13.5px] text-accent hover:underline" data-test="cleanup-open" @click="previewCleanup">
            {{ t('timers.cleanup.open', { count: cleanable }, cleanable) }}
          </button>
        </div>
        <PlanPreview
          v-if="cleanup"
          class="mt-3"
          :plan="cleanup.plan"
          :confirm-label="t('timers.cleanup.confirm')"
          :busy="cleanup.busy"
          :error="cleanup.error"
          @confirm="confirmCleanup"
          @cancel="cleanup = null"
        >
          {{ t('timers.cleanup.preview', { count: cleanup.plan?.changes.length ?? 0 }, cleanup.plan?.changes.length ?? 0) }}
        </PlanPreview>
        <ul v-if="showFinished" class="mt-2 flex flex-col opacity-80">
          <TimerRow
            v-for="timer in finished"
            :id="`timer-${rowKey(timer)}`"
            :key="rowKey(timer)"
            :class="{ 'rounded-sm ring-2 ring-accent': highlighted === rowKey(timer) }"
            :timer="timer"
            :time-zone="timeZone"
            show-date
            :deleting="deleting?.key === rowKey(timer) ? deleting : null"
            :editing="editing?.key === rowKey(timer) ? editing : null"
            :locations="locations"
            @edit="startEdit(timer)"
            @preview-edit="(c) => previewEdit(timer, c)"
            @confirm-edit="confirmEdit"
            @cancel-edit="editing = null"
            @back-edit="backToForm"
            @delete="previewDelete(timer)"
            @toggle="previewToggle(timer)"
            @confirm="confirmDelete"
            @cancel="deleting = null"
          />
        </ul>
      </section>

      <!-- AutoTimer: one folded line (decision D1), read-only as before. -->
      <section class="mt-8 border-t border-line-soft pt-4" data-test="autotimer">
        <div class="flex flex-wrap items-center gap-3">
          <button type="button" class="flex items-center gap-1.5 text-[15px] font-semibold text-text" :aria-expanded="showAutoTimer" data-test="autotimer-toggle" @click="showAutoTimer = !showAutoTimer">
            <Icon name="chevron-down" :size="14" class="text-faint transition-transform" :class="{ '-rotate-90 rtl:rotate-90': !showAutoTimer }" />
            {{ t('timers.autoTimer.title') }}
            <span class="text-[13px] font-normal text-muted">{{ autoTimerSummary }}</span>
          </button>
        </div>
        <div v-if="showAutoTimer" class="mt-2">
        <div v-if="autoTimers?.installed" class="flex flex-wrap gap-3">
          <button type="button" class="tap rounded-sm px-2 py-1 text-[13px] text-accent hover:bg-tile-2" :disabled="simulating" @click="simulate">
            {{ simulating ? t('timers.autoTimer.simulating') : t('timers.autoTimer.simulate') }}
          </button>
          <a v-if="autoTimerEditorUrl" :href="autoTimerEditorUrl" target="_blank" rel="noopener" class="tap rounded-sm px-2 py-1 text-[13px] text-accent hover:bg-tile-2">
            {{ t('timers.autoTimer.openEditor') }}
          </a>
        </div>
        <p v-if="autoTimers?.installed" class="mt-1 text-[13px] text-muted">{{ t('timers.autoTimer.intro') }}</p>
        <p v-if="autoTimers && !autoTimers.installed" class="mt-2 text-[13px] text-faint">{{ t('timers.autoTimer.notInstalled') }}</p>
        <p v-else-if="autoTimerError" class="mt-2 text-[13px] text-muted">{{ autoTimerError }}</p>
        <template v-else-if="autoTimers?.installed">
          <p v-if="autoTimers.autoTimers.length === 0" class="mt-2 text-[13px] text-muted">{{ t('timers.autoTimer.none') }}</p>
          <ul v-else class="mt-2 flex flex-col">
            <li v-for="at in autoTimers.autoTimers" :key="at.id" class="flex items-center gap-3 border-b border-line-soft py-2 last:border-none">
              <span class="h-1.5 w-1.5 shrink-0 rounded-full" :class="at.enabled ? 'bg-ok' : 'bg-faint'" />
              <span class="min-w-0 flex-1">
                <span class="block truncate text-[14px] text-text">{{ at.name }}</span>
                <span class="block truncate text-[12.5px] text-muted">
                  {{ t('timers.autoTimer.match', { match: at.match }) }}
                  <template v-if="at.services.length > 0"> · {{ at.services.map((s) => s.serviceName).join(', ') }}</template>
                </span>
              </span>
              <span class="shrink-0 text-[12.5px] text-faint">{{ at.enabled ? t('timers.autoTimer.enabled') : t('timers.autoTimer.disabled') }}</span>
            </li>
          </ul>
          <p v-if="simulateError" class="mt-3 text-[13px] text-warn" role="alert" data-test="simulate-error">{{ simulateError }}</p>
          <div v-if="simulated !== null" class="mt-3 rounded-sm border border-line-soft bg-bg p-3">
            <p class="mb-1.5 text-[12px] text-faint">{{ t('timers.autoTimer.simulateEyebrow') }}</p>
            <p v-if="simulated.length === 0" class="text-[13px] text-muted">{{ t('timers.autoTimer.simulateNone') }}</p>
            <ul v-else class="flex flex-col">
              <li v-for="(s, i) in simulated" :key="i" class="flex items-center gap-3 py-1.5">
                <span class="w-28 shrink-0 whitespace-nowrap font-mono text-[12.5px] text-faint">{{ formatDateTime(s.begin) }}</span>
                <span class="min-w-0 flex-1 truncate text-[13.5px] text-text">{{ s.name }}</span>
                <span class="shrink-0 truncate text-[12.5px] text-muted">{{ s.serviceName }}</span>
              </li>
            </ul>
          </div>
        </template>
        </div>
      </section>
      </template>
    </template>
  </div>
</template>

<script setup lang="ts">
import { formatMoment } from '@/lib/format'
import HubStatusBanner from '@/components/HubStatusBanner.vue'
import { useHubLabel } from '@/composables/useHubLabel'
import { useNow } from '@/composables/useNow'
import ErrorText from '@/components/ErrorText.vue'
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import Icon from '@/components/Icon.vue'
import SeriesMarkers from '@/components/series/SeriesMarkers.vue'
import TimerRow from '@/components/timers/TimerRow.vue'
import PlanPreview from '@/components/PlanPreview.vue'
import type { DeleteState, EditState } from '@/components/timers/types'
import { useNavigationStore } from '@/stores/navigation'
import { usePlanError } from '@/composables/usePlanError'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { zonedUnix } from '@/lib/zonedTime'
import { useBoxWeb } from '@/composables/useBoxWeb'
import { useAuth } from '@/composables/useAuth'
import type { AutoTimers, Plan, SimulatedTimer, Timer, TimerChange, TunerState } from '@/api/types'

const { t, locale } = useI18n()
const { hubTitle } = useHubLabel()
const navigation = useNavigationStore()
const { planErrorMessage } = usePlanError()
const { timeZone } = useDisplayTimeZone()
const route = useRoute()
const router = useRouter()

// --- tabs: in the address (?tab=series), so a reload or the back button keeps it
const TABS = ['timers', 'series'] as const
type Tab = (typeof TABS)[number]
const tabFromAddress = (): Tab => TABS.find((x) => x === route.query.tab) ?? 'timers'
const tab = ref<Tab>(tabFromAddress())
function setTab(tb: Tab) {
  tab.value = tb
  void router.push({ query: { ...route.query, tab: tb === 'timers' ? undefined : tb } })
}
watch(() => route.query.tab, () => {
  tab.value = tabFromAddress()
})

// All / Series: a timer from SerienRecorder carries the series icon.
const FILTERS = ['all', 'series'] as const
const filter = ref<(typeof FILTERS)[number]>('all')
const showLater = ref(false)
const showAutoTimer = ref(false)

const item = computed(() => navigation.navigation?.sections.flatMap((s) => s.items).find((i) => i.path === '/timers'))

const timers = ref<Timer[]>([])
const tuners = ref(0)
const tunerStates = ref<TunerState[]>([])
const loading = ref(true)
const loadFailed = ref(false)
const showFinished = ref(false)
const notice = ref('')

const rowKey = (timer: Timer) => `${timer.serviceReference}|${timer.begin}|${timer.end}`

// A timer is finished once its end has passed — not by state alone, since
// a disabled timer is reported as "ended" (3) even when it lies ahead.
// Reactive: a timer that ends while the page is open moves to the finished ones (W11).
const { now: nowMs } = useNow()
const nowSec = () => nowMs.value / 1000
const matchesFilter = (x: Timer) => filter.value === 'all' || x.source === 'serienrecorder'
const upcomingAll = computed(() => timers.value.filter((x) => x.end > nowSec()).sort((a, b) => a.begin - b.begin))
const upcoming = computed(() => upcomingAll.value.filter(matchesFilter))
const finished = computed(() => timers.value.filter((x) => x.end <= nowSec() && matchesFilter(x)).sort((a, b) => b.begin - a.begin))

// Day key and heading in the display time zone (PRINCIPLES.md: UTC inside,
// local only on screen).
function dayKey(unixSeconds: number): string {
  return new Intl.DateTimeFormat('en-CA', { timeZone: timeZone.value, year: 'numeric', month: '2-digit', day: '2-digit' }).format(unixSeconds * 1000)
}
function dayLabel(unixSeconds: number): string {
  const key = dayKey(unixSeconds)
  if (key === dayKey(nowSec())) return t('timers.today')
  if (key === dayKey(zonedUnix(timeZone.value, 1, 12, 0))) return t('timers.tomorrow')
  return formatMoment(unixSeconds * 1000, 'dayLong', locale.value, timeZone.value)
}
const conflicting = computed(() => upcomingAll.value.filter((x) => x.conflict))
const hasConflict = computed(() => conflicting.value.length > 0)
const upcomingDays = computed(() => {
  const days: { key: string; label: string; timers: Timer[] }[] = []
  for (const timer of upcoming.value) {
    const key = dayKey(timer.begin)
    let day = days.find((d) => d.key === key)
    if (!day) {
      day = { key, label: dayLabel(timer.begin), timers: [] }
      days.push(day)
    }
    day.timers.push(timer)
  }
  return days
})

// Today and tomorrow (and anything still running from before) stay open; the
// days after that are folded under "Later (n)".
const openDays = computed(() => upcomingDays.value.filter((d) => d.key <= dayKey(zonedUnix(timeZone.value, 1, 12, 0))))
const laterDays = computed(() => upcomingDays.value.filter((d) => d.key > dayKey(zonedUnix(timeZone.value, 1, 12, 0))))
const laterCount = computed(() => laterDays.value.reduce((n, d) => n + d.timers.length, 0))

// "9 timers · 1 recording now · 1 conflict · 2 tuners, 1 free" — only the parts that are true.
const summary = computed(() => {
  if (loading.value || loadFailed.value) return ''
  const parts: string[] = [t('timers.summary.timers', { count: upcomingAll.value.length }, upcomingAll.value.length)]
  const rec = upcomingAll.value.filter((x) => x.state === 2).length
  if (rec > 0) parts.push(t('timers.summary.recording', { count: rec }, rec))
  if (conflicting.value.length > 0) parts.push(t('timers.summary.conflicts', { count: conflicting.value.length }, conflicting.value.length))
  if (tuners.value > 0) {
    const free = tunerStates.value.filter((s) => !s.rec && !s.live).length
    parts.push(tunerStates.value.length ? t('timers.summary.tunersFree', { count: tuners.value, free }, tuners.value) : t('timers.tuners', { count: tuners.value }, tuners.value))
  }
  return parts.join(' · ')
})

// The banner's link: open "Later" if the clash is there, then scroll to the row.
async function jumpToConflict() {
  const first = conflicting.value[0]
  if (!first) return
  filter.value = 'all'
  if (first.begin && dayKey(first.begin) > dayKey(zonedUnix(timeZone.value, 1, 12, 0))) showLater.value = true
  await nextTick()
  const el = document.getElementById(`timer-${rowKey(first)}`)
  el?.scrollIntoView?.({ block: 'center' })
  el?.querySelector<HTMLElement>('button')?.focus()
}

function formatDateTime(unixSeconds: number): string {
  return formatMoment(unixSeconds * 1000, 'dateTimeShort', locale.value, timeZone.value)
}

async function retryLoad() {
  loading.value = true
  await load()
}

async function load() {
  try {
    const res = await api.timers()
    timers.value = res.timers
    tuners.value = res.tuners
    tunerStates.value = res.tunerStates ?? []
    loadFailed.value = false
  } catch {
    loadFailed.value = true
  } finally {
    loading.value = false
  }
}

// --- delete: preview, then confirm ---------------------------------------

const deleting = ref<DeleteState | null>(null)

async function previewDelete(timer: Timer) {
  notice.value = ''
  const key = rowKey(timer)
  deleting.value = { key, kind: 'delete', busy: true }
  try {
    const res = await api.timerDeletePlan(timer)
    if (deleting.value?.key === key) deleting.value = { key, kind: 'delete', plan: res.plan, busy: false }
  } catch (err) {
    if (deleting.value?.key === key) deleting.value = { key, kind: 'delete', busy: false, error: planErrorMessage(err) }
  }
}

// Disable/enable (decision D5): taken out and put back with the other
// flag, all or nothing — the backend restores the timer if the box
// refuses (POST /api/v1/timers/toggle/plan).
async function previewToggle(timer: Timer) {
  notice.value = ''
  const key = rowKey(timer)
  const kind = timer.disabled ? 'enable' : 'disable'
  deleting.value = { key, kind, busy: true }
  try {
    const res = await api.timerTogglePlan(timer, timer.disabled)
    if (deleting.value?.key === key) deleting.value = { key, kind, plan: res.plan, busy: false }
  } catch (err) {
    if (deleting.value?.key === key) deleting.value = { key, kind, busy: false, error: planErrorMessage(err) }
  }
}

async function confirmDelete() {
  const state = deleting.value
  if (!state?.plan) return
  deleting.value = { ...state, busy: true, error: undefined }
  try {
    await api.plans.apply(state.plan.id)
    const before = state.plan.changes[0]?.before as Timer | undefined
    deleting.value = null
    notice.value = t(`timers.done.${state.kind}`, { name: before?.name ?? '' })
    await load()
  } catch (err) {
    // A failed or stale plan is used up — the user previews again.
    deleting.value = { key: state.key, kind: state.kind, busy: false, error: planErrorMessage(err) }
  }
}

// --- edit: a form under the row, a preview Before → After, then confirm ---

const editing = ref<EditState | null>(null)
const locations = ref<string[]>([])

async function startEdit(timer: Timer) {
  notice.value = ''
  deleting.value = null
  editing.value = { key: rowKey(timer), busy: false }
  if (locations.value.length === 0) {
    try {
      locations.value = (await api.timerLocations()).locations
    } catch {
      // The folder choice then offers only the timer's own folder.
    }
  }
}

async function previewEdit(timer: Timer, change: TimerChange) {
  const key = rowKey(timer)
  editing.value = { key, busy: true }
  try {
    const res = await api.timerChangePlan(timer, change)
    if (editing.value?.key === key) editing.value = { key, plan: res.plan, busy: false }
  } catch (err) {
    if (editing.value?.key === key) editing.value = { key, busy: false, error: planErrorMessage(err) }
  }
}

// "Cancel" in the preview goes back to the form, so a typo is quick to fix.
function backToForm() {
  if (editing.value) editing.value = { key: editing.value.key, busy: false }
}

async function confirmEdit() {
  const state = editing.value
  if (!state?.plan) return
  editing.value = { ...state, busy: true, error: undefined }
  try {
    await api.plans.apply(state.plan.id)
    const after = state.plan.changes[0]?.after as Timer | undefined
    editing.value = null
    notice.value = t('timers.done.change', { name: after?.name ?? '' })
    await load()
  } catch (err) {
    // A failed or stale plan is used up — back to the form with the reason.
    editing.value = { key: state.key, busy: false, error: planErrorMessage(err) }
    await load()
  }
}

// --- clean up: remove every finished one-off timer ------------------------

const cleanup = ref<{ plan: Plan; busy: boolean; error?: string } | null>(null)
// Same rule as the backend (finishedTimer): what the box reports as ended,
// not switched off (that is reported as ended too) and not repeating. A
// timer whose time is over but the box still calls waiting is not offered:
// the plan would have nothing in it.
const cleanable = computed(() => finished.value.filter((x) => x.state === 3 && !x.disabled && !x.repeated).length)

async function previewCleanup() {
  notice.value = ''
  try {
    const res = await api.timerCleanupPlan()
    cleanup.value = res.plan ? { plan: res.plan, busy: false } : null
    // Nothing the box reports as ended (or nothing of yours): say so rather than nothing at all.
    if (!res.plan) notice.value = t('timers.cleanup.nothing')
  } catch (err) {
    notice.value = planErrorMessage(err)
  }
}

async function confirmCleanup() {
  const state = cleanup.value
  if (!state) return
  cleanup.value = { ...state, busy: true, error: undefined }
  try {
    await api.plans.apply(state.plan.id)
    notice.value = t('timers.cleanup.done', { count: state.plan.changes.length }, state.plan.changes.length)
    cleanup.value = null
    await load()
  } catch (err) {
    cleanup.value = { plan: state.plan, busy: false, error: planErrorMessage(err) }
  }
}

// --- AutoTimer (optional plugin, read-only) -------------------------------

const autoTimers = ref<AutoTimers | null>(null)
const autoTimerError = ref('')
// A failed trial run: said beside the list, which it must not replace.
const simulateError = ref('')
const simulated = ref<SimulatedTimer[] | null>(null)
const simulating = ref(false)

// The plugin's own editor lives on WebControl (port 80), same host.
const { can } = useAuth()
// The plugin's own editor on the box's web interface. Only for admins: it
// changes and deletes every AutoTimer without asking DreamHub's permissions.
// At the selected box's address — not the page's host, which is another box
// or a server when DreamHub does not run on this one (lib/boxWeb.ts).
const boxWeb = useBoxWeb()
const autoTimerEditorUrl = computed(() => (autoTimers.value?.installed && can('settings.global') ? boxWeb(autoTimers.value.editorPath) : ''))

// The folded line's text: how many rules, or why there are none to show.
const autoTimerSummary = computed(() => {
  if (autoTimerError.value) return t('timers.autoTimer.unavailableShort')
  if (!autoTimers.value) return ''
  if (!autoTimers.value.installed) return t('timers.autoTimer.notInstalledShort')
  const n = autoTimers.value.autoTimers.length
  return t('timers.autoTimer.rules', { count: n }, n)
})

async function loadAutoTimers() {
  try {
    autoTimers.value = await api.autoTimers()
  } catch (err) {
    const code = err instanceof ApiError ? err.code : 'network_error'
    autoTimerError.value = code === 'webcontrol_unauthorized' ? t('error.plan.webcontrol_unauthorized') : t('timers.autoTimer.unavailable')
  }
}

async function simulate() {
  simulating.value = true
  simulateError.value = ''
  try {
    simulated.value = (await api.autoTimerSimulate()).timers
  } catch {
    simulateError.value = t('timers.autoTimer.simulateFailed')
  } finally {
    simulating.value = false
  }
}

// A search result names its timer (?timer=channel|begin|end): open the day it is
// in, scroll to the row and mark it; a timer that is gone is said to be gone.
const highlighted = ref('')
const missingTimer = ref(false)
async function revealTimer() {
  const want = route.query.timer
  if (typeof want !== 'string' || !want || loading.value || loadFailed.value) return
  highlighted.value = ''
  missingTimer.value = false
  const found = timers.value.find((x) => rowKey(x) === want)
  if (!found) {
    missingTimer.value = true
    return
  }
  filter.value = 'all'
  if (found.end <= nowSec()) showFinished.value = true
  else if (dayKey(found.begin) > dayKey(zonedUnix(timeZone.value, 1, 12, 0))) showLater.value = true
  highlighted.value = want
  await nextTick()
  const el = document.getElementById(`timer-${want}`)
  el?.scrollIntoView?.({ block: 'center' })
  el?.querySelector<HTMLElement>('button')?.focus()
}
watch(() => route.query.timer, () => void revealTimer())

onMounted(async () => {
  void loadAutoTimers()
  await load()
  await revealTimer()
})
</script>
