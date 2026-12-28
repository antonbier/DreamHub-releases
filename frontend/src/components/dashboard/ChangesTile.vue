<!--
  Opt-in tile "Recent changes": the newest lines of the change log (GET
  /api/v1/changes) — who changed what on the box, so nothing happens unseen.
-->
<template>
  <p v-if="loading" class="text-[13px] text-faint">{{ t('common.loading') }}</p>
  <p v-else-if="failed" class="text-[13px] text-faint"><ErrorText /></p>
  <p v-else-if="changes.length === 0" class="text-[13px] text-muted">{{ t('dashboard.changesTile.none') }}</p>
  <ul v-else class="flex flex-col">
    <li v-for="c in changes" :key="c.id" class="border-b border-line-soft py-1.5 last:border-none">
      <span class="block truncate text-[14px] text-text" :title="c.summary">{{ c.summary }}</span>
      <span class="block truncate text-[12.5px] text-muted">{{ when(c.at) }}<template v-if="c.userName"> · {{ c.userName }}</template></span>
    </li>
  </ul>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import ErrorText from '@/components/ErrorText.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { formatMoment } from '@/lib/format'
import type { ChangeEntry } from '@/api/types'

const { t, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const changes = ref<ChangeEntry[]>([])
const loading = ref(true)
const failed = ref(false)
const when = (iso: string) => formatMoment(new Date(iso), 'dateTime', locale.value, timeZone.value)

onMounted(async () => {
  try {
    changes.value = (await api.changes(5)).changes
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
})
</script>
