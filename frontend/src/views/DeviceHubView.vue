<!--
  DeviceHub ("Gerät", docs/archive/ADMINHUB_PLAN.md, #47): SystemHub and AdminHub
  merged into one nav entry, admin-only (both already needed the same
  `system` permission — SystemHub was never actually visible to a plain
  user despite CONCEPT.md's older description, which is corrected now
  too). Same device, tabs instead of two separate hub screens:
  - Übersicht: device info, the reception of the tuner in use
    (TunerSignalPanel), the change log (ex-SystemHubView)
  - Diagnose: the self-test, every hub's status (ex-SystemHubView)
  - Box settings: the receiver's own setup menus, read only for now
    (docs/BOXSETTINGS_PLAN.md, S1) — any box, a Basic one too
  - Administration: services, log level, journald log viewer, crash logs
    (ex-AdminHubView)
  - Erweitert: scripts and the terminal. Packages and feeds moved to
    AppsHub → System (#47, #49).
-->
<template>
  <div class="mx-auto max-w-content p-6 below-md:p-4">
    <div class="flex items-center gap-3">
      <Icon name="admin" :size="24" class="text-muted" />
      <h1 class="text-[26px] font-bold">{{ hubTitle('device', 'hub.device') }}</h1>
    </div>

    <HubStatusBanner :item="item" />

    <TabBar v-model="tab" class="mt-4" :items="tabItems" />

    <template v-if="tab === 'overview'">
        <!-- Device info: its own loading and failure, apart from the change log below (W27). -->
        <section class="mt-5 rounded-sm border border-line bg-tile p-4">
          <h2 class="text-[14px] font-semibold text-text">{{ t('system.device.title') }}</h2>
          <!-- Label and value side by side; one under the other on phones. -->
          <p v-if="loading" class="mt-2 text-[13px] text-muted">{{ t('common.loading') }}</p>
          <p v-else-if="loadFailed" class="mt-2 flex flex-wrap items-center gap-3 text-[13px] text-muted" data-test="device-failed">
            <ErrorText />
            <button type="button" class="btn-secondary" data-test="device-retry" @click="loadDevice">{{ t('common.retry') }}</button>
          </p>
          <dl v-else class="mt-2 grid grid-cols-[max-content_1fr] gap-x-6 gap-y-1.5 text-[13px] below-sm:grid-cols-1 below-sm:gap-y-0">
            <template v-for="row in deviceRows" :key="row.label">
              <dt class="text-muted below-sm:mt-1.5">{{ row.label }}</dt>
              <dd class="min-w-0 wrap-break-word text-text">{{ row.value }}</dd>
            </template>
          </dl>
        </section>

        <TunerSignalPanel />

        <!-- Several boxes: adding and pairing them is in the settings. -->
        <p v-if="can('settings.global')" class="mt-4 text-[13px] text-muted" data-testid="boxes-link">
          {{ t('system.boxesLink.text') }}
          <RouterLink to="/settings/boxes" class="text-accent hover:underline">{{ t('system.boxesLink.link') }}</RouterLink>
        </p>

        <!-- Change log: DreamHub's own, so it belongs to a box that runs
             DreamHub — on a Basic box it would read as that box's. -->
        <BoxNeedsDreamHub v-if="!navigation.isFull" part class="mt-4" />
        <section v-else class="mt-4">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <h2 class="text-[15px] font-semibold text-text">{{ t('system.changes.title') }}</h2>
            <div class="flex flex-wrap items-center gap-2">
              <label v-if="profiles.length > 1" class="flex items-center gap-1.5 text-[13px]">
                <span class="text-muted">{{ t('system.changes.by') }}</span>
                <select v-model="byUser" class="rounded-sm border border-line bg-field px-2 py-1.5 text-text" @change="changeProfile">
                  <option :value="-1">{{ t('system.changes.everyone') }}</option>
                  <option v-for="p in profiles" :key="p.id" :value="p.id">{{ p.name }}</option>
                  <option :value="0">{{ t('system.changes.system') }}</option>
                </select>
              </label>
              <input
                v-model="filter"
                type="search"
                :placeholder="t('system.changes.filterPlaceholder')"
                class="w-72 max-w-full rounded-sm below-sm:w-full border border-line bg-field px-2.5 py-1.5 text-[13px] text-text"
              />
            </div>
          </div>
          <p v-if="changesFailed" class="mt-2 flex flex-wrap items-center gap-3 text-[13px] text-muted" data-test="changes-failed">
            <ErrorText />
            <button type="button" class="btn-secondary" data-test="changes-retry" @click="loadChanges">{{ t('common.retry') }}</button>
          </p>
          <p v-else-if="changesLoading && filteredChanges.length === 0" class="mt-2 text-[13px] text-muted" role="status" data-test="changes-loading">{{ t('common.loading') }}</p>
          <!-- No history is not the same as no match: the search only sees the loaded rows (W51). -->
          <p v-else-if="filteredChanges.length === 0 && changes.length === 0" class="mt-2 text-[13px] text-faint">{{ t('system.changes.empty') }}</p>
          <div v-else-if="filteredChanges.length === 0" class="mt-2 flex flex-col items-start gap-1 text-[13px] text-muted" data-test="changes-nomatch">
            <span>{{ t('system.changes.noMatch', { count: changes.length }, changes.length) }}</span>
            <span v-if="moreOnBox" class="text-faint" data-test="changes-loaded-only">{{ t('system.changes.loadedOnly', { count: changes.length }) }}</span>
            <button type="button" class="btn-secondary mt-1" data-test="changes-clear-filter" @click="filter = ''">{{ t('system.changes.clearFilter') }}</button>
          </div>
          <ul v-else class="mt-2 flex flex-col">
            <!-- Narrow screens: the summary wraps on its own line; date and profile share the line below it (W52). -->
            <li v-for="c in filteredChanges" :key="c.id" class="flex items-start gap-3 border-b border-line-soft py-2 last:border-none below-sm:flex-wrap below-sm:gap-x-2 below-sm:gap-y-0.5">
              <span class="w-36 shrink-0 whitespace-nowrap text-[12px] font-mono text-faint below-sm:order-2 below-sm:w-auto">{{ formatDate(c.at) }}</span>
              <span class="min-w-0 flex-1 below-sm:contents">
                <span class="block truncate text-[13.5px] text-text below-sm:order-1 below-sm:basis-full below-sm:whitespace-normal below-sm:break-words">{{ changeText(c.summary, t, te) }}</span>
                <span v-if="profiles.length > 1" class="block truncate text-[12px] text-faint below-sm:order-3 below-sm:min-w-0">
                  <template v-if="profiles.length > 1">{{ c.userName || (c.userId ? t('system.changes.deletedProfile') : t('system.changes.system')) }}</template>
                </span>
              </span>
            </li>
          </ul>
          <p v-if="filteredChanges.length > 0 && filter.trim() && moreOnBox" class="mt-2 text-[12.5px] text-faint" data-test="changes-loaded-only">
            {{ t('system.changes.loadedOnly', { count: changes.length }) }}
          </p>
          <button
            v-if="moreOnBox"
            type="button"
            class="btn-secondary mt-3"
            @click="loadMoreChanges"
          >
            {{ t('system.changes.loadMore') }}
          </button>
        </section>
    </template>

    <template v-else-if="tab === 'diagnostics'">
      <SelfTestPanel />
      <p v-if="diagLoading" class="mt-5 text-[14px] text-muted">{{ t('common.loading') }}</p>
      <p v-else-if="diagLoadFailed" class="mt-5 flex flex-wrap items-center gap-3 text-[14px] text-muted" data-test="diag-failed">
        <ErrorText />
        <button type="button" class="btn-secondary" data-test="diag-retry" @click="loadDiagnostics">{{ t('common.retry') }}</button>
      </p>
      <template v-else>
        <section v-for="group in diagGroups" :key="group.key" class="mt-5 first:mt-5">
          <h2 class="text-[15px] font-semibold text-text">{{ t(`diagnostics.group.${group.key}`) }} ({{ group.hubs.length }})</h2>
          <ul v-if="group.hubs.length > 0" class="mt-2 flex flex-col">
            <li v-for="hub in group.hubs" :key="hub.id" class="flex items-start gap-3 border-b border-line-soft py-2.5 last:border-none">
              <Icon :name="hub.icon" :size="18" class="mt-0.5 shrink-0 text-muted" />
              <span class="min-w-0 flex-1">
                <span class="flex items-center gap-2">
                  <span class="truncate text-[14px] text-text">{{ hubLabel(hub) }}</span>
                  <span v-if="!hub.enabled" class="shrink-0 text-[12px] text-faint">{{ t('diagnostics.disabled') }}</span>
                </span>
                <ul v-if="hub.problems.length > 0" class="mt-0.5 flex flex-col gap-0.5 text-[12.5px] text-muted">
                  <li v-for="(p, i) in hub.problems" :key="i">
                    {{ describe(p) }}
                    <span v-if="describeFix(p)" class="text-faint">{{ ' — ' + describeFix(p) }}</span>
                  </li>
                </ul>
              </span>
            </li>
          </ul>
          <p v-else class="mt-2 text-[13px] text-faint">{{ t('diagnostics.groupEmpty') }}</p>
        </section>
      </template>
    </template>

    <!-- Advanced: for people who know their way around a shell. Scripts
         and the terminal are the two ways to run things on the box by
         hand, so they sit together instead of among the services. -->
    <BoxSettingsPanel v-else-if="tab === 'boxsettings'" />

    <template v-else-if="tab === 'advanced'">
      <p class="mt-3 text-[13px] text-muted">{{ t('admin.advancedIntro') }}</p>
      <ScriptsPanel />
      <TerminalPanel />
    </template>

    <template v-else-if="!item || item.status !== 'unavailable'">
      <ServicesPanel @logs="showLogsFor" />

      <!-- Log level -->
      <section class="mt-5 rounded-sm border border-line bg-tile p-4">
        <h2 class="text-[14px] font-semibold text-text">{{ t('admin.logLevel.title') }}</h2>
        <p class="mt-0.5 text-[12.5px] text-muted">
          {{ level?.until ? t('admin.logLevel.currentUntil', { level: level.level, until: formatDate(level.until) }) : t('admin.logLevel.current', { level: level?.level }) }}
        </p>
        <div class="mt-3 flex flex-wrap gap-2">
          <button
            type="button"
            class="btn-secondary"
            :disabled="levelBusy || level?.level === 'debug'"
            @click="setLevel('debug')"
          >
            {{ t('admin.logLevel.debugFor', { minutes: 60 }) }}
          </button>
          <button
            type="button"
            class="btn-secondary"
            :disabled="levelBusy || level?.level === 'info'"
            @click="setLevel('info')"
          >
            {{ t('admin.logLevel.backToInfo') }}
          </button>
        </div>
      </section>

      <!-- Logs -->
      <section ref="logsSection" class="mt-4 scroll-mt-4">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <h2 class="text-[15px] font-semibold text-text">{{ t('admin.logs.title') }}</h2>
          <div class="flex items-center gap-2">
            <button
              type="button"
              class="flex items-center gap-1.5 rounded-sm border px-3 py-1.5 text-[13px] hover:bg-field"
              :class="live ? 'border-accent text-accent' : 'border-line text-text'"
              @click="toggleLive"
            >
              <span class="h-1.5 w-1.5 rounded-full" :class="live ? 'bg-onair' : 'bg-faint'" />
              {{ t('admin.logs.live') }}
            </button>
            <button
              type="button"
              class="btn-secondary"
              :disabled="live"
              @click="loadLogs"
            >
              {{ t('admin.logs.refresh') }}
            </button>
          </div>
        </div>
        <p class="mt-1 text-[12.5px] text-faint">{{ t('admin.logs.sinceBoot') }}</p>
        <div class="mt-2 flex flex-wrap gap-2">
          <input
            v-model="logUnit"
            type="text"
            :placeholder="t('admin.logs.unitPlaceholder')"
            :aria-label="t('admin.logs.unitPlaceholder')"
            class="w-56 max-w-full rounded-sm border border-line bg-field px-2.5 py-1.5 text-[13px] text-text"
            @change="onFilterChange"
          />
          <select v-model="logLevelFilter" :aria-label="t('admin.logs.levelFilter')" class="rounded-sm border border-line bg-field px-2.5 py-1.5 text-[13px] text-text" @change="onFilterChange">
            <option value="">{{ t('admin.logs.levelAny') }}</option>
            <option v-for="lv in logLevels" :key="lv" :value="lv">{{ t(`admin.logs.level.${lv}`) }}</option>
          </select>
          <input
            v-model="logText"
            type="search"
            :placeholder="t('admin.logs.textPlaceholder')"
            :aria-label="t('admin.logs.textPlaceholder')"
            class="w-56 max-w-full rounded-sm border border-line bg-field px-2.5 py-1.5 text-[13px] text-text"
            @change="onFilterChange"
          />
        </div>
        <p v-if="logsLoading" class="mt-3 text-[13px] text-faint">{{ t('common.loading') }}</p>
        <p v-else-if="logsError" class="mt-3 text-[13px] text-warn">{{ logsError }}</p>
        <p v-else-if="logs.length === 0" class="mt-3 text-[13px] text-faint">{{ t('admin.logs.empty') }}</p>
        <ul v-else class="mt-2 flex flex-col font-mono text-[12.5px]">
          <li
            v-for="(e, i) in logs"
            :key="i"
            class="flex items-start gap-x-3 border-b border-line-soft py-1.5 last:border-none below-sm:flex-wrap"
            :class="{ 'text-warn': e.level === 'warning', 'text-onair': ['emerg', 'alert', 'crit', 'err'].includes(e.level) }"
          >
            <span class="w-44 shrink-0 whitespace-nowrap text-faint below-sm:w-auto">{{ formatDate(e.time) }}</span>
            <span class="w-40 shrink-0 truncate text-faint below-sm:w-auto below-sm:min-w-0 below-sm:flex-1">{{ e.unit }}</span>
            <!-- On phones the message gets its own full-width line: squeezed
                 next to time and unit it would wrap after every letter. -->
            <span class="min-w-0 flex-1 wrap-break-word below-sm:basis-full">{{ e.message }}</span>
          </li>
        </ul>
      </section>

      <!-- Crash logs -->
      <section class="mt-4">
        <h2 class="text-[15px] font-semibold text-text">{{ t('admin.crashLogs.title') }}</h2>
        <p v-if="crashLogs.length === 0" class="mt-2 text-[13px] text-faint">{{ t('admin.crashLogs.empty') }}</p>
        <ul v-else class="mt-2 flex flex-col">
          <li v-for="c in crashLogs" :key="c.name" class="flex items-center gap-3 border-b border-line-soft py-2 last:border-none">
            <span class="min-w-0 flex-1">
              <span class="block truncate text-[13.5px] text-text">{{ c.name }}</span>
              <span class="block text-[12px] text-faint">{{ c.at ? formatDate(c.at) : '' }} · {{ formatBytes(c.size, locale) }}</span>
            </span>
            <button type="button" class="btn-secondary btn-sm shrink-0" @click="viewCrashLog(c.name)">
              {{ t('admin.crashLogs.view') }}
            </button>
          </li>
        </ul>
        <div v-if="openCrashLog" class="mt-3 rounded-sm border border-line bg-tile p-3">
          <div class="mb-2 flex items-center justify-between gap-3">
            <span class="truncate text-[13px] font-semibold text-text">{{ openCrashLog.name }}</span>
            <button type="button" class="shrink-0 text-[12.5px] text-accent hover:underline" @click="openCrashLog = null">{{ t('admin.crashLogs.close') }}</button>
          </div>
          <pre class="max-h-96 overflow-auto whitespace-pre-wrap wrap-break-word font-mono text-[12px] text-text">{{ openCrashLog.content }}</pre>
        </div>
      </section>
    </template>
  </div>
</template>

<script setup lang="ts">
import TabBar from '@/components/TabBar.vue'
import HubStatusBanner from '@/components/HubStatusBanner.vue'
import { changeText } from '@/lib/changeText'
import { useHubLabel } from '@/composables/useHubLabel'
import { useFriendlyError } from '@/composables/useFriendlyError'
import ErrorText from '@/components/ErrorText.vue'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useAuth } from '@/composables/useAuth'
import { api, ApiError } from '@/api/client'
import BoxNeedsDreamHub from '@/components/BoxNeedsDreamHub.vue'
import Icon from '@/components/Icon.vue'
import ServicesPanel from '@/components/admin/ServicesPanel.vue'
import ScriptsPanel from '@/components/admin/ScriptsPanel.vue'
import TerminalPanel from '@/components/admin/TerminalPanel.vue'
import BoxSettingsPanel from '@/components/boxsettings/BoxSettingsPanel.vue'
import SelfTestPanel from '@/components/system/SelfTestPanel.vue'
import TunerSignalPanel from '@/components/system/TunerSignalPanel.vue'
import { formatBytes, formatMoment } from '@/lib/format'
import { openEventStream } from '@/composables/useEventStream'
import { useNavigationStore } from '@/stores/navigation'
import { useProblem } from '@/composables/useProblem'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import type { ChangeEntry, CrashLog, DeviceInfo, HubStatus, LogEntry, LogLevel, Profile } from '@/api/types'
import { scrollBehavior } from '@/lib/motion'

const { t, te, locale } = useI18n()
const { hubLabel, hubTitle } = useHubLabel()
const { lastFriendly } = useFriendlyError()
const { can } = useAuth()
const route = useRoute()
const router = useRouter()
const navigation = useNavigationStore()
const { describe, describeFix } = useProblem()
const { timeZone } = useDisplayTimeZone()

const item = computed(() => navigation.navigation?.sections.flatMap((s) => s.items).find((i) => i.path === '/device'))

function formatDate(iso: string): string {
  return formatMoment(new Date(iso), 'dateTimeSeconds', locale.value, timeZone.value)
}

const boxSettingsAvailable = ref(false)
async function checkBoxSettings() {
  try {
    boxSettingsAvailable.value = (await api.boxSettings.overview()).available
  } catch {
    boxSettingsAvailable.value = false
  }
  if (!boxSettingsAvailable.value && tab.value === 'boxsettings') tab.value = 'overview'
}

type Tab = 'overview' | 'diagnostics' | 'boxsettings' | 'admin' | 'advanced'
const tabItems = computed(() => {
  const list = [
    { id: 'overview', label: t('system.tabs.overview') },
    { id: 'diagnostics', label: t('diagnostics.title') },
  ]
  // Box settings exist only where the box offers them to change (VTi and other
  // OpenWebif boxes); on a Dreambox the tab would only say it cannot be done.
  if (boxSettingsAvailable.value) list.push({ id: 'boxsettings', label: t('system.tabs.boxsettings') })
  // The admin tabs only exist on a box that runs DreamHub.
  if (navigation.isFull) list.push({ id: 'admin', label: t('admin.tabs.admin') }, { id: 'advanced', label: t('admin.tabs.advanced') })
  return list
})
const tab = ref<Tab>(
  route.query.tab === 'diagnostics'
    ? 'diagnostics'
    : route.query.tab === 'boxsettings'
      ? 'boxsettings'
      : route.query.tab === 'advanced'
        ? 'advanced'
        : route.query.tab === 'admin' || typeof route.query.logUnit === 'string'
          ? 'admin'
          : 'overview',
)
watch(tab, (t) => router.replace({ query: { ...route.query, tab: t === 'overview' ? undefined : t } }))
// A Basic box has no administration (it needs DreamHub on that box).
watch(
  () => navigation.isFull,
  (full) => {
    if (!full && (tab.value === 'admin' || tab.value === 'advanced')) tab.value = 'overview'
  },
  { immediate: true },
)

// --- overview (ex-SystemHubView) ---------------------------------------------

const device = ref<DeviceInfo | null>(null)
const deviceRows = computed(() => {
  const d = device.value
  if (!d) return []
  const tuners = d.frontends.map((f) => f.model.trim()).filter(Boolean)
  return [
    { label: t('system.device.model'), value: `Dreambox ${d.deviceName}` },
    { label: t('system.device.imageLabel'), value: d.imageVersion },
    { label: 'Enigma2', value: d.enigmaVersion },
    { label: 'WebControl', value: d.webifVersion },
    { label: t('system.device.tuners', { count: d.frontends.length }, d.frontends.length), value: tuners.join(', ') || '—' },
  ]
})
const changes = ref<ChangeEntry[]>([])
const changesLimit = ref(50)
// A search result (?changes=) opens the change log already filtered.
const filter = ref(typeof route.query.changes === 'string' ? route.query.changes : '')
watch(
  () => route.query.changes,
  (q) => {
    if (typeof q === 'string') {
      filter.value = q
      tab.value = 'overview'
    }
  },
)
const loading = ref(true)
const loadFailed = ref(false)

// A full page: older entries may exist on the box.
const moreOnBox = computed(() => changes.value.length >= changesLimit.value)
const filteredChanges = computed(() => {
  const q = filter.value.trim().toLowerCase()
  if (!q) return changes.value
  return changes.value.filter((c) => changeText(c.summary, t, te).toLowerCase().includes(q) || c.summary.toLowerCase().includes(q) || c.action.toLowerCase().includes(q))
})

// Whose changes: everyone's (-1), a profile's, or the system's own (0) —
// the profile choice only shows once there's more than one profile.
const profiles = ref<Profile[]>([])
const byUser = ref(-1)
void api.profiles
  .list()
  .then((r) => (profiles.value = r.profiles))
  .catch(() => {})

const changesFailed = ref(false)
const changesLoading = ref(false)
// Only the newest read may set rows, failure and loading, and only for the profile
// and page size it was asked for (W50).
let changesSeq = 0
// Whose rows are on screen: another profile's rows are not shown under this one's name.
let changesOf = -1
// true: answered, false: failed, undefined: a newer read replaced this one.
async function loadChanges(): Promise<boolean | undefined> {
  const mine = ++changesSeq
  const user = byUser.value
  const limit = changesLimit.value
  if (user !== changesOf) changes.value = []
  changesFailed.value = false
  changesLoading.value = true
  try {
    const res = await api.changes(limit, user)
    if (mine !== changesSeq) return undefined
    changes.value = res.changes
    changesOf = user
    return true
  } catch {
    if (mine !== changesSeq) return undefined
    changesFailed.value = true
    return false
  } finally {
    if (mine === changesSeq) changesLoading.value = false
  }
}

// Another profile starts from the first page again.
function changeProfile() {
  changesLimit.value = 50
  void loadChanges()
}

async function loadMoreChanges() {
  const before = changesLimit.value
  changesLimit.value += 50
  if ((await loadChanges()) === false) changesLimit.value = before
}

async function loadDevice() {
  loading.value = true
  loadFailed.value = false
  try {
    device.value = await api.deviceInfo()
  } catch {
    loadFailed.value = true
  } finally {
    loading.value = false
  }
}

// --- diagnostics (ex-SystemHubView) ------------------------------------------

const diagHubs = ref<HubStatus[]>([])
const diagLoading = ref(true)
const diagLoadFailed = ref(false)
const diagLoaded = ref(false)

const diagGroups = computed(() => [
  { key: 'unavailable', hubs: diagHubs.value.filter((h) => h.enabled && h.status === 'unavailable') },
  { key: 'degraded', hubs: diagHubs.value.filter((h) => h.enabled && h.status === 'degraded') },
  { key: 'disabled', hubs: diagHubs.value.filter((h) => !h.enabled) },
  { key: 'available', hubs: diagHubs.value.filter((h) => h.enabled && h.status === 'available') },
])

// Marked as loaded only after a success, so coming back to the tab asks again
// after a failure; one request at a time (W28).
let diagBusy = false
async function loadDiagnostics() {
  if (diagLoaded.value || diagBusy) return
  diagBusy = true
  diagLoading.value = true
  diagLoadFailed.value = false
  try {
    const res = await api.hubs()
    diagHubs.value = res.hubs
    diagLoaded.value = true
  } catch {
    diagLoadFailed.value = true
  } finally {
    diagLoading.value = false
    diagBusy = false
  }
}

watch(tab, (t) => { if (t === 'diagnostics') loadDiagnostics() }, { immediate: true })

// --- administration (ex-AdminHubView) ----------------------------------------

const level = ref<LogLevel | null>(null)
const levelBusy = ref(false)

async function setLevel(l: 'info' | 'debug') {
  levelBusy.value = true
  try {
    level.value = await api.admin.logLevel.set(l, l === 'debug' ? 60 : undefined)
  } finally {
    levelBusy.value = false
  }
}

const logLevels = ['emerg', 'alert', 'crit', 'err', 'warning', 'notice', 'info', 'debug'] as const
// AppsHub links here with ?logUnit=docker to open straight at the
// Docker daemon's own journald entries — Docker-the-service's health
// reuses this exact viewer rather than a separate one
// (docs/APPSHUB_PLAN.md, "Logs: two tiers").
const logUnit = ref(typeof route.query.logUnit === 'string' ? route.query.logUnit : '')
const logLevelFilter = ref('')
const logText = ref('')
const logs = ref<LogEntry[]>([])
const logsLoading = ref(false)
const logsError = ref('')

async function loadLogs() {
  logsLoading.value = true
  logsError.value = ''
  try {
    const res = await api.admin.logs({ unit: logUnit.value, level: logLevelFilter.value, text: logText.value })
    logs.value = res.entries
  } catch (err) {
    const code = err instanceof ApiError ? err.code : 'network_error'
    logsError.value = t(`error.admin.${code}`) !== `error.admin.${code}` ? t(`error.admin.${code}`) : lastFriendly().text
  } finally {
    logsLoading.value = false
  }
}

// Live tail (SSE, see backend's handleEventsStream doc comment for why not
// a real WebSocket). Starts from the current snapshot so switching it on
// doesn't lose what's already on screen, then appends each new line as the
// stream pushes it.
const live = ref(false)
let stopStream: (() => void) | null = null

function toggleLive() {
  if (live.value) {
    stopLive()
  } else {
    startLive()
  }
}

function startLive() {
  stopStream?.()
  live.value = true
  logsError.value = ''
  const path = api.admin.logsStreamPath({ unit: logUnit.value, level: logLevelFilter.value, text: logText.value })
  stopStream = openEventStream(path, (e) => {
    if (e.event !== 'log') return
    try {
      logs.value = [...logs.value, JSON.parse(e.data) as LogEntry]
    } catch {
      // Malformed push — skip it, the rest of the tail keeps working.
    }
  })
}

function stopLive() {
  live.value = false
  stopStream?.()
  stopStream = null
}

// A service's "Logs": filter the viewer to that unit, switch to the
// Administration tab and bring the log section into view.
const logsSection = ref<HTMLElement | null>(null)
function showLogsFor(unit: string) {
  tab.value = 'admin'
  logUnit.value = unit
  onFilterChange()
  logsSection.value?.scrollIntoView({ behavior: scrollBehavior(), block: 'start' })
}

function onFilterChange() {
  if (live.value) {
    startLive() // re-subscribe with the new filters
  } else {
    void loadLogs()
  }
}

onUnmounted(stopLive)

const crashLogs = ref<CrashLog[]>([])
const openCrashLog = ref<{ name: string; content: string } | null>(null)

async function viewCrashLog(name: string) {
  openCrashLog.value = await api.admin.crashLog(name)
}

onMounted(async () => {
  void checkBoxSettings()
  await Promise.all([loadDevice(), loadChanges()])
  // Administration needs DreamHub on the box itself; a Basic box answers
  // 409 and the tab is hidden, so there is nothing to load. A fresh page load
  // may get here before the navigation (and with it the box tier) is known.
  if (!navigation.navigation) await navigation.load()
  if (!navigation.isFull) return
  try {
    const [levelRes, crashRes] = await Promise.all([api.admin.logLevel.get(), api.admin.crashLogs()])
    level.value = levelRes
    crashLogs.value = crashRes.logs
  } catch {
    return
  }
  await loadLogs()
})
</script>
