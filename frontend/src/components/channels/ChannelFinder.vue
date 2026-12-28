<!--
  "Sender finden" (docs/CHANNEL_PROGRESS.md, R2): the box's whole channel list in one place, the
  old "All channels" and the add panel of the edit mode together. Search and the filters
  (Art, Herkunft, Zugang, Qualität, Empfang, Anbieter, Neu seit dem Suchlauf, In keinem Bouquet),
  tick, then the bar at the bottom: "In Bouquet übernehmen…" asks for the bouquet, shows what
  will change and applies one plan with a backup (POST /api/v1/channels/bouquet/plan). The
  new channels go to the end of the bouquet; one the bouquet already holds is skipped.
  Internet entries are made on the IPTV page (a link at the bottom); they are listed here
  but cannot be ticked. The bar is sticky inside the page's scrolling area, like the one of
  the bouquet editor, and its dialogs open above its buttons.
-->
<template>
  <div class="relative flex flex-1 flex-col" data-test="finder">
    <div class="flex flex-col gap-3">
      <label class="block">
        <span class="sr-only">{{ t('channels.find.search') }}</span>
        <input v-model="f.search" type="search" :placeholder="t('channels.find.search')" class="w-full rounded-sm border border-line bg-field px-3 py-2 text-[15px] text-text" data-test="finder-search" />
      </label>
      <ChannelFilters v-model:kind="f.kind" v-model:origin="f.origin" v-model:access="f.access" :access-unknown="payUnknown" />
      <div class="flex flex-wrap items-center gap-2 text-[13.5px]">
        <label class="flex items-center gap-1.5">
          <span class="text-muted">{{ t('channels.services.quality') }}</span>
          <select v-model="f.quality" class="rounded-sm border border-line bg-field px-2 py-1 text-text" data-test="finder-quality">
            <option value="">{{ t('channels.services.all') }}</option>
            <option value="sd">SD</option>
            <option value="hd">HD</option>
            <option value="uhd">UHD</option>
          </select>
        </label>
        <label v-if="f.origin !== 'iptv' && receptions.length" class="flex min-w-0 max-w-full items-center gap-1.5" data-test="finder-reception-label">
          <span class="text-muted">{{ t('channels.find.satellite') }}</span>
          <select v-model="f.reception" class="min-w-0 max-w-full flex-1 truncate rounded-sm border border-line bg-field px-2 py-1 text-text" data-test="finder-reception">
            <option value="">{{ t('channels.find.anySatellite') }}</option>
            <option v-for="s in receptions" :key="s.key" :value="s.key">{{ satelliteLabel(s.key, s.name) }} ({{ s.count }})</option>
          </select>
        </label>
        <label v-if="f.origin !== 'iptv'" class="flex min-w-0 max-w-full items-center gap-1.5" data-test="finder-provider-label">
          <span class="text-muted">{{ t('channels.find.provider') }}</span>
          <select v-model="f.provider" class="min-w-0 max-w-full flex-1 truncate rounded-sm border border-line bg-field px-2 py-1 text-text" data-test="finder-provider">
            <option value="">{{ t('channels.find.anyProvider') }}</option>
            <option v-for="p in providers" :key="p.key || NO_PROVIDER" :value="p.key || NO_PROVIDER">{{ p.name || t('channels.find.noProvider') }} ({{ p.count }})</option>
          </select>
        </label>
        <button v-for="o in toggles" :key="o.key" type="button" class="rounded-full border px-3 py-1" :class="f[o.key] ? 'border-accent bg-tile-2 text-text' : 'border-line text-muted hover:text-text'" :aria-pressed="f[o.key]" :data-test="`finder-${o.key}`" @click="f[o.key] = !f[o.key]">
          {{ t(o.label) }}
        </button>
      </div>
    </div>

    <p v-if="loading" class="mt-4 text-[14px] text-muted">{{ t('common.loading') }}</p>
    <p v-else-if="failed" class="mt-4 text-[14px] text-muted"><ErrorText /></p>
    <template v-else>
      <p class="mt-3 text-[12.5px] text-faint" aria-live="polite" data-test="finder-count">
        {{ t('channels.find.summary', { n: matches.length }, matches.length) }}
      </p>
      <p v-if="matches.length === 0 && f.origin === 'iptv' && !f.search.trim()" class="mt-2 text-[14px] text-muted" data-test="filter-empty">
        {{ t('channels.filter.emptyIptv') }}
        <RouterLink to="/iptv" class="text-accent hover:underline">{{ t('channels.filter.openIptv') }}</RouterLink>
      </p>
      <ul class="mt-2 flex flex-col pb-4">
        <li v-for="c in shown" :key="c.ref" class="border-b border-line-soft last:border-none" data-test="finder-row">
          <div class="flex min-h-[52px] items-center gap-2 py-2" :class="{ 'opacity-60': c.gone }">
            <input v-if="takeable(c)" type="checkbox" class="h-5 w-5 shrink-0 accent-[var(--accent)]" :checked="ticked.has(c.ref)" :aria-label="t('channels.select.tick', { name: c.name })" data-test="finder-tick" @change="tick(c.ref)" />
            <span v-else class="w-5 shrink-0" aria-hidden="true" />
            <span class="flex w-12 shrink-0 justify-center"><ChannelLogo source="channels" :service-reference="c.ref" :service-name="c.name" :height="22" /></span>
            <span class="min-w-0 flex-1">
              <span class="flex flex-wrap items-center gap-1.5">
                <span class="truncate text-[14.5px] text-text">{{ c.name }}</span>
                <span v-if="c.quality && c.quality !== 'sd'" class="shrink-0 rounded-sm bg-tile-2 px-1 text-[11px] uppercase text-muted">{{ c.quality }}</span>
                <StreamBadge :stream="c.stream" :source="c.source" :vavoo="c.vavoo" />
                <AccessBadges :pay="c.pay" :locked="c.locked" />
                <span v-if="c.new" class="rounded-sm bg-accent px-1.5 text-[11px] font-semibold text-bg">{{ t('channels.find.new') }}</span>
                <span v-if="c.gone" class="text-[12px] text-warn">{{ t('channels.find.gone') }}</span>
              </span>
              <span class="block truncate text-[12.5px] text-muted">
                {{ c.stream ? t('channels.kind.' + c.kind) : c.provider || t('channels.find.noProvider') }}<template v-if="c.satellite && !c.stream"> · {{ satelliteLabel(c.satellite, names[c.satellite]) }}</template><template v-if="twinIds.has(c.ref)"> · <span data-test="finder-twin">{{ idOf(c.ref) }}</span></template> ·
                {{ c.bouquets.length ? t('channels.find.inBouquets', { names: c.bouquets.join(', ') }) : t('channels.find.inNone') }}
              </span>
            </span>
            <button v-if="c.stream" type="button" class="shrink-0 rounded-sm px-2.5 py-1.5 text-[13px] text-accent hover:bg-tile-2" :aria-label="t('channels.stream.detailsNamed', { name: c.name })" @click="emit('details', c)">
              {{ t('channels.stream.details') }}
            </button>
          </div>
        </li>
      </ul>
      <p v-if="matches.length > shown.length" class="mb-3 text-[13px] text-faint">{{ t('channels.find.more', { n: matches.length - shown.length }) }}</p>
      <p class="mb-3 text-[13px] text-muted" data-test="finder-iptv-note">
        {{ t('channels.finder.iptvNote') }}
        <RouterLink to="/iptv" class="text-accent hover:underline">{{ t('channels.filter.openIptv') }}</RouterLink>
      </p>
    </template>

    <!-- The bar at the bottom: what is ticked, and "In Bouquet übernehmen…". -->
    <div class="sticky bottom-0 z-10 -mx-1 mt-auto border-t border-line bg-bg px-1 py-3" role="toolbar" :aria-label="t('channels.finder.bar')" data-test="finder-bar">
      <div v-if="dlg" class="mb-3 max-h-[55vh] overflow-y-auto" data-test="finder-panel">
        <PlanPreview v-if="dlg.plan" :plan="dlg.plan" :confirm-label="t('channels.edit.apply')" :busy="dlg.busy" :error="dlg.error" @confirm="apply" @cancel="dlg = null">
          <p class="mb-1">{{ t('channels.finder.intro', { bouquet: dlg.planned?.name ?? '' }) }}</p>
          <ul class="flex flex-col gap-0.5">
            <li v-for="(c, n) in dlg.plan.changes" :key="n">{{ describeChange(c) }}</li>
          </ul>
          <p v-if="dlg.already" class="mt-2 text-muted">{{ t('channels.finder.already', { n: dlg.already, bouquet: dlg.planned?.name ?? '' }, dlg.already) }}</p>
          <p v-if="dlg.other.length" class="mt-1 text-muted">{{ t('channels.finder.otherKind', { names: nameList(dlg.other) }) }}</p>
          <p class="mt-2 text-[12.5px] text-faint">{{ t('channels.edit.backupNote') }}</p>
        </PlanPreview>
        <div v-else class="rounded-sm border border-line bg-tile p-3 text-[13.5px]" role="group" :aria-label="t('channels.finder.take')" data-test="take-dialog">
          <h3 class="font-semibold text-text">{{ t('channels.finder.takeTitle', { n: picked.length }, picked.length) }}</h3>
          <fieldset v-if="targets.length" class="mt-3 flex flex-col gap-1">
            <legend class="mb-1 text-faint">{{ t('channels.select.dialog.target') }}</legend>
            <label v-for="b in targets" :key="b.ref" class="flex min-h-[40px] items-center gap-2">
              <input v-model="dlg.targetRef" :disabled="dlg.busy" type="radio" name="take-target" :value="b.ref" data-test="take-target" />
              <span class="text-text">{{ b.name }}</span>
              <span class="text-faint">{{ t('channels.select.dialog.entries', { n: b.count }, b.count) }}</span>
            </label>
          </fieldset>
          <p v-else class="mt-3 text-muted" data-test="take-none">{{ t('channels.finder.noTarget') }}</p>
          <p class="mt-3 text-faint">{{ t('channels.finder.note') }}</p>
          <p v-if="dlg.error" class="mt-2 text-warn" role="alert">{{ dlg.error }}</p>
          <div class="mt-3 flex justify-end gap-2">
            <button type="button" class="rounded-sm px-3 py-1.5 text-muted hover:bg-tile-2" @click="dlg = null">{{ t('plan.cancel') }}</button>
            <button type="button" class="btn-primary" :disabled="!dlg.targetRef || dlg.busy" data-test="take-review" @click="review">
              {{ dlg.busy ? t('common.loading') : t('channels.edit.review') }}
            </button>
          </div>
        </div>
      </div>
      <p v-if="note" class="mb-2 text-[13px] text-ok" role="status" data-test="finder-note">{{ note }}</p>
      <div class="flex flex-wrap items-center gap-2 text-[13.5px]">
        <span class="text-text" aria-live="polite" data-test="finder-selected">{{ picked.length ? t('channels.select.count', { n: picked.length }, picked.length) : t('channels.bar.none') }}</span>
        <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2 disabled:opacity-40" :disabled="!takeables.length" data-test="finder-all" @click="ticked = new Set(takeables.map((c) => c.ref))">{{ t('channels.select.all') }}</button>
        <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2 disabled:opacity-40" :disabled="!picked.length" data-test="finder-none" @click="ticked = new Set()">{{ t('channels.select.none') }}</button>
        <button type="button" class="btn-primary ms-auto" :disabled="!picked.length || !!dlg" data-test="take" @click="openTake">{{ t('channels.finder.take') }}</button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import ErrorText from '@/components/ErrorText.vue'
import PlanPreview from '@/components/PlanPreview.vue'
import ChannelLogo from '@/components/guide/ChannelLogo.vue'
import ChannelFilters from './ChannelFilters.vue'
import StreamBadge from './StreamBadge.vue'
import AccessBadges from './AccessBadges.vue'
import { useChannelChange } from './useChannelChange'
import { useSatelliteLabel } from '@/composables/useSatelliteLabel'
import { usePlanError } from '@/composables/usePlanError'
import { api } from '@/api/client'
import { NO_PROVIDER } from '@/lib/serviceList'
import { namesWithMore } from '@/lib/bouquetDraft'
import { type FinderFilters, appendServices, findChannels, symbolsLast, finderProviders, providerKey, noFinderFilters, splitForBouquet, takeable } from '@/lib/finder'
import type { ChannelBouquet, ChannelInfo, ChannelSatellite, Plan } from '@/api/types'

const props = withDefaults(
  defineProps<{ bouquets: ChannelBouquet[]; payUnknown?: boolean; query?: string; satellite?: string; kind?: 'all' | 'tv' | 'radio'; origin?: 'all' | 'tuner' | 'iptv'; restore?: FinderFilters | null }>(),
  { payUnknown: false, query: '', satellite: '', kind: 'all', origin: 'all', restore: null },
)
const emit = defineEmits<{ done: [message: string]; details: [channel: ChannelInfo]; filters: [filters: FinderFilters] }>()
const { t, locale } = useI18n()
const { describeChange } = useChannelChange()
const { planErrorMessage } = usePlanError()
const satelliteLabel = useSatelliteLabel()

const TOGGLES = [
  { key: 'onlyNew', label: 'channels.find.onlyNew' },
  { key: 'onlyUnused', label: 'channels.find.onlyUnused' },
] as const

// "New" means nothing for an internet entry.
const toggles = computed(() => TOGGLES.filter((o) => o.key !== 'onlyNew' || f.origin !== 'iptv'))

// The page keeps the search and the display filters while another tab is open
// (`restore`), so coming back finds them as left (review W22). Ticks and what
// is being edited stay with the finder.
const f = reactive({ ...noFinderFilters(), search: props.query, reception: props.satellite, kind: props.kind, origin: props.origin, ...(props.restore ?? {}) })
watch(f, () => emit('filters', { ...f }), { deep: true })
watch(() => props.query, (q) => (f.search = q))
watch(() => props.satellite, (s) => (f.reception = s))
watch(
  () => [f.kind, f.origin, f.access],
  () => (f.provider = ''),
)

const all = ref<ChannelInfo[]>([])
const receptions = ref<ChannelSatellite[]>([])
const loading = ref(true)
const failed = ref(false)
const names = computed(() => Object.fromEntries(receptions.value.map((s) => [s.key, s.name ?? ''])))

async function load() {
  loading.value = true
  failed.value = false
  try {
    const res = await api.channels.all(true, true)
    all.value = res.channels
    receptions.value = res.satellites ?? []
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}
void load()

const matches = computed(() => symbolsLast(findChannels(all.value, f, locale.value)))
// Two lines with the same name and provider (the box lists "#VAMOS" twice) are told apart by the
// transponder and service numbers of their reference, shown only on those lines.
const idOf = (ref: string) => {
  const p = ref.split(':')
  return p.length > 4 ? `${p[4].toUpperCase()}:${p[3].toUpperCase()}` : ref
}
const twinIds = computed(() => {
  const seen = new Map<string, string[]>()
  for (const c of matches.value) {
    if (c.stream) continue
    const k = `${c.kind}|${c.name.toLocaleLowerCase()}|${providerKey(c.provider ?? '')}`
    seen.set(k, [...(seen.get(k) ?? []), c.ref])
  }
  return new Set([...seen.values()].filter((l) => l.length > 1).flat())
})
const providers = computed(() => finderProviders(all.value, f, locale.value))
// A long list on a phone: the first 200, the rest by narrowing the search.
const shown = computed(() => matches.value.slice(0, 200))
const takeables = computed(() => matches.value.filter(takeable))

// "ATV, ATV 2 and 3 more", as the bar of the bouquet names entries.
function nameList(list: ChannelInfo[]): string {
  const { shown, more } = namesWithMore(list.map((c) => c.name))
  return more ? t('channels.bar.andMore', { names: shown.join(', '), n: more }, more) : shown.join(', ')
}

// --- ticks ----------------------------------------------------------------------
const ticked = ref(new Set<string>())
function tick(ref: string) {
  const next = new Set(ticked.value)
  if (!next.delete(ref)) next.add(ref)
  ticked.value = next
}
// What is ticked and still shown: a filter may have taken a tick away.
const picked = computed(() => takeables.value.filter((c) => ticked.value.has(c.ref)))
watch(matches, () => {
  const keep = new Set(takeables.value.map((c) => c.ref))
  ticked.value = new Set([...ticked.value].filter((r) => keep.has(r)))
})

// --- taking into a bouquet --------------------------------------------------------
interface Dlg {
  targetRef: string
  // What the plan was made for, kept with it: the preview and the result name
  // this bouquet and count, whatever the radios say later (review finding F-029).
  planned?: { ref: string; name: string; added: number }
  busy: boolean
  error: string
  plan: Plan | null
  already: number
  other: ChannelInfo[]
}
const dlg = ref<Dlg | null>(null)
const note = ref('')
// The bouquets that can take the picked channels: of the kind of at least one of them.
const kindsPicked = computed(() => new Set(picked.value.map((c) => c.kind)))
const targets = computed(() => props.bouquets.filter((b) => kindsPicked.value.has(b.kind)))
const target = computed(() => props.bouquets.find((b) => b.ref === dlg.value?.targetRef))

function openTake() {
  note.value = ''
  dlg.value = { targetRef: targets.value[0]?.ref ?? '', busy: false, error: '', plan: null, already: 0, other: [] }
}

async function review() {
  const d = dlg.value
  const to = target.value
  if (!d || !to) return
  d.busy = true
  d.error = ''
  try {
    const split = splitForBouquet(picked.value, to.kind)
    const read = await api.channels.bouquet(to.ref)
    const current = read.entries.map((e) => ({ ref: e.ref, name: e.name, marker: e.marker }))
    const next = appendServices(current, split.fit)
    d.already = next.already
    d.other = split.other
    if (next.added === 0) {
      d.error = t('channels.finder.nothingNew', { bouquet: to.name })
      return
    }
    d.plan = (await api.channels.planBouquet(to.ref, to.kind, next.entries, read.revision)).plan
    d.planned = { ref: to.ref, name: to.name, added: next.added }
  } catch (err) {
    d.error = planErrorMessage(err)
  } finally {
    d.busy = false
  }
}

async function apply() {
  const d = dlg.value
  const to = d?.planned
  if (!d?.plan || !to) return
  d.busy = true
  d.error = ''
  try {
    await api.plans.apply(d.plan.id)
    const n = to.added
    ticked.value = new Set()
    dlg.value = null
    note.value = t('channels.finder.added', { n, bouquet: to.name }, n)
    emit('done', note.value)
    await load()
  } catch (err) {
    d.error = planErrorMessage(err)
  } finally {
    if (dlg.value) dlg.value.busy = false
  }
}
</script>
