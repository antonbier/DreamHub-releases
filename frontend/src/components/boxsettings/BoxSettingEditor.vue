<!--
  The editor under a setting's row (docs/BOXSETTINGS_PLAN.md, S3): the value
  in the shape its kind has — a choice, on/off, a whole number, text, or a set
  of values to tick — and a button that asks for the preview. Nothing is sent
  to the box from here; the panel turns the value into a plan.
-->
<template>
  <form class="mt-2 rounded-sm border border-line-soft bg-field p-3" @submit.prevent="submit" @keydown.esc.stop="emit('cancel')">
    <label v-if="item.kind === 'bool'" class="flex items-center gap-2 text-[13.5px] text-text">
      <input v-model="draftBool" type="checkbox" class="size-4 accent-accent" />
      {{ item.label }}
    </label>
    <label v-else-if="item.kind === 'choice'" class="block text-[13px] text-muted">
      <span class="sr-only">{{ item.label }}</span>
      <select v-model="draftText" class="w-full rounded-sm border border-line bg-bg px-2.5 py-2 text-[13.5px] text-text">
        <option v-for="c in choicesWithCurrent" :key="c.value" :value="c.value">{{ c.label }}</option>
      </select>
    </label>
    <label v-else-if="item.kind === 'number'" class="block text-[13px] text-muted">
      <span class="sr-only">{{ item.label }}</span>
      <input v-model.number="draftNumber" type="number" step="1" class="w-full rounded-sm border border-line bg-bg px-2.5 py-2 text-[13.5px] text-text" />
    </label>
    <label v-else-if="item.kind === 'text'" class="block text-[13px] text-muted">
      <span class="sr-only">{{ item.label }}</span>
      <input v-model="draftText" type="text" maxlength="256" class="w-full rounded-sm border border-line bg-bg px-2.5 py-2 text-[13.5px] text-text" />
    </label>
    <fieldset v-else-if="item.kind === 'multichoice'" class="flex flex-wrap gap-x-4 gap-y-1.5">
      <legend class="sr-only">{{ item.label }}</legend>
      <label v-for="c in item.choices ?? []" :key="c.value" class="flex items-center gap-1.5 text-[13.5px] text-text">
        <input v-model="draftMulti" type="checkbox" :value="c.value" class="size-4 accent-accent" />
        {{ c.label }}
      </label>
    </fieldset>
    <div class="mt-3 flex justify-end gap-2">
      <button type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-bg" @click="emit('cancel')">{{ t('plan.cancel') }}</button>
      <button type="submit" class="rounded-sm bg-accent px-3 py-1.5 text-[13px] font-semibold text-bg disabled:opacity-60" :disabled="!valid || !changed">
        {{ t('boxsettings.preview') }}
      </button>
    </div>
  </form>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { BoxSetting, BoxSettingChangeRequest } from '@/api/types'

const props = defineProps<{ item: BoxSetting }>()
const emit = defineEmits<{ submit: [value: BoxSettingChangeRequest['value']]; cancel: [] }>()
const { t } = useI18n()

const cur = props.item.value
const draftBool = ref(cur === true)
const draftNumber = ref<number | string>(typeof cur === 'number' ? cur : 0)
const draftText = ref(cur == null ? '' : String(cur))
const draftMulti = ref<string[]>(Array.isArray(cur) ? cur.map(String) : [])

// A value the box has that its list of choices does not name (a long list is cut) stays selectable.
const choicesWithCurrent = computed(() => {
  const list = props.item.choices ?? []
  const v = cur == null ? '' : String(cur)
  return v === '' || list.some((c) => c.value === v) ? list : [...list, { value: v, label: v }]
})

const value = computed<BoxSettingChangeRequest['value']>(() => {
  switch (props.item.kind) {
    case 'bool':
      return draftBool.value
    case 'number':
      return Number(draftNumber.value)
    case 'multichoice':
      return draftMulti.value.map(Number).sort((a, b) => a - b)
    default:
      return draftText.value
  }
})

const valid = computed(() => props.item.kind !== 'number' || (draftNumber.value !== '' && Number.isInteger(Number(draftNumber.value))))

const changed = computed(() => {
  const v = value.value
  if (Array.isArray(v)) {
    const was = (Array.isArray(cur) ? cur : []).map(Number).sort((a, b) => a - b)
    return was.length !== v.length || was.some((x, i) => x !== v[i])
  }
  return String(v) !== String(cur ?? (props.item.kind === 'bool' ? false : ''))
})

function submit() {
  if (valid.value && changed.value) emit('submit', value.value)
}
</script>
