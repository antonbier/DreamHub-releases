<!--
  Start page tile "Now & next": the channels of the first bouquet with what is on
  now and what follows (GET /api/v1/guide/bouquets and /guide/nownext) — the
  guide on the start page. A row opens the guide. Shows only; recording is done
  in the guide, through its preview.
-->
<template>
  <p v-if="loading" class="text-[13px] text-faint">{{ t('common.loading') }}</p>
  <p v-else-if="failed" class="text-[13px] text-faint"><ErrorText /></p>
  <p v-else-if="rows.length === 0" class="text-[13px] text-faint">{{ t('dashboard.guideFavourites.empty') }}</p>
  <template v-else>
    <ul class="flex flex-col">
      <li v-for="r in rows" :key="r.serviceReference" class="border-b border-line-soft last:border-none">
        <RouterLink to="/guide" class="-mx-2 flex items-start gap-3 rounded-sm px-2 py-2 hover:bg-tile-2" :data-test="`now-next-${r.serviceReference}`">
          <span class="w-28 shrink-0 truncate pt-px text-[12.5px] text-muted">{{ r.serviceName }}</span>
          <span class="min-w-0 flex-1">
            <span class="block truncate text-[14px] text-text">{{ r.now?.title ?? '—' }}</span>
            <span v-if="r.next" class="block truncate text-[12.5px] text-faint">{{ t('dashboard.guideFavourites.then', { time: clock(r.next.start), title: r.next.title }) }}</span>
          </span>
        </RouterLink>
      </li>
    </ul>
    <RouterLink to="/guide" class="mt-2 inline-block text-[13px] text-accent hover:underline">{{ t('dashboard.guideFavourites.open') }}</RouterLink>
  </template>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import ErrorText from '@/components/ErrorText.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { formatMoment } from '@/lib/format'
import type { NowNext } from '@/api/types'

const MAX_ROWS = 6
const { t, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const rows = ref<NowNext[]>([])
const loading = ref(true)
const failed = ref(false)

const clock = (unix: number) => formatMoment(unix * 1000, 'time', locale.value, timeZone.value)

onMounted(async () => {
  try {
    const first = (await api.guide.bouquets()).bouquets[0]
    if (first) rows.value = (await api.guide.nowNext(first.serviceReference)).channels.slice(0, MAX_ROWS)
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
})
</script>
