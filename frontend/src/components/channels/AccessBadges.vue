<!--
  The two marks of a channel that come from the box's own files: "Pay" for an
  encrypted channel (docs/PLAN_CHANNEL_LIST.md, the pay mark) and "Locked" for
  one on the parental block list (B10). Free, unlocked channels show nothing.
  One component for the bouquet, the edit mode and the finder.
-->
<template>
  <span v-if="pay" class="shrink-0 rounded-sm border border-line px-1 text-[10.5px] font-semibold text-muted" :title="t('channels.pay.tip')" data-test="pay-badge">{{ t('channels.pay.label') }}</span>
  <span v-if="locked" class="inline-flex shrink-0 items-center gap-0.5 rounded-sm border border-line px-1 text-[10.5px] font-semibold text-muted" :title="t('channels.lock.tip')" data-test="lock-badge">
    <Icon name="lock" :size="10" />{{ t('channels.lock.label') }}
  </span>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/Icon.vue'

defineProps<{ pay?: boolean; locked?: boolean }>()
const { t } = useI18n()
</script>
