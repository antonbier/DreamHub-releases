<!--
  The library (docs/PLAN_LIBRARY.md): every media server in one place. L2a is
  the foundation — the page, its empty state with the four cards, and the list
  of connected servers; the grid of films and series follows in L2c. Until the
  film and series pages exist, a server's own page (the Plex / Jellyfin
  screen) opens from its row.
-->
<template>
  <div class="mx-auto max-w-content p-6 below-md:p-4">
    <h1 class="text-[26px] font-bold">{{ hubTitle('library', 'hub.library') }}</h1>

    <p v-if="!loaded" class="mt-4 text-[14px] text-muted" role="status">{{ t('library.loading') }}</p>
    <p v-else-if="failed" class="mt-4 text-[14px] text-warn" role="alert">{{ t('library.failed') }}</p>

    <template v-else-if="!hasServers && !anyBox">
      <p class="mt-2 max-w-[70ch] text-[14.5px] text-muted">{{ t('library.empty.lead') }}</p>
      <ul class="mt-4 grid list-none grid-cols-[repeat(auto-fit,minmax(240px,1fr))] gap-3.5 p-0" data-testid="library-cards">
        <li v-for="c in LIBRARY_CARDS" :key="c.id" class="grid content-start gap-2 rounded-lg border border-line bg-tile p-4">
          <span class="flex h-[34px] w-[34px] items-center justify-center rounded-md border border-line bg-tile-2 text-muted" aria-hidden="true">
            <Icon :name="c.icon" :size="18" />
          </span>
          <h2 class="text-[16px] font-semibold">{{ t(`library.cards.${c.id}.title`) }}</h2>
          <p class="text-[13.5px] text-muted">{{ t(`library.cards.${c.id}.text`) }}</p>
          <div>
            <RouterLink
              :to="c.to"
              class="inline-block rounded-md border border-line px-3 py-1.5 text-[13.5px] font-medium hover:bg-tile-2"
              :class="c.id === 'connect' ? 'border-accent bg-accent text-bg hover:bg-accent' : ''"
            >{{ t(`library.cards.${c.id}.action`) }}</RouterLink>
          </div>
        </li>
      </ul>
      <p class="mt-4 text-[13.5px] text-muted">
        <button type="button" class="text-accent hover:underline" @click="tour.start()">{{ t('library.empty.tour') }}</button>
      </p>
    </template>

    <template v-else>
      <p class="mt-2 max-w-[70ch] text-[14.5px] text-muted">{{ t('library.lead') }}</p>

      <!-- Sources: All, then one chip per server with its status dot. -->
      <div v-if="!ownList" class="mt-4 flex flex-wrap gap-2 below-md:flex-nowrap below-md:overflow-x-auto below-md:pb-1 [&>button]:shrink-0 [&>button]:whitespace-nowrap" role="group" :aria-label="t('library.sources.label')" data-testid="library-chips">
        <button
          type="button"
          class="rounded-full border px-3 py-1 text-[13.5px]"
          :class="filters.instance === '' ? 'border-accent bg-accent text-bg' : 'border-line hover:bg-tile-2'"
          :aria-pressed="filters.instance === ''"
          @click="setInstance('')"
        >{{ t('library.sources.all') }}</button>
        <button
          v-for="i in servers"
          :key="i.id"
          type="button"
          class="flex items-center gap-2.5 rounded-xl border px-3 py-1.5 text-start text-[13.5px]"
          :class="filters.instance === i.id ? 'border-accent bg-accent text-bg' : 'border-line hover:bg-tile-2'"
          :aria-pressed="filters.instance === i.id"
          @click="setInstance(i.id)"
        >
          <span class="inline-block h-2 w-2 shrink-0 rounded-full" :class="i.online ? 'bg-ok' : 'bg-warn'" role="img" :aria-label="t(i.online ? 'library.servers.online' : 'library.servers.offline')" />
          <span class="min-w-0">
            <span class="block font-semibold">{{ instanceLabel(i.id) }}</span>
            <span class="block text-[12px] opacity-75">{{ i.online ? t(`library.sources.kind.${i.kind}`) : (i.syncedAt ? t('library.servers.asOf', { when: formatSynced(i.syncedAt) }) : t('library.servers.offline')) }}</span>
          </span>
          <span v-if="facets?.instances[i.id]" class="ms-1 text-[12.5px] tabular-nums opacity-75">{{ formatCount(facets.instances[i.id]) }}</span>
        </button>
        <!-- Every shown box is a source of its own (X-D1): Box: name, with its state; a box that does not answer lists its last known state. -->
        <button
          v-for="b in boxChips"
          :key="b.id"
          type="button"
          class="flex items-center gap-2.5 rounded-xl border px-3 py-1.5 text-start text-[13.5px]"
          :class="filters.instance === b.instance ? 'border-accent bg-accent text-bg' : 'border-line hover:bg-tile-2'"
          :aria-pressed="filters.instance === b.instance"
          data-testid="library-chip-box"
          @click="setInstance(b.instance)"
        >
          <span class="inline-block h-2 w-2 shrink-0 rounded-full" :class="b.online ? 'bg-ok' : 'bg-warn'" role="img" :aria-label="t(b.online ? 'library.servers.online' : 'library.servers.offline')" />
          <span class="min-w-0">
            <span class="block font-semibold">{{ t('library.box.chip', { name: b.name }) }}<span v-if="b.selected && boxChips.length > 1" class="ms-1.5 rounded-full border border-current px-1.5 text-[11px] font-normal opacity-80" data-testid="library-chip-selected">{{ t('library.box.selectedMark') }}</span></span>
            <span v-if="!b.online" class="block text-[12px] opacity-75" data-testid="library-chip-box-stale">{{ b.syncedAt ? t('library.box.staleAsOf', { when: formatSynced(b.syncedAt) }) : t('library.box.stale') }}</span>
            <span v-else class="block text-[12px] opacity-75">{{ t('library.sources.kind.box') }}</span>
          </span>
          <span class="ms-1 text-[12.5px] tabular-nums opacity-75">{{ formatCount(b.entries) }}</span>
        </button>
      </div>
      <div v-if="!ownList && box.unmatched > 0 && (filters.instance === selectedBox?.instance || box.entries === 0)" class="mt-2 max-w-[70ch] text-[13px] text-muted" data-testid="library-box-hint">
        {{ t('library.box.hint', { n: box.unmatched }, box.unmatched) }}
        <RouterLink to="/library/unmatched" class="text-accent hover:underline" data-testid="library-box-unmatched">{{ t('library.box.list') }}</RouterLink>
        <RouterLink to="/media" class="ms-2 text-accent hover:underline">{{ t('library.box.open') }}</RouterLink>
        <details v-if="boxWhy" class="mt-1">
          <summary class="cursor-pointer text-accent hover:underline">{{ t('library.box.whyTitle') }}</summary>
          <span class="mt-1 block" data-testid="library-box-why">{{ boxWhy }}</span>
        </details>
      </div>

      <!-- Other boxes whose recordings could not be matched have no chip: say so (their list is on that box). -->
      <p v-for="b in otherLeft" v-show="!ownList" :key="b.id" class="mt-2 max-w-[70ch] text-[13px] text-muted" data-testid="library-box-left">
        {{ t('library.box.otherHint', { name: b.name, n: b.unmatched }, b.unmatched) }}
      </p>
      <p v-if="boxesFailed && !ownList" class="mt-2 max-w-[70ch] text-[13px] text-muted" role="status" data-testid="library-boxes-failed">{{ t('library.box.boxesFailed') }}</p>

      <!-- Continue: one row across the servers. -->
      <section v-if="filters.tab === 'all' && !filters.q && shownCont.length" class="mt-6" :aria-label="t('library.continue.title')" data-testid="library-continue">
        <h2 class="text-[16px] font-semibold">
          <button type="button" class="flex items-center gap-1.5 hover:text-text" :aria-expanded="contOpen" data-testid="library-continue-toggle" @click="toggleCont">
            <span aria-hidden="true" class="inline-block text-[10px] transition-transform" :class="contOpen ? 'rotate-90' : 'rtl:rotate-180'">▶</span>
            {{ t('library.continue.title') }} ({{ shownCont.length }})
          </button>
        </h2>
        <ul v-show="contOpen" class="mt-2 flex list-none gap-3 overflow-x-auto p-0 pb-2">
          <li v-for="c in shownCont" :key="`${c.instance}/${c.ref}`" class="w-[150px] shrink-0">
            <RouterLink :to="continueTarget(c)" class="block" :aria-label="c.showTitle || c.title">
            <div class="relative">
              <PosterImage
                :library="c.poster ? { instance: c.instance, kind: c.poster.Kind, ref: c.poster.Ref } : undefined"
                :plex-width="240"
                fill
                lazy
                class="aspect-[2/3] !h-auto"
              />
              <span v-if="progress(c) > 0" class="absolute inset-x-0 bottom-0 block h-1 bg-black/40"><span class="block h-full bg-accent" :style="{ width: `${progress(c)}%` }" /></span>
            </div>
            <span class="mt-1 block truncate text-[13.5px] font-medium">{{ c.showTitle || c.title }}</span>
            <span v-if="c.type === 'episode'" class="block truncate text-[12.5px] text-muted">{{ episodeLabel(c) }}</span>
            <span v-if="c.also?.length" class="block truncate text-[12px] text-faint" data-testid="library-continue-also">{{ t('library.continue.also', { n: c.also.length }) }}</span>
            </RouterLink>
          </li>
        </ul>
      </section>

      <!-- Tabs, search, sort, filter. -->
      <div class="mt-6 border-b border-line">
        <div role="tablist" :aria-label="t('library.tabs.label')" class="flex gap-1">
          <button
            v-for="tb in tabs"
            :key="tb"
            type="button"
            role="tab"
            :aria-selected="filters.tab === tb"
            class="-mb-px border-b-2 px-3 py-1.5 text-[14px]"
            :class="filters.tab === tb ? 'border-accent font-semibold' : 'border-transparent text-muted hover:text-text'"
            @click="setTab(tb)"
          >{{ t(`library.tabs.${tb}`) }}</button>
        </div>
      </div>
      <!-- Search, sort, filter: under the tabs, a calmer page. -->
      <div v-if="!ownList" class="mt-3 flex flex-wrap items-center gap-x-4 gap-y-2">
        <template v-if="!ownList">
        <input
          v-model="search"
          type="search"
          :aria-label="t('library.search.label')"
          :placeholder="t('library.search.placeholder')"
          class="min-w-[180px] flex-1 rounded-md border border-line bg-field px-3 py-1.5 text-[14px]"
          @input="onSearch"
        />
        <!-- Below a tablet the sort, the watched state and the multi-source filter sit behind one button. -->
        <button v-if="!ownList" type="button" class="hidden rounded-md border border-line px-3 py-1.5 text-[13.5px] hover:bg-tile-2 below-md:inline-block" :aria-expanded="filtersOpen" aria-controls="library-more-filters" data-testid="library-filters-toggle" @click="filtersOpen = !filtersOpen">{{ t('library.filters.toggle') }}<span v-if="basicActive" class="ms-1.5 rounded-full border border-current px-1.5 text-[12px]" data-testid="library-filters-count">{{ basicActive }}</span></button>
        <!-- Every active constraint can be undone from where it is seen, panel open or not (W39). -->
        <button v-if="basicActive + extraCount > 0" type="button" class="rounded-md border border-accent px-3 py-1.5 text-[13.5px] text-accent hover:bg-tile-2" data-testid="library-filters-reset" @click="resetFilters">{{ t('library.filters.resetAll') }}</button>
        <button type="button" class="rounded-md border px-3 py-1.5 text-[13.5px] hover:bg-tile-2" :class="panelOpen || extraCount ? 'border-accent text-accent' : 'border-line'" :aria-expanded="panelOpen" data-testid="library-filter-toggle" @click="panelOpen = !panelOpen">
          {{ t('library.filter.button') }}<span v-if="extraCount" class="ms-1.5 rounded-full border border-current px-1.5 text-[12px]" data-testid="library-filter-count">{{ extraCount }}</span>
        </button>
        <div id="library-more-filters" class="contents" :class="filtersOpen ? '' : 'below-md:hidden'" data-testid="library-more-filters">
        <label class="flex items-center gap-2 text-[13.5px] text-muted">
          {{ t('library.sort.label') }}
          <select v-model="filters.sort" class="rounded-md border border-line bg-field px-2 py-1.5 text-[14px] text-text" @change="reload">
            <option v-for="o in SORTS" :key="o" :value="o">{{ t(`library.sort.${o}`) }}</option>
          </select>
        </label>
        <label class="flex items-center gap-2 text-[13.5px] text-muted">
          {{ t('library.watched.label') }}
          <select v-model="filters.watched" class="rounded-md border border-line bg-field px-2 py-1.5 text-[14px] text-text" @change="reload">
            <option v-for="o in WATCHED" :key="o" :value="o">{{ t(`library.watched.${o}`) }}</option>
          </select>
        </label>
        <label v-if="servers.length > 1 || boxChips.length > 0" class="flex items-center gap-2 text-[13.5px] text-muted" :title="t('library.multi.hint')">
          <input v-model="filters.multi" type="checkbox" data-testid="library-multi" @change="reload" />
          {{ t('library.multi.label') }}
        </label>
        </div>
        </template>
      </div>

      <LibraryFilterPanel v-if="!ownList" v-model="extra" :open="panelOpen" :facets="facets" :places="filterPlaces" :hidden="grid.hidden.value" />

      <LibraryWatchlist v-if="filters.tab === 'watchlist'" :instances="instances" />
      <LibraryRequests v-else-if="filters.tab === 'requests'" />
      <template v-else>

      <p v-if="grid.failed.value" class="mt-4 text-[14px] text-warn" role="alert">{{ t('library.failed') }}</p>
      <p v-else-if="!grid.loading.value && grid.rows.value.length === 0" class="mt-4 text-[14px] text-muted" role="status">{{ t('library.grid.none') }}</p>
      <p v-else class="mt-3 text-[13px] text-muted" role="status" data-testid="library-count">{{ t('library.grid.count', { shown: formatCount(grid.rows.value.length), total: formatCount(grid.total.value) }) }}</p>

      <ul class="mt-3 grid list-none grid-cols-[repeat(auto-fill,minmax(130px,1fr))] gap-3.5 p-0" data-testid="library-grid">
        <li v-for="r in grid.rows.value" :key="`${r.instance}/${r.ref}`" class="min-w-0" data-testid="library-card">
          <RouterLink :to="itemTarget(byId.get(r.instance)?.kind, r.instance, r.ref, r.kind, r.box?.folder, boxIdOf(r.instance))" class="block" :aria-label="probable(r) ? `${r.title} (${t('library.box.probable')})` : r.title" :title="probable(r) ? t('library.box.probable') : undefined">
          <div class="relative">
            <PosterImage
              :library="r.poster ? { instance: r.instance, kind: 'poster', ref: r.poster } : undefined"
              :plex-width="240"
              fill
              lazy
              class="aspect-[2/3] !h-auto"
            />
            <span
              style="inset-inline-end: 4px" class="absolute bottom-1 rounded-xs bg-black/70 px-1.5 text-[11px] font-bold text-white"
              :title="sourceNames(r)"
              data-testid="library-marks"
            >{{ marks(r) }}</span>
            <span v-if="r.watched" style="inset-inline-end: 4px" class="absolute top-1 rounded-xs bg-black/70 px-1.5 text-[11px] text-white">✓</span>
            <LibraryWatchButton
              bare
              style="inset-inline-start: 4px" class="absolute top-1 rounded-xs bg-black/70 px-1.5 py-0.5"
              :instance="r.instance"
              :item-ref="r.ref"
              :title-key="r.titleKey"
              :also="r.sources"
            />
          </div>
          <span class="mt-1 line-clamp-2 break-words text-[13.5px] font-medium" :title="r.title">{{ r.title }}</span>
          <span class="line-clamp-2 break-words text-[12.5px] text-muted">{{ subline(r) }}</span>
          </RouterLink>
        </li>
      </ul>

      <div v-if="grid.next.value" class="mt-5 text-center">
        <button type="button" class="rounded-md border border-line px-4 py-2 text-[14px] font-medium hover:bg-tile-2 disabled:opacity-60" :disabled="grid.loading.value" @click="grid.more()">
          {{ t('library.grid.more') }}
        </button>
      </div>
      <!-- What the same search finds outside the library (V6, D4). -->
      <!-- Nothing in the library, but recordings on the box that are not matched yet: they come before external setup (W17). -->
      <p v-if="localHint" class="mt-3 max-w-[70ch] text-[13.5px] text-muted" role="status" data-testid="library-local-hint">
        {{ t('library.box.noMatchLocal', { n: box.unmatched }, box.unmatched) }}
        <RouterLink :to="`/library/unmatched?q=${encodeURIComponent(filters.q.trim())}`" class="text-accent hover:underline" data-testid="library-local-search">{{ t('library.box.searchLocal') }}</RouterLink>
      </p>
      <LibraryDiscover v-if="filters.instance === ''" :q="filters.q" :kind="filters.tab === 'films' ? 'film' : filters.tab === 'series' ? 'series' : undefined" />
      </template>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import type { LibraryBoxView, LibraryContinueItem, LibraryFacets, LibraryRow } from '@/api/types'
import Icon from '@/components/Icon.vue'
import PosterImage from '@/components/enrich/PosterImage.vue'
import LibraryDiscover from '@/components/library/LibraryDiscover.vue'
import LibraryWatchButton from '@/components/library/LibraryWatchButton.vue'
import LibraryFilterPanel from '@/components/library/LibraryFilterPanel.vue'
import LibraryRequests from '@/components/library/LibraryRequests.vue'
import LibraryWatchlist from '@/components/library/LibraryWatchlist.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { useHubLabel } from '@/composables/useHubLabel'
import { useAuth } from '@/composables/useAuth'
import { useLibrary } from '@/composables/useLibrary'
import { useLibraryBoxes } from '@/composables/useLibraryBoxes'
import { saveLibraryView, takeLibraryView, useLibraryGrid, type LibraryFilters, type LibrarySort, type LibraryTab, type LibraryWatched } from '@/composables/useLibraryGrid'
import { useTour } from '@/composables/useTour'
import { formatWhen } from '@/lib/format'
import { loadChip, saveChip } from '@/lib/libraryChips'
import { LIBRARY_CARDS } from '@/lib/libraryCards'
import { activeCount, emptyExtra, extraFromQuery, extraToQuery, sameExtra, type LibraryExtraFilters } from '@/lib/libraryFilters'
import { filmPath, isBoxInstance, itemTarget, seriesPath } from '@/lib/libraryLinks'

const TABS: LibraryTab[] = ['all', 'films', 'series', 'watchlist', 'requests']
const SORTS: LibrarySort[] = ['title', 'added', 'year', 'rating']
const WATCHED: LibraryWatched[] = ['all', 'unwatched', 'started', 'watched']

const { t, locale, n } = useI18n()
const { hubTitle } = useHubLabel()
const { timeZone } = useDisplayTimeZone()
const tour = useTour()
const { instances, servers, loaded, failed, hasServers, load, instanceLabel } = useLibrary()
const grid = useLibraryGrid()
const { username } = useAuth()
const { shown: shownBoxes, selected: selectedBox, failed: boxesFailed, boxIdOf, nameOf, load: loadBoxes } = useLibraryBoxes()
// One chip per shown box that has titles; a box that does not answer keeps its last known state.
const boxChips = computed(() => shownBoxes.value.filter((b) => b.entries > 0))
// A box other than the selected one with recordings but none matched: no chip, so a line tells.
const otherLeft = computed(() => shownBoxes.value.filter((b) => !b.selected && b.unmatched > 0 && (b.entries === 0 || filters.instance === b.instance)))
const anyBox = computed(() => boxChips.value.length > 0 || box.value.entries > 0)

const route = useRoute()
const router = useRouter()
// The tab is in the address (?tab=watchlist), so a reload or the back button keeps it.
const tabFromAddress = (): LibraryTab => (TABS.find((x) => x === route.query.tab) ?? 'all')
// The search too (?q=): the palette's *Not in your library* rows land here.
const queryFromAddress = () => (typeof route.query.q === 'string' ? route.query.q.slice(0, 120) : '')
// The source chip too (?source=): a link keeps it, and Back after a title brings it back.
const sourceFromAddress = () => (typeof route.query.source === 'string' ? route.query.source.slice(0, 120) : '')
const filters = reactive<LibraryFilters>({ tab: tabFromAddress(), instance: sourceFromAddress(), sort: 'title', watched: 'all', q: queryFromAddress(), multi: false })
const search = ref(filters.q)
// The Mediathek's filters (genre, place, age, runtime, year, rating, added): in the address, so Back keeps them.
const extra = computed<LibraryExtraFilters>({
  get: () => filters.extra ?? emptyExtra(),
  set(v) {
    filters.extra = v
    void router.replace({ query: { ...route.query, ...extraToQuery(v) } })
    reload()
  },
})
filters.extra = extraFromQuery(route.query)
const extraCount = computed(() => activeCount(extra.value))
// The watched state and the multi-source switch live behind the collapsed "Sort and filter"
// button; they count as active constraints and reset with the others (W39).
const basicActive = computed(() => (filters.watched !== 'all' ? 1 : 0) + (filters.multi ? 1 : 0))
function resetFilters() {
  filters.watched = 'all'
  filters.multi = false
  extra.value = emptyExtra()
  reload()
}
const panelOpen = ref(extraCount.value > 0)
// The counts behind the chips follow the tab.
const facets = ref<LibraryFacets | null>(null)
async function loadFacets() {
  try {
    facets.value = await api.library.facets(filters.tab === 'films' || filters.tab === 'series' ? filters.tab : undefined)
  } catch {
    facets.value = null
  }
}
// Where a title can lie: every server and every shown box, with its count.
const filterPlaces = computed(() => [
  ...servers.value.map((i) => ({ id: i.id, label: instanceLabel(i.id), count: facets.value?.instances[i.id] ?? 0 })),
  ...boxChips.value.map((b) => ({ id: b.instance, label: t('library.box.chip', { name: b.name }), count: facets.value?.instances[b.instance] ?? 0 })),
])
// The two tabs that read a list of their own, not a page of the index.
const ownList = computed(() => filters.tab === 'watchlist' || filters.tab === 'requests')
// The Requests tab is there only while a request manager is set up (X-D4); until that is known it is not offered.
const requestsOn = ref(false)
const tabs = computed(() => TABS.filter((x) => x !== 'requests' || requestsOn.value))
// The extra filters are folded away on a phone until asked for.
const filtersOpen = ref(false)
const cont = ref<LibraryContinueItem[]>([])
// The Continue row folds like the one on the recordings page and remembers the choice (open at first).
const CONT_KEY = 'dreamhub.library.continue.open'
const contOpen = ref((() => { try { return localStorage.getItem(CONT_KEY) !== '0' } catch { return true } })())
function toggleCont() {
  contOpen.value = !contOpen.value
  try { localStorage.setItem(CONT_KEY, contOpen.value ? '1' : '0') } catch { /* not remembered */ }
}
// What the unmatched recordings are, in words: the two groups a person can
// act on (no sign of a film or series; a film TMDB could not settle).
const localHint = computed(() => !ownList.value && !grid.loading.value && !grid.failed.value && grid.rows.value.length === 0 && filters.q.trim() !== '' && box.value.unmatched > 0)
const boxWhy = computed(() => {
  const by = box.value.unmatchedBy ?? {}
  const parts = (['unknown', 'film_open'] as const).filter((k) => (by[k] ?? 0) > 0).map((k) => t(`library.box.why.${k}`, { n: by[k] }, by[k]))
  return parts.length ? new Intl.ListFormat(undefined, { style: 'long', type: 'conjunction' }).format(parts) + '.' : ''
})
// The Continue row follows the chip: one server's own, none for the box (it keeps no position).
const CONT_MAX = 8
const shownCont = computed(() => (filters.instance ? cont.value.filter((c) => c.instance === filters.instance) : cont.value).slice(0, CONT_MAX))
const box = ref<LibraryBoxView>({ instance: '', available: false, entries: 0, recordings: 0, unmatched: 0 })
let timer: ReturnType<typeof setTimeout> | undefined

const formatCount = (v: number) => n(v)
const formatSynced = (unix: number) => formatWhen(unix, locale.value, timeZone.value)
const byId = computed(() => new Map(instances.value.map((i) => [i.id, i])))

const MARKS = { plex: 'P', jellyfin: 'J', emby: 'E' } as const
const sourceMark = (id: string) => (isBoxInstance(id) ? 'B' : MARKS[byId.value.get(id)?.kind ?? 'plex'])
const sourceName = (id: string) => (isBoxInstance(id) ? (nameOf(id) ? t('library.box.chip', { name: nameOf(id) }) : t('library.box.name')) : (byId.value.has(id) ? instanceLabel(id) : ''))
// A title on several servers shows one mark per server (the row is the merged entry).
const sourcesOf = (r: LibraryRow) => (r.sources?.length ? r.sources : [{ instance: r.instance, ref: r.ref }])
const marks = (r: LibraryRow) => sourcesOf(r).map((x) => sourceMark(x.instance)).join(' ')
const sourceNames = (r: LibraryRow) => sourcesOf(r).map((x) => sourceName(x.instance)).join(', ')

// A recording is matched by its guide text only: the card says so in its tooltip, not in every line.
const probable = (r: LibraryRow) => !!r.box && !(r.sources && r.sources.length > 1)
function subline(r: LibraryRow): string {
  const kind = t(r.kind === 'film' ? 'library.kind.film' : 'library.kind.series')
  const base = r.year ? `${kind} · ${r.year}` : kind
    return base
}
// A film opens its page; an episode its series' page, on the episode's season.
function continueTarget(c: LibraryContinueItem) {
  return c.type === 'movie' ? filmPath(c.instance, c.ref) : seriesPath(c.instance, c.ref)
}
function progress(c: LibraryContinueItem): number {
  return c.duration && c.viewOffset ? Math.min(100, Math.round((c.viewOffset / c.duration) * 100)) : 0
}
function episodeLabel(c: LibraryContinueItem): string {
  const pad = (v?: number) => String(v ?? 0).padStart(2, '0')
  return `S${pad(c.parentIndex)}E${pad(c.index)} · ${c.title}`
}

function reload() {
  if (!ownList.value) void grid.load(filters)
}
function setTab(tb: LibraryTab) {
  filters.tab = tb
  void loadFacets()
  void router.push({ query: { ...route.query, tab: tb === 'all' ? undefined : tb } })
  reload()
}
function setInstance(id: string) {
  filters.instance = id
  saveChip(username.value, id)
  void router.push({ query: { ...route.query, source: id || undefined } })
  reload()
}
// The search waits for a pause in the typing; the server folds accents.
function onSearch() {
  clearTimeout(timer)
  timer = setTimeout(() => {
    filters.q = search.value
    // A search is one place in the history, not one entry per pause.
    void router.replace({ query: { ...route.query, q: filters.q.trim() || undefined } })
    reload()
  }, 250)
}

// Back from a title: the list as it was (pages loaded, place), when the address is the same.
const mainScroller = () => document.getElementById('main')
let restored = false
let restoredTop = 0
onBeforeUnmount(() => {
  if (grid.rows.value.length && !ownList.value) {
    saveLibraryView({ filters: { ...filters }, rows: grid.rows.value, total: grid.total.value, next: grid.next.value, meta: grid.meta.value, scrollTop: mainScroller()?.scrollTop ?? 0, at: Date.now() })
  }
})
onMounted(async () => {
  const saved = takeLibraryView()
  if (saved && window.history.state?.forward && saved.filters.tab === filters.tab && saved.filters.q === filters.q && saved.filters.instance === filters.instance && sameExtra(saved.filters.extra ?? emptyExtra(), extra.value)) {
    Object.assign(filters, saved.filters)
    grid.restore(saved)
    restored = true
    restoredTop = saved.scrollTop
    void nextTick(() => {
      const m = mainScroller()
      if (m) m.scrollTop = saved.scrollTop
    })
  }
  await load()
  // The Requests tab shows only while a request manager is set up; a link to it without one lands on All.
  try {
    requestsOn.value = (await api.library.requests([])).configured
  } catch {
    requestsOn.value = false
  }
  if (!requestsOn.value && filters.tab === 'requests') {
    filters.tab = 'all'
    void router.replace({ query: { ...route.query, tab: undefined } })
  }
  // The box's recordings count even when no server is connected.
  try {
    box.value = await api.library.box()
  } catch {
    // No box answer: the library is the servers' alone.
  }
  await loadBoxes()
  if (!restored) settleChip()
  if (!hasServers.value && !anyBox.value) return
  void loadFacets()
  if (!restored) reload()
  try {
    cont.value = (await api.library.continue()).items
  } catch {
    cont.value = []
  }
  // The Continue row came in above the list after the place was set: set it again (found on the box, 300 px off).
  if (restored) {
    await nextTick()
    const m = mainScroller()
    if (m && restoredTop) m.scrollTop = restoredTop
  }
})
// The address says `box` for the selected box (old links); a chip of nothing comes back to All. With no chip in
// the address the profile's own last choice comes back, when that source is still there.
function settleChip() {
  const known = (id: string) => servers.value.some((i) => i.id === id) || boxChips.value.some((b) => b.instance === id)
  let id = filters.instance
  if (id === 'box' && selectedBox.value) id = selectedBox.value.instance
  // A link with a search (the palette's *Not in your library*) starts on All sources: the remembered chip would hide hits.
  if (!id && typeof route.query.source !== 'string' && !filters.q) {
    const kept = loadChip(username.value)
    if (kept && known(kept)) id = kept
  }
  if (id && !known(id) && !(selectedBox.value && id === selectedBox.value.instance)) id = ''
  if (id !== filters.instance) {
    filters.instance = id
    void router.replace({ query: { ...route.query, source: id || undefined } })
  }
}
// The back button and a changed address move the tab too.
watch(() => route.query.q, () => {
  const q = queryFromAddress()
  if (q !== filters.q) {
    filters.q = search.value = q
    reload()
  }
})
watch(() => route.query.source, () => {
  const id = sourceFromAddress()
  if (id !== filters.instance) {
    filters.instance = id
    reload()
  }
})
watch(() => route.query.tab, () => {
  const tb = tabFromAddress()
  if (tb !== filters.tab) {
    filters.tab = tb
    reload()
  }
})
onBeforeUnmount(() => clearTimeout(timer))
</script>
