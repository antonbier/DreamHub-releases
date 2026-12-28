<!--
  The sources in the IPTV page's navigation (docs/IPTV_REWORK.md §1): each with
  a state dot and its channel count, Netcast's sources as one row that unfolds,
  and a ⋯ menu per source with Refresh, Programme… and (for those who manage
  the channel list) Settings…. "+ Add source" sits below the list. The page
  owns what is open and which scope is chosen; this only draws the rows and
  says what was asked for.
-->
<template>
  <div>
    <ul class="space-y-0.5" :aria-label="t('iptv.sources.list')">
      <li v-if="netcast.length > 0">
        <div class="flex items-center">
          <button type="button" class="flex min-w-0 grow items-center justify-between gap-2 rounded-sm px-3 py-1.5 text-start text-[14px]" :class="netcastActive ? 'font-semibold text-text' : 'text-muted hover:bg-tile'" :aria-expanded="netcastUnfolded" aria-controls="iptv-netcast-rows" data-test="netcast-row" @click="netcastOpen = !netcastOpen">
            <span class="flex min-w-0 items-center gap-2">
              <span class="shrink-0 text-[11px]" aria-hidden="true">{{ netcastUnfolded ? '▾' : '▸' }}</span>
              <span class="truncate">{{ t('iptv.sources.netcast') }}</span>
            </span>
            <span class="flex shrink-0 items-center gap-1.5 text-[12px] text-faint">
              <span v-if="netcastProblems > 0" class="h-2 w-2 rounded-full bg-warn" :title="t('iptv.sources.problems', { n: netcastProblems }, netcastProblems)" role="img" :aria-label="t('iptv.sources.problems', { n: netcastProblems }, netcastProblems)" />
              {{ number(netcast.length) }}
            </span>
          </button>
        </div>
        <ul v-show="netcastUnfolded" id="iptv-netcast-rows" class="mb-1 ms-3 border-s border-line-soft ps-1">
          <SourceRow v-for="r in netcast" :key="r.source.ref" :row="r" :can-manage="canManage" :menu-open="menuFor === r.source.ref" @select="(g) => emit('select', r.source.id, g)" @menu="toggleMenu(r.source.ref)" @act="(a) => act(a, r.source.id)" />
        </ul>
      </li>
      <SourceRow v-for="r in own" :key="r.source.ref" :row="r" :can-manage="canManage" :menu-open="menuFor === r.source.ref" @select="(g) => emit('select', r.source.id, g)" @menu="toggleMenu(r.source.ref)" @act="(a) => act(a, r.source.id)" />
    </ul>
    <p v-if="netcast.length === 0 && own.length === 0" class="px-3 py-1 text-[12.5px] text-faint">{{ t('iptv.sources.none') }}</p>
    <button v-if="canManage" type="button" class="mt-2 flex w-full items-center gap-2 rounded-sm px-3 py-1.5 text-start text-[14px] text-accent hover:bg-tile" data-test="add-source" @click="emit('add')">
      {{ t('iptv.sources.add') }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import SourceRow from '@/components/channels/IptvSourceRow.vue'
import type { SourceRowModel } from '@/components/channels/IptvSourceRow.vue'

const props = defineProps<{ netcast: SourceRowModel[]; own: SourceRowModel[]; canManage: boolean }>()
const emit = defineEmits<{
  select: [sid: string, group?: string]
  refresh: [sid: string]
  programme: [sid: string]
  settings: [sid: string]
  add: []
}>()

const { t, n: formatNumber } = useI18n()
const number = (v: number) => formatNumber(v)

const menuFor = ref('')
function toggleMenu(ref_: string) {
  menuFor.value = menuFor.value === ref_ ? '' : ref_
}
function act(a: 'refresh' | 'programme' | 'settings', sid: string) {
  menuFor.value = ''
  if (a === 'refresh') emit('refresh', sid)
  else if (a === 'programme') emit('programme', sid)
  else emit('settings', sid)
}

// Netcast's row unfolds by itself when one of its sources is the chosen scope or has a problem.
const netcastOpen = ref(false)
const netcastActive = computed(() => props.netcast.some((r) => r.active || r.activeAll))
const netcastProblems = computed(() => props.netcast.filter((r) => r.dot === 'problem').length)
const netcastUnfolded = computed(() => netcastOpen.value || netcastActive.value)
watch(netcastActive, (on) => {
  if (on) netcastOpen.value = true
})
</script>
