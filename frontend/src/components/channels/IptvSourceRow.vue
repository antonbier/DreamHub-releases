<!--
  One source in the navigation: dot, name, count, the groups of the source
  when it is the chosen one, and its ⋯ menu (Refresh, Programme…, Settings…).
-->
<script lang="ts">
import type { Dot } from '@/lib/iptvSources'
import type { NetcastHubSource } from '@/api/types'

export interface SourceGroupModel {
  name: string
  count: number
  active: boolean
}
export interface SourceRowModel {
  source: NetcastHubSource
  count?: number
  dot: Dot
  // The source itself is the chosen scope, and no group of it is.
  activeAll: boolean
  // The source is the scope (with or without a group).
  active: boolean
  groups?: SourceGroupModel[]
  // What the source answered when it could not be read.
  problem?: string
}
</script>

<template>
  <li>
    <div class="relative flex items-center">
      <button type="button" class="flex min-w-0 grow items-center justify-between gap-2 rounded-sm px-3 py-1.5 text-start text-[14px]" :class="row.activeAll ? 'bg-tile-2 font-semibold text-text' : 'text-muted hover:bg-tile'" :aria-current="row.activeAll ? 'true' : undefined" :disabled="!openable(row.source)" @click="emit('select')">
        <span class="flex min-w-0 items-center gap-2">
          <span class="h-2 w-2 shrink-0 rounded-full" :class="dotClass" role="img" :aria-label="t(`iptv.sources.dot_${row.dot}`)" />
          <span class="truncate">{{ row.source.name }}</span>
        </span>
        <span v-if="row.count !== undefined" class="shrink-0 text-[12px] text-faint">{{ number(row.count) }}</span>
      </button>
      <button type="button" class="shrink-0 rounded-sm px-2 py-1 text-[14px] text-muted hover:bg-tile-2" aria-haspopup="menu" :aria-expanded="menuOpen" :aria-label="t('iptv.sources.menu', { name: row.source.name })" data-test="source-menu" @click="emit('menu')" @keydown.esc="menuOpen && emit('menu')">⋯</button>
      <div v-if="menuOpen" class="absolute z-20 mt-1 w-44 rounded-sm border border-line bg-side p-1 text-[13.5px] shadow-lg" style="inset-inline-end: 0; top: 100%" role="menu" @keydown.esc.stop="emit('menu')">
        <button type="button" role="menuitem" class="block w-full rounded-sm px-3 py-1.5 text-start hover:bg-tile-2 disabled:text-faint" :disabled="!openable(row.source)" data-test="source-refresh" @click="emit('act', 'refresh')">{{ t('iptv.sources.refresh') }}</button>
        <button type="button" role="menuitem" class="block w-full rounded-sm px-3 py-1.5 text-start hover:bg-tile-2 disabled:text-faint" :disabled="!openable(row.source)" data-test="source-programme" @click="emit('act', 'programme')">{{ t('iptv.sources.programme') }}</button>
        <button v-if="canManage" type="button" role="menuitem" class="block w-full rounded-sm px-3 py-1.5 text-start hover:bg-tile-2" data-test="source-settings" @click="emit('act', 'settings')">{{ t('iptv.sources.settings') }}</button>
      </div>
    </div>
    <ul v-if="row.groups" class="mb-1 ms-3 border-s border-line-soft ps-2" data-test="source-groups">
      <li v-for="g in row.groups" :key="g.name">
        <button type="button" class="flex w-full items-center justify-between gap-2 rounded-sm px-2 py-1 text-start text-[13px]" :class="g.active ? 'bg-tile-2 font-semibold text-text' : 'text-muted hover:bg-tile'" :aria-current="g.active ? 'true' : undefined" @click="emit('select', g.name)">
          <span class="truncate">{{ g.name || '—' }}</span>
          <span class="shrink-0 text-[11.5px] text-faint">{{ number(g.count) }}</span>
        </button>
      </li>
    </ul>
  </li>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { openable } from '@/lib/iptvSources'

const props = defineProps<{ row: SourceRowModel; canManage: boolean; menuOpen: boolean }>()
const emit = defineEmits<{ select: [group?: string]; menu: []; act: [action: 'refresh' | 'programme' | 'settings'] }>()
const { t, n: formatNumber } = useI18n()
const number = (v: number) => formatNumber(v)
const dotClass = computed(() => ({ ok: 'bg-ok', busy: 'bg-accent animate-pulse', problem: 'bg-warn', idle: 'bg-faint' })[props.row.dot])
</script>
