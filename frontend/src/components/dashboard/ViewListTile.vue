<!--
  A built-in tile that lists what one hub view source returns (POST
  /api/v1/dashboard/view) with a fixed question — today's picks, the radio now,
  the recordings not watched yet, the biggest ones, the films tonight. The same
  data a custom tile shows, with a look and a question chosen for you.
-->
<template>
  <p v-if="loading" class="text-[13px] text-faint">{{ t('common.loading') }}</p>
  <p v-else-if="unavailable" class="text-[13px] text-faint" data-test="view-unavailable">
    {{ t('dashboard.viewTile.unavailable') }}
    <RouterLink :to="fallback" class="text-accent hover:underline" data-test="view-unavailable-open">{{ t('firstSteps.go') }}</RouterLink>
  </p>
  <p v-else-if="failed" class="text-[13px] text-faint">
    <ErrorText />
    <button type="button" class="ms-2 text-accent hover:underline" data-test="view-retry" @click="load">{{ t('common.retry') }}</button>
  </p>
  <p v-else-if="items.length === 0" class="text-[13px] text-faint">{{ t(empty) }}</p>
  <ul v-else class="flex flex-col">
    <li v-for="(item, i) in items" :key="i" class="border-b border-line-soft last:border-none">
      <RouterLink
        :to="item.recording ? { path: '/stream', query: { recording: item.recording, title: item.title } } : (item.path ?? fallback)"
        class="-mx-2 block rounded-sm px-2 py-1.5 hover:bg-tile-2"
      >
        <span class="block truncate text-[14px] text-text">{{ item.title }}</span>
        <span class="block truncate text-[12.5px] text-muted">{{ line(item) }}</span>
      </RouterLink>
    </li>
  </ul>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import ErrorText from '@/components/ErrorText.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { formatBytes, formatMoment } from '@/lib/format'
import type { ViewItem } from '@/api/types'

const props = defineProps<{ source: string; query: Record<string, unknown>; empty: string; fallback: string; size?: boolean }>()
const { t, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const items = ref<ViewItem[]>([])
const loading = ref(true)
const failed = ref(false)
// The source's feature is off (no AI key for the picks, a hub switched off): not a failure.
const unavailable = ref(false)

function line(item: ViewItem): string {
  const parts: string[] = []
  if (item.subtitle) parts.push(item.subtitle)
  if (props.size && item.size) parts.push(formatBytes(item.size, locale.value))
  if (item.time) parts.push(formatMoment(item.time * 1000, 'dayTime', locale.value, timeZone.value))
  return parts.join(' · ')
}

async function load() {
  loading.value = true
  failed.value = false
  try {
    items.value = (await api.dashboard.view(props.source, props.query as never, timeZone.value ?? 'UTC')).items
  } catch (e) {
    if (e instanceof ApiError && e.code === 'source_unavailable') unavailable.value = true
    else failed.value = true
  } finally {
    loading.value = false
  }
}
onMounted(load)
</script>
