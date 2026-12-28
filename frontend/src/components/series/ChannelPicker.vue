<!--
  Which channels a marker records from (docs/PLAN_TIMERS_UX.md, T3/T4): all of
  them, or a pick of the plugin's own channel names (`activechannels`). An
  empty pick is "all".
-->
<template>
  <fieldset class="min-w-0" data-test="channel-picker">
    <legend class="text-[12.5px] text-muted">{{ t('series.channels.label') }}</legend>
    <div class="mt-1 flex flex-wrap items-center gap-x-4 gap-y-1.5">
      <label class="flex items-center gap-1.5 text-[13.5px] text-text">
        <input type="radio" :name="uid" :checked="!pick" class="accent-accent" data-test="channels-all" @change="setPick(false)" />
        {{ t('series.channels.all') }}
      </label>
      <label class="flex items-center gap-1.5 text-[13.5px] text-text">
        <input type="radio" :name="uid" :checked="pick" class="accent-accent" data-test="channels-pick" @change="setPick(true)" />
        {{ t('series.channels.pick') }}
      </label>
    </div>
    <template v-if="pick">
      <p v-if="!known.length" class="mt-2 text-[13px] text-muted">{{ t('series.channels.none') }}</p>
      <ul v-else class="mt-2 grid max-h-52 grid-cols-3 gap-x-4 gap-y-1 overflow-auto below-md:grid-cols-2 below-sm:grid-cols-1" data-test="channel-list">
        <li v-for="c in known" :key="c">
          <label class="flex items-center gap-1.5 text-[13px] text-text">
            <input type="checkbox" :checked="model.includes(c)" class="size-4 accent-accent" @change="toggle(c)" />
            <span class="truncate">{{ c }}</span>
          </label>
        </li>
      </ul>
      <p v-if="model.length === 0" class="mt-1 text-[12px] text-faint">{{ t('series.channels.emptyMeansAll') }}</p>
    </template>
  </fieldset>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'

// The names picked; empty means every channel.
const model = defineModel<string[]>({ required: true })
const props = defineProps<{ channels: string[] }>()
const { t } = useI18n()
const uid = `channels-${Math.random().toString(36).slice(2, 8)}`
const pick = ref(model.value.length > 0)
// A name the marker has that the plugin's list lacks stays listed.
const known = computed(() => [...new Set([...props.channels, ...model.value])].sort((a, b) => a.localeCompare(b)))

function setPick(on: boolean) {
  pick.value = on
  if (!on) model.value = []
}
function toggle(c: string) {
  model.value = model.value.includes(c) ? model.value.filter((x) => x !== c) : [...model.value, c]
}
</script>
