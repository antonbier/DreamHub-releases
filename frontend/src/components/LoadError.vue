<!--
  A failed read of a list, said in the place of the list, with a way to try
  again. The same block on every AI Center and Automation screen, so a failed
  read never looks like an empty list (docs/archive/assistant/QA_PASS.md, R2 · X).
-->
<template>
  <div class="mt-4 flex flex-wrap items-center gap-3" role="alert">
    <p class="text-[13px] text-warn">{{ message }}</p>
    <button type="button" class="rounded-sm border border-line px-2.5 py-1 text-[13px] hover:bg-tile-2" @click="emit('retry')">{{ t('common.retry') }}</button>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'

defineProps<{ message: string }>()
const emit = defineEmits<{ retry: [] }>()
const { t } = useI18n()
</script>
