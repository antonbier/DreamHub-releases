<!--
  Start page tile "New in the library": the titles the servers added most
  recently, as a row of covers (GET /api/v1/library/items?sort=added). A cover
  opens its film or series page. Quiet about servers it does not have: one line
  with the way to set one up.
-->
<template>
  <p v-if="loading" class="text-[13px] text-faint">{{ t('common.loading') }}</p>
  <p v-else-if="!hasServers" class="text-[13px] text-faint">
    {{ t('dashboard.libraryTile.notConfigured') }}
    <RouterLink to="/settings/media" class="text-accent hover:underline">{{ t('dashboard.libraryTile.setUp') }}</RouterLink>
  </p>
  <p v-else-if="failed" class="text-[13px] text-faint">{{ t('dashboard.libraryTile.unavailable') }}</p>
  <p v-else-if="items.length === 0" class="text-[13px] text-faint">{{ t('dashboard.libraryRecent.empty') }}</p>
  <ul v-else class="flex gap-3 overflow-x-auto pb-1">
    <li v-for="it in items" :key="`${it.instance}/${it.ref}`" class="w-[96px] shrink-0">
      <RouterLink :to="it.kind === 'film' ? filmPath(it.instance, it.ref) : seriesPath(it.instance, it.ref)" class="group block" :title="it.title">
        <span class="relative block aspect-2/3 w-full overflow-hidden rounded-sm border border-line-soft bg-field">
          <PosterImage :library="it.poster ? { instance: it.instance, kind: 'poster', ref: it.poster } : undefined" :plex-width="240" fill lazy alt="" />
        </span>
        <span class="mt-1 block truncate text-[12.5px] text-text group-hover:text-accent">{{ it.title }}</span>
        <span v-if="it.year" class="block truncate text-[11.5px] text-muted">{{ it.year }}</span>
      </RouterLink>
    </li>
  </ul>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import PosterImage from '@/components/enrich/PosterImage.vue'
import { useLibrary } from '@/composables/useLibrary'
import { filmPath, seriesPath } from '@/lib/libraryLinks'
import type { LibraryRow } from '@/api/types'

const { t } = useI18n()
const lib = useLibrary()
const items = ref<LibraryRow[]>([])
const loading = ref(true)
const failed = ref(false)
const hasServers = computed(() => lib.hasServers.value)

onMounted(async () => {
  try {
    await lib.load()
    if (lib.hasServers.value) items.value = (await api.library.items({ sort: 'added', limit: 12 })).items
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
})
</script>
