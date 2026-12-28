<!--
  Global search (CONCEPT.md, "Global search"): opened with `/` or
  Cmd/Ctrl+K (DESIGN.md, Interaction), closed with Escape or a backdrop
  click. Three sources, merged into one list: the sidebar's own pages
  (Dashboard, Settings, every hub) and every setting (section titles and
  field labels, from GET /api/v1/settings, loaded once per opening)
  matched locally, and GET /api/v1/search
  (debounced) for hub-contributed content — TimerHub is the first real
  provider (ROADMAP.md, hub contract); more hubs join as they implement
  hub.SearchProvider.

  Four areas under the field (docs/archive/PLAN_SEARCH_UX.md, S1): All, TV, Library,
  DreamHub, each with its count; the last one is remembered. In All the
  DreamHub group shows at most three hits and an exact page name is the Best
  hit. Matched words are marked; an empty field offers Continue watching,
  Tonight on TV and the last searches; a typo gets "Did you mean".
-->
<template>
  <div
    v-if="open"
    class="fixed inset-0 z-40 flex items-start justify-center bg-black/50 pt-[15vh]"
    @click.self="close"
  >
    <div
      ref="panelEl"
      role="dialog"
      aria-modal="true"
      :aria-label="t('search.label')"
      class="w-full max-w-[480px] rounded-lg border border-line bg-tile shadow-lg"
      @keydown="onKeydown"
    >
      <label class="relative block border-b border-line-soft">
        <Icon name="search" :size="16" class="pointer-events-none absolute inset-s-3 top-1/2 -translate-y-1/2 text-faint" />
        <input
          ref="inputEl"
          v-model="query"
          type="text"
          :placeholder="t('topbar.searchPlaceholder')"
          :aria-label="t('search.label')"
          role="combobox"
          aria-autocomplete="list"
          :aria-expanded="listShown"
          :aria-controls="listId"
          :aria-activedescendant="listShown ? optionId(active) : undefined"
          class="w-full bg-transparent py-3 ps-10 pe-3 text-[14.5px] text-text"
        />
      </label>
      <div role="tablist" :aria-label="t('search.areas')" class="flex gap-1 border-b border-line-soft px-2 py-1.5" data-test="areas">
        <button
          v-for="a in SEARCH_AREAS"
          :key="a"
          type="button"
          role="tab"
          :aria-selected="area === a"
          :data-area="a"
          class="rounded-md px-2.5 py-1 text-[13px]"
          :class="area === a ? 'bg-tile-2 text-text' : 'text-muted hover:text-text'"
          @click="chooseArea(a)"
        >
          {{ t(`search.area.${a}`) }}
          <span v-if="query.trim()" class="ms-1 text-faint" data-test="area-count">{{ counts[a] }}</span>
        </button>
      </div>

      <div v-if="!query.trim()" class="max-h-[360px] overflow-y-auto" data-test="start">
        <p class="px-3 pt-3 text-[13px] text-faint" data-test="what-it-finds">{{ t('search.empty') }}</p>
        <section v-if="startContinue.length > 0" class="px-3 pt-3">
          <h3 class="text-[11.5px] font-semibold uppercase tracking-wide text-faint">{{ t('search.start.continue') }}</h3>
          <div class="mt-1 flex flex-wrap gap-1.5">
            <button v-for="c in startContinue" :key="c.key" type="button" class="rounded-md border border-line px-2 py-1 text-[12.5px] text-muted hover:text-text" data-test="start-continue" @click="go(c)">{{ c.label }}</button>
          </div>
        </section>
        <section v-if="startTonight.length > 0" class="px-3 pt-3">
          <h3 class="text-[11.5px] font-semibold uppercase tracking-wide text-faint">{{ t('search.start.tonight') }}</h3>
          <div class="mt-1 flex flex-col">
            <button v-for="c in startTonight" :key="c.key" type="button" class="py-1 text-start text-[13.5px] text-muted hover:text-text" data-test="start-tonight" @click="go(c)">
              {{ c.label }} <span class="text-[12px] text-faint">{{ c.subtitle }}</span>
            </button>
          </div>
        </section>
        <section v-if="recent.length > 0" class="px-3 py-3">
          <h3 class="text-[11.5px] font-semibold uppercase tracking-wide text-faint">{{ t('search.start.recent') }}</h3>
          <div class="mt-1 flex flex-wrap gap-1.5">
            <button v-for="r in recent" :key="r" type="button" class="rounded-full border border-line px-2.5 py-0.5 text-[12.5px] text-muted hover:text-text" data-test="start-recent" @click="query = r">{{ r }}</button>
          </div>
        </section>
      </div>
      <p v-if="quickFailedShown" class="px-3 pt-3 text-[13px] text-faint" role="status" data-test="quick-failed">
        {{ t('search.quickFailed') }}
        <button type="button" class="text-accent hover:underline" data-test="quick-retry" @click="retryQuick">{{ t('search.retry') }}</button>
      </p>
      <p v-if="query.trim() && searching" class="px-3 pt-3 text-[13px] text-faint" role="status" data-test="searching">{{ t('search.loading') }}</p>
      <p v-if="someFailed && query.trim()" class="px-3 pt-2 text-[13px] text-warn" role="status" data-test="some-failed">{{ t('search.someFailed') }}</p>
      <p v-if="noQuickMatch" class="px-3 pt-3 text-[13px] text-faint" role="status" data-test="no-quick-match">
        {{ area === 'all' ? t('search.noQuickMatch', { query: query.trim() }) : t('search.noneInArea', { query: query.trim(), area: t(`search.area.${area}`) }) }}
        <button v-if="area !== 'all'" type="button" class="text-accent hover:underline" data-test="search-in-all" @click="chooseArea('all')">{{ t('search.searchInAll') }}</button>
      </p>
      <p v-if="suggestion && noQuickMatch" class="px-3 pt-1 text-[13px] text-muted" data-test="did-you-mean">
        {{ t('search.didYouMean') }}
        <button type="button" class="text-accent hover:underline" @click="query = suggestion ?? ''">{{ suggestion }}</button>?
      </p>
      <ul v-if="listShown" :id="listId" ref="listEl" role="listbox" :aria-label="t('search.label')" class="max-h-[320px] overflow-y-auto py-1.5">
        <template v-for="(item, i) in results" :key="item.key">
          <li v-if="item.group && (i === 0 || results[i - 1].group !== item.group)" role="presentation" class="px-3 pt-2 pb-0.5 text-[11.5px] font-semibold uppercase tracking-wide text-faint" data-test="group">
            {{ item.group }}
          </li>
          <li role="presentation">
            <div :id="optionId(i)" role="option" :aria-selected="i === active" class="flex items-center" :class="i === active ? 'bg-tile-2 text-text' : 'text-muted'" @mouseenter="active = i">
              <button
                type="button"
                class="flex min-w-0 flex-1 items-center gap-2.5 px-3 py-2 text-start text-[14px]"
                :data-row="item.key"
                @focus="active = i"
                @click="go(item)"
              >
                <Icon :name="item.icon" :size="16" />
                <span class="min-w-0 flex-1">
                  <span class="block truncate"><template v-for="(p, k) in highlight(item.label, query)" :key="k"><mark v-if="p.hit" class="rounded-sm bg-accent/25 text-inherit">{{ p.text }}</mark><template v-else>{{ p.text }}</template></template></span>
                  <span v-if="item.subtitle" class="block truncate text-[12px] text-faint">{{ item.subtitle }}</span>
                </span>
                <span v-if="item.more" class="shrink-0 text-[12px] text-faint">{{ item.more }}</span>
              </button>
              <button
                v-for="a in usableActions(item.actions)"
                :key="a.id"
                type="button"
                class="me-2 shrink-0 rounded-md border border-line px-2 py-0.5 text-[12px] text-muted hover:text-text"
                :data-action="a.id"
                @click="runAction(item, a)"
              >
                {{ t(`search.action.${a.id}`) }}
              </button>
            </div>
            <PlanPreview
              v-if="pending && pendingRow === item.key"
              class="mx-3 mb-2"
              :plan="pending.plan"
              :confirm-label="pending.kind === 'record' ? t('guide.confirmRecord') : t('library.request.confirm')"
              :busy="pending.busy"
              :error="pending.error"
              data-test="action-preview"
              @confirm="confirmAction"
              @cancel="cancel"
            >
              {{ pending.kind === 'record' ? t('search.recordPreview', { name: pending.title }) : t('library.request.preview', { title: pending.title }) }}
            </PlanPreview>
          </li>
          <li v-if="item.hint" role="presentation" class="px-3 pb-1 text-[12px] text-faint" data-test="more-hint">{{ item.hint }}</li>
        </template>
      </ul>

      <p v-if="actionMessage" class="px-3 py-2 text-[13px]" :class="actionFailed ? 'text-warn' : 'text-ok'" role="status" data-test="action-message">{{ actionMessage }}</p>

      <!-- Keyboard hints: nothing to press on a touch screen. -->
      <div class="border-t border-line-soft px-3 py-1.5 text-[11.5px] text-faint [@media(pointer:coarse)]:hidden">{{ t('search.hint') }}</div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import Icon from './Icon.vue'
import PlanPreview from './PlanPreview.vue'
import { api } from '@/api/client'
import { useNavigationStore } from '@/stores/navigation'
import { useUiStore } from '@/stores/ui'
import { useFocusTrap } from '@/composables/useFocusTrap'
import { useDreamHubSearch, type DreamHubHit } from '@/composables/useDreamHubSearch'
import { useResultActions } from '@/composables/useResultActions'
import { useHelp } from '@/composables/useHelp'
import type { SearchAction, SearchResult } from '@/api/types'
import { discoverIconHub, discoverResults, ownedTitles } from '@/lib/discoverResults'
import { SEARCH_AREAS, areaOfHub, didYouMean, highlight, loadArea, loadRecent, rememberSearch, saveArea, type SearchArea } from '@/lib/searchAreas'
import { formatMoment } from '@/lib/format'
import { zonedUnix } from '@/lib/zonedTime'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'

const { t, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const help = useHelp()
// Matching ignores case and accents ("ä" is found by "a"), as the backend's does.
const router = useRouter()
const navigation = useNavigationStore()

const open = ref(false)
const ui = useUiStore()
const query = ref('')
const active = ref(0)
// The list is a listbox the field points at (aria-activedescendant): the focus stays
// where the person types, the active row is announced and kept in view (W57).
const listId = `sp-list-${useId()}`
const optionId = (i: number) => `${listId}-o${i}`
const listEl = ref<HTMLElement | null>(null)
const listShown = computed(() => !!query.value.trim() && results.value.length > 0)
function showActive() {
  void nextTick(() => {
    const row = document.getElementById(optionId(active.value))
    // The first row of a group brings its heading along.
    const heading = row?.parentElement?.previousElementSibling
    const target = heading?.matches('[data-test="group"]') ? heading : row
    target?.scrollIntoView?.({ block: 'nearest' })
  })
}
const area = ref<SearchArea>(loadArea())
const recent = ref<string[]>([])
function chooseArea(a: SearchArea) {
  area.value = a
  saveArea(a)
  active.value = 0
  if (listEl.value) listEl.value.scrollTop = 0
  void nextTick(() => inputEl.value?.focus())
}
const inputEl = ref<HTMLInputElement | null>(null)
const panelEl = ref<HTMLElement | null>(null)
// Tab stays in the palette while it's open; Escape closes it from anywhere.
useFocusTrap(panelEl, { active: () => open.value, onEscape: () => close() })
let opener: HTMLElement | null = null

interface ResultItem {
  key: string
  path: string
  label: string
  subtitle?: string
  icon: string
  area?: Exclude<SearchArea, 'all'>
  /** The source the hit is listed under (a heading above its first row). */
  group?: string
  actions?: SearchAction[]
  /** A help topic opens the Help panel instead of a page. */
  helpId?: string
  /** Text under the last row of a group, and the label at the row's end. */
  hint?: string
  more?: string
}

// DreamHub itself: pages (also by their keywords), settings with their path,
// help topics, apps and extensions (docs/archive/PLAN_SEARCH_UX.md, S2).
const dreamhub = useDreamHubSearch()
const DREAMHUB_GROUPS = { page: 'search.group.pages', setting: 'search.group.settings', help: 'search.group.help', app: 'search.group.apps' } as const
const DREAMHUB_ORDER = ['page', 'setting', 'help', 'app'] as const
function dreamhubItem(h: DreamHubHit): ResultItem {
  return { key: h.key, path: h.path ?? '', label: h.label, subtitle: h.subtitle, icon: h.icon, area: 'dreamhub', helpId: h.helpId, group: t(DREAMHUB_GROUPS[h.kind]) }
}

// Hub-contributed content (GET /api/v1/search) — debounced, and only while
// the palette is open and there's something to search for.
const hubResults = ref<ResultItem[]>([])
let debounce: ReturnType<typeof setTimeout> | undefined
let searchSeq = 0
let rawFound: SearchResult[] = []
// A failed quick search is not an empty one (F-087).
const quickFailed = ref(false)
// A slow source that failed after others had answered: the hits stay, and the list says it is incomplete (W58).
const someFailed = ref(false)
// From the first keystroke until the quick answer (and the slow sources) are in: the previous query's rows are gone meanwhile (W56).
const searching = ref(false)
watch(query, (q) => {
  clearTimeout(debounce)
  searchSeq++
  const trimmed = q.trim()
  quickFailed.value = false
  someFailed.value = false
  // The rows and actions of the previous query must not stay to be opened or run (W56).
  hubResults.value = []
  rawFound = []
  if (pending.value && !pending.value.busy && pendingRow.value.startsWith('hub:')) cancel()
  if (!open.value || trimmed === '') {
    searching.value = false
    return
  }
  searching.value = true
  const mine = ++searchSeq
  debounce = setTimeout(async () => {
    const rows = (found: SearchResult[], from: number): ResultItem[] =>
      found.map((r, i) => ({
        key: `hub:${r.hubId}:${r.path}:${r.title}:${from + i}`,
        path: r.path,
        label: r.title,
        subtitle: [t(r.hubLabel), r.subtitle].filter(Boolean).join(' · '),
        icon: navigation.navigation?.sections.flatMap((s) => s.items).find((i) => i.id === discoverIconHub(r.hubId))?.icon ?? 'search',
        area: areaOfHub(r.hubId),
        group: t(r.hubLabel),
        actions: r.actions,
      }))
    try {
      // The quick hubs first; a slow one (the guide's title search on the
      // box takes seconds) is asked again on its own and added when it answers.
      const { results, late } = await api.search(trimmed, undefined, { fast: true })
      if (mine !== searchSeq) return // a newer query is on its way
      rawFound = results ?? []
      hubResults.value = rows(rawFound, 0)
      if (!late?.length) searching.value = false
      // Titles outside the library come after the quick hubs, without holding them up.
      void discoverResults(trimmed, t as never, 4, () => ownedTitles(rawFound)).then((found) => {
        if (mine !== searchSeq || found.length === 0) return
        hubResults.value = [...hubResults.value, ...rows(found, hubResults.value.length)]
      })
      if (late?.length) {
        try {
          const more = await api.search(trimmed, undefined, { hubs: late })
          if (mine !== searchSeq) return
          hubResults.value = [...hubResults.value, ...rows(more.results ?? [], hubResults.value.length)]
        } catch {
          // What this query already found stays; only the slow sources are missing (W58).
          if (mine === searchSeq) someFailed.value = true
        } finally {
          if (mine === searchSeq) searching.value = false
        }
      }
    } catch {
      if (mine === searchSeq) {
        hubResults.value = []
        quickFailed.value = true
        searching.value = false
      }
    }
  }, 150)
})
// Titles the palette has already shown: what "did you mean" compares against
// (never an outside call).
const seenTitles = new Set<string>()
watch(hubResults, (rows) => {
  for (const r of rows) if (seenTitles.size < 500) seenTitles.add(r.label)
})
const suggestion = computed(() => {
  if (!noQuickMatch.value) return null
  const terms = [...dreamhub.terms.value, ...seenTitles, ...recent.value]
  return didYouMean(query.value, terms)
})

// An empty field: what to continue and what is on tonight, loaded once per
// opening; each part fails quietly (a hub that is off is simply not shown).
const startContinue = ref<ResultItem[]>([])
const startTonight = ref<ResultItem[]>([])
async function loadStart() {
  startContinue.value = []
  startTonight.value = []
  try {
    const c = await api.library.continue()
    startContinue.value = (c.items ?? []).slice(0, 4).map((i) => ({
      key: `continue:${i.instance}:${i.ref}`,
      path: `/library?q=${encodeURIComponent(i.showTitle ?? i.title)}`,
      label: i.showTitle ? `${i.showTitle}` : i.title,
      icon: 'library',
    }))
  } catch {
    /* no library: no row */
  }
  try {
    const bq = (await api.guide.bouquets()).bouquets[0]
    if (bq) {
      const now = Date.now() / 1000
      // Whole seconds: the guide route refuses a fraction (a 400 on the real box).
      const from = Math.floor(Math.max(zonedUnix(timeZone.value, 0, 19, 55), now))
      const until = zonedUnix(timeZone.value, 0, 21, 30)
      // Late in the evening there is no "tonight" left to show; the route refuses a window that ends before it starts (a 400 found on the box at 21:43).
      if (until - from < 30 * 60) return
      const rows = await api.guide.grid(bq.serviceReference, from, until)
      startTonight.value = rows.channels
        .flatMap((ch) => ch.events)
        .filter((e) => e.start >= from && e.duration >= 30 * 60)
        .sort((a, b) => a.start - b.start || b.duration - a.duration)
        .slice(0, 3)
        .map((e) => ({
          key: `tonight:${e.serviceReference}:${e.id}`,
          path: '/guide',
          label: e.title,
          subtitle: `${formatMoment(e.start * 1000, 'time', locale.value, timeZone.value)} · ${e.serviceName}`,
          icon: 'guide',
        }))
    }
  } catch {
    /* no guide: no row */
  }
}

// The row to act on starts at the top again whenever the list changes.
watch(query, () => {
  active.value = 0
  if (listEl.value) listEl.value.scrollTop = 0
})

// Rows whose title is the typed words, or has a word that starts with them,
// come before rows that only contain them inside a word ("andor" is in
// "Pandora"): Enter on the first row must open what was meant. Stable, so the
// hubs' own order stays within a rank.
const fold = (v: string) => v.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase()
function ranked(rows: ResultItem[], q: string): ResultItem[] {
  const w = fold(q).trim()
  if (!w) return rows
  const rank = (r: ResultItem) => {
    const l = fold(r.label)
    if (l === w) return 0
    const labelWords = l.split(/[^\p{L}\p{N}]+/u)
    return w.split(/\s+/).every((q) => labelWords.some((x) => x.startsWith(q))) ? 1 : 2
  }
  return rows.map((r, i) => ({ r, i, k: rank(r) })).sort((a, b) => a.k - b.k || a.i - b.i).map((x) => x.r)
}

// Everything found for the query, per area, before any cut: the tabs' counts.
const found = computed(() => {
  const hits = dreamhub.search(query.value)
  const rows = DREAMHUB_ORDER.flatMap((k) => hits.filter((h) => h.kind === k).map(dreamhubItem))
  // The best hit: a page whose name is exactly what was typed.
  const bestHit = hits.find((h) => h.kind === 'page' && h.exact)
  return { dreamhub: rows, best: bestHit ? dreamhubItem(bestHit) : undefined, hubs: ranked(hubResults.value, query.value) }
})
const counts = computed<Record<SearchArea, number>>(() => {
  const f = found.value
  const all = [...f.dreamhub, ...f.hubs]
  const c = { all: all.length, tv: 0, library: 0, dreamhub: 0 }
  for (const r of all) c[r.area ?? 'tv']++
  return c
})

const DREAMHUB_IN_ALL = 3
const results = computed(() => {
  const f = found.value
  const best = f.best
  const rest = f.dreamhub.filter((p) => p.key !== best?.key)
  const bestRow = best ? [{ ...best, group: t('search.bestHit') }] : []
  let list: ResultItem[] = []
  if (area.value === 'all') {
    const shown = rest.slice(0, DREAMHUB_IN_ALL)
    const hidden = rest.length - shown.length
    if (shown.length > 0 && hidden > 0) shown[shown.length - 1] = { ...shown[shown.length - 1], hint: t('search.moreInDreamHub', { count: hidden }) }
    list = [...bestRow, ...f.hubs.slice(0, 10), ...shown]
  } else if (area.value === 'dreamhub') {
    list = [...bestRow, ...rest]
  } else {
    list = f.hubs.filter((r) => r.area === area.value).slice(0, 20)
  }
  list = list.slice(0, 24)
  // The last row hands the query to the page of all results (SEARCH_PLAN.md,
  // step 2); Shift+Enter does the same from any row.
  if (query.value.trim() !== '') {
    list.push({
      key: 'all',
      path: `/search?q=${encodeURIComponent(query.value.trim())}`,
      label: t('search.allWithFilters', { query: query.value.trim() }),
      icon: 'search',
    })
  }
  return list
})

// Only the "all results" row is left: the list says "no quick match" above it.
const noQuickMatch = computed(() => query.value.trim() !== '' && results.value.length === 1 && !quickFailed.value && !searching.value)
const quickFailedShown = computed(() => query.value.trim() !== '' && results.value.length === 1 && quickFailed.value)
function retryQuick() {
  const q = query.value
  query.value = ''
  void nextTick(() => {
    query.value = q
    inputEl.value?.focus()
  })
}

function show() {
  if (!open.value) {
    const a = document.activeElement as HTMLElement | null
    // Opened with Ctrl+K from nowhere in particular (focus on the page body):
    // Esc hands the focus to the page's content, not to the body.
    opener = a && a !== document.body && a !== document.documentElement ? a : document.getElementById('main')
  }
  open.value = true
  query.value = ''
  hubResults.value = []
  active.value = 0
  recent.value = loadRecent()
  cancel()
  actionMessage.value = ''
  void dreamhub.load()
  void loadStart()
  void nextTick(() => inputEl.value?.focus())
}
function close() {
  open.value = false
  // Back to where the user was (the search field in the top bar, say).
  void nextTick(() => opener?.focus())
}
function go(item: ResultItem) {
  if (item.key !== 'all') rememberSearch(query.value)
  open.value = false
  if (item.helpId) help.open(item.helpId)
  else void router.push(item.path)
}
// A direct action on a row (docs/archive/PLAN_SEARCH_UX.md, D5): whatever changes
// something shows its preview in the popup and waits for the confirmation.
const { pending, pendingRow, message: actionMessage, failed: actionFailed, run, confirm: confirmAction, cancel, usableActions } = useResultActions((p) => {
  open.value = false
  void router.push(p)
})
function runAction(item: ResultItem, a: SearchAction) {
  rememberSearch(query.value)
  void run(item.key, item.label, a)
}
function onKeydown(e: KeyboardEvent) {
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    active.value = Math.min(active.value + 1, results.value.length - 1)
    showActive()
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    active.value = Math.max(active.value - 1, 0)
    showActive()
  } else if (e.key === 'Tab' && !e.shiftKey && document.activeElement === inputEl.value && query.value.trim() !== '') {
    // Tab on the field steps to the next area; the focus trap handles the rest.
    e.preventDefault()
    chooseArea(SEARCH_AREAS[(SEARCH_AREAS.indexOf(area.value) + 1) % SEARCH_AREAS.length])
  } else if (e.key === 'Enter' && (e.target as HTMLElement | null)?.closest('button:not([data-row])')) {
    // A focused tab, link button or suggestion takes Enter itself, as Space does (F-072).
    return
  } else if (e.key === 'Enter') {
    e.preventDefault()
    const row = results.value[active.value]
    // Ctrl/Cmd+Enter runs the row's first action (its preview opens first).
    if ((e.ctrlKey || e.metaKey) && row) {
      const a = usableActions(row.actions)[0]
      if (a) runAction(row, a)
      return
    }
    const item = e.shiftKey && query.value.trim() !== '' ? results.value[results.value.length - 1] : results.value[active.value]
    if (item) go(item)
  }
}

// Global shortcuts: Cmd/Ctrl+K always; `/` only when not already typing
// somewhere else (DESIGN.md, Interaction).
function onGlobalKeydown(e: KeyboardEvent) {
  const target = e.target as HTMLElement | null
  const typing = target?.tagName === 'INPUT' || target?.tagName === 'TEXTAREA' || target?.isContentEditable
  if ((e.key === 'k' && (e.metaKey || e.ctrlKey)) || (e.key === '/' && !typing)) {
    e.preventDefault()
    show()
  }
}

watch(() => ui.searchRequest, () => show())
onMounted(() => document.addEventListener('keydown', onGlobalKeydown))
onBeforeUnmount(() => document.removeEventListener('keydown', onGlobalKeydown))

defineExpose({ show })
</script>
