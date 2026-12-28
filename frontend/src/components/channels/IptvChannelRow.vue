<!--
  A channel of the IPTV Channels screen as one line of the list: logo, name
  (with its group, and the provider where "All" mixes several), what runs now
  with its progress, and what comes next. As high as every other line (the
  list is windowed). A click plays it on the TV; the star is the profile's.
  `tab` is the roving tabindex of the keyboard navigation.
-->
<template>
  <div class="relative flex h-[52px] items-center gap-3 rounded-sm border px-2 hover:bg-tile-2" :class="selected ? 'border-accent bg-tile-2' : playing ? 'border-onair bg-tile' : 'border-transparent'" :draggable="draggable || undefined" @dragstart="draggable && emit('drag', $event)">
    <component
      :is="canPlay || selecting ? 'button' : 'div'"
      :type="canPlay || selecting ? 'button' : undefined"
      :tabindex="canPlay || selecting ? tab : undefined"
      class="flex min-w-0 grow items-center gap-3 text-start"
      :aria-label="selecting ? t('iptv.channels.select.pick', { name: row.c.name }) : canPlay ? t('netcast.playNamed', { name: row.c.name }) : undefined"
      :aria-pressed="selecting ? !!selected : undefined"
      :aria-busy="busy || undefined"
      @click="(canPlay || selecting) && emit('play')"
    >
      <span v-if="selecting" class="flex h-5 w-5 shrink-0 items-center justify-center rounded-sm border" :class="selected ? 'border-accent bg-accent text-bg' : 'border-line'" aria-hidden="true"><Icon v-if="selected" name="check" :size="14" /></span>
      <span class="block h-9 w-14 shrink-0 overflow-hidden rounded-sm bg-tile-2">
        <NetcastLogo :token="row.token" :id="row.c.id" :name="row.c.name" :has-logo="true" />
      </span>
      <span class="block w-48 shrink-0 below-md:w-auto below-md:min-w-0 below-md:grow">
        <span class="flex items-center gap-1">
          <span class="min-w-0 truncate text-[14px] font-semibold text-text">{{ row.c.name }}</span>
          <span v-if="guideState" class="shrink-0 text-[11px] font-semibold" :class="guideState === 'none' ? 'text-warn' : guideState === 'ok' || guideState === 'twin' || guideState === 'box' ? 'text-ok' : 'text-faint'" :title="t(`iptv.guideCheck.${guideState}`)" :aria-label="t(`iptv.guideCheck.${guideState}`)" data-test="guide-mark"><span aria-hidden="true">{{ guideState === 'none' ? '✗' : guideState === 'unknown' || guideState === 'loading' ? '?' : '✓' }}</span></span>
        <span v-if="playing" class="shrink-0 rounded-sm bg-onair px-1 text-[10.5px] font-semibold text-bg">{{ t('netcast.nowPlaying') }}</span>
          <span v-else-if="busy" class="shrink-0 text-[11px] text-muted">…</span>
        </span>
        <span class="block truncate text-[11.5px] text-faint">{{ [showSource ? row.source : '', row.c.group, row.c.radio ? t('channels.iptv.radio') : '', from && from > 1 ? t('iptv.channels.fromSources', { n: from }, from) : ''].filter(Boolean).join(' · ') }}</span>
      </span>
      <span class="block min-w-0 grow below-md:hidden">
        <span v-if="row.c.radio" class="block truncate text-[13px] text-text"><template v-if="title"><span aria-hidden="true">♪</span> {{ title }}</template></span>
        <template v-else-if="guide?.now">
          <span class="block truncate text-[13px] text-text"><span class="tabular-nums text-faint">{{ clock(guide.now.start) }}</span> {{ guide.now.title }}</span>
          <span class="mt-1 block h-1 max-w-xs overflow-hidden rounded-sm bg-line" role="progressbar" :aria-valuenow="progress" aria-valuemin="0" aria-valuemax="100" :aria-label="t('guide.progress')">
            <span class="block h-full bg-onair" :style="{ width: progress + '%' }" />
          </span>
        </template>
      </span>
      <span class="block w-44 shrink-0 truncate text-[12px] text-faint below-lg:hidden">
        <template v-if="!row.c.radio && guide?.next"><span class="tabular-nums">{{ t('guide.then', { time: clock(guide.next.start) }) }}</span> {{ guide.next.title }}</template>
      </span>
    </component>
    <button
      v-if="canPlay && variants.length > 1"
      type="button"
      class="shrink-0 rounded-sm px-1.5 py-0.5 text-[11.5px] text-accent hover:bg-tile-2"
      :tabindex="tab"
      :title="t('netcast.variantHint')"
      @click="emit('variant')"
    >{{ t('netcast.variant', { n: variant + 1, total: variants.length }) }}</button>
    <button
      v-if="details"
      type="button"
      class="shrink-0 rounded-sm p-1.5 text-faint hover:bg-tile-2 below-md:p-2.5"
      :tabindex="tab"
      :aria-label="t('iptv.detail.openFor', { name: row.c.name })"
      :title="t('iptv.detail.openFor', { name: row.c.name })"
      @click="emit('details')"
    ><Icon name="info" :size="16" /></button>
    <button
      v-if="favourite !== undefined"
      type="button"
      class="shrink-0 rounded-sm p-1.5 hover:bg-tile-2 below-md:p-2.5"
      :class="favourite ? 'text-accent' : 'text-faint'"
      :tabindex="tab"
      :aria-pressed="favourite"
      :aria-label="t(favourite ? 'netcast.unfavourite' : 'netcast.favourite', { name: row.c.name })"
      :title="t(favourite ? 'netcast.unfavourite' : 'netcast.favourite', { name: row.c.name })"
      @click="emit('favourite')"
    ><Icon :name="favourite ? 'star-filled' : 'star'" :size="16" /></button>
    <button
      v-if="menu"
      type="button"
      class="shrink-0 rounded-sm p-1.5 text-faint hover:bg-tile-2 below-md:p-2.5"
      :tabindex="tab"
      aria-haspopup="menu"
      :aria-label="t('iptv.channels.moreFor', { name: row.c.name })"
      :title="t('iptv.channels.moreFor', { name: row.c.name })"
      @click="emit('menu', $event.currentTarget as HTMLElement)"
    ><Icon name="more" :size="16" /></button>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/Icon.vue'
import NetcastLogo from '@/components/channels/NetcastLogo.vue'
import type { NetcastRow } from '@/components/channels/NetcastTile.vue'
import type { GuideState, NetcastNowNext } from '@/api/types'

const props = defineProps<{ row: NetcastRow; guide?: NetcastNowNext; guideState?: GuideState; nowSec: number; playing: boolean; busy: boolean; canPlay: boolean; clock: (s: number) => string; variant?: number; favourite?: boolean; tab?: 0 | -1; showSource?: boolean; menu?: boolean; draggable?: boolean; details?: boolean; selecting?: boolean; selected?: boolean; from?: number; title?: string }>()
const emit = defineEmits<{ play: []; variant: []; favourite: []; menu: [el: HTMLElement]; drag: [ev: DragEvent]; details: [] }>()
const variants = computed(() => props.row.c.variants ?? [])
const variant = computed(() => Math.min(props.variant ?? 0, Math.max(0, variants.value.length - 1)))
const { t } = useI18n()

const progress = computed(() => {
  const n = props.guide?.now
  if (!n || n.end <= n.start) return 0
  return Math.round(Math.min(100, Math.max(0, ((props.nowSec - n.start) / (n.end - n.start)) * 100)))
})
</script>
