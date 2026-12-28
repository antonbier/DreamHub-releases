<!--
  The status line of the Vavoo proxy (docs/PLAN_CHANNEL_LIST.md, V1). It lives
  on the IPTV page (R3); in the channel list it shows up only as a warning
  with a link there (prop "warn"), and only when the helper has a problem. Vavoo
  entries in a bouquet play through a small proxy on the box; without it the
  TV says "Unknown media type". DreamHub keeps it running while a bouquet
  needs it; this line says where it stands, names the cost, and has "Start now".
-->
<template>
  <div v-if="show" class="mt-3 flex flex-wrap items-center gap-2 rounded-sm border border-line bg-tile px-3 py-2 text-[13.5px]" data-test="vavoo-line" role="status">
    <span class="h-2 w-2 shrink-0 rounded-full" :class="status.state === 'running' ? 'bg-ok' : 'bg-warn'" aria-hidden="true" />
    <span v-if="warn" class="min-w-0 flex-1 text-text" data-test="vavoo-warn">
      {{ t('channels.vavoo.warn', { n: status.entries }, status.entries) }}
      <RouterLink to="/iptv" class="text-accent hover:underline" data-test="vavoo-open-iptv">{{ t('channels.vavoo.openIptv') }}</RouterLink>
    </span>
    <span v-else class="min-w-0 flex-1 text-text">
      <span class="block" data-test="vavoo-about">{{ t('channels.vavoo.about') }}</span>
      {{ t(`channels.vavoo.${status.state}`, { n: status.entries, mb: status.memoryMB }, status.entries) }}
      <span class="text-faint">{{ t('channels.vavoo.cost', { mb: status.memoryMB }) }}</span>
    </span>
    <button v-if="canStart && !warn" type="button" class="rounded-sm border border-line px-3 py-1 text-accent hover:bg-tile-2 disabled:opacity-50" :disabled="starting" @click="start">
      {{ starting ? t('common.loading') : t('channels.vavoo.start') }}
    </button>
    <span v-if="failed" class="basis-full text-warn" role="alert">{{ t('channels.vavoo.failed') }}</span>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { useAuth } from '@/composables/useAuth'
import type { VavooProxyStatus } from '@/api/types'

const props = defineProps<{ warn?: boolean }>()
const { t } = useI18n()
const { can } = useAuth()
const status = ref<VavooProxyStatus>({ state: 'unavailable', enabled: true, entries: 0, memoryMB: 40 })
const starting = ref(false)
const failed = ref(false)

// The line is there while it has something to say: entries need the proxy, or
// it runs. A box without Vavoo entries sees nothing.
const show = computed(() => (props.warn ? ['stopped', 'off', 'lowMemory'] : ['running', 'stopped', 'off', 'lowMemory']).includes(status.value.state))
const canStart = computed(() => status.value.state !== 'running' && status.value.state !== 'lowMemory' && can('channels.manage'))

async function load() {
  try {
    status.value = await api.channels.vavooProxy()
  } catch {
    // the line stays hidden when the status cannot be read
  }
}

async function start() {
  starting.value = true
  failed.value = false
  try {
    status.value = await api.channels.startVavooProxy()
  } catch {
    failed.value = true
  } finally {
    starting.value = false
  }
}

onMounted(load)

</script>
