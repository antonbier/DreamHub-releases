<!--
  The body of a "mark a season/series as seen" preview: one sentence and
  every episode that changes, in monospace like the other previews.
-->
<template>
  <p>{{ t(`${source}.${watched ? 'previewWatched' : 'previewUnwatched'}`, { count: plan.changes.length }, plan.changes.length) }}</p>
  <ul class="mt-2 flex max-h-64 flex-col gap-0.5 overflow-y-auto font-mono text-[12.5px]">
    <li v-for="(c, i) in plan.changes" :key="i" class="truncate">{{ titleOf(c.after) }}</li>
  </ul>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Plan } from '@/api/types'
import type { LibrarySource } from '@/lib/library'

const props = defineProps<{ plan: Plan; source: LibrarySource }>()
const { t } = useI18n()

const watched = computed(() => (props.plan.changes[0]?.after as { watched?: boolean } | undefined)?.watched ?? true)
function titleOf(v: unknown): string {
  return (v as { title?: string } | undefined)?.title ?? ''
}
</script>
