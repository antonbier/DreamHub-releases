<!--
  Opt-in tile "Continue watching" for recordings: the ones the box's player
  stopped in the middle (GET /api/v1/media/continue, read from their own cut
  lists), each with a bar and a way back into the picture. The Plex tile does
  the same for Plex.
-->
<template>
  <template v-if="quiet && (loading || failed || !available || items.length === 0)" />
  <p v-else-if="loading" class="text-[13px] text-faint">{{ t('common.loading') }}</p>
  <p v-else-if="failed" class="text-[13px] text-faint"><ErrorText /></p>
  <p v-else-if="!available" class="text-[13px] text-faint">{{ t('dashboard.continueTile.unavailable') }}</p>
  <p v-else-if="items.length === 0" class="text-[13px] text-faint">{{ t('dashboard.continueTile.empty') }}</p>
  <ul v-else class="flex flex-col">
    <li v-for="it in items.slice(0, 4)" :key="it.path" class="border-b border-line-soft last:border-none">
      <RouterLink :to="link(it)" class="-mx-2 block rounded-sm px-2 py-1.5 hover:bg-tile-2">
        <span class="block truncate text-[14px] text-text">{{ it.title }}</span>
        <span class="block text-[12.5px] text-muted">{{ t('media.continue.at', { at: formatPosition(it.resume) }) }}<template v-if="it.length"> · {{ t('media.continue.of', { length: formatPosition(it.length) }) }}</template></span>
        <span class="block text-[12px] text-accent" data-test="continue-action-recording">{{ t(it.share ? 'dashboard.continueTile.actionBrowser' : 'dashboard.continueTile.actionRecordings') }}</span>
        <span v-if="it.share" class="mt-1 block h-[3px] rounded-full bg-field"><span class="block h-full rounded-full bg-accent" :style="{ width: `${Math.round(it.share * 100)}%` }" /></span>
      </RouterLink>
    </li>
  </ul>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import ErrorText from '@/components/ErrorText.vue'
import { formatPosition } from '@/lib/format'
import type { ContinueItem } from '@/api/types'

// `quiet`: only the list (the start page's merged tile says the rest once); `count` says how many there are.
defineProps<{ quiet?: boolean }>()
const emit = defineEmits<{ count: [n: number]; failed: [failed: boolean] }>()
const { t } = useI18n()
const items = ref<ContinueItem[]>([])
const available = ref(true)
const loading = ref(true)
const failed = ref(false)

// The same way into the browser player as "Continue here" in Recordings; without a length, Recordings.
function link(it: ContinueItem) {
  return it.share ? { path: '/stream', query: { recording: it.path, title: it.title, at: it.share.toFixed(4) } } : { path: '/media' }
}

// A failed read keeps what is shown and says so (`failed`); `reload` is the retry.
async function reload() {
  try {
    const res = await api.media.continue()
    available.value = res.available
    items.value = res.items
    failed.value = false
  } catch {
    failed.value = true
  } finally {
    loading.value = false
    emit('count', items.value.length)
    emit('failed', failed.value)
  }
}

onMounted(reload)
defineExpose({ reload })
</script>
