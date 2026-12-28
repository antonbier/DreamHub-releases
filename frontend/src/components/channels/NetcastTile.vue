<!--
  A channel of the IPTV Channels screen as a tile: logo, name, what runs now
  (with its progress) and what comes next. A click plays it on the TV; the star
  makes it a favourite of the profile. Every tile is exactly as high (the list
  of tiles is windowed), so the stream switch of a channel with several
  streams sits over the logo. `tab` is the roving tabindex of the keyboard
  navigation; `showSource` names the provider where "All" mixes several.
-->
<template>
  <div class="relative h-[180px] overflow-hidden rounded-sm border bg-tile" :class="selected ? 'border-accent ring-2 ring-accent' : playing ? 'border-onair' : 'border-line'" :draggable="draggable || undefined" @dragstart="draggable && emit('drag', $event)">
  <component
    :is="canPlay || selecting ? 'button' : 'div'"
    :type="canPlay || selecting ? 'button' : undefined"
    class="group block w-full text-start"
    :tabindex="canPlay || selecting ? tab : undefined"
    :class="canPlay || selecting ? 'hover:bg-tile-2' : ''"
    :aria-label="selecting ? t('iptv.channels.select.pick', { name: row.c.name }) : canPlay ? t('netcast.playNamed', { name: row.c.name }) : undefined"
    :aria-pressed="selecting ? !!selected : undefined"
    :aria-busy="busy || undefined"
    @click="(canPlay || selecting) && emit('play')"
  >
    <span class="relative block h-24 overflow-hidden rounded-t-sm bg-tile-2">
      <span v-if="selecting" class="absolute flex h-5 w-5 items-center justify-center rounded-sm border bg-bg/80" style="inset-block-start: 0.375rem; inset-inline-start: 0.375rem" :class="selected ? 'border-accent bg-accent text-bg' : 'border-line'" aria-hidden="true"><Icon v-if="selected" name="check" :size="14" /></span>
      <NetcastLogo :token="row.token" :id="row.c.id" :name="row.c.name" :has-logo="true" />
      <span v-if="from && from > 1 && variants.length < 2" class="absolute rounded-sm bg-black/60 px-1.5 py-0.5 text-[11px] text-white" style="inset-block-end: 0.25rem; inset-inline-end: 0.25rem" data-test="from-sources">{{ t('iptv.channels.fromSources', { n: from }, from) }}</span>
    </span>
    <span class="block px-2 pb-2 pt-1.5">
      <span class="flex items-center gap-1">
        <span class="min-w-0 grow truncate text-[13.5px] font-semibold text-text">{{ row.c.name }}</span>
        <span v-if="guideState" class="shrink-0 text-[11px] font-semibold" :class="guideState === 'none' ? 'text-warn' : guideState === 'ok' || guideState === 'twin' || guideState === 'box' ? 'text-ok' : 'text-faint'" :title="t(`iptv.guideCheck.${guideState}`)" :aria-label="t(`iptv.guideCheck.${guideState}`)" data-test="guide-mark"><span aria-hidden="true">{{ guideState === 'none' ? '✗' : guideState === 'unknown' || guideState === 'loading' ? '?' : '✓' }}</span></span>
        <span v-if="playing" class="shrink-0 rounded-sm bg-onair px-1 text-[10.5px] font-semibold text-bg">{{ t('netcast.nowPlaying') }}</span>
        <span v-else-if="busy" class="shrink-0 text-[11px] text-muted">…</span>
      </span>
      <template v-if="row.c.radio">
        <!-- a station: the song where the stream names it, no programme line and no progress -->
        <span v-if="title" class="mt-0.5 block truncate text-[12.5px] text-text" data-test="radio-title"><span aria-hidden="true">♪</span> {{ title }}</span>
        <span class="mt-0.5 block truncate text-[11.5px] text-faint">{{ [showSource ? row.source : '', row.c.group, t('channels.iptv.radio')].filter(Boolean).join(' · ') }}</span>
      </template>
      <template v-else-if="guide?.now">
        <span class="mt-0.5 block truncate text-[12.5px] text-text">{{ guide.now.title }}</span>
        <span class="mt-1 block h-1 overflow-hidden rounded-sm bg-line" role="progressbar" :aria-valuenow="progress" aria-valuemin="0" aria-valuemax="100" :aria-label="t('guide.progress')">
          <span class="block h-full bg-onair" :style="{ width: progress + '%' }" />
        </span>
      </template>
      <template v-if="row.c.radio" />
      <span v-else-if="guide?.next" class="mt-1 block truncate text-[11.5px] text-faint"><span class="tabular-nums">{{ t('guide.then', { time: clock(guide.next.start) }) }}</span> {{ guide.next.title }}</span>
      <span v-else-if="!guide?.now" class="mt-0.5 block truncate text-[11.5px] text-faint">{{ [showSource ? row.source : '', row.c.group, row.c.radio ? t('channels.iptv.radio') : ''].filter(Boolean).join(' · ') }}</span>
    </span>
  </component>
  <button
    v-if="canPlay && variants.length > 1"
    type="button"
    class="absolute inset-x-0 top-[72px] block truncate bg-black/55 px-2 py-0.5 text-start text-[11.5px] text-white hover:bg-black/70"
    :tabindex="tab"
    :title="t('netcast.variantHint')"
    @click="emit('variant')"
  >{{ t('netcast.variant', { n: variant + 1, total: variants.length }) }} · {{ variants[variant] }}</button>
  <button
    v-if="favourite !== undefined"
    type="button"
    class="absolute end-1 top-1 rounded-sm bg-black/50 p-1 hover:bg-black/60"
    :class="favourite ? 'text-accent' : 'text-white'"
    :tabindex="tab"
    :aria-pressed="favourite"
    :aria-label="t(favourite ? 'netcast.unfavourite' : 'netcast.favourite', { name: row.c.name })"
    :title="t(favourite ? 'netcast.unfavourite' : 'netcast.favourite', { name: row.c.name })"
    @click="emit('favourite')"
  ><Icon :name="favourite ? 'star-filled' : 'star'" :size="16" /></button>
  <button
    v-if="details"
    type="button"
    class="absolute end-[4.25rem] top-1 rounded-sm bg-black/50 p-1 text-white hover:bg-black/60"
    :tabindex="tab"
    :aria-label="t('iptv.detail.openFor', { name: row.c.name })"
    :title="t('iptv.detail.openFor', { name: row.c.name })"
    @click="emit('details')"
  ><Icon name="info" :size="16" /></button>
  <button
    v-if="menu"
    type="button"
    class="absolute end-9 top-1 rounded-sm bg-black/50 p-1 text-white hover:bg-black/60"
    :tabindex="tab"
    aria-haspopup="menu"
    :aria-label="t('iptv.channels.moreFor', { name: row.c.name })"
    :title="t('iptv.channels.moreFor', { name: row.c.name })"
    @click="emit('menu', $event.currentTarget as HTMLElement)"
  ><Icon name="more" :size="16" /></button>
  </div>
</template>

<script lang="ts">
import type { IptvChannel } from '@/api/types'
// One channel of an opened source; `key` is "<source>:<id>", `token` the
// kept list it came from.
export interface NetcastRow {
  key: string
  sid: string
  // How favourites name the provider ("p:<id>" or "netcast:<id>").
  provider: string
  source: string
  token: string
  c: IptvChannel
}
</script>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/Icon.vue'
import NetcastLogo from '@/components/channels/NetcastLogo.vue'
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
