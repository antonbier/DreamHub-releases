<!--
  All results of a search (docs/archive/PLAN_SEARCH_UX.md, S3): the four areas as tabs
  with their counts, a filter column per area, sort and pages. ?q= is the
  query, ?area= one of all / tv / library / dreamhub. A result opens the page
  it points to; what changes something opens its preview first.
-->
<template>
  <div class="mx-auto max-w-content p-6 below-md:p-4">
    <h1 class="text-[26px] font-bold">{{ t('search.label') }}</h1>
    <label class="relative mt-4 block">
      <Icon name="search" :size="16" class="pointer-events-none absolute inset-s-3 top-1/2 -translate-y-1/2 text-faint" />
      <input
        v-model="query"
        type="search"
        :placeholder="t('topbar.searchPlaceholder')"
        :aria-label="t('search.label')"
        class="w-full rounded-lg border border-line bg-tile py-2.5 ps-10 pe-3 text-[14.5px] text-text"
      />
    </label>

    <div role="tablist" :aria-label="t('search.areas')" class="mt-3 flex flex-wrap gap-1 border-b border-line-soft pb-1.5" data-test="areas">
      <button
        v-for="a in SEARCH_AREAS"
        :key="a"
        type="button"
        role="tab"
        :aria-selected="area === a"
        :data-area="a"
        class="rounded-md px-3 py-1.5 text-[13.5px]"
        :class="area === a ? 'bg-tile-2 text-text' : 'text-muted hover:text-text'"
        @click="area = a"
      >
        {{ t(`search.area.${a}`) }}
        <span v-if="trimmed" class="ms-1 text-faint" data-test="area-count">{{ counts[a] }}</span>
      </button>
    </div>

    <p v-if="trimmed === ''" class="mt-6 text-[14px] text-muted">{{ t('search.empty') }}</p>
    <p v-else-if="failed" class="mt-6 text-[14px] text-warn" role="alert">{{ t('search.failed') }}</p>
    <p v-else-if="loading && all.length === 0" class="mt-6 text-[14px] text-muted">{{ t('search.loading') }}</p>

    <PlanPreview
      v-if="pending"
      class="mt-4"
      :plan="pending.plan"
      :confirm-label="pending.kind === 'record' ? t('guide.confirmRecord') : t('library.request.confirm')"
      :busy="pending.busy"
      :error="pending.error"
      @confirm="confirm"
      @cancel="cancel"
    >
      {{ pending.kind === 'record' ? t('search.recordPreview', { name: pending.title }) : t('library.request.preview', { title: pending.title }) }}
    </PlanPreview>
    <p v-if="actionMessage" class="mt-4 text-[13.5px]" :class="actionFailed ? 'text-warn' : 'text-ok'" role="status">{{ actionMessage }}</p>

    <div v-if="trimmed !== ''" class="mt-5 grid grid-cols-[230px_1fr] gap-6 below-md:grid-cols-1">
      <aside :aria-label="t('search.filter.title')" data-test="filters">
        <p v-if="area === 'all'" class="text-[13px] text-muted">{{ t('search.filter.chooseArea', { tv: t('search.area.tv'), library: t('search.area.library'), dreamhub: t('search.area.dreamhub') }) }}</p>
        <template v-else>
          <h2 class="mb-2 text-[13px] font-semibold text-faint">{{ t('search.filter.title') }}</h2>
          <fieldset v-for="f in facets" :key="f.by" class="mb-4">
            <legend class="mb-1 text-[12.5px] text-faint">{{ t(`search.filter.${f.by}`) }}</legend>
            <label v-for="v in f.values" :key="v.value" class="flex items-center gap-2 py-0.5 text-[13.5px] text-text">
              <input type="checkbox" :checked="filter[f.by === 'source' ? 'sources' : 'kinds'].includes(v.value)" @change="toggle(f.by, v.value)" />
              <span class="min-w-0 flex-1 truncate">{{ v.label }}</span>
              <span class="text-faint">{{ f.by === 'source' && v.count >= ASK ? `${v.count}+` : v.count }}</span>
            </label>
          </fieldset>
          <!-- What cannot be filtered yet is said once, not once per filter (W07). -->
          <details v-if="unavailable.length" class="mb-3 text-[12.5px] text-faint" data-test="filter-disabled">
            <summary class="cursor-pointer text-muted hover:text-text">{{ t('search.filter.unavailableTitle', { count: unavailable.length }, unavailable.length) }}</summary>
            <p class="mt-1">{{ t(`search.filter.reason.${unavailable[0].reason}`) }}</p>
            <ul class="mt-1 list-disc ps-5">
              <li v-for="u in unavailable" :key="u.id">{{ t(`search.filter.${u.id}`) }}</li>
            </ul>
          </details>
          <div class="mb-4 flex flex-wrap gap-2">
            <button type="button" class="rounded-md border border-line px-2.5 py-1 text-[12.5px] text-muted hover:text-text" data-test="filter-reset" @click="resetFilter">{{ t('search.filter.reset') }}</button>
            <button type="button" class="rounded-md border border-line px-2.5 py-1 text-[12.5px] text-muted hover:text-text" data-test="filter-save" @click="saveFilter">{{ t('search.filter.save') }}</button>
            <button v-if="savedHere" type="button" class="rounded-md border border-line px-2.5 py-1 text-[12.5px] text-muted hover:text-text" data-test="filter-saved" @click="applySaved">{{ t('search.filter.useSaved') }}</button>
          </div>
        </template>
      </aside>

      <div class="min-w-0" aria-live="polite">
        <div v-if="area !== 'all'" class="mb-2 flex items-center gap-2 text-[13px] text-muted">
          <label for="search-sort">{{ t('search.sort.label') }}</label>
          <select id="search-sort" v-model="filter.sort" class="rounded-md border border-line bg-tile px-2 py-1 text-[13px] text-text">
            <option value="relevance">{{ t('search.sort.relevance') }}</option>
            <option value="title">{{ t('search.sort.title') }}</option>
          </select>
          <span class="ms-auto text-faint" data-test="shown-count">{{ t('search.count', { count: fmt(filtered.length) }) }}</span>
        </div>
        <p v-if="!loading && filtered.length === 0 && !failed" class="text-[14px] text-muted" data-test="none">
          {{ area === 'all' ? t('search.none', { query: trimmed }) : t('search.noneInArea', { query: trimmed, area: t(`search.area.${area}`) }) }}
        </p>
        <ul v-if="paged.length > 0" class="divide-y divide-line-soft rounded-lg border border-line bg-tile" data-test="results">
          <li v-for="r in paged" :key="r.key" :data-key="r.key">
            <div class="flex flex-wrap items-center gap-x-2 hover:bg-tile-2" data-test="result-row">
              <component :is="r.path ? RouterLink : 'button'" v-bind="r.path ? { to: r.path } : { type: 'button' }" class="block min-w-[min(100%,14rem)] flex-1 px-3 py-2 text-start" @click="r.helpId ? help.open(r.helpId) : undefined">
                <span class="block break-words text-[14px] text-text" data-test="result-title">
                  <template v-for="(p, i) in highlight(r.title, trimmed)" :key="i"><mark v-if="p.hit" class="rounded-sm bg-accent/25 text-inherit">{{ p.text }}</mark><template v-else>{{ p.text }}</template></template>
                </span>
                <span class="block break-words text-[12px] text-faint">{{ [r.sourceLabel, r.subtitle, airing(r)].filter(Boolean).join(' · ') }}</span>
              </component>
              <RouterLink v-if="planned(r)" to="/timers" class="me-3 mb-2 ms-3 shrink-0 rounded-md border border-line px-2.5 py-1 text-[12.5px] text-ok hover:text-text" data-test="timer-planned">
                {{ t('search.timerPlanned') }}
              </RouterLink>
              <button
                v-for="a in usableActions(r.actions).filter((x) => !(x.id === 'record' && planned(r)))"
                :key="a.id"
                type="button"
                class="me-3 mb-2 ms-3 shrink-0 rounded-md border border-line px-2.5 py-1 text-[12.5px] text-muted hover:text-text"
                @click="runAction(r.key, r.title, a)"
              >
                {{ t(`search.action.${a.id}`) }}
              </button>
            </div>
          </li>
        </ul>
        <nav v-if="pages > 1" class="mt-3 flex items-center justify-center gap-3 text-[13px]" :aria-label="t('search.pages')" data-test="pager">
          <button type="button" class="rounded-md border border-line px-2.5 py-1 disabled:opacity-40" :disabled="page <= 1" data-test="prev" @click="page--">{{ t('search.prev') }}</button>
          <span class="text-muted">{{ t('search.pageOf', { page: fmt(page), pages: fmt(pages) }) }}</span>
          <button type="button" class="rounded-md border border-line px-2.5 py-1 disabled:opacity-40" :disabled="page >= pages" data-test="next" @click="page++">{{ t('search.next') }}</button>
        </nav>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { api } from '@/api/client'
import type { SearchAction, Timer } from '@/api/types'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { formatMoment } from '@/lib/format'
import { timerCovers } from '@/lib/timerCovers'
import PlanPreview from '@/components/PlanPreview.vue'
import Icon from '@/components/Icon.vue'
import { useAuth } from '@/composables/useAuth'
import { useDreamHubSearch } from '@/composables/useDreamHubSearch'
import { useHelp } from '@/composables/useHelp'
import { useResultActions } from '@/composables/useResultActions'
import { discoverResults, ownedTitles } from '@/lib/discoverResults'
import { SEARCH_AREAS, areaOfHub, highlight, loadArea, rememberSearch, saveArea, type SearchArea } from '@/lib/searchAreas'
import { UNAVAILABLE, applyFilter, emptyFilter, facet, loadStored, pageCount, pageSlice, saveStored, type FilterArea, type FilterState, type PageHit } from '@/lib/searchFilters'
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute, useRouter } from 'vue-router'

const { t, te, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const help = useHelp()
const { username } = useAuth()
const dreamhub = useDreamHubSearch()

// What the page asks of each hub, and how many hits it lists per page.
const ASK = 100
const PAGE_SIZE = 20

interface Row extends PageHit {
  subtitle?: string
  path?: string
  helpId?: string
  actions?: SearchAction[]
}

const query = ref(String(route.query.q ?? ''))
const routeArea = String(route.query.area ?? '')
const area = ref<SearchArea>((SEARCH_AREAS as string[]).includes(routeArea) ? (routeArea as SearchArea) : loadArea())
const all = ref<Row[]>([])
const loading = ref(false)
const failed = ref(false)
const page = ref(1)
const trimmed = computed(() => query.value.trim())
const fmt = (n: number) => new Intl.NumberFormat(locale.value).format(n)

// ---- filters, remembered per profile ----
const stored = reactive(loadStored(username.value))
const filterArea = computed<FilterArea | null>(() => (area.value === 'all' ? null : area.value))
const filter = reactive<FilterState>(emptyFilter())
function loadFilter() {
  const a = filterArea.value
  Object.assign(filter, emptyFilter(), (a && stored.last[a]) || {})
  page.value = 1
}
loadFilter()
watch(area, () => {
  saveArea(area.value)
  loadFilter()
})
watch(
  () => [filter.sources, filter.kinds, filter.sort].map((x) => JSON.stringify(x)).join('|'),
  () => {
    page.value = 1
    const a = filterArea.value
    if (!a) return
    stored.last[a] = { sources: [...filter.sources], kinds: [...filter.kinds], sort: filter.sort }
    saveStored(username.value, stored)
  },
)
function toggle(by: 'source' | 'kind', value: string) {
  const list = by === 'source' ? filter.sources : filter.kinds
  const i = list.indexOf(value)
  if (i >= 0) list.splice(i, 1)
  else list.push(value)
}
function resetFilter() {
  Object.assign(filter, emptyFilter())
}
const savedHere = computed(() => (filterArea.value ? stored.saved[filterArea.value] : undefined))
function saveFilter() {
  const a = filterArea.value
  if (!a) return
  stored.saved[a] = { sources: [...filter.sources], kinds: [...filter.kinds], sort: filter.sort }
  saveStored(username.value, stored)
}
function applySaved() {
  if (savedHere.value) Object.assign(filter, emptyFilter(), JSON.parse(JSON.stringify(savedHere.value)))
}

// ---- what is shown ----
const inArea = computed(() => (area.value === 'all' ? all.value : all.value.filter((r) => r.area === area.value)))
const counts = computed<Record<SearchArea, number>>(() => {
  const c: Record<SearchArea, number> = { all: all.value.length, tv: 0, library: 0, dreamhub: 0 }
  for (const r of all.value) c[r.area]++
  return c
})
const facets = computed(() => [
  { by: 'source' as const, values: facet(inArea.value, 'source') },
  { by: 'kind' as const, values: facet(inArea.value, 'kind').map((v) => ({ ...v, label: kindLabel(v.value) })) },
].filter((f) => f.values.length > 1))
const unavailable = computed(() => (filterArea.value ? UNAVAILABLE[filterArea.value] : []))
const filtered = computed(() => (area.value === 'all' ? inArea.value : applyFilter(inArea.value, filter)))
const pages = computed(() => pageCount(filtered.value.length, PAGE_SIZE))
const paged = computed(() => pageSlice(filtered.value, Math.min(page.value, pages.value), PAGE_SIZE))
function kindLabel(k: string): string {
  return k === '' ? t('search.kind.other') : te(`search.kind.${k}`) ? t(`search.kind.${k}`) : k
}

// Actions on a result (docs/archive/PLAN_SEARCH_UX.md, D5): what changes something
// opens its preview first.
// A programme hit says when it airs and whether a timer already records it,
// by the same matching the guide uses (W05, W06).
const { timeZone } = useDisplayTimeZone()
const timers = ref<Timer[]>([])
const recordOf = (r: Row) => r.actions?.find((a) => a.id === 'record')?.params
function airing(r: Row): string {
  const p = recordOf(r)
  if (!p || typeof p.begin !== 'number' || typeof p.end !== 'number') return ''
  return `${formatMoment(p.begin * 1000, 'dayTime', locale.value, timeZone.value)}–${formatMoment(p.end * 1000, 'time', locale.value, timeZone.value)}`
}
function planned(r: Row): boolean {
  const p = recordOf(r)
  if (!p || typeof p.begin !== 'number' || typeof p.end !== 'number') return false
  return !!timerCovers(timers.value, { serviceReference: String(p.serviceReference), start: p.begin, duration: p.end - p.begin })
}
const { pending, message: actionMessage, failed: actionFailed, run: runAction, confirm, cancel, usableActions } = useResultActions((p) => void router.push(p))

let seq = 0
async function run(q: string) {
  const text = q.trim()
  const mine = ++seq
  page.value = 1
  if (text === '') {
    all.value = []
    failed.value = false
    loading.value = false
    return
  }
  loading.value = true
  failed.value = false
  try {
    await dreamhub.load()
    const { results: found } = await api.search(text, ASK)
    if (mine !== seq) return
    const hubRows: Row[] = (found ?? []).map((r, i) => ({
      key: `hub:${r.hubId}:${r.path}:${r.title}:${i}`,
      area: areaOfHub(r.hubId),
      source: r.hubId,
      sourceLabel: t(r.hubLabel),
      kind: r.kind ?? '',
      title: r.title,
      subtitle: r.subtitle,
      path: r.path,
      actions: r.actions,
    }))
    // Only a programme hit needs the timers; a failed read leaves "Record" as it was.
    if (hubRows.some((r) => r.actions?.some((a) => a.id === 'record'))) {
      const list = await api.timers().then((r) => r.timers).catch(() => [] as Timer[])
      if (mine !== seq) return
      timers.value = list
    }
    const own: Row[] = dreamhub.search(text).map((h) => ({ key: h.key, area: 'dreamhub', source: 'dreamhub', sourceLabel: 'DreamHub', kind: h.kind, title: h.label, subtitle: h.subtitle, path: h.path, helpId: h.helpId }))
    // DreamHub's own pages, settings and help come before the change log's entries of the Box admin hub.
    all.value = [...hubRows.filter((r) => r.area !== 'dreamhub'), ...own, ...hubRows.filter((r) => r.area === 'dreamhub')]
    rememberSearch(text)
    // The titles outside the library join when the request manager has answered.
    void discoverResults(text, t as never, ASK, () => ownedTitles(found ?? [])).then((more) => {
      if (mine !== seq || more.length === 0) return
      all.value = [
        ...all.value,
        ...more.map((r, i) => ({ key: `discover:${r.path}:${i}`, area: 'library' as const, source: r.hubId, sourceLabel: t(r.hubLabel), kind: r.kind ?? '', title: r.title, subtitle: r.subtitle, path: r.path, actions: r.actions })),
      ]
    })
  } catch {
    if (mine !== seq) return
    all.value = []
    failed.value = true
  } finally {
    if (mine === seq) loading.value = false
  }
}

// The address follows the field and the tab, so a reload or a shared link
// lands on the same search; the search itself waits for a pause in typing.
const syncAddress = () => void router.replace({ query: { ...(trimmed.value ? { q: trimmed.value } : {}), ...(area.value !== 'all' ? { area: area.value } : {}) } })
let debounce: ReturnType<typeof setTimeout> | undefined
watch(query, (q) => {
  clearTimeout(debounce)
  // The hits on screen answer the previous text: drop them, and any answer still on
  // its way, from the first keystroke on (W35).
  seq++
  all.value = []
  failed.value = false
  page.value = 1
  loading.value = q.trim() !== ''
  debounce = setTimeout(() => {
    syncAddress()
    void run(q)
  }, 250)
})
watch(area, syncAddress)
// A new ?area= from outside (back / forward, a link with an area).
watch(
  () => route.query.area,
  (a) => {
    const next = (SEARCH_AREAS as string[]).includes(String(a ?? '')) ? (String(a) as SearchArea) : 'all'
    if (next !== area.value) area.value = next
  },
)
// A new ?q= from outside (the palette's "All results" row while on this page).
watch(
  () => route.query.q,
  (q) => {
    const next = String(q ?? '')
    if (next !== trimmed.value) query.value = next
  },
)
void run(query.value)
onBeforeUnmount(() => clearTimeout(debounce))
</script>
