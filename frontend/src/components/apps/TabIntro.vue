<!--
  The one plain sentence a tab opens with, and — on tabs that have
  settings — the button, gear and name, that opens them.
-->
<template>
  <div class="mt-3 flex flex-wrap items-start gap-x-3 gap-y-2">
    <p class="min-w-0 flex-1 basis-60 text-[13px] text-muted">{{ text }}</p>
    <!-- The settings are named in words, not a bare icon (review of 2026-12-06): nobody has to guess what the gear does. -->
    <button
      v-if="gearLabel"
      type="button"
      class="tap inline-flex shrink-0 items-center gap-1.5 rounded-sm border border-line px-2.5 py-1 text-[13px] text-muted hover:bg-tile-2 hover:text-text"
      data-test="tab-settings"
      @click="emit('gear')"
    >
      <Icon name="settings" :size="16" />
      <span>{{ gearLabel }}</span>
    </button>
  </div>
</template>

<script setup lang="ts">
import Icon from '@/components/Icon.vue'

defineProps<{ text: string; gearLabel?: string }>()
const emit = defineEmits<{ gear: [] }>()
</script>
