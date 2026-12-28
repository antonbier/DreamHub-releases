<!--
  Optional dashboard tile "Continue watching" (the library hub): the started
  films and next episodes of every connected server, one row of small covers
  with a progress bar (GET /api/v1/library/continue). Hidden until switched on
  in edit mode. Each cover opens its film or series page. It replaces the two
  tiles of the old Plex and Jellyfin hubs (their ids still load as this one).
  A server that is off shows the last known list and says so.
-->
<template>
  <template v-if="quiet && (loading || !hasServers || failed || items.length === 0)" />
  <p v-else-if="loading" class="text-[13px] text-faint">{{ t('common.loading') }}</p>
  <p v-else-if="!hasServers" class="text-[13px] text-faint">
    {{ t('dashboard.libraryTile.notConfigured') }}
    <RouterLink to="/settings/library" class="text-accent hover:underline">{{ t('dashboard.libraryTile.setUp') }}</RouterLink>
  </p>
  <p v-else-if="failed" class="text-[13px] text-faint">{{ t('dashboard.libraryTile.unavailable') }}</p>
  <p v-else-if="items.length === 0" class="text-[13px] text-faint">{{ t('dashboard.libraryTile.empty') }}</p>
  <template v-else>
    <ul class="flex gap-3 overflow-x-auto pb-1">
      <li v-for="it in items" :key="`${it.instance}/${it.ref}`" class="w-[96px] shrink-0">
        <RouterLink :to="target(it)" class="group block" :title="it.showTitle || it.title">
          <span class="relative block aspect-2/3 w-full overflow-hidden rounded-sm border border-line-soft bg-field">
            <PosterImage :library="it.poster ? { instance: it.instance, kind: it.poster.Kind, ref: it.poster.Ref } : undefined" :plex-width="240" fill lazy alt="" />
            <span v-if="progress(it) > 0" class="absolute inset-x-0 bottom-0 h-[3px] bg-field">
              <span class="block h-full bg-accent" :style="{ width: `${progress(it)}%` }" />
            </span>
          </span>
          <span class="mt-1 block truncate text-[12.5px] text-text group-hover:text-accent">{{ it.showTitle || it.title }}</span>
          <span v-if="it.type === 'episode'" class="block truncate text-[11.5px] text-muted">{{ episodeCode(it) }}</span>
          <span class="block truncate text-[11.5px] text-faint" data-test="continue-action-library">{{ t('dashboard.libraryTile.actionDetails') }}</span>
        </RouterLink>
      </li>
    </ul>
    <p v-if="offline" class="mt-1 text-[12px] text-warn">{{ t('dashboard.libraryTile.offline') }}</p>
  </template>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import PosterImage from '@/components/enrich/PosterImage.vue'
import { useLibrary } from '@/composables/useLibrary'
import { filmPath, seriesPath } from '@/lib/libraryLinks'
import type { LibraryContinueItem } from '@/api/types'

// `quiet`: nothing but the covers (the start page's merged tile says the rest once); `count` says how many there are.
const props = defineProps<{ quiet?: boolean }>()
const emit = defineEmits<{ count: [n: number]; failed: [failed: boolean] }>()
const { t } = useI18n()
const lib = useLibrary()
const items = ref<LibraryContinueItem[]>([])
const loading = ref(true)
const failed = ref(false)

const hasServers = computed(() => lib.hasServers.value)
const offline = computed(() => lib.servers.value.some((s) => !s.online))
// A film opens its page; an episode its series' page, on the episode's season.
const target = (it: LibraryContinueItem) => (it.type === 'movie' ? filmPath(it.instance, it.ref) : seriesPath(it.instance, it.ref))
const progress = (it: LibraryContinueItem) => (it.duration && it.viewOffset ? Math.min(100, Math.round((it.viewOffset / it.duration) * 100)) : 0)
function episodeCode(it: LibraryContinueItem): string {
  const pad = (v?: number) => String(v ?? 0).padStart(2, '0')
  return `S${pad(it.parentIndex)}E${pad(it.index)}`
}

// A failed read keeps what is shown and says so (`failed`); `reload` is the retry.
async function reload() {
  try {
    await lib.load()
    if (lib.hasServers.value) items.value = (await api.library.continue()).items.slice(0, 12)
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
