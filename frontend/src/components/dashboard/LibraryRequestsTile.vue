<!--
  Start page tile "Requests": the request manager's (Jellyseerr's) newest
  requests with their state (GET /api/v1/library/requests/list). Shows only; the
  Library's Requests tab has the rest. Without a request manager it says so
  once, with the way to set it up.
-->
<template>
  <p v-if="loading" class="text-[13px] text-faint">{{ t('common.loading') }}</p>
  <p v-else-if="!configured" class="text-[13px] text-faint">
    {{ t('dashboard.libraryRequests.notConfigured') }}
    <RouterLink to="/settings/media#jellyseerr" class="text-accent hover:underline">{{ t('dashboard.libraryTile.setUp') }}</RouterLink>
  </p>
  <p v-else-if="failed || !available" class="text-[13px] text-faint">{{ t('library.requests.off') }}</p>
  <p v-else-if="rows.length === 0" class="text-[13px] text-faint">{{ t('library.requests.none') }}</p>
  <ul v-else class="flex flex-col">
    <li v-for="r in rows" :key="r.id" class="flex items-center gap-3 border-b border-line-soft py-2 last:border-none">
      <span class="min-w-0 flex-1 truncate text-[14px] text-text">{{ r.title ?? t('library.requests.untitled', { kind: r.kind === 'film' ? t('dashboard.libraryRequests.kindFilm') : t('dashboard.libraryRequests.kindSeries'), id: r.tmdb }) }}</span>
      <span class="shrink-0 rounded-full border px-2 text-[12px]" :class="r.state === 'available' ? 'border-ok text-ok' : r.state === 'declined' || r.state === 'failed' ? 'border-warn text-warn' : 'border-line text-muted'">{{ t(`dashboard.libraryRequests.state.${r.state}`) }}</span>
    </li>
  </ul>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import type { LibraryRequestRow } from '@/api/types'

const MAX_ROWS = 5
const { t } = useI18n()
const rows = ref<LibraryRequestRow[]>([])
const loading = ref(true)
const failed = ref(false)
const configured = ref(true)
const available = ref(true)

onMounted(async () => {
  try {
    const res = await api.library.requestList(1, 'all')
    configured.value = res.configured
    available.value = res.available
    rows.value = res.items.slice(0, MAX_ROWS)
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
})
</script>
