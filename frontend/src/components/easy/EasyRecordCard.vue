<!--
  "Record this?" in the simple view: the same preview-and-confirm as
  everywhere (PRINCIPLES.md) in large type — what will be recorded, any
  warning the plan carries (a clash with another recording), and two large
  buttons. Nothing is recorded before the person confirms.
-->
<template>
  <div class="rounded-sm border border-line bg-tile p-4" role="group" :aria-label="t('easy.record.title')">
    <p class="text-[15px] text-muted">{{ t('easy.record.title') }}</p>
    <p class="mt-1 text-[20px] font-semibold text-text">{{ title }}</p>
    <p class="text-[16px] text-muted">{{ detail }}</p>
    <ul v-if="plan.warnings.length > 0" class="mt-3 flex flex-col gap-1 text-[16px] text-warn">
      <li v-for="(w, i) in plan.warnings" :key="i">{{ describe(w) }}</li>
    </ul>
    <p v-if="error" class="mt-3 text-[16px] text-warn" role="alert">{{ error }}</p>
    <div class="mt-4 flex gap-3">
      <button type="button" class="btn-secondary min-h-14 flex-1 text-[17px]" :disabled="busy" @click="$emit('cancel')">{{ t('plan.cancel') }}</button>
      <button ref="confirmEl" type="button" class="btn-primary min-h-14 flex-1 text-[17px]" :disabled="busy" @click="$emit('confirm')">
        {{ busy ? t('plan.applying') : t('easy.record.confirm') }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useProblem } from '@/composables/useProblem'
import type { Plan } from '@/api/types'

defineProps<{ plan: Plan; title: string; detail: string; busy?: boolean; error?: string }>()
defineEmits<{ confirm: []; cancel: [] }>()
const { t } = useI18n()
const { describe } = useProblem()
const confirmEl = ref<HTMLButtonElement | null>(null)
onMounted(() => confirmEl.value?.focus())
</script>
