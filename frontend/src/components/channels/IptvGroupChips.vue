<!--
  The groups of a source as chips above its list (docs/IPTV_REWORK.md §2):
  "All · Films · TV shows · News …", in the order the page gives (the
  person's language first). A chip is a toggle button; hiding a group (⋯ on a
  channel) removes its chip. The row scrolls sideways rather than wrapping
  into a wall when a source has many groups.
-->
<template>
  <div v-if="groups.length > 0" class="mb-2 flex gap-1.5 overflow-x-auto pb-1" role="group" :aria-label="t('iptv.channels.groupsLabel')" data-test="group-chips">
    <button type="button" class="shrink-0 rounded-full border px-3 py-1 text-[13px]" :class="active === undefined ? 'border-accent bg-tile-2 font-semibold text-text' : 'border-line text-muted hover:bg-tile-2'" :aria-pressed="active === undefined" data-test="chip-all" @click="emit('pick', undefined)">{{ t('netcast.all') }}</button>
    <button v-for="g in groups" :key="g.name" type="button" class="shrink-0 rounded-full border px-3 py-1 text-[13px]" :class="active === g.name ? 'border-accent bg-tile-2 font-semibold text-text' : 'border-line text-muted hover:bg-tile-2'" :aria-pressed="active === g.name" @click="emit('pick', g.name)">
      {{ g.name || '—' }} <span class="text-faint">{{ number(g.count) }}</span>
    </button>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'

defineProps<{ groups: { name: string; count: number }[]; active?: string }>()
const emit = defineEmits<{ pick: [group: string | undefined] }>()
const { t, n } = useI18n()
const number = (v: number) => n(v)
</script>
