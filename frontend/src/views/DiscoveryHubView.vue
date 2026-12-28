<!--
  DiscoveryHub's real screen (ROADMAP.md, "v1 — hubs"): AI recommendations
  from a chosen bouquet's EPG. The AI only proposes — "Create timer" is a
  plain call to TimerHub's own POST /api/v1/timers/plan and
  POST /api/v1/plans/{id}/apply (PRINCIPLES.md, "Preview and confirm";
  CONCEPT.md: DiscoveryHub calls TimerHub's API, not its Go code). Nothing
  here calls the AI automatically — every real API call costs money, so
  generating is always an explicit click, never on page load.

  The last generated set is kept server-side (GET
  /api/v1/discovery/recommendations), so leaving the page or reloading
  shows it again without a new AI call; ended broadcasts drop out. Picks
  are cards grouped by day; a card opens the details (RecommendationDetail:
  picture, the data sources' info, why it was picked, Create timer).

  "Use my taste" sends what the user records, follows and has planned
  (titles only) along, so the picks fit them. It's the user's own viewing
  data going to an external provider, so it's an explicit, remembered
  choice, and "What gets sent" shows exactly that list before anything is
  sent (GET /api/v1/discovery/taste sends nothing).

  UX_PLAN.md, U5: each card says why it was picked; "Not for me" is remembered
  per user (by series part) and hides that title from now on; "Series to
  continue" and "Your taste" come from the box, not from the AI, so they work
  with the AI provider unset; filters narrow what is shown (the EPG has no
  genre, so by time and timer state, not by genre).
-->
<template>
  <div class="mx-auto max-w-content p-6 below-md:p-4">
    <div class="flex items-center gap-3">
      <Icon name="recommendations" :size="24" class="text-muted" />
      <h1 class="text-[26px] font-bold">{{ hubTitle('discovery', 'hub.discovery') }}</h1>
    </div>
    <p class="mt-1 text-[13.5px] text-muted">{{ t('discovery.subtitle') }}</p>

    <!-- Inbox and Connect need no AI provider: the banner is for the tabs that do (Recommendations says it in its own words) -->
    <HubStatusBanner v-if="tab === 'assistant' || (tab === 'recommendations' && aiReady)" :item="item" />

    <TabBar class="mt-4" :model-value="tab" :items="tabs" :aria-label="t('discovery.tabs.label')" id-prefix="ai" @update:model-value="tab = $event as Tab">
      <template #item="{ item: tabItem }">
        {{ tabItem.label }}
        <span v-if="tabItem.id === 'inbox' && proposals.count > 0" class="ms-1.5 rounded-full bg-accent px-1.5 py-px text-[11.5px] font-semibold text-bg"><span aria-hidden="true">{{ proposals.count }}</span><span class="sr-only">{{ t('sidebar.waiting', { n: proposals.count }) }}</span></span>
      </template>
    </TabBar>
    <div id="ai-panel" role="tabpanel" :aria-labelledby="`ai-tab-${tab}`">
    <ConnectionsTab v-if="canConnect && tab === 'connect'" />
    <AskTab v-else-if="canAsk && tab === 'assistant'" @open-proposals="tab = 'inbox'" />
    <ProposalsTab v-else-if="tab === 'inbox'" />

    <template v-else-if="tab === 'recommendations'">
      <!-- generating needs the AI provider; "Series to continue" and "Your taste" below do not -->
      <template v-if="aiReady">
      <div class="mt-5 flex flex-wrap items-center gap-3">
        <select
          v-if="bouquets.length > 1"
          v-model="selectedBouquet"
          class="rounded-sm border border-line bg-field px-3 py-1.5 text-[13.5px] text-text"
        >
          <option v-for="b in bouquets" :key="b.serviceReference" :value="b.serviceReference">{{ b.serviceName }}</option>
        </select>
        <button
          type="button"
          class="btn-primary"
          :disabled="generating || !selectedBouquet || budgetExhausted"
          @click="generate"
        >
          {{ generating ? t('discovery.generating') : hasGenerated ? t('discovery.regenerate') : t('discovery.generate') }}
        </button>
        <span v-if="budget" class="text-[12.5px] text-muted">{{ t('discovery.budget', { used: num(budget.usedToday), limit: num(budget.dailyLimit) }) }}</span>
      </div>
      <p v-if="generatedAt" class="mt-2 text-[12.5px] text-faint">
        {{ t('discovery.generatedAt', { time: formatGenerated(generatedAt), bouquet: generatedBouquetName }) }}
      </p>

      <div class="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1">
        <label class="flex cursor-pointer items-center gap-2 text-[13.5px] text-text">
          <input v-model="useTaste" type="checkbox" class="rounded-sm" />
          {{ t('discovery.taste.use') }}
        </label>
        <button
          type="button"
          class="rounded-sm px-1.5 py-0.5 text-[13px] text-accent hover:bg-tile-2"
          :aria-expanded="tasteShown"
          aria-controls="taste-panel"
          @click="toggleTaste"
        >
          {{ tasteShown ? t('discovery.taste.hide') : t('discovery.taste.show') }}
        </button>
      </div>
      <section v-if="tasteShown" id="taste-panel" class="mt-2 rounded-sm border border-line bg-tile p-4">
        <p class="text-[12.5px] text-faint">{{ t('discovery.taste.explain') }}</p>
        <p v-if="tasteLoading" class="mt-2 text-[13px] text-muted">{{ t('common.loading') }}</p>
        <p v-else-if="!taste" class="mt-2 text-[13px] text-muted"><ErrorText /></p>
        <dl v-else class="mt-2 grid grid-cols-[160px_1fr] gap-x-4 gap-y-2 text-[13px] below-sm:grid-cols-1 below-sm:gap-y-0.5">
          <template v-for="part in tasteParts" :key="part.key">
            <dt class="text-muted below-sm:mt-2">{{ t(`discovery.taste.${part.key}`) }}</dt>
            <dd class="text-text">{{ part.items.length ? part.items.join(' · ') : t('discovery.taste.none') }}</dd>
          </template>
        </dl>
      </section>

      <p v-if="genError" class="mt-3 text-[13px] text-warn">{{ genError }}</p>
      <p v-if="hidden" class="mt-3 flex items-center gap-2 text-[13px] text-muted" role="status">
        {{ t('discovery.hidden', { title: hidden }) }}
        <button type="button" class="text-accent hover:underline" @click="undoHide(hidden)">{{ t('discovery.yourTaste.undo') }}</button>
      </p>
      <p v-if="usedTaste && hasGenerated" class="mt-3 text-[12.5px] text-faint">{{ usedTaste }}</p>

      <div v-if="!hasGenerated && !loading" class="mt-6 flex flex-col items-center gap-3 rounded-sm border border-dashed border-line px-6 py-10 text-center">
        <Icon name="recommendations" :size="28" class="text-faint" />
        <p class="max-w-md text-[14px] text-muted">{{ bouquets.length > 1 ? t('discovery.empty') : t('discovery.emptySingle') }}</p>
      </div>
      <p v-else-if="hasGenerated && recommendations.length === 0 && !generating" class="mt-5 text-[14px] text-muted">
        {{ t('discovery.noPicks') }}
      </p>
      <template v-else>
        <div v-if="recommendations.length" class="mt-5 flex flex-wrap items-center gap-2" role="group" :aria-label="t('discovery.filter.label')">
          <h2 class="me-1 text-[15.5px] font-semibold text-text">{{ t('discovery.forYou') }}</h2>
          <button
            v-for="f in filterIds"
            :key="f"
            type="button"
            class="rounded-full border px-3 py-0.5 text-[13px]"
            :class="filter === f ? 'border-accent bg-tile-2 text-text' : 'border-line text-muted hover:bg-tile-2'"
            :aria-pressed="filter === f"
            @click="filter = f"
          >
            {{ t(`discovery.filter.${f}`) }}
          </button>
        </div>
        <p v-if="recommendations.length && !shownCount" class="mt-3 text-[13.5px] text-muted">{{ t('discovery.filter.none') }}</p>
        <section v-for="g in groups" :key="g.key" class="mt-6">
          <h2 class="text-[15.5px] font-semibold text-text">{{ g.label }}</h2>
          <ul class="mt-2 grid grid-cols-2 gap-3 below-md:grid-cols-1">
            <li v-for="rec in g.items" :key="keyOf(rec)">
              <RecommendationCard
                :rec="rec"
                :info="enrich.info(rec.title)"
                :time="formatClock(rec.start)"
                :now="nowSec"
                :has-timer="hasTimer(rec)"
                @open="openKey = keyOf(rec)"
              />
              <div class="mt-1 flex justify-end gap-1">
                <LibraryRememberButton v-if="enrich.info(rec.title)" v-bind="remember(enrich.info(rec.title)!)" source="recommendation" />
                <button type="button" class="rounded-sm px-1.5 py-0.5 text-[12.5px] text-muted hover:bg-tile-2" :aria-label="t('discovery.notForMeFor', { title: rec.title })" @click="hide(rec.title)">
                  {{ t('discovery.notForMe') }}
                </button>
              </div>
            </li>
          </ul>
        </section>
      </template>
      </template>
      <p v-else class="mt-5 text-[13.5px] text-muted">
        {{ t('discovery.noProvider') }}
        <RouterLink to="/settings/ai" class="text-accent underline">{{ t('discovery.noProviderLink') }}</RouterLink>
      </p>

      <LoadError v-if="loadFailed" :message="loadFailed" @retry="retryLoad" />
      <SeriesToContinue :items="continueRows" @open="openKey = $event" @hide="hide" />
      <TastePanel :more="tasteMore" :less="notForMe" @unhide="undoHide" />

      <section v-if="canAsk" class="mt-8 flex flex-wrap items-center gap-3 rounded-sm border border-line bg-tile p-4">
        <div class="min-w-0 flex-1">
          <h2 class="text-[15.5px] font-semibold text-text">{{ t('discovery.discuss.title') }}</h2>
          <p class="mt-1 text-[13px] text-muted">{{ t('discovery.discuss.text') }}</p>
        </div>
        <button type="button" class="btn-secondary" @click="tab = 'assistant'">{{ t('discovery.discuss.button') }}</button>
      </section>
      <p class="mt-4 text-[12.5px] text-faint">{{ t('discovery.sharedNote') }}</p>
    </template>
    </div>

    <RecommendationDetail
      v-if="opened"
      :rec="opened"
      :info="enrich.info(opened.title)"
      :when="formatTime(opened.start)"
      :now="nowSec"
      :has-timer="hasTimer(opened)"
      :state="timerState[keyOf(opened)]"
      :can-create-timers="canCreateTimers"
      @close="openKey = ''"
      @preview-timer="previewTimer(opened)"
      @confirm-timer="confirmTimer(opened)"
      @cancel-timer="delete timerState[keyOf(opened)]"
    />
  </div>
</template>

<script setup lang="ts">
import { formatMoment } from '@/lib/format'
import HubStatusBanner from '@/components/HubStatusBanner.vue'
import { useHubLabel } from '@/composables/useHubLabel'
import ErrorText from '@/components/ErrorText.vue'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import Icon from '@/components/Icon.vue'
import TabBar from '@/components/TabBar.vue'
import ConnectionsTab from '@/components/discovery/ConnectionsTab.vue'
import AskTab from '@/components/discovery/AskTab.vue'
import ProposalsTab from '@/components/discovery/ProposalsTab.vue'
import { RouterLink, useRoute } from 'vue-router'
import { resolveDiscoveryTab, type DiscoveryTab } from '@/lib/discoveryTabs'
import { useProposalsStore } from '@/stores/proposals'
import { useAuth } from '@/composables/useAuth'
import LibraryRememberButton from '@/components/library/LibraryRememberButton.vue'
import { rememberProps as remember } from '@/lib/libraryLinks'
import RecommendationCard from '@/components/discovery/RecommendationCard.vue'
import RecommendationDetail from '@/components/discovery/RecommendationDetail.vue'
import LoadError from '@/components/LoadError.vue'
import { useFriendlyError } from '@/composables/useFriendlyError'
import SeriesToContinue, { type ContinueRow } from '@/components/discovery/SeriesToContinue.vue'
import TastePanel from '@/components/discovery/TastePanel.vue'
import type { TimerState } from '@/components/discovery/types'
import { useEnrichStore } from '@/stores/enrich'
import { useNavigationStore } from '@/stores/navigation'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { usePlanError } from '@/composables/usePlanError'
import { dayKey as zonedDayKey, zonedUnix } from '@/lib/zonedTime'
import type { Bouquet, DiscoveryStatus, Recommendation, SeriesToContinue as SeriesNext, TasteCounts, TasteProfile } from '@/api/types'

const { t, locale } = useI18n()
const { hubTitle } = useHubLabel()
const navigation = useNavigationStore()
const { friendly } = useFriendlyError()
const { timeZone } = useDisplayTimeZone()
const { planErrorMessage } = usePlanError()
const enrich = useEnrichStore()
const { can } = useAuth()

// Connections manages assistant tokens, so it needs the System permission.
const canConnect = computed(() => can('system'))
// Ask is the built-in assistant: only profiles with assistant.use see it.
const canAsk = computed(() => can('assistant.use'))
type Tab = DiscoveryTab
const route = useRoute()
const proposals = useProposalsStore()
// Tab order as decided (UX_PLAN.md, decision 2). Old links (?tab=proposals,
// ?tab=ask, ?tab=connections) resolve to the renamed tabs.
const visibleTabs = computed<Tab[]>(() => [
  ...(canAsk.value ? (['assistant'] as Tab[]) : []),
  'inbox',
  'recommendations',
  ...(canConnect.value ? (['connect'] as Tab[]) : []),
])
const tab = ref<Tab>(resolveDiscoveryTab(route.query.tab, visibleTabs.value, 'recommendations'))
// The proposal.new notification links here with ?tab=inbox, also while this
// page is already open.
watch(
  () => route.query.tab,
  (q) => {
    if (q !== undefined) tab.value = resolveDiscoveryTab(q, visibleTabs.value, tab.value)
  },
)
const tabs = computed(() => visibleTabs.value.map((id) => ({ id, label: t(`discovery.tabs.${id}`) })))

const item = computed(() => navigation.navigation?.sections.flatMap((s) => s.items).find((i) => i.path === '/discovery'))
// TimerHub is an optional requirement (CONCEPT.md); DiscoveryHub itself can
// still be "available" without it, but timer creation specifically needs it.
// the AI provider is set up (or the status is not known yet)
const aiReady = computed(() => !item.value || item.value.status !== 'unavailable')
const canCreateTimers = computed(() => navigation.navigation?.sections.flatMap((s) => s.items).find((i) => i.id === 'timer')?.status !== 'unavailable')

const bouquets = ref<Bouquet[]>([])
const selectedBouquet = ref('')
const budget = ref<DiscoveryStatus | null>(null)
const num = (n: number) => new Intl.NumberFormat(locale.value).format(n)
const budgetExhausted = computed(() => (budget.value ? budget.value.usedToday >= budget.value.dailyLimit : false))

const loading = ref(true)
const generating = ref(false)
const hasGenerated = ref(false)
const genError = ref('')
const recommendations = ref<Recommendation[]>([])

// The taste profile: an explicit, per-browser choice (see the comment on
// top), off until the user turns it on.
const TASTE_KEY = 'dreamhub.discoveryUseTaste'
function readUseTaste(): boolean {
  try {
    return localStorage.getItem(TASTE_KEY) === '1'
  } catch {
    return false
  }
}
const useTaste = ref(readUseTaste())
watch(useTaste, (on) => {
  try {
    localStorage.setItem(TASTE_KEY, on ? '1' : '0')
  } catch {
    // Not remembered, still applies to this visit.
  }
})

const tasteShown = ref(false)
const tasteLoading = ref(false)
const taste = ref<TasteProfile | null>(null)
async function toggleTaste() {
  tasteShown.value = !tasteShown.value
  if (!tasteShown.value) return
  tasteLoading.value = true
  try {
    taste.value = await api.discovery.taste()
  } catch {
    taste.value = null
  } finally {
    tasteLoading.value = false
  }
}
const tasteParts = computed(() =>
  taste.value
    ? (['series', 'recordings', 'timers', 'autoTimers'] as const).map((key) => ({ key, items: taste.value![key] ?? [] }))
    : [],
)

// "Considered: 3 series, 38 recordings, 2 timers" under the results.
const lastTaste = ref<TasteCounts | null>(null)
const usedTaste = computed(() => {
  const c = lastTaste.value
  if (!c) return ''
  const parts = (['series', 'recordings', 'timers', 'autoTimers'] as const)
    .filter((k) => c[k] > 0)
    .map((k) => t(`discovery.taste.count.${k}`, { n: c[k] }, c[k]))
  return parts.length ? t('discovery.taste.considered', { list: parts.join(', ') }) : ''
})

// Timer state per recommendation, by channel and start (stable across a
// reload of the saved set, unlike a list index).
const keyOf = (r: Recommendation) => `${r.serviceReference}@${r.start}`
const timerState = reactive<Record<string, TimerState>>({})
const hasTimer = (r: Recommendation) => !!r.hasTimer || timerState[keyOf(r)]?.status === 'created'

// The detail dialog: which recommendation is open.
const openKey = ref('')
const opened = computed(
  () => [...recommendations.value, ...continueRecs.value].find((r) => keyOf(r) === openKey.value) ?? null,
)

// When the shown set was generated, and from which bouquet.
const generatedAt = ref(0)
const generatedBouquet = ref('')
const generatedBouquetName = computed(
  () => bouquets.value.find((b) => b.serviceReference === generatedBouquet.value)?.serviceName ?? '',
)

// "Now" for the on-air marker, ticking once a minute.
const nowSec = ref(Math.floor(Date.now() / 1000))
const ticker = setInterval(() => (nowSec.value = Math.floor(Date.now() / 1000)), 60_000)
onBeforeUnmount(() => clearInterval(ticker))

// Filters over the shown picks. The EPG has no genre, so: all, the evening
// (from 18:00 on the display clock), or not planned yet (no timer).
const filterIds = ['all', 'evening', 'open'] as const
const filter = ref<(typeof filterIds)[number]>('all')
function hourOf(unixSeconds: number): number {
  const h = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', hourCycle: 'h23', timeZone: timeZone.value }).format(unixSeconds * 1000)
  return Number(h)
}
function passesFilter(r: Recommendation): boolean {
  if (filter.value === 'evening') return hourOf(r.start) >= 18
  if (filter.value === 'open') return !hasTimer(r)
  return true
}

// Day of a Unix time in the display zone, as YYYY-MM-DD (for grouping).
const dayKey = (unixSeconds: number) => zonedDayKey(unixSeconds, timeZone.value)
// Picks grouped by day ("Today", "Tomorrow", else the date), in airing order.
const groups = computed(() => {
  const today = dayKey(nowSec.value)
  const tomorrow = dayKey(zonedUnix(timeZone.value, 1, 12, 0, nowSec.value * 1000))
  const sorted = recommendations.value.filter(passesFilter).sort((a, b) => a.start - b.start)
  const out: { key: string; label: string; items: Recommendation[] }[] = []
  for (const r of sorted) {
    const k = dayKey(r.start)
    let g = out.find((x) => x.key === k)
    if (!g) {
      const label =
        k === today
          ? t('discovery.today')
          : k === tomorrow
            ? t('discovery.tomorrow')
            : formatMoment(r.start * 1000, 'dayLong', locale.value, timeZone.value)
      g = { key: k, label, items: [] }
      out.push(g)
    }
    g.items.push(r)
  }
  return out
})

const shownCount = computed(() => groups.value.reduce((n, g) => n + g.items.length, 0))

function formatClock(unixSeconds: number): string {
  return formatMoment(unixSeconds * 1000, 'time', locale.value, timeZone.value)
}

// "today, 07:15" / a full date for an older set.
function formatGenerated(unixSeconds: number): string {
  if (dayKey(unixSeconds) === dayKey(nowSec.value)) return t('discovery.todayAt', { time: formatClock(unixSeconds) })
  return formatMoment(unixSeconds * 1000, 'dateTime', locale.value, timeZone.value)
}

function showPicks(recs: Recommendation[], at: number, bouquet: string) {
  recommendations.value = recs
  generatedAt.value = at
  generatedBouquet.value = bouquet
  hasGenerated.value = true
}

function translateOrRaw(key: string, raw: string): string {
  const result = t(key)
  return result === key ? raw : result
}

function formatTime(unixSeconds: number): string {
  return formatMoment(unixSeconds * 1000, 'dateTime', locale.value, timeZone.value)
}

// "Not for me": remembered server-side per user; the title leaves every list
// at once, with an undo.
const notForMe = ref<string[]>([])
const hidden = ref('')
const normTitle = (s: string) => s.toLowerCase().trim()
async function hide(title: string) {
  try {
    const res = await api.discovery.hide(title)
    await refreshAfterFeedback()
    if (!notForMe.value.includes(res.title)) notForMe.value = [res.title, ...notForMe.value]
    hidden.value = res.title
  } catch {
    genError.value = t('discovery.hideFailed')
  }
}
async function undoHide(title: string) {
  try {
    await api.discovery.unhide(title)
  } catch {
    genError.value = t('discovery.hideFailed')
    return
  }
  notForMe.value = notForMe.value.filter((x) => normTitle(x) !== normTitle(title))
  if (normTitle(hidden.value) === normTitle(title)) hidden.value = ''
  await refreshAfterFeedback()
}
// The server applies the filter to the saved set and the series list (by
// series part), so both are simply read again — no AI call.
async function refreshAfterFeedback() {
  const saved = await api.discovery.saved().catch(() => null)
  if (saved?.saved && !generating.value) showPicks(saved.saved.recommendations, saved.saved.generatedAt, saved.saved.bouquet)
  await loadContinue()
}

// Series to continue: the next broadcast of a followed or recorded series.
// Read from the box, no AI; shown as pick-like entries so the details dialog
// and Create timer work unchanged.
const continueRecs = ref<Recommendation[]>([])
const continueSource = ref<Record<string, SeriesNext['source']>>({})
async function loadContinue() {
  if (!selectedBouquet.value) return
  try {
    const res = await api.discovery.continueSeries(selectedBouquet.value)
    continueRecs.value = res.items.map((i) => ({
      title: i.title,
      serviceReference: i.serviceReference,
      serviceName: i.serviceName,
      start: i.start,
      duration: i.duration,
      reason: t(`discovery.continue.${i.source}`),
      hasTimer: i.hasTimer,
    }))
    continueSource.value = Object.fromEntries(res.items.map((i) => [`${i.serviceReference}@${i.start}`, i.source]))
  } catch (err) {
    continueRecs.value = []
    loadFailed.value = friendly(err).text
  }
}
const continueRows = computed<ContinueRow[]>(() =>
  continueRecs.value.map((r) => ({
    key: keyOf(r),
    title: r.title,
    when: formatTime(r.start),
    serviceName: r.serviceName,
    source: continueSource.value[keyOf(r)] ?? 'followed',
    hasTimer: hasTimer(r),
  })),
)
watch(selectedBouquet, () => void loadContinue())

// "Your taste": what the box knows (read-only), shown without sending anything.
const tasteMore = computed(() => {
  const t0 = taste.value
  if (!t0) return []
  return [...new Set([...t0.series, ...t0.autoTimers, ...t0.recordings])].slice(0, 8)
})
// A failed read is said, with a way to try again; an empty panel would look
// like "nothing here".
const loadFailed = ref('')
async function loadTasteOverview() {
  try {
    taste.value = await api.discovery.taste()
    const fb = await api.discovery.notForMe()
    notForMe.value = fb.notForMe.map((x) => x.title)
    loadFailed.value = ''
  } catch (err) {
    loadFailed.value = friendly(err).text
  }
}
function retryLoad() {
  loadFailed.value = ''
  void loadTasteOverview()
  void loadContinue()
}

async function generate() {
  if (!selectedBouquet.value) return
  generating.value = true
  genError.value = ''
  try {
    const res = await api.discovery.generate(selectedBouquet.value, useTaste.value)
    Object.keys(timerState).forEach((k) => delete timerState[k])
    openKey.value = ''
    showPicks(res.recommendations, res.generatedAt, res.bouquet)
    lastTaste.value = res.taste ?? null
    budget.value = { usedToday: res.usedToday, dailyLimit: res.dailyLimit }
  } catch (err) {
    const code = err instanceof ApiError ? err.code : 'network_error'
    genError.value = translateOrRaw(`error.discovery.${code}`, code)
    if (err instanceof ApiError && err.code !== 'network_error') {
      // The backend still reports the up-to-date budget even on a
      // budget/config error — refresh so the button/label stay honest.
      void loadStatus()
    }
  } finally {
    generating.value = false
  }
}

async function previewTimer(rec: Recommendation) {
  const k = keyOf(rec)
  try {
    const res = await api.timerPlan({
      serviceReference: rec.serviceReference,
      serviceName: rec.serviceName,
      name: rec.title,
      description: rec.reason,
      begin: rec.start,
      end: rec.start + rec.duration,
    })
    timerState[k] = { status: 'previewing', plan: res.plan }
  } catch (err) {
    timerState[k] = { status: 'error', error: planErrorMessage(err) }
  }
}

async function confirmTimer(rec: Recommendation) {
  const k = keyOf(rec)
  const st = timerState[k]
  if (!st?.plan) return
  st.busy = true
  try {
    await api.plans.apply(st.plan.id)
    timerState[k] = { status: 'created' }
  } catch (err) {
    timerState[k] = { status: 'previewing', plan: st.plan, error: planErrorMessage(err) }
  }
}

async function loadStatus() {
  try {
    budget.value = await api.discovery.status()
  } catch {
    // Non-fatal — the generate button just won't show a budget hint yet.
  }
}

onMounted(async () => {
  void loadTasteOverview()
  const [, saved] = await Promise.all([loadStatus(), api.discovery.saved().catch(() => null)])
  if (saved?.saved?.recommendations.length) {
    showPicks(saved.saved.recommendations, saved.saved.generatedAt, saved.saved.bouquet)
    lastTaste.value = saved.saved.taste ?? null
  }
  try {
    const res = await api.guide.bouquets()
    bouquets.value = res.bouquets
    const keep = res.bouquets.find((b) => b.serviceReference === generatedBouquet.value)
    if (keep) selectedBouquet.value = keep.serviceReference
    else if (res.bouquets.length > 0) selectedBouquet.value = res.bouquets[0].serviceReference
  } catch {
    // Bouquet list unavailable — the generate button stays disabled
    // (selectedBouquet stays empty), no separate error banner needed.
  } finally {
    loading.value = false
  }
})
</script>
