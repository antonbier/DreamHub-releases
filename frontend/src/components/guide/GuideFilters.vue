<!--
  GuideHub's filters (docs/design/guide-layout-mock.html): a search field and
  a "Filter" button with a count at the end of the toolbar; the button opens a
  panel of chip groups (running now, from a time of day, timer, picture, kind,
  rating); what is on shows as chips under the toolbar, each with a ✕, and
  "Reset". Several root elements on purpose: the parent's toolbar wraps, and
  the panel and the chips take whole rows. The groups that need the film
  database (kind, rating) are left out when it is off.
-->
<template>
  <div class="ms-auto flex min-w-0 items-center gap-2 below-sm:w-full">
    <input
      v-model="f.query"
      type="search"
      class="min-w-0 flex-1 rounded-sm border border-line bg-field px-3 py-2 text-[15px] text-text sm:w-56 sm:flex-none"
      :placeholder="t('guide.search')"
      :aria-label="t('guide.search')"
    />
    <button
      type="button"
      class="tap shrink-0 rounded-sm border px-3.5 py-2 text-[15px]"
      :class="open ? 'border-accent text-accent' : 'border-line text-text hover:bg-tile'"
      :aria-expanded="open"
      aria-controls="guide-filter-panel"
      @click="open = !open"
    >
      {{ t('guide.filters.label') }}<span v-if="count" class="ms-1.5 rounded-full border border-current px-1.5 text-[12px]">{{ count }}</span>
    </button>
  </div>

  <div v-if="open" id="guide-filter-panel" class="w-full basis-full rounded-sm border border-line bg-tile p-4" role="group" :aria-label="t('guide.filters.label')">
    <div class="grid grid-cols-3 gap-x-6 gap-y-4 below-lg:grid-cols-2 below-sm:grid-cols-1">
      <div>
        <h3 class="mb-1.5 text-[13px] font-semibold text-muted">{{ t('guide.filters.runs') }}</h3>
        <div class="flex flex-wrap gap-1.5">
          <button type="button" :class="chip(f.running)" :aria-pressed="f.running" @click="f.running = !f.running">{{ t('guide.filters.runningNow') }}</button>
          <button v-for="h in FROM_TIMES" :key="h" type="button" :class="chip(f.from === h)" :aria-pressed="f.from === h" @click="f.from = f.from === h ? '' : h">
            {{ t('guide.filters.from', { time: h }) }}
          </button>
        </div>
      </div>
      <div>
        <h3 class="mb-1.5 text-[13px] font-semibold text-muted">{{ t('guide.filters.timer') }}</h3>
        <div class="flex flex-wrap gap-1.5">
          <button type="button" :class="chip(f.timer === 'with')" :aria-pressed="f.timer === 'with'" @click="f.timer = f.timer === 'with' ? '' : 'with'">{{ t('guide.filters.withTimer') }}</button>
          <button type="button" :class="chip(f.timer === 'without')" :aria-pressed="f.timer === 'without'" @click="f.timer = f.timer === 'without' ? '' : 'without'">{{ t('guide.filters.withoutTimer') }}</button>
        </div>
      </div>
      <div>
        <h3 class="mb-1.5 text-[13px] font-semibold text-muted">{{ t('guide.filters.picture') }}</h3>
        <div class="flex flex-wrap gap-1.5">
          <button type="button" :class="chip(f.hd)" :aria-pressed="f.hd" @click="f.hd = !f.hd">{{ t('guide.filters.hd') }}</button>
        </div>
      </div>
      <template v-if="enrichOn">
        <div>
          <h3 class="mb-1.5 text-[13px] font-semibold text-muted">{{ t('guide.filters.kind') }}</h3>
          <div class="flex flex-wrap gap-1.5">
            <button type="button" :class="chip(f.kind === 'movie')" :aria-pressed="f.kind === 'movie'" @click="f.kind = f.kind === 'movie' ? '' : 'movie'">{{ t('guide.filters.movies') }}</button>
            <button type="button" :class="chip(f.kind === 'tv')" :aria-pressed="f.kind === 'tv'" @click="f.kind = f.kind === 'tv' ? '' : 'tv'">{{ t('guide.filters.series') }}</button>
          </div>
        </div>
        <div>
          <h3 class="mb-1.5 text-[13px] font-semibold text-muted">{{ t('guide.filters.rating') }}</h3>
          <div class="flex flex-wrap gap-1.5">
            <button v-for="r in RATINGS" :key="r" type="button" :class="chip(f.rating === r)" :aria-pressed="f.rating === r" @click="f.rating = f.rating === r ? 0 : r">
              {{ t('guide.filters.ratingFrom', { rating: fmt.format(r) }) }}
            </button>
          </div>
          <p class="mt-1.5 text-[12.5px] text-faint">{{ t('guide.filters.ratingNote') }}</p>
        </div>
      </template>
    </div>
    <div class="mt-4 flex flex-wrap items-center justify-between gap-2">
      <span class="text-[12.5px] text-faint">{{ t('guide.filters.dimNote') }}</span>
      <span class="flex gap-2">
        <button type="button" class="btn-secondary btn-sm" :disabled="!count" @click="$emit('reset')">{{ t('guide.filters.reset') }}</button>
        <button type="button" class="btn-primary btn-sm" @click="open = false">{{ t('guide.filters.done') }}</button>
      </span>
    </div>
  </div>

  <div v-if="chips.length" class="flex w-full basis-full flex-wrap items-center gap-1.5" data-test="active-filters">
    <button v-for="c in chips" :key="c.key" type="button" class="tap rounded-full border border-accent bg-accent/15 px-3 py-0.5 text-[14px] text-text" :aria-label="t('guide.filters.remove', { name: c.label })" @click="c.clear()">
      {{ c.label }} <span aria-hidden="true" class="ms-1 text-muted">✕</span>
    </button>
    <button type="button" class="tap px-2 py-0.5 text-[14px] text-muted hover:text-text" @click="$emit('reset')">{{ t('guide.filters.reset') }}</button>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { FROM_TIMES, RATINGS, type GuideFilterState } from '@/composables/useGuideFilters'

const props = defineProps<{ f: GuideFilterState; count: number; enrichOn: boolean }>()
defineEmits<{ reset: [] }>()

const { t, locale } = useI18n()
const open = ref(false)
const fmt = computed(() => new Intl.NumberFormat(locale.value, { maximumFractionDigits: 1 }))

const chip = (on: boolean) => [
  'tap rounded-full border px-3 py-1 text-[14px]',
  on ? 'border-accent bg-accent text-bg font-semibold' : 'border-line bg-field text-text hover:border-muted',
]

const chips = computed(() => {
  const f = props.f
  const out: { key: string; label: string; clear: () => void }[] = []
  if (f.query.trim()) out.push({ key: 'q', label: `“${f.query.trim()}”`, clear: () => (f.query = '') })
  if (f.running) out.push({ key: 'running', label: t('guide.filters.runningNow'), clear: () => (f.running = false) })
  if (f.from) out.push({ key: 'from', label: t('guide.filters.from', { time: f.from }), clear: () => (f.from = '') })
  if (f.timer) out.push({ key: 'timer', label: t(f.timer === 'with' ? 'guide.filters.withTimer' : 'guide.filters.withoutTimer'), clear: () => (f.timer = '') })
  if (f.hd) out.push({ key: 'hd', label: t('guide.filters.hd'), clear: () => (f.hd = false) })
  if (props.enrichOn && f.kind) out.push({ key: 'kind', label: t(f.kind === 'movie' ? 'guide.filters.movies' : 'guide.filters.series'), clear: () => (f.kind = '') })
  if (props.enrichOn && f.rating) out.push({ key: 'rating', label: t('guide.filters.ratingFrom', { rating: fmt.value.format(f.rating) }), clear: () => (f.rating = 0) })
  return out
})
</script>
