<!--
  Settings → TV → Start page: which parts the TV's start page shows and in which order (`tv.home.parts`),
  and which small tiles sit beside the big card (`tv.home.tiles`; empty = the default tiles). Both are hidden
  fields edited through the page's settings form, like the TV card and the Immich albums: drafts, errors,
  the preview before saving and the unsaved-changes guard work as everywhere. The list of tiles comes from
  the backend (`GET /tv/start-tiles`), so an app that has a start tile shows up without a change here.
-->
<template>
  <div class="mt-4 border-t border-line-soft pt-4" data-testid="tv-home">
    <h3 class="text-[14px] font-semibold">{{ t('settings.tv.home') }}</h3>
    <p class="mt-1 text-[12.5px] text-faint">{{ t('settings.tv.homeIntro') }}</p>

    <h4 class="mt-3 text-[13px] font-semibold text-muted">{{ t('settings.tv.homeParts') }}</h4>
    <ul class="mt-1 flex flex-col gap-1">
      <li v-for="(id, i) in parts" :key="id" class="flex items-center gap-2 text-[13.5px]">
        <input type="checkbox" class="accent-(--dh-accent)" :checked="partOn(id)" :data-testid="`tv-part-${id}`" :aria-label="partName(id)" @change="togglePart(id, ($event.target as HTMLInputElement).checked)" />
        <span class="min-w-40">{{ partName(id) }}</span>
        <button type="button" class="text-accent disabled:opacity-30" :disabled="i === 0" :aria-label="t('settings.tv.moveUp')" :data-testid="`tv-part-up-${id}`" @click="movePart(id, -1)">↑</button>
        <button type="button" class="text-accent disabled:opacity-30" :disabled="i === parts.length - 1" :aria-label="t('settings.tv.moveDown')" :data-testid="`tv-part-down-${id}`" @click="movePart(id, 1)">↓</button>
      </li>
    </ul>

    <h4 class="mt-3 text-[13px] font-semibold text-muted">{{ t('settings.tv.homeTiles') }}</h4>
    <ul v-if="tiles.length" class="mt-1 flex flex-col gap-1">
      <li v-for="(tile, i) in ordered" :key="tile.id" class="flex items-center gap-2 text-[13.5px]">
        <input type="checkbox" class="accent-(--dh-accent)" :checked="tileOn(tile.id)" :disabled="!tileOn(tile.id) && full" :data-testid="`tv-tile-${tile.id}`" :aria-label="tileName(tile)" @change="toggleTile(tile.id, ($event.target as HTMLInputElement).checked)" />
        <span class="min-w-40" :class="tile.available === false ? 'text-faint' : ''">{{ tileName(tile) }}<span v-if="tile.available === false" class="ms-1 text-[12px]" :data-testid="`tv-tile-unavailable-${tile.id}`">({{ t('settings.tv.tileUnavailable') }})</span></span>
        <button type="button" class="text-accent disabled:opacity-30" :disabled="i === 0" :aria-label="t('settings.tv.moveUp')" :data-testid="`tv-tile-up-${tile.id}`" @click="moveTile(tile.id, -1)">↑</button>
        <button type="button" class="text-accent disabled:opacity-30" :disabled="i === ordered.length - 1" :aria-label="t('settings.tv.moveDown')" :data-testid="`tv-tile-down-${tile.id}`" @click="moveTile(tile.id, 1)">↓</button>
      </li>
    </ul>
    <p v-else class="mt-1 text-[13px] text-muted">{{ t('settings.tv.tilesNone') }}</p>
    <label v-if="tileOn('phone') && tiles.some((x) => x.id === 'phone')" class="mt-2 flex flex-col gap-1 text-[13px]">
      <span class="text-muted" data-testid="tv-phone-url-label">{{ t('settings.tv.homePhoneUrl') }}</span>
      <input type="url" class="max-w-md rounded border bg-surface px-2 py-1" :class="phoneUrlError ? 'border-warn' : 'border-line'" data-testid="tv-phone-url" :value="String(form.drafts[PHONE_URL_KEY] ?? '')" :placeholder="t('settings.tv.homePhoneUrlHint')" :aria-invalid="phoneUrlError ? 'true' : undefined" :aria-describedby="phoneUrlError ? 'tv-phone-url-error' : undefined" @input="form.setValue(PHONE_URL_KEY, ($event.target as HTMLInputElement).value)" />
      <span v-if="phoneUrlError" id="tv-phone-url-error" role="alert" class="text-[12.5px] text-warn" data-testid="tv-phone-url-error">{{ phoneUrlError }}</span>
      <span class="text-[12.5px] text-faint" data-testid="tv-phone-url-scope">{{ t('settings.tv.homePhoneUrlScope') }}</span>
    </label>
    <p class="mt-1 text-[12.5px] text-faint">{{ t('settings.tv.tilesMax', { n: max }) }}</p>
    <p v-if="full" class="mt-1 text-[12.5px] text-faint" data-testid="tv-tiles-full">{{ t('settings.tv.tilesFull', { n: max }) }}</p>

    <h4 class="mt-3 text-[13px] font-semibold text-muted">{{ t('settings.tv.homePreview') }}</h4>
    <div class="mt-1 grid max-w-md gap-1.5" :class="previewTiles.length > 3 ? 'grid-cols-2' : 'grid-cols-1'" data-testid="tv-tile-preview" aria-hidden="true">
      <div v-for="tile in previewTiles" :key="tile.id" class="truncate rounded border border-line bg-surface px-2 py-2 text-[12.5px]" data-testid="tv-tile-preview-item">{{ tileName(tile) }}</div>
    </div>
    <p v-if="!previewTiles.length" class="mt-1 text-[12.5px] text-faint">{{ t('settings.tv.tilesNone') }}</p>
    <button type="button" class="mt-2 text-[13px] text-accent" data-testid="tv-home-defaults" @click="restoreDefaults">{{ t('settings.tv.restoreDefaults') }}</button>

    <h4 class="mt-4 text-[13px] font-semibold text-muted">{{ t('settings.tv.mediathekTabs') }}</h4>
    <p class="mt-1 text-[12.5px] text-faint">{{ t('settings.tv.mediathekTabsIntro') }}</p>
    <ul class="mt-1 flex flex-col gap-1">
      <li v-for="id in TABS" :key="id" class="flex items-center gap-2 text-[13.5px]">
        <input type="checkbox" class="accent-(--dh-accent)" :checked="tabVisible(id)" :disabled="tabVisible(id) && visibleTabs.length <= 1" :data-testid="`tv-tab-${id}`" :aria-label="tabName(id)" @change="setTab(id, ($event.target as HTMLInputElement).checked)" />
        <span>{{ tabName(id) }}</span>
      </li>
    </ul>
    <p v-if="visibleTabs.length <= 1" class="mt-1 text-[12.5px] text-faint" data-testid="tv-tab-last">{{ t('settings.tv.tabLast') }}</p>
    <p v-for="id in hiddenWithTile" :key="id" role="status" class="mt-1 text-[12.5px] text-warn" :data-testid="`tv-tab-warn-${id}`">{{ t('settings.tv.tabHiddenTile', { name: tabName(id) }) }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import type { useSettingsForm } from '@/composables/useSettingsForm'
import type { TvStartTile } from '@/api/types'
import { useSettingsText } from '@/composables/useSettingsText'

const props = defineProps<{ form: ReturnType<typeof useSettingsForm> }>()
const { t, locale } = useI18n()
const PARTS_KEY = 'tv.home.parts'
const TILES_KEY = 'tv.home.tiles'
const PHONE_URL_KEY = 'tv.home.phoneUrl'
const HIDDEN_KEY = 'tv.mediathek.hidden'
// the Mediathek's tabs in their fixed order (the TV never reorders them)
const TABS = ['films', 'series', 'recordings', 'continue', 'watchlist']
const { fieldError } = useSettingsText()
const phoneUrlError = computed(() => {
  const e = props.form.errors[PHONE_URL_KEY]
  return e ? fieldError(e) : ''
})
const DEFAULT_PARTS = ['continue', 'tiles', 'new']

const tiles = ref<TvStartTile[]>([])
const max = ref(6)
onMounted(async () => {
  try {
    const a = await api.tvStartTiles()
    tiles.value = a.tiles
    if (a.max) max.value = a.max
  } catch {
    tiles.value = []
  }
})

function list(key: string): string[] {
  return String(props.form.drafts[key] ?? '')
    .split(',')
    .map((x) => x.trim())
    .filter(Boolean)
}

// --- parts: the listed ones in their order, then the ones that are off ---
const parts = computed(() => {
  const on = list(PARTS_KEY).filter((p) => DEFAULT_PARTS.includes(p))
  return [...on, ...DEFAULT_PARTS.filter((p) => !on.includes(p))]
})
const partOn = (id: string) => list(PARTS_KEY).includes(id)
function writeParts(order: string[], on: Set<string>) {
  props.form.setValue(PARTS_KEY, order.filter((p) => on.has(p)).join(','))
}
function togglePart(id: string, on: boolean) {
  const s = new Set(list(PARTS_KEY).filter((p) => DEFAULT_PARTS.includes(p)))
  if (on) s.add(id)
  else s.delete(id)
  writeParts(parts.value, s)
}
function movePart(id: string, by: number) {
  const order = [...parts.value]
  const i = order.indexOf(id)
  const j = i + by
  if (j < 0 || j >= order.length) return
  ;[order[i], order[j]] = [order[j]!, order[i]!]
  writeParts(order, new Set(list(PARTS_KEY)))
}
const partName = (id: string) => t(`settings.tv.part_${id}`)

// --- tiles: an empty setting means every tile that is on by default, in the default order (an optional tile, the phone, is only there when named) ---
// `tonight` is the same tile as `evening` (the TV shows one of them): read it as the id the editor lists, once each
const chosen = computed(() => {
  const ids = list(TILES_KEY).map((id) => (id === 'tonight' && tiles.value.some((x) => x.id === 'evening') ? 'evening' : id))
  return ids.filter((id, i) => ids.indexOf(id) === i)
})
const ordered = computed(() => {
  const byId = new Map(tiles.value.map((x) => [x.id, x]))
  if (chosen.value.length === 0) return tiles.value
  const first = chosen.value.map((id) => byId.get(id)).filter((x): x is TvStartTile => !!x)
  return [...first, ...tiles.value.filter((x) => !chosen.value.includes(x.id))]
})
// the default list is what the TV shows while the setting is empty: no shortcut, no optional tile
const defaultTiles = computed(() => tiles.value.filter((x) => !x.optional && x.kind !== 'target'))
const tileOn = (id: string) => (chosen.value.length === 0 ? defaultTiles.value.some((x) => x.id === id) : chosen.value.includes(id))
function writeTiles(order: TvStartTile[], on: Set<string>) {
  const ids = order.filter((x) => on.has(x.id)).map((x) => x.id)
  const sameAsDefault = ids.length === defaultTiles.value.length && ids.every((id, i) => defaultTiles.value[i]?.id === id)
  props.form.setValue(TILES_KEY, sameAsDefault ? '' : ids.join(','))
}
const shownTiles = computed(() => ordered.value.filter((x) => tileOn(x.id)))
const full = computed(() => shownTiles.value.length >= max.value)
// what the TV draws: tiles that are on and there in this box, in the stored order, at most `max` (an unavailable one stays in the list above)
const previewTiles = computed(() => shownTiles.value.filter((x) => x.available !== false).slice(0, max.value))
function restoreDefaults() {
  props.form.setValue(TILES_KEY, '')
  props.form.setValue(HIDDEN_KEY, '')
}

// --- hidden Mediathek tabs: hide only, at least one stays ---
// all five stored as hidden: the TV ignores that value and shows every tab, so the editor shows the same
const hiddenTabs = computed(() => {
  const h = list(HIDDEN_KEY).filter((id) => TABS.includes(id))
  return new Set(h).size >= TABS.length ? [] : h
})
const tabVisible = (id: string) => !hiddenTabs.value.includes(id)
const visibleTabs = computed(() => TABS.filter(tabVisible))
function setTab(id: string, on: boolean) {
  const hide = new Set(hiddenTabs.value)
  if (on) hide.delete(id)
  else if (visibleTabs.value.length > 1) hide.add(id)
  props.form.setValue(HIDDEN_KEY, TABS.filter((x) => hide.has(x)).join(','))
}
const tabName = (id: string) => t(`settings.tv.target_mediathek_${id}`)
// a tile may still point at a hidden tab (it opens it for that visit): say so, it is allowed but easy to forget
const hiddenWithTile = computed(() => hiddenTabs.value.filter((id) => tileOn(`mediathek:${id}`)))

function onSet(): Set<string> {
  return new Set(tiles.value.filter((x) => tileOn(x.id)).map((x) => x.id))
}
function toggleTile(id: string, on: boolean) {
  const s = onSet()
  if (on) s.add(id)
  else s.delete(id)
  // An address typed for the phone tile and not saved yet goes with the tile when it is turned off: it must not stay in the
  // preview or the save (an invalid one would refuse every other change of the card). A saved address is kept.
  if (!on && id === 'phone') props.form.resetDraft(PHONE_URL_KEY)
  let order = ordered.value
  if (on) {
    // a tile that comes back on goes to its place in the default order: before the first tile that is on and follows it by default
    const def = tiles.value.map((x) => x.id)
    const me = order.find((x) => x.id === id)
    const rest = order.filter((x) => x.id !== id)
    const next = rest.findIndex((x) => s.has(x.id) && def.indexOf(x.id) > def.indexOf(id))
    if (me) order = next < 0 ? [...rest.filter((x) => s.has(x.id)), me, ...rest.filter((x) => !s.has(x.id))] : [...rest.slice(0, next), me, ...rest.slice(next)]
  }
  writeTiles(order, s)
}
function moveTile(id: string, by: number) {
  const order = [...ordered.value]
  const i = order.findIndex((x) => x.id === id)
  const j = i + by
  if (j < 0 || j >= order.length) return
  ;[order[i], order[j]] = [order[j]!, order[i]!]
  writeTiles(order, onSet())
}
function tileName(tile: TvStartTile): string {
  if (tile.kind === 'app') {
    const name = tile.titles?.[String(locale.value).slice(0, 2)] ?? tile.titles?.en ?? tile.id
    return t('settings.tv.tileApp', { name })
  }
  if (tile.kind === 'target') return t(`settings.tv.target_${tile.id.replace(':', '_')}`)
  return t(`settings.tv.tile_${tile.kind}`)
}
</script>
