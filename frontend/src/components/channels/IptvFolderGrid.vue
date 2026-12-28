<!--
  The Programme view (docs/IPTV_REWORK.md §2): a time grid over a few hours,
  one row per channel. The TV Guide page's grid reads the box's events by
  service reference, so it cannot show internet channels; this one takes its
  programmes from the folder's own list, or from the open list of a source or
  group (`items`, up to about 200 channels, the page decides), through the
  same guide files the detail panel uses. Never a grid over all channels. Positions are fractions of the window and use logical
  properties, so the time axis flips with the text direction.
-->
<template>
  <div class="rounded-sm border border-line bg-tile p-3" role="region" :aria-label="t('iptv.folderGrid.title', { name })">
    <div class="flex flex-wrap items-center gap-3">
      <h4 class="text-[14px] font-semibold">{{ t('iptv.folderGrid.title', { name }) }}</h4>
      <div class="flex items-center gap-1.5">
        <button type="button" class="rounded-sm border border-line px-2.5 py-1 text-[13px] hover:bg-tile-2" :aria-label="t('guide.earlier')" @click="from -= GRID_HOURS * 3600"><span class="inline-block rtl:-scale-x-100" aria-hidden="true">←</span></button>
        <button type="button" class="rounded-sm border border-line px-2.5 py-1 text-[13px] hover:bg-tile-2" @click="from = hourOf(Date.now() / 1000)">{{ t('guide.now') }}</button>
        <button type="button" class="rounded-sm border border-line px-2.5 py-1 text-[13px] hover:bg-tile-2" :aria-label="t('guide.later')" @click="from += GRID_HOURS * 3600"><span class="inline-block rtl:-scale-x-100" aria-hidden="true">→</span></button>
      </div>
      <span class="text-[13px] text-muted">{{ clock(from) }} – {{ clock(to) }}</span>
      <button type="button" class="ms-auto rounded-sm px-2 py-1 text-[13px] text-muted hover:bg-tile-2" @click="$emit('close')">{{ t('iptv.folderGrid.close') }}</button>
    </div>

    <p v-if="loading" class="mt-4 text-[14px] text-muted" role="status">{{ t('common.loading') }}</p>
    <p v-else-if="failed" class="mt-4 text-[14px] text-muted">{{ t('iptv.folderGrid.failed') }}</p>
    <p v-else-if="rows.length === 0" class="mt-4 text-[14px] text-muted">{{ t('iptv.folderGrid.empty') }}</p>
    <div v-else class="relative mt-4 overflow-x-auto">
      <div class="relative min-w-[36rem]">
        <div v-if="nowAt !== null" class="absolute top-0 bottom-0 w-px bg-warn" :style="{ insetInlineStart: `calc(${NAME_COL_REM}rem + (100% - ${NAME_COL_REM}rem) * ${nowAt / 100})` }" aria-hidden="true" />
        <div class="flex">
          <div class="shrink-0" :style="{ width: `${NAME_COL_REM}rem` }" />
          <div class="relative h-6 flex-1 border-b border-line-soft">
            <span v-for="m in marks" :key="m.at" class="absolute whitespace-nowrap text-[11px] text-faint" :style="{ insetInlineStart: m.percent + '%' }">{{ clock(m.at) }}</span>
          </div>
        </div>
        <div v-for="r in rows" :key="r.id" class="flex">
          <div class="flex shrink-0 items-center py-1 pe-2" :style="{ width: `${NAME_COL_REM}rem` }">
            <span class="truncate text-[13px] font-semibold text-text" :title="r.name">{{ r.name }}</span>
          </div>
          <div class="relative h-11 flex-1 border-b border-line-soft">
            <template v-for="(p, i) in r.programmes" :key="i">
              <div
                v-if="place(p)"
                class="absolute bottom-1 top-1 overflow-hidden text-ellipsis whitespace-nowrap rounded-sm px-1.5 py-1 text-[12px] text-text"
                :class="isRunning(p) ? 'bg-tile-2 ring-1 ring-onair' : 'bg-tile-2/60'"
                :style="{ insetInlineStart: place(p)!.start + '%', width: place(p)!.width + '%' }"
                :title="`${clock(p.start)} ${p.title}`"
              >
                {{ p.title }}
              </div>
            </template>
            <span v-if="r.none" class="absolute inset-y-0 start-2 flex items-center text-[12px] text-faint">{{ t('iptv.folderGrid.noGuide') }}</span>
          </div>
        </div>
      </div>
      <p v-if="skipped.length > 0" class="mt-3 text-[12.5px] text-muted">{{ t('iptv.folderGrid.missing', { names: skipped.join(', ') }) }}</p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { formatMoment } from '@/lib/format'
import { GRID_HOURS, hourMarks, hourOf, inBatches, nowPlace, placeInWindow } from '@/lib/iptvFolderGrid'
import type { GridItem } from '@/lib/iptvFolderGrid'

const NAME_COL_REM = 9
const PARALLEL = 4

// A folder is read as a list of its own; a source's or group's channels are given.
const props = defineProps<{ folderId?: number; name: string; items?: { token: string; id: number; name: string }[] }>()
defineEmits<{ close: [] }>()

const { t, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()

interface Row {
  id: number
  token: string
  name: string
  programmes: GridItem[]
  none: boolean
}

const from = ref(hourOf(Date.now() / 1000))
const to = computed(() => from.value + GRID_HOURS * 3600)
const rows = ref<Row[]>([])
const skipped = ref<string[]>([])
const loading = ref(true)
const failed = ref(false)
const nowSec = ref(Date.now() / 1000)

const clock = (s: number) => formatMoment(s * 1000, 'time', locale.value, timeZone.value)
const marks = computed(() => hourMarks(from.value, to.value))
const nowAt = computed(() => nowPlace(nowSec.value, from.value, to.value))
const place = (p: GridItem) => placeInWindow(p, from.value, to.value)
const isRunning = (p: GridItem) => p.start <= nowSec.value && nowSec.value < p.end

onMounted(async () => {
  try {
    let token = ''
    const given = props.items
    if (given) {
      rows.value = given.map((c) => ({ id: c.id, token: c.token, name: c.name, programmes: [], none: false }))
    } else {
      const list = await api.netcast.folderList(props.folderId ?? 0)
      skipped.value = list.missing
      token = list.token
      rows.value = list.channels.map((c) => ({ id: c.id, token, name: c.name, programmes: [], none: false }))
    }
    loading.value = false
    await inBatches(rows.value, PARALLEL, async (r) => {
      const g = await api.netcast.channelGuide(r.token, r.id)
      nowSec.value = g.now
      r.programmes = g.programmes
      r.none = g.programmes.length === 0
    })
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
})
</script>
