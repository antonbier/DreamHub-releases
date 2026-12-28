<!--
  The bar that pins to the bottom while recordings are ticked (MediaHubView). The
  actions people use all the time stay in view — rename by scheme, move, move to
  the trash — and the specialised tools for covers, Kodi files and ad detection sit
  behind "More" (review of 2026-12-06: six actions at once made it hard to see
  which one to press).
-->
<template>
  <div class="sticky bottom-3 z-20 mt-3 rounded-sm border border-line bg-tile px-3 py-2 text-[13.5px] shadow-lg" data-test="selection-bar">
    <div class="flex flex-wrap items-center gap-3">
      <span class="text-text">{{ t('media.selected', { count }, count) }}</span>
      <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2" data-test="clear" @click="emit('clear')">{{ t('media.clearSelection') }}</button>
      <button v-if="canSelectAll" type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2" data-test="select-all" @click="emit('selectAll')">
        {{ t('media.selectAll') }}
      </button>
      <!-- The actions wrap as one group: on a phone they start at the same edge instead of
           leaving one button alone on a row. -->
      <div class="flex w-full flex-wrap items-center gap-2 sm:ms-auto sm:w-auto">
        <button type="button" class="rounded-sm px-3 py-1.5 text-accent hover:bg-tile-2 disabled:opacity-60" :disabled="busy" data-test="rename-open" @click="emit('batch')">
          {{ t('media.batch.open') }}
        </button>
        <button type="button" class="rounded-sm px-3 py-1.5 text-accent hover:bg-tile-2 disabled:opacity-60" :disabled="busy" data-testid="move-open" @click="emit('move')">
          {{ t('media.move.open') }}
        </button>
        <button
          v-if="hasMore"
          type="button"
          class="rounded-sm px-3 py-1.5 text-accent hover:bg-tile-2"
          :aria-expanded="moreOpen"
          aria-controls="selection-more"
          data-test="more"
          @click="moreOpen = !moreOpen"
        >
          {{ t('media.moreActions') }}
        </button>
        <button type="button" class="btn-primary" :disabled="busy" data-test="trash-open" @click="emit('trash')">
          {{ t('media.moveSelectedToTrash') }}
        </button>
      </div>
    </div>
    <div v-if="hasMore && moreOpen" id="selection-more" class="mt-2 flex flex-wrap items-center gap-2 border-t border-line-soft pt-2" data-test="more-actions">
      <button v-if="showCovers" type="button" class="rounded-sm px-3 py-1.5 text-accent hover:bg-tile-2 disabled:opacity-60" :disabled="busy" data-test="covers-open" @click="emit('covers')">
        {{ t('media.covers.open') }}
      </button>
      <button v-if="showCovers" type="button" class="rounded-sm px-3 py-1.5 text-accent hover:bg-tile-2 disabled:opacity-60" :disabled="busy" data-testid="kodi-open" @click="emit('kodi')">
        {{ t('media.kodi.open') }}
      </button>
      <button v-if="showAds" type="button" class="rounded-sm px-3 py-1.5 text-accent hover:bg-tile-2 disabled:opacity-60" :disabled="busy || adsStarting" data-test="ads-detect" @click="emit('ads')">
        {{ t('media.ads.detect') }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'

const props = defineProps<{
  count: number
  canSelectAll: boolean
  /** Something else is open or running: every action waits. */
  busy: boolean
  /** The cover and Kodi tools need a title source (TMDB). */
  showCovers: boolean
  showAds: boolean
  adsStarting?: boolean
}>()
const emit = defineEmits<{
  clear: []
  selectAll: []
  batch: []
  move: []
  trash: []
  covers: []
  kodi: []
  ads: []
}>()
const { t } = useI18n()
const moreOpen = ref(false)
const hasMore = computed(() => props.showCovers || props.showAds)
</script>
