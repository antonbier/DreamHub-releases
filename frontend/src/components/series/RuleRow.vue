<!--
  One optional recording rule: "Standard" (the plugin's global setting) or
  "Own", and when it is Own, its value (docs/PLAN_TIMERS_UX.md, D7).
-->
<template>
  <div class="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1" :data-test="`rule-${field.key}`">
    <span class="w-52 shrink-0 text-[13.5px] text-text below-sm:w-full">{{ t(`series.rules.field.${field.key}`) }}</span>
    <select :value="model?.enabled ? 'own' : 'standard'" class="rounded-sm border border-line bg-bg px-2 py-1 text-[13.5px]" :aria-label="t(`series.rules.field.${field.key}`)" data-test="rule-mode" @change="setEnabled(($event.target as HTMLSelectElement).value === 'own')">
      <option value="standard">{{ t('series.rules.standard') }}</option>
      <option value="own">{{ t('series.rules.own') }}</option>
    </select>
    <template v-if="model?.enabled">
      <select v-if="field.kind === 'folder'" :value="model.value" class="max-w-full rounded-sm border border-line bg-bg px-2 py-1 text-[13.5px]" data-test="rule-value" @change="setValue(($event.target as HTMLSelectElement).value)">
        <option v-for="d in folders" :key="d" :value="d">{{ d }}</option>
      </select>
      <input v-else-if="field.kind === 'number'" type="number" min="0" max="999" :value="model.value" class="w-24 rounded-sm border border-line bg-bg px-2 py-1 text-[13.5px]" data-test="rule-value" @input="setValue(($event.target as HTMLInputElement).value)" />
      <input v-else-if="field.kind === 'time'" type="time" :value="toTimeInput(model.value)" class="rounded-sm border border-line bg-bg px-2 py-1 text-[13.5px]" data-test="rule-value" @input="setValue(fromTimeInput(($event.target as HTMLInputElement).value))" />
      <input v-else-if="field.kind === 'text'" type="text" maxlength="120" :value="model.value" class="min-w-0 flex-1 rounded-sm border border-line bg-bg px-2 py-1 text-[13.5px]" data-test="rule-value" @input="setValue(($event.target as HTMLInputElement).value)" />
      <label v-else-if="field.kind === 'bool'" class="flex items-center gap-1.5 text-[13.5px] text-text">
        <input type="checkbox" :checked="!!model.value" class="size-4 accent-accent" data-test="rule-value" @change="setValue(($event.target as HTMLInputElement).checked)" />
        {{ t('series.rules.yes') }}
      </label>
      <span v-else-if="field.kind === 'weekdays'" class="flex flex-wrap gap-x-3 gap-y-1" data-test="rule-value">
        <label v-for="(d, i) in PLUGIN_WEEKDAYS" :key="d" class="flex items-center gap-1.5 text-[13px] text-text">
          <input type="checkbox" :checked="(model.value ?? []).includes(d)" class="size-4 accent-accent" @change="toggleDay(d)" />
          {{ dayName(i) }}
        </label>
      </span>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { PLUGIN_WEEKDAYS, fromTimeInput, toTimeInput, type RuleField } from '@/lib/markerRules'

const props = defineProps<{ field: RuleField; model: any; settings: Record<string, any> }>()
const emit = defineEmits<{ update: [value: any] }>()
const { t, locale } = useI18n()

const folders = computed<string[]>(() => {
  const g: string[] = props.settings.recordDir?.global ?? []
  const v = props.model?.value
  return v && !g.includes(v) ? [...g, v] : g
})
const dayName = (i: number) => new Intl.DateTimeFormat(locale.value, { weekday: 'short', timeZone: 'UTC' }).format(Date.UTC(2024, 0, 1 + i))

function setEnabled(on: boolean) {
  let value = props.model?.value
  // A folder rule switched on starts with the first folder the box offers.
  if (on && props.field.kind === 'folder' && !value) value = folders.value[0] ?? ''
  emit('update', { ...props.model, enabled: on, value })
}
function setValue(value: unknown) {
  emit('update', { ...props.model, value })
}
function toggleDay(d: string) {
  const cur: string[] = props.model?.value ?? []
  emit('update', { ...props.model, value: cur.includes(d) ? cur.filter((x) => x !== d) : [...cur, d] })
}
</script>
