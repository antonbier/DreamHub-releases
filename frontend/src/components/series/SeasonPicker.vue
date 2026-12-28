<!--
  Which seasons a marker records (docs/PLAN_TIMERS_UX.md, T3/T4): every season,
  from season n on (from episode m of it), or specials only. A hand-made list
  from the plugin itself ("manual") is shown, not editable here.
-->
<template>
  <fieldset class="min-w-0" data-test="season-picker">
    <legend class="text-[12.5px] text-muted">{{ t('series.seasons.label') }}</legend>
    <p v-if="model.mode === 'manual'" class="mt-1 text-[13px] text-text" data-test="season-manual">
      {{ t('series.seasons.manual', { list: (model.seasons ?? []).join(', ') || '–' }) }}
    </p>
    <div class="mt-1 flex flex-wrap items-center gap-x-4 gap-y-1.5">
      <label v-for="m in MODES" :key="m" class="flex items-center gap-1.5 text-[13.5px] text-text">
        <input type="radio" :name="uid" :value="m" :checked="model.mode === m" class="accent-accent" :data-test="`season-${m}`" @change="setMode(m)" />
        {{ t(`series.seasons.${m}`) }}
      </label>
    </div>
    <div v-if="model.mode === 'from'" class="mt-2 flex flex-wrap items-center gap-2 text-[13px] text-muted">
      <label class="flex items-center gap-1.5">
        {{ t('series.seasons.fromSeason') }}
        <input type="number" min="1" max="100" :value="model.from ?? 1" class="w-20 rounded-sm border border-line bg-bg px-2 py-1 text-[13.5px] text-text" data-test="season-from" @input="update({ from: num($event) })" />
      </label>
      <label class="flex items-center gap-1.5">
        {{ t('series.seasons.fromEpisode') }}
        <input type="number" min="0" max="100000" :value="model.episode ?? 0" class="w-24 rounded-sm border border-line bg-bg px-2 py-1 text-[13.5px] text-text" data-test="season-episode" @input="update({ episode: num($event) })" />
      </label>
    </div>
  </fieldset>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { SeasonChoice } from '@/api/types'

const model = defineModel<SeasonChoice>({ required: true })
const { t } = useI18n()
const uid = `seasons-${Math.random().toString(36).slice(2, 8)}`
const MODES = ['all', 'from', 'specials'] as const

const num = (e: Event) => Math.max(0, Math.floor(Number((e.target as HTMLInputElement).value) || 0))
function setMode(m: (typeof MODES)[number]) {
  model.value = m === 'from' ? { mode: 'from', from: model.value.from || 1, episode: model.value.episode ?? 0 } : { mode: m }
}
function update(p: Partial<SeasonChoice>) {
  model.value = { ...model.value, ...p, mode: 'from' }
}
</script>
