<!--
  Opt-in tile "Inbox": what an assistant or a rule has proposed and is waiting
  for a person (GET /api/v1/proposals). It only lists; Review and Apply stay in
  AI Center → Inbox, where the preview and the PIN are. The assistant's words
  are shown as plain text.
-->
<template>
  <p v-if="loading" class="text-[13px] text-faint">{{ t('common.loading') }}</p>
  <p v-else-if="failed" class="text-[13px] text-faint"><ErrorText /></p>
  <p v-else-if="items.length === 0" class="text-[13px] text-faint">{{ t('dashboard.inboxTile.empty') }}</p>
  <template v-else>
    <ul class="flex flex-col">
      <li v-for="p in items.slice(0, 4)" :key="p.id" class="border-b border-line-soft py-1.5 last:border-none">
        <span class="block truncate text-[14px] text-text">{{ label(p) }}</span>
        <span class="block truncate text-[12.5px] text-muted">{{ p.reason || p.origin }}</span>
      </li>
    </ul>
    <RouterLink :to="{ path: '/discovery', query: { tab: 'inbox' } }" class="mt-2 inline-block text-[13px] text-accent hover:underline">{{ t('dashboard.inboxTile.open', { n: items.length }) }}</RouterLink>
  </template>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import ErrorText from '@/components/ErrorText.vue'
import type { Proposal } from '@/api/types'

const { t, te } = useI18n()
const items = ref<Proposal[]>([])
const loading = ref(true)
const failed = ref(false)

// The same words the Inbox itself uses for what was proposed.
function label(p: Proposal): string {
  const key = `proposals.capability.${p.capability}`
  return te(key) ? t(key) : p.capability
}

onMounted(async () => {
  try {
    items.value = (await api.proposals.list()).proposals
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
})
</script>
