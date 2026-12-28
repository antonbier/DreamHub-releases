<!--
  "Make a marker" in the TimerHub (docs/PLAN_LIBRARY_UX3.md, V2): search a
  series with SerienRecorder's own search, preview, confirm, read back. Nothing
  is searched until a person types two letters; a search asks the plugin's
  internet server inside enigma2 (ARCHITECTURE.md, "searchseries"), so it waits
  for a pause in the typing. The marker is made with the plugin's defaults (all
  seasons, all channels); the plan says so.
-->
<template>
  <section v-if="visible" :class="inline ? '' : 'mt-5 rounded-sm border border-line bg-tile p-4'" data-testid="marker-make">
    <div v-if="!inline" class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h2 class="text-[14px] font-semibold text-text">{{ t('series.make.title') }}</h2>
        <p class="mt-0.5 text-[12.5px] text-muted">{{ t('series.make.body') }}</p>
      </div>
      <button v-if="!open" type="button" class="btn-secondary" data-testid="marker-make-open" @click="open = true">{{ t('series.make.open') }}</button>
    </div>
    <div v-if="open" :class="inline ? '' : 'mt-3'">
      <label class="block text-[13px] text-muted" :class="{ 'sr-only': inline }" for="marker-make-q">{{ t('series.make.label') }}</label>
      <input
        id="marker-make-q"
        v-model="q"
        type="search"
        autocomplete="off"
        class="mt-1 w-full max-w-[420px] rounded-md border border-line bg-bg px-3 py-2 text-[14px]"
        :placeholder="t('series.make.placeholder')"
        data-testid="marker-make-q"
      />
      <p v-if="!writable && searched" class="mt-2 text-[13px] text-warn" role="status" data-testid="marker-make-readonly">{{ t('series.make.readonly') }}</p>
      <p v-if="searching" class="mt-3 text-[13.5px] text-muted" role="status">{{ t('common.loading') }}</p>
      <p v-else-if="failed" class="mt-3 text-[13.5px] text-warn" role="status" data-testid="marker-make-failed">{{ t('series.make.failed') }}</p>
      <p v-else-if="searched && !stale && hits.length === 0" class="mt-3 text-[13.5px] text-muted" role="status" data-testid="marker-make-none">{{ t('series.make.none', { query: q.trim().slice(0, 60) }) }}</p>
      <ul v-if="hits.length" class="mt-3 flex flex-col" :class="{ 'opacity-50': stale }" :aria-busy="stale" data-testid="marker-make-hits">
        <li v-for="h in shown" :key="h.fsid" class="flex items-center gap-3 border-b border-line-soft py-2 last:border-none">
          <span class="min-w-0 flex-1">
            <span class="block truncate text-[14px] text-text">{{ h.name }}</span>
            <span class="block truncate text-[12.5px] text-muted">{{ [h.info, h.subtitle].filter(Boolean).join(' · ') }}</span>
          </span>
          <span v-if="h.marker" class="shrink-0 text-[12.5px] text-faint" :data-testid="`marker-make-has-${h.fsid}`">
            {{ h.marker === 1 ? t('series.make.tracked') : t('series.make.paused') }}
          </span>
          <button
            v-else-if="writable"
            type="button"
            class="btn-secondary shrink-0"
            :disabled="planning || stale"
            :data-testid="`marker-make-${h.fsid}`"
            @click="choose(h)"
          >
            {{ t('series.make.button') }}
          </button>
        </li>
      </ul>
      <div v-if="(hits.length > limit || next > 0) && !searching && !stale" class="mt-3">
        <button type="button" class="btn-secondary" data-testid="marker-make-more" @click="more">{{ t('library.grid.more') }}</button>
      </div>
    </div>
    <p v-if="notice" class="mt-3 text-[13.5px] text-ok" role="status" data-testid="marker-make-notice">{{ notice }}</p>
    <div v-if="target && !plan && choosing" class="mt-3 max-w-[60ch] rounded-sm border border-line-soft bg-field p-3" data-testid="marker-make-options">
      <p class="text-[13.5px] text-text">{{ t('series.make.optionsTitle', { name: target.name, info: target.info }) }}</p>
      <SeasonPicker v-model="seasons" class="mt-3" />
      <ChannelPicker v-model="channels" :channels="channelNames" class="mt-3" />
      <p v-if="planError" class="mt-3 text-[13.5px] text-warn" role="alert" data-testid="marker-make-error">{{ planError }}</p>
      <div class="mt-3 flex justify-end gap-2">
        <button type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-bg" @click="cancel">{{ t('plan.cancel') }}</button>
        <button type="button" class="rounded-sm bg-accent px-3 py-1.5 text-[13px] font-semibold text-bg disabled:opacity-60" :disabled="planning" data-testid="marker-make-preview" @click="preview(target)">{{ t('series.make.previewButton') }}</button>
      </div>
    </div>
    <div v-else-if="target" class="mt-3 max-w-[60ch]" data-testid="marker-make-plan">
      <div v-if="partial" class="mb-2 rounded-sm border border-warn px-3 py-2 text-[13px] text-warn" role="alert" data-testid="marker-make-partial">
        {{ partial.message }}
        <button type="button" class="ms-2 text-accent hover:underline" data-testid="marker-make-delete" @click="previewDelete">{{ t('series.make.deleteMarker') }}</button>
      </div>
      <PlanPreview v-if="plan" :plan="plan" :confirm-label="t('series.make.confirm')" :busy="applying" :error="planError" @confirm="apply" @cancel="cancel">
        <p>{{ deleting ? t('series.make.deletePreview', { name: target.name }) : t('series.make.preview', { name: target.name, info: target.info }) }}</p>
        <p v-if="!deleting" class="mt-1 text-[13px] text-muted" data-testid="marker-make-summary">{{ t('series.make.summary', { seasons: seasonText, channels: channelText }) }}</p>
      </PlanPreview>
      <p v-else-if="planError" class="text-[13.5px] text-warn" role="alert" data-testid="marker-make-error">{{ planError }}</p>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import PlanPreview from '@/components/PlanPreview.vue'
import SeasonPicker from './SeasonPicker.vue'
import ChannelPicker from './ChannelPicker.vue'
import { useAuth } from '@/composables/useAuth'
import { usePlanError } from '@/composables/usePlanError'
import type { Plan, SeasonChoice, SeriesSearchHit } from '@/api/types'

// `inline`: the Series tab's search field at the top — no card, no title, no
// "Search a series" button; the field is there from the start.
const props = defineProps<{ inline?: boolean; initialQuery?: string }>()
const emit = defineEmits<{ created: [] }>()
const { t } = useI18n()
const { can } = useAuth()
const { planErrorMessage } = usePlanError()

const open = ref(!!props.inline)
const q = ref(props.initialQuery ?? '')
const hits = ref<SeriesSearchHit[]>([])
const next = ref(0)
const writable = ref(true)
// The plugin answers a whole search at once (dozens for a common word); eight show, the rest on request.
const PAGE = 8
const limit = ref(PAGE)
const shown = computed(() => hits.value.slice(0, limit.value))
const searching = ref(false)
const stale = ref(false) // hits on screen belong to an older text
const searched = ref(false)
const failed = ref(false)
let seq = 0
let timer: ReturnType<typeof setTimeout> | undefined

// Only a person who may plan timers sees it.
const visible = computed(() => can('timers.plan'))

function more() {
  if (hits.value.length > limit.value) limit.value += PAGE
  else void search(next.value)
}

async function search(start: number) {
  const mine = ++seq
  const text = q.value.trim()
  searching.value = true
  failed.value = false
  try {
    const r = await api.library.markerSearch(text, start)
    if (mine !== seq) return
    writable.value = r.writable
    failed.value = !r.available
    if (start === 0) limit.value = PAGE
    hits.value = start > 0 ? [...hits.value, ...r.hits] : r.hits
    next.value = r.next
    searched.value = true
  } catch {
    if (mine !== seq) return
    failed.value = true
    searched.value = true
    if (start === 0) hits.value = []
  } finally {
    if (mine === seq) {
      searching.value = false
      stale.value = false
    }
  }
}

watch(q, (v) => {
  clearTimeout(timer)
  notice.value = ''
  seq++ // an answer to an older text is dropped
  // The hits on screen answer the previous text until the new answer is in.
  stale.value = v.trim().length >= 2
  if (v.trim().length < 2) {
    hits.value = []
    next.value = 0
    searched.value = false
    failed.value = false
    searching.value = false
    return
  }
  timer = setTimeout(() => void search(0), 450)
})
onMounted(() => {
  if (q.value.trim().length >= 2) timer = setTimeout(() => void search(0), 0)
})
onBeforeUnmount(() => clearTimeout(timer))

// The preview and the confirmation (nothing is made before it).
const target = ref<SeriesSearchHit | null>(null)
const plan = ref<Plan | null>(null)
const planning = ref(false)
const applying = ref(false)
const planError = ref('')
const notice = ref('')

// Step one: which seasons and channels (the plugin's defaults are all of them).
const choosing = ref(false)
const seasons = ref<SeasonChoice>({ mode: 'all' })
const channels = ref<string[]>([])
const channelNames = ref<string[]>([])
const partial = ref<{ message: string } | null>(null)
const deleting = ref(false)

const seasonText = computed(() => {
  const s = seasons.value
  if (s.mode === 'from') return s.episode ? t('series.seasons.summaryFromEpisode', { n: s.from, e: s.episode }) : t('series.seasons.summaryFrom', { n: s.from })
  return t(`series.seasons.${s.mode}`)
})
const channelText = computed(() => (channels.value.length ? channels.value.join(', ') : t('series.channels.all')))

async function choose(h: SeriesSearchHit) {
  notice.value = ''
  planError.value = ''
  partial.value = null
  plan.value = null
  target.value = h
  seasons.value = { mode: 'all' }
  channels.value = []
  choosing.value = true
  if (channelNames.value.length === 0) {
    try {
      channelNames.value = (await api.library.markerChannels()).channels
    } catch {
      // The pick then offers nothing; "all channels" still works.
    }
  }
}

async function preview(h: SeriesSearchHit) {
  planError.value = ''
  plan.value = null
  deleting.value = false
  planning.value = true
  try {
    const body: Parameters<typeof api.library.markerCreatePlan>[0] = { fsid: h.fsid, wlid: h.wlid, name: h.name, info: h.info }
    if (seasons.value.mode !== 'all') body.seasons = seasons.value
    if (channels.value.length) body.channels = channels.value
    plan.value = (await api.library.markerCreatePlan(body)).plan
    choosing.value = false
  } catch (err) {
    planError.value = planErrorMessage(err)
  } finally {
    planning.value = false
  }
}

// A marker made only half (created, the second call failed): delete it again.
async function previewDelete() {
  if (!target.value) return
  planError.value = ''
  planning.value = true
  try {
    plan.value = (await api.library.markerRemovePlan(target.value.fsid, true)).plan
    deleting.value = true
    partial.value = null
  } catch (err) {
    planError.value = planErrorMessage(err)
  } finally {
    planning.value = false
  }
}
function cancel() {
  target.value = null
  plan.value = null
  planError.value = ''
  choosing.value = false
  partial.value = null
  deleting.value = false
}
async function apply() {
  if (!plan.value || !target.value) return
  const h = target.value
  applying.value = true
  planError.value = ''
  try {
    await api.plans.apply(plan.value.id)
    plan.value = null
    target.value = null
    if (deleting.value) {
      deleting.value = false
      notice.value = t('series.make.deleted', { name: h.name })
      hits.value = hits.value.map((x) => (x.fsid === h.fsid ? { ...x, marker: 0 } : x))
    } else {
      notice.value = t('series.make.done', { name: h.name })
      hits.value = hits.value.map((x) => (x.fsid === h.fsid ? { ...x, marker: 1 } : x))
    }
    emit('created')
  } catch (err) {
    if (err instanceof ApiError && err.code === 'library_marker_partial') {
      // The marker exists; say so, and offer to delete it.
      plan.value = null
      partial.value = { message: planErrorMessage(err) }
      hits.value = hits.value.map((x) => (x.fsid === h.fsid ? { ...x, marker: 1 } : x))
      emit('created')
    } else {
      planError.value = planErrorMessage(err)
    }
  } finally {
    applying.value = false
  }
}
</script>
