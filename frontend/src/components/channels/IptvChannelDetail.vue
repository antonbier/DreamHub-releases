<!--
  The detail panel of an internet channel (docs/archive/IPTV_PLAN.md, "The detail
  panel"): its programme for a day with a strip for the week, play, star and
  folder, and which guide the programme comes from, with the match by hand.
  A side panel that leaves the list usable; Escape or the close button
  closes it. There is no "Record" — an internet stream has no tuner.
  The guide files are DreamHub's own cache of the XMLTV addresses set up in
  Netcast; "updated … ago" says how old it is, and the button loads it again.
-->
<template>
  <div
    class="fixed inset-y-0 end-0 z-30 flex w-[26rem] max-w-full flex-col border-s border-line bg-side shadow-lg"
    role="dialog"
    :aria-label="t('iptv.detail.title', { name: row.c.name })"
    @keydown.esc.prevent.stop="emit('close')"
  >
    <div class="flex items-start gap-3 border-b border-line px-4 py-3">
      <span class="block h-10 w-16 shrink-0 overflow-hidden rounded-sm bg-tile-2"><NetcastLogo :token="row.token" :id="row.c.id" :name="row.c.name" :has-logo="true" /></span>
      <div class="min-w-0 grow">
        <h2 class="truncate text-[16px] font-semibold text-text">{{ row.c.name }}</h2>
        <p class="truncate text-[12.5px] text-faint">{{ [others > 0 ? t('iptv.sheet.fromSources', { n: others + 1 }) : row.source, row.c.group].filter(Boolean).join(' · ') }}</p>
      </div>
      <button ref="closeEl" type="button" class="shrink-0 rounded-sm p-1.5 text-muted hover:bg-tile-2" :aria-label="t('iptv.detail.close')" :title="t('iptv.detail.close')" @click="emit('close')"><Icon name="close" :size="16" /></button>
    </div>

    <div class="flex flex-wrap items-center gap-2 border-b border-line px-4 py-2.5">
      <button v-if="canPlay" type="button" class="rounded-sm bg-accent px-3 py-1.5 text-[14px] font-semibold text-bg hover:opacity-90 disabled:opacity-60" :disabled="busy" @click="emit('play')">
        {{ playing ? t('netcast.nowPlaying') : t('iptv.detail.play') }}
      </button>
      <button v-if="canWatch" type="button" class="rounded-sm border border-line px-3 py-1.5 text-[14px] text-text hover:bg-tile-2" :aria-pressed="watching" data-test="watch-here" @click="watching = !watching">{{ t('iptv.watch.button') }}</button>
      <button v-if="!limited" type="button" class="inline-flex items-center gap-1.5 rounded-sm border border-line px-3 py-1.5 text-[14px] hover:bg-tile-2" :class="favourite ? 'text-accent' : 'text-text'" :aria-pressed="favourite" @click="emit('favourite')">
        <Icon :name="favourite ? 'star-filled' : 'star'" :size="15" />{{ t(favourite ? 'iptv.detail.starred' : 'iptv.detail.star') }}
      </button>
      <button v-if="!limited" type="button" class="rounded-sm border border-line px-3 py-1.5 text-[14px] text-text hover:bg-tile-2" aria-haspopup="menu" @click="emit('menu', $event.currentTarget as HTMLElement)">{{ t('iptv.detail.folder') }}</button>
    </div>

    <IptvWatchPlayer
      v-if="watching && canWatch"
      :provider="row.provider"
      :channel="row.c.ref ?? ''"
      :name="row.c.name"
      :can-play="canPlay"
      :busy="busy"
      @close="watching = false"
      @tv="emit('play')"
    />

    <div class="flex border-b border-line px-2" role="tablist" :aria-label="t('iptv.sheet.tabs')">
      <button
        v-for="x in TABS"
        :id="`${tabsId}-${x}`"
        :key="x"
        type="button"
        role="tab"
        class="border-b-2 px-3 py-2 text-[14px]"
        :class="tab === x ? 'border-accent font-semibold text-text' : 'border-transparent text-muted hover:text-text'"
        :aria-selected="tab === x"
        :aria-controls="`${tabsId}-panel`"
        :tabindex="tab === x ? 0 : -1"
        @click="tab = x"
        @keydown.right.prevent="tab = 'properties'"
        @keydown.left.prevent="tab = 'programme'"
      >{{ t(`iptv.sheet.tab.${x}`) }}</button>
    </div>

    <div v-if="tab === 'properties'" :id="`${tabsId}-panel`" role="tabpanel" :aria-labelledby="`${tabsId}-properties`" class="min-h-0 grow overflow-y-auto px-4 py-3">
      <IptvChannelProperties
        :row="row"
        :sources="sources"
        :loading="sourcesLoading"
        :split="split"
        :guide-name="data?.source?.name ?? ''"
        :has-programme="all.length > 0 || !!data?.fromBox"
        :guide-ready="data !== null || failed"
        :by-hand="!!data?.manual"
        :can-play="canPlay"
        :can-manage="canManage"
        :can-change-guide="canChange"
        :can-hide="canHide"
        :can-make="!limited"
        :error="splitError"
        @split="setSplit"
        @change-guide="changeGuide"
        @hide="emit('hide')"
        @bouquet="emit('bouquet')"
        @bouquet-changed="emit('bouquetChanged')"
      />
    </div>

    <div v-else :id="`${tabsId}-panel`" role="tabpanel" :aria-labelledby="`${tabsId}-programme`" class="min-h-0 grow overflow-y-auto px-4 py-3">
      <p v-if="gone" class="text-[13.5px] text-warn" role="alert">{{ t('netcast.gone') }}</p>
      <p v-else-if="failed" class="text-[13.5px] text-warn" role="alert">{{ t('iptv.detail.failed') }}</p>
      <p v-else-if="!data" class="text-[13.5px] text-muted" role="status">{{ t('iptv.detail.loading') }}</p>
      <template v-else>
        <!-- the week -->
        <div v-if="all.length > 0" class="mb-3 flex gap-1 overflow-x-auto pb-1" role="group" :aria-label="t('iptv.detail.days')">
          <button
            v-for="d in days"
            :key="d.key"
            type="button"
            class="flex min-w-[3.25rem] shrink-0 flex-col items-center rounded-sm border px-2 py-1 text-[12px] leading-tight"
            :class="d.key === day ? 'border-accent text-text' : d.has ? 'border-line text-muted hover:bg-tile-2' : 'border-line-soft text-faint hover:bg-tile-2'"
            :aria-pressed="d.key === day"
            @click="day = d.key"
          >
            <span>{{ d.label.weekday }}</span>
            <span class="tabular-nums">{{ d.label.date }}</span>
          </button>
        </div>

        <!-- the day -->
        <ul v-if="all.length > 0 && dayList.length > 0" class="space-y-0.5">
          <li
            v-for="p in dayList"
            :key="p.start"
            class="flex gap-3 rounded-sm px-2 py-1.5 text-[13.5px]"
            :class="isRunning(p) ? 'border-s-2 border-onair bg-tile' : ''"
            :aria-current="isRunning(p) ? 'true' : undefined"
          >
            <span class="w-14 shrink-0 tabular-nums text-faint">{{ clock(p.start) }}</span>
            <span class="min-w-0 grow">
              <span class="text-text">{{ p.title }}</span>
              <span v-if="isRunning(p)" class="ms-2 rounded-sm bg-onair px-1 text-[10.5px] font-semibold text-bg">{{ t('iptv.detail.now') }}</span>
            </span>
          </li>
        </ul>
        <p v-else-if="all.length > 0" class="text-[13.5px] text-muted">{{ t('iptv.detail.nothingOnDay') }}</p>

        <!-- no programme at all -->
        <template v-else>
          <p class="text-[13.5px] text-text">{{ t('iptv.detail.none') }}</p>
          <p v-if="data.loading" class="mt-1 text-[12.5px] text-muted" role="status">{{ t('iptv.detail.guideLoading') }}</p>
          <p v-else-if="data.sources === 0" class="mt-1 text-[12.5px] text-muted">{{ t('iptv.detail.noSources') }}</p>
        </template>
        <p v-if="data.fromBox" class="mt-2 text-[12.5px] text-muted">{{ t('iptv.detail.fromBox') }}</p>

        <!-- which guide, and the match by hand -->
        <section class="mt-4 border-t border-line pt-3" :aria-label="t('iptv.detail.guideSection')">
          <p v-if="data.source" class="text-[13px] text-muted">
            {{ t('iptv.detail.guideFrom', { name: data.source.name }) }}
            <span v-if="data.manual" class="text-faint">· {{ t('iptv.detail.byHand') }}</span>
            <button v-if="canChange" type="button" class="ms-1 text-accent hover:underline" :aria-expanded="matching" @click="matching = !matching">{{ t('iptv.detail.change') }}</button>
          </p>
          <p v-else-if="canChange && data.sources > 0" class="text-[13px] text-muted">
            <button type="button" class="text-accent hover:underline" :aria-expanded="matching" @click="matching = !matching">{{ t('iptv.detail.choose') }}</button>
          </p>
          <p v-else-if="!data.canMatch && data.sources > 0" class="text-[12.5px] text-faint">{{ t('iptv.detail.cannotMatch') }}</p>

          <div v-if="matching" class="mt-2 rounded-sm border border-line p-2">
            <label class="block text-[12.5px] text-muted" :for="searchId">{{ t('iptv.detail.searchLabel') }}</label>
            <input :id="searchId" v-model="query" type="search" class="mt-1 w-full rounded-sm border border-line bg-field px-2 py-1 text-[14px]" maxlength="100" autocomplete="off" />
            <p v-if="searching" class="mt-2 text-[12.5px] text-muted" role="status">{{ t('iptv.detail.searching') }}</p>
            <p v-else-if="candidates.length === 0 && query.trim() !== ''" class="mt-2 text-[12.5px] text-muted">{{ t('iptv.detail.noCandidates') }}</p>
            <ul v-if="candidates.length > 0" class="mt-2 max-h-56 space-y-0.5 overflow-y-auto">
              <li v-for="c in candidates" :key="c.source + c.channel">
                <button type="button" class="block w-full rounded-sm px-2 py-1.5 text-start hover:bg-tile-2" :disabled="saving" @click="pick(c)">
                  <span class="block truncate text-[13.5px] text-text">{{ c.name }} <span class="text-faint">· {{ c.sourceName }}</span></span>
                  <span class="block truncate text-[12px] text-faint">{{ c.now ? t('iptv.detail.candidateNow', { title: c.now.title }) : t('iptv.detail.candidateIdle') }}</span>
                </button>
              </li>
            </ul>
            <button v-if="data.manual" type="button" class="mt-2 rounded-sm border border-line px-2 py-1 text-[13px] hover:bg-tile-2" :disabled="saving" @click="forget">{{ t('iptv.detail.useAuto') }}</button>
            <p v-if="matchError" class="mt-2 text-[12.5px] text-warn" role="alert">{{ matchError }}</p>
          </div>

          <p v-if="data.source?.updatedAt" class="mt-2 flex flex-wrap items-center gap-x-2 text-[12px] text-faint">
            <span>{{ t('iptv.detail.updated', { when: ago(data.source.updatedAt) }) }}</span>
            <button type="button" class="text-accent hover:underline disabled:opacity-60" :disabled="refreshing" @click="reload">{{ refreshing ? t('iptv.detail.reloading') : t('iptv.detail.reload') }}</button>
          </p>
        </section>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import Icon from '@/components/Icon.vue'
import IptvChannelProperties from '@/components/channels/IptvChannelProperties.vue'
import IptvWatchPlayer from '@/components/channels/IptvWatchPlayer.vue'
import NetcastLogo from '@/components/channels/NetcastLogo.vue'
import type { NetcastRow } from '@/components/channels/NetcastTile.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { usePlanError } from '@/composables/usePlanError'
import { formatMoment } from '@/lib/format'
import { agoParts, dayKey, dayLabel, dayStrip, daysWithProgrammes, programmesOn } from '@/lib/iptvGuideDays'
import type { IptvChannelGuide, IptvChannelSource, IptvGuideCandidate } from '@/api/types'

const WEEK = 7
const POLL_MS = 4000
const POLL_MAX = 8
const SEARCH_MS = 300

const props = defineProps<{
  row: NetcastRow
  favourite: boolean
  playing: boolean
  busy: boolean
  canPlay: boolean
  // May tie the channel to a guide by hand (a box setting: channels.manage).
  canManage: boolean
  // May hide the channel (the page does it for the profile).
  canHide?: boolean
  // Opened from the box's channel list: Play, Programme and Properties, without
  // the IPTV page's own star, folder and bouquet-from-a-selection actions.
  limited?: boolean
  // Start "Watch here" as the sheet opens (from the channel's ⋯ menu).
  watchOnOpen?: boolean
}>()
const emit = defineEmits<{ close: []; play: []; favourite: []; menu: [el: HTMLElement]; hide: []; bouquet: []; bouquetChanged: [] }>()

const { t, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const { planErrorMessage } = usePlanError()

const TABS = ['programme', 'properties'] as const
const tab = ref<(typeof TABS)[number]>('programme')
const tabsId = `iptv-sheet-${Math.random().toString(36).slice(2, 8)}`
const closeEl = ref<HTMLButtonElement | null>(null)
const searchId = `iptv-detail-search-${Math.random().toString(36).slice(2, 8)}`

// Watch here: only for an http(s) stream, and not where the source's stream is
// known to be no kind a browser plays or to lead to the box itself.
const watching = ref(!!props.watchOnOpen)
const canWatch = computed(() => {
  const scheme = props.row.c.scheme
  if (!props.row.c.ref || (scheme !== 'http' && scheme !== 'https')) return false
  if (sourcesLoading.value) return false // the answer says whether the stream can open at all
  const self = sources.value.find((s) => s.provider === props.row.provider && s.channel === props.row.c.ref)
  return !self?.noWeb
})
watch(() => props.row.key, () => { watching.value = !!props.watchOnOpen })

const data = ref<IptvChannelGuide | null>(null)
const failed = ref(false)
const gone = ref(false)
const day = ref('')
const refreshing = ref(false)

const all = computed(() => data.value?.programmes ?? [])
const nowSec = computed(() => data.value?.now ?? Date.now() / 1000)
const days = computed(() => {
  const has = daysWithProgrammes(all.value, timeZone.value)
  return dayStrip(nowSec.value, WEEK, timeZone.value).map((key) => ({ key, has: has.has(key), label: dayLabel(key, locale.value) }))
})
const dayList = computed(() => programmesOn(all.value, day.value, timeZone.value))
const isRunning = (p: { start: number; end: number }) => p.start <= nowSec.value && nowSec.value < p.end
const clock = (s: number) => formatMoment(s * 1000, 'time', locale.value, timeZone.value)
const canChange = computed(() => props.canManage && !!data.value?.canMatch && data.value.sources > 0)

function ago(at: number): string {
  const { value, unit } = agoParts(nowSec.value - at)
  return new Intl.RelativeTimeFormat(locale.value, { numeric: 'auto' }).format(value, unit)
}

// --- loading, and again while the guide files are still being read -------------------------

let run = 0
let timer: ReturnType<typeof setTimeout> | undefined
async function load(tries = 0, until = 0) {
  const mine = ++run
  clearTimeout(timer)
  try {
    const g = await api.netcast.channelGuide(props.row.token, props.row.c.id)
    if (mine !== run) return
    data.value = g
    failed.value = false
    gone.value = false
    if (!day.value || !days.value.some((d) => d.key === day.value)) day.value = dayKey(g.now, timeZone.value)
    // waiting for a file that is being read, or for a reload to come in
    const waiting = g.loading || (until > 0 && (g.source?.updatedAt ?? 0) <= until)
    if (waiting && tries < POLL_MAX) timer = setTimeout(() => void load(tries + 1, until), POLL_MS)
    else refreshing.value = false
  } catch (err) {
    if (mine !== run) return
    refreshing.value = false
    gone.value = err instanceof ApiError && err.code === 'iptv_session_gone'
    failed.value = !gone.value
  }
}

async function reload() {
  refreshing.value = true
  const before = data.value?.source?.updatedAt ?? 0
  try {
    await api.netcast.refreshGuide()
  } catch {
    refreshing.value = false
    return
  }
  void load(0, before)
}

// --- the same channel from other sources ---------------------------------------------------

const sources = ref<IptvChannelSource[]>([])
const sourcesLoading = ref(false)
const split = ref(false)
const splitError = ref('')
const others = computed(() => Math.max(0, sources.value.length - 1))
let sourcesRun = 0
async function loadSources() {
  const mine = ++sourcesRun
  const ref = props.row.c.ref
  if (!ref) {
    sources.value = []
    split.value = false
    return
  }
  sourcesLoading.value = true
  try {
    const res = await api.netcast.channelSources(props.row.provider, ref)
    if (mine !== sourcesRun) return
    sources.value = res.sources
    split.value = res.split
  } catch {
    if (mine === sourcesRun) sources.value = []
  } finally {
    if (mine === sourcesRun) sourcesLoading.value = false
  }
}
// Tell an entry apart from the others (or the channel itself, to join again).
async function setSplit(s: IptvChannelSource | null, on: boolean) {
  const target = s ?? { provider: props.row.provider, channel: props.row.c.ref ?? '' }
  try {
    await api.netcast.splitChannel(target.provider, target.channel, on)
  } catch (err) {
    splitError.value = planErrorMessage(err)
    return
  }
  splitError.value = ''
  await loadSources()
}
function changeGuide() {
  tab.value = 'programme'
  matching.value = true
}

// --- the match by hand ---------------------------------------------------------------------

const matching = ref(false)
const query = ref('')
const candidates = ref<IptvGuideCandidate[]>([])
const searching = ref(false)
const saving = ref(false)
const matchError = ref('')
let searchTimer: ReturnType<typeof setTimeout> | undefined
let searchRun = 0

async function search() {
  const mine = ++searchRun
  if (query.value.trim() === '') {
    candidates.value = []
    searching.value = false
    return
  }
  searching.value = true
  try {
    const res = await api.netcast.searchGuide(props.row.token, props.row.c.id, query.value)
    if (mine === searchRun) candidates.value = res.candidates
  } catch (err) {
    if (mine === searchRun) matchError.value = planErrorMessage(err)
  } finally {
    if (mine === searchRun) searching.value = false
  }
}
watch(query, () => {
  clearTimeout(searchTimer)
  searchTimer = setTimeout(() => void search(), SEARCH_MS)
})
watch(matching, (on) => {
  if (on && query.value === '') query.value = props.row.c.name
  else if (on) void search()
})

async function setMatch(source: string, channel: string) {
  saving.value = true
  matchError.value = ''
  try {
    await api.netcast.matchGuide(props.row.token, props.row.c.id, source, channel)
    matching.value = false
    await load()
  } catch (err) {
    matchError.value = planErrorMessage(err)
  } finally {
    saving.value = false
  }
}
const pick = (c: IptvGuideCandidate) => setMatch(c.source, c.channel)
const forget = () => setMatch('', '')

// A different channel: start over.
watch(
  () => props.row.key,
  () => {
    data.value = null
    day.value = ''
    matching.value = false
    query.value = ''
    candidates.value = []
    matchError.value = ''
    refreshing.value = false
    sources.value = []
    split.value = false
    void load()
    void loadSources()
  },
)

let opener: HTMLElement | null = null
onMounted(() => {
  opener = document.activeElement instanceof HTMLElement ? document.activeElement : null
  closeEl.value?.focus()
  void load()
  void loadSources()
})
onBeforeUnmount(() => {
  run++
  sourcesRun++
  searchRun++
  clearTimeout(timer)
  clearTimeout(searchTimer)
  if (opener && document.contains(opener)) opener.focus()
})
</script>
