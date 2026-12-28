<!--
  The Mediathek's filters (docs/design/library-filters-mock.html): under the
  search row, a panel of chips — place, genre, age rating, runtime, year,
  rating, added — each with how many titles it holds, and above the list the
  chips that are on (one tap takes one off). Every list of values is "any of";
  different filters combine with AND. A title on several servers passes when
  any of its entries does. Titles that lack the data a filter needs are not
  guessed at: the line under the panel says how many were left out.
-->
<template>
  <div data-testid="library-filter">
    <div v-if="activeChips.length" class="mt-3 flex flex-wrap items-center gap-1.5" data-testid="library-filter-active">
      <button
        v-for="c in activeChips"
        :key="c.key"
        type="button"
        class="rounded-full border border-accent bg-accent/15 px-2.5 py-0.5 text-[13px] hover:bg-accent/25"
        :aria-label="t('library.filter.remove', { filter: c.text })"
        data-testid="library-filter-chip"
        @click="c.remove()"
      >{{ c.text }} <span aria-hidden="true" class="ms-1 opacity-70">✕</span></button>
      <button type="button" class="ms-1 text-[13px] text-accent hover:underline" data-testid="library-filter-clear" @click="clear">{{ t('library.filter.clear') }}</button>
    </div>

    <div v-if="open" class="mt-3 rounded-lg border border-line bg-tile p-4" data-testid="library-filter-panel">
      <div class="grid grid-cols-4 gap-x-6 gap-y-4 below-lg:grid-cols-2 below-sm:grid-cols-1">
        <fieldset v-if="places.length > 1" class="min-w-0">
          <legend class="mb-1.5 text-[12.5px] font-semibold text-muted">{{ t('library.filter.place') }}</legend>
          <div class="flex flex-wrap gap-1.5">
            <button v-for="p in places" :key="p.id" type="button" :class="chip(model.places.includes(p.id))" :aria-pressed="model.places.includes(p.id)" data-testid="library-filter-place" @click="toggle('places', p.id)">
              {{ p.label }}<small class="ms-1 opacity-60">{{ p.count }}</small>
            </button>
          </div>
        </fieldset>

        <fieldset class="min-w-0">
          <legend class="mb-1.5 text-[12.5px] font-semibold text-muted">{{ t('library.filter.genre') }} <span class="font-normal text-faint">{{ t('library.filter.anyOf') }}</span></legend>
          <div class="flex flex-wrap gap-1.5">
            <button v-for="g in shownGenres" :key="g.name" type="button" :class="chip(model.genres.includes(g.name))" :aria-pressed="model.genres.includes(g.name)" data-testid="library-filter-genre" @click="toggle('genres', g.name)">
              {{ g.name }}<small class="ms-1 opacity-60">{{ g.count }}</small>
            </button>
            <button v-if="(facets?.genres.length ?? 0) > GENRES_SHOWN" type="button" class="px-1 text-[13px] text-accent hover:underline" data-testid="library-filter-genre-more" @click="allGenres = !allGenres">
              {{ allGenres ? t('library.filter.less') : t('library.filter.more') }}
            </button>
          </div>
        </fieldset>

        <fieldset class="min-w-0">
          <legend class="mb-1.5 text-[12.5px] font-semibold text-muted">{{ t('library.filter.age') }}</legend>
          <div class="flex flex-wrap gap-1.5">
            <button v-for="a in AGES" :key="a" type="button" :class="chip(model.ages.includes(a))" :aria-pressed="model.ages.includes(a)" data-testid="library-filter-age" @click="toggle('ages', a)">
              {{ a === 'unknown' ? t('library.filter.unknown') : a }}<small v-if="facets" class="ms-1 opacity-60">{{ facets.ages[a] ?? 0 }}</small>
            </button>
          </div>
        </fieldset>

        <fieldset class="min-w-0">
          <legend class="mb-1.5 text-[12.5px] font-semibold text-muted">{{ t('library.filter.runtime') }}</legend>
          <div class="flex flex-wrap gap-1.5">
            <button v-for="r in RUNTIMES" :key="r" type="button" :class="chip(model.runtimes.includes(r))" :aria-pressed="model.runtimes.includes(r)" data-testid="library-filter-runtime" @click="toggle('runtimes', r)">
              {{ t('library.filter.minutes', { range: runtimeLabel(r) }) }}<small v-if="facets" class="ms-1 opacity-60">{{ facets.runtimes[r] ?? 0 }}</small>
            </button>
          </div>
        </fieldset>

        <fieldset class="min-w-0">
          <legend class="mb-1.5 text-[12.5px] font-semibold text-muted">{{ t('library.filter.year') }}</legend>
          <div class="flex items-center gap-2 text-[13px]">
            <input type="number" inputmode="numeric" :min="yearMin" :max="yearMax" :value="model.yearFrom || ''" :placeholder="String(yearMin)" class="w-20 rounded-sm border border-line bg-field px-2 py-1" :aria-label="t('library.filter.yearFrom')" data-testid="library-filter-year-from" @change="setYear('yearFrom', $event)" />
            <span aria-hidden="true">–</span>
            <input type="number" inputmode="numeric" :min="yearMin" :max="yearMax" :value="model.yearTo || ''" :placeholder="String(yearMax)" class="w-20 rounded-sm border border-line bg-field px-2 py-1" :aria-label="t('library.filter.yearTo')" data-testid="library-filter-year-to" @change="setYear('yearTo', $event)" />
          </div>
        </fieldset>

        <fieldset class="min-w-0">
          <legend class="mb-1.5 text-[12.5px] font-semibold text-muted">{{ t('library.filter.rating') }}</legend>
          <div class="flex flex-wrap gap-1.5">
            <button v-for="r in RATINGS" :key="r" type="button" :class="chip(model.ratingMin === r)" :aria-pressed="model.ratingMin === r" data-testid="library-filter-rating" @click="set({ ratingMin: model.ratingMin === r ? 0 : r })">{{ t('library.filter.ratingFrom', { n: r }) }}</button>
          </div>
        </fieldset>

        <fieldset class="min-w-0">
          <legend class="mb-1.5 text-[12.5px] font-semibold text-muted">{{ t('library.filter.added') }}</legend>
          <div class="flex flex-wrap gap-1.5">
            <button v-for="a in ADDED" :key="a" type="button" :class="chip(model.added === a)" :aria-pressed="model.added === a" data-testid="library-filter-added" @click="set({ added: model.added === a ? '' : a })">{{ t(`library.filter.addedOpt.${a}`) }}</button>
          </div>
        </fieldset>
      </div>
      <div class="mt-4 flex justify-end">
        <button type="button" class="rounded-md border border-line px-3 py-1.5 text-[13.5px] hover:bg-tile-2 disabled:opacity-50" :disabled="activeChips.length === 0" @click="clear">{{ t('library.filter.clear') }}</button>
      </div>
    </div>

    <p v-if="hidden > 0" class="mt-2 text-[13px] text-muted" role="status" data-testid="library-filter-hidden">{{ t('library.filter.hidden', { n: hidden }, hidden) }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { LibraryFacets } from '@/api/types'
import { ADDED, AGES, RATINGS, RUNTIMES, emptyExtra, runtimeLabel, type LibraryExtraFilters } from '@/lib/libraryFilters'

const props = defineProps<{
  open: boolean
  facets: LibraryFacets | null
  /** The places a title can lie (servers and boxes) with their names and counts. */
  places: { id: string; label: string; count: number }[]
  hidden: number
}>()
const model = defineModel<LibraryExtraFilters>({ required: true })
const { t } = useI18n()

const GENRES_SHOWN = 8
const allGenres = ref(false)
const shownGenres = computed(() => {
  const all = props.facets?.genres ?? []
  // A chosen genre stays visible even when it is not among the top ones.
  const top = all.slice(0, GENRES_SHOWN)
  const picked = model.value.genres.filter((g) => !top.some((x) => x.name === g)).map((g) => all.find((x) => x.name === g) ?? { name: g, count: 0 })
  return allGenres.value ? all : [...top, ...picked]
})
const yearMin = computed(() => props.facets?.yearMin || 1900)
const yearMax = computed(() => props.facets?.yearMax || new Date().getFullYear())

const chip = (on: boolean) => ['rounded-full border px-2.5 py-0.5 text-[13px]', on ? 'border-accent bg-accent font-semibold text-bg' : 'border-line bg-field hover:bg-tile-2']

function set(p: Partial<LibraryExtraFilters>) {
  model.value = { ...model.value, ...p }
}
type ListKey = 'genres' | 'places' | 'ages' | 'runtimes'
function toggle(k: ListKey, v: string) {
  const cur = model.value[k]
  set({ [k]: cur.includes(v) ? cur.filter((x) => x !== v) : [...cur, v] } as Partial<LibraryExtraFilters>)
}
function setYear(k: 'yearFrom' | 'yearTo', e: Event) {
  const n = Number.parseInt((e.target as HTMLInputElement).value, 10)
  set({ [k]: Number.isFinite(n) && n > 0 ? n : 0 } as Partial<LibraryExtraFilters>)
}
function clear() {
  model.value = emptyExtra()
}

const placeLabel = (id: string) => props.places.find((p) => p.id === id)?.label ?? id
const activeChips = computed(() => {
  const m = model.value
  const out: { key: string; text: string; remove: () => void }[] = []
  for (const p of m.places) out.push({ key: `p:${p}`, text: `${t('library.filter.place')}: ${placeLabel(p)}`, remove: () => toggle('places', p) })
  for (const g of m.genres) out.push({ key: `g:${g}`, text: `${t('library.filter.genre')}: ${g}`, remove: () => toggle('genres', g) })
  for (const a of m.ages) out.push({ key: `a:${a}`, text: `${t('library.filter.age')}: ${a === 'unknown' ? t('library.filter.unknown') : a}`, remove: () => toggle('ages', a) })
  for (const r of m.runtimes) out.push({ key: `r:${r}`, text: `${t('library.filter.runtime')}: ${t('library.filter.minutes', { range: runtimeLabel(r) })}`, remove: () => toggle('runtimes', r) })
  if (m.yearFrom || m.yearTo) out.push({ key: 'y', text: `${t('library.filter.year')}: ${m.yearFrom || yearMin.value}–${m.yearTo || yearMax.value}`, remove: () => set({ yearFrom: 0, yearTo: 0 }) })
  if (m.ratingMin) out.push({ key: 'rt', text: `${t('library.filter.rating')}: ${t('library.filter.ratingFrom', { n: m.ratingMin })}`, remove: () => set({ ratingMin: 0 }) })
  if (m.added) out.push({ key: 'ad', text: `${t('library.filter.added')}: ${t(`library.filter.addedOpt.${m.added}`)}`, remove: () => set({ added: '' }) })
  return out
})
</script>
