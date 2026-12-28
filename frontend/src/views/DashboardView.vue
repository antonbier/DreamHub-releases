<!--
  Dashboard — CONCEPT.md, "Dashboard (decided: tiles)". The grid follows
  DESIGN.md exactly (4 columns, 14px gap, the three breakpoints). Tiles,
  their order, width and visibility come from GET/PUT /api/v1/dashboard
  (backend/internal/dashboard): the built-in tiles, plus custom tiles —
  saved views with criteria over a hub's view source, created and edited
  in CustomTileBuilder.vue from edit mode.
-->
<template>
  <div class="mx-auto max-w-content p-6 below-md:p-4">
    <div class="mb-4 flex flex-wrap items-center gap-2">
      <Icon name="dashboard" :size="24" class="text-muted" />
      <h1 class="text-[26px] font-bold">{{ template ? t('dashboard.template.title') : t('dashboard.title') }}</h1>
      <button
        v-if="canReset"
        type="button"
        class="ms-auto rounded-sm px-3 py-1.5 text-[13.5px] text-muted hover:bg-tile-2 hover:text-text"
        @click="resetToTemplate"
      >
        {{ t('dashboard.template.reset') }}
      </button>
      <button
        type="button"
        class="tap rounded-sm px-3 py-1.5 text-[13.5px] font-semibold"
        :class="[dash.editing.value ? 'bg-accent text-bg' : 'text-accent hover:bg-tile-2', canReset ? '' : 'ms-auto']"
        @click="dash.editing.value = !dash.editing.value"
      >
        {{ dash.editing.value ? t('dashboard.done') : t('dashboard.edit') }}
      </button>
    </div>

    <p v-if="restricted" class="mb-4 flex flex-wrap items-center gap-x-3 gap-y-1 rounded-sm border border-warn bg-tile px-4 py-3 text-[13.5px] text-muted" role="status" data-test="restricted">
      {{ t('dashboard.restricted') }}
      <button type="button" class="text-accent hover:underline" data-test="restricted-switch" @click="switchProfile()">{{ t('userMenu.switchProfile') }}</button>
      <button type="button" class="text-accent hover:underline" data-test="restricted-dismiss" @click="restricted = false">{{ t('common.close') }}</button>
    </p>

    <BoxStrip v-if="!template" />

    <p v-if="template" class="mb-4 rounded-sm border border-accent bg-tile px-4 py-3 text-[13.5px] text-muted">
      {{ t('dashboard.template.explain') }}
      <RouterLink to="/settings/profiles" class="ms-1 text-accent hover:underline">{{ t('dashboard.template.back') }}</RouterLink>
    </p>

    <!-- Edit mode: the page stays where it is and the widget gallery is a side sheet beside it
         (from below on a phone); a tile taken off the dashboard goes back into the gallery. -->
    <div :class="dash.editing.value ? 'grid grid-cols-[minmax(0,1fr)_340px] items-start gap-4 below-md:grid-cols-1 below-md:pb-[55vh]' : ''">
    <div class="min-w-0">
    <p v-if="dash.loading.value" class="text-[14px] text-muted">{{ t('common.loading') }}</p>
    <div v-else-if="dash.loadFailed.value" class="rounded-sm border border-line bg-tile p-5">
      <p class="mb-3 text-[14px] text-muted">{{ t('dashboard.loadFailed') }}</p>
      <button type="button" class="text-[13.5px] text-accent hover:underline" @click="dash.load()">
        {{ t('common.retry') }}
      </button>
    </div>

    <div v-else-if="visibleTiles.length === 0 && !dash.editing.value" class="rounded-sm border border-line bg-tile p-6">
      <h2 class="mb-1.5 text-[15.5px] font-semibold">{{ t('dashboard.allHidden.title') }}</h2>
      <p class="text-[14px] text-muted">{{ t('dashboard.allHidden.body') }}</p>
    </div>

    <div v-else class="grid grid-cols-4 gap-[14px] below-lg:grid-cols-2 below-sm:grid-cols-1">
      <div
        v-for="(tile, i) in shownTiles"
        :key="tileKey(tile)"
        :draggable="dash.editing.value"
        :data-tile="tileKey(tile)"
        class="transition-opacity"
        :class="[WIDTH_CLASSES[tile.width], tile.hidden ? 'opacity-50' : '', draggingKey === tileKey(tile) ? 'opacity-30' : '']"
        @dragstart="onDragStart(tileKey(tile), $event)"
        @dragend="draggingKey = null"
        @dragover.prevent
        @drop.prevent="onDrop(tileKey(tile))"
      >
        <DashboardTileFrame
          :tile="tile"
          :title="tile.custom ? tile.custom.title : t(tile.label)"
          :meta="tile.custom ? t('dashboard.custom.meta') : undefined"
          :removable="tile.type === 'custom'"
          :editing="dash.editing.value"
          :untitled="UNTITLED.has(tile.type)"
          :can-up="i > 0"
          :can-down="i < shownTiles.length - 1"
          @width="dash.setWidth(tileKey(tile), $event)"
          @up="dash.move(tileKey(tile), -1)"
          @down="dash.move(tileKey(tile), 1)"
          @hide="dash.toggleHidden(tileKey(tile))"
          @remove="dash.removeCustom(tileKey(tile))"
        >
          <CustomTile v-if="tile.custom" :custom="tile.custom" editable @edit="openBuilder(tile)" />
          <FirstStepsTile v-else-if="tile.type === 'help.firstSteps'" />
          <SearchAskTile v-else-if="tile.type === 'search.ask'" />
          <NowPlayingTile v-else-if="tile.type === 'control.nowPlaying'" />
          <NextUpTile v-else-if="tile.type === 'timers.upcoming'" />
          <ContinueAllTile v-else-if="tile.type === 'library.continue'" />
          <StatusTile v-else-if="tile.type === 'hubs.status'" />
          <GuideFavouritesTile v-else-if="tile.type === 'guide.favourites'" />
          <WeekPlanTile v-else-if="tile.type === 'timers.week'" />
          <LibraryRecentTile v-else-if="tile.type === 'library.recent'" />
          <LibraryRequestsTile v-else-if="tile.type === 'library.requests'" />
          <RecordingsTile v-else-if="tile.type === 'media.recent'" />
          <TonightTile v-else-if="tile.type === 'guide.tonight'" />
          <LibraryFollowList v-else-if="tile.type === 'library.follows'" compact show-empty />
          <WatchOnlineTile v-else-if="tile.type === 'stream.channels'" />
          <RemoteKeysTile v-else-if="tile.type === 'remote.keys'" />
          <ActivityTile v-else-if="tile.type === 'inbox.proposals'" />
          <ExtensionsTile v-else-if="tile.type === 'extensions.tiles'" :cards="extensionCards" />
        </DashboardTileFrame>
      </div>

    </div>

    </div>
    <WidgetGallery
      v-if="dash.editing.value && !dash.loading.value && !dash.loadFailed.value"
      class="sticky top-4 max-h-[calc(100vh-6rem)] overflow-auto below-md:fixed below-md:inset-x-0 below-md:bottom-0 below-md:top-auto below-md:z-30 below-md:max-h-[55vh] below-md:rounded-b-none"
      :tiles="dash.layout.value.tiles"
      @toggle="onGalleryToggle"
      @custom="openBuilder()"
    />
    </div>

    <CustomTileBuilder
      v-if="builder.open"
      ref="builderEl"
      :initial="builder.tile?.custom"
      @close="closeBuilder"
      @save="saveBuilder"
    />
  </div>
</template>

<script setup lang="ts">
import BoxStrip from '@/components/dashboard/BoxStrip.vue'
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/Icon.vue'
import DashboardTileFrame from '@/components/dashboard/DashboardTileFrame.vue'
import CustomTile from '@/components/dashboard/CustomTile.vue'
import CustomTileBuilder from '@/components/dashboard/CustomTileBuilder.vue'
import NowPlayingTile from '@/components/dashboard/NowPlayingTile.vue'
import FirstStepsTile from '@/components/dashboard/FirstStepsTile.vue'
import SearchAskTile from '@/components/dashboard/SearchAskTile.vue'
import NextUpTile from '@/components/dashboard/NextUpTile.vue'
import ContinueAllTile from '@/components/dashboard/ContinueAllTile.vue'
import StatusTile from '@/components/dashboard/StatusTile.vue'
import GuideFavouritesTile from '@/components/dashboard/GuideFavouritesTile.vue'
import WeekPlanTile from '@/components/dashboard/WeekPlanTile.vue'
import LibraryRecentTile from '@/components/dashboard/LibraryRecentTile.vue'
import LibraryRequestsTile from '@/components/dashboard/LibraryRequestsTile.vue'
import RecordingsTile from '@/components/dashboard/RecordingsTile.vue'
import TonightTile from '@/components/dashboard/TonightTile.vue'
import WatchOnlineTile from '@/components/dashboard/WatchOnlineTile.vue'
import ActivityTile from '@/components/dashboard/ActivityTile.vue'
import LibraryFollowList from '@/components/library/LibraryFollowList.vue'
import ExtensionsTile from '@/components/dashboard/ExtensionsTile.vue'
import WidgetGallery from '@/components/dashboard/WidgetGallery.vue'
import RemoteKeysTile from '@/components/dashboard/RemoteKeysTile.vue'
import { api } from '@/api/client'
import { useAuth } from '@/composables/useAuth'
import { useFirstSteps } from '@/composables/useFirstSteps'
import { tileKey, useDashboard } from '@/composables/useDashboard'
import type { CustomTileView, DashboardTile, ExtensionCard } from '@/api/types'
import { scrollBehavior } from '@/lib/motion'

// Tiles whose own line says enough: no heading above them (shown in edit mode).
const UNTITLED = new Set(['search.ask', 'help.firstSteps', 'hubs.status'])

// DESIGN.md, "Dashboard grid": spans 3-4 collapse to 2 columns below 1180px,
// everything is 1 column below 640px. Tailwind needs the full class names
// written out somewhere to include them in the build — this is that place.
const WIDTH_CLASSES: Record<number, string> = {
  1: 'col-span-1 below-lg:col-span-1 below-sm:col-span-1',
  2: 'col-span-2 below-lg:col-span-2 below-sm:col-span-1',
  3: 'col-span-3 below-lg:col-span-2 below-sm:col-span-1',
  4: 'col-span-4 below-lg:col-span-2 below-sm:col-span-1',
}

const { t } = useI18n()
const { me, can, switchProfile } = useAuth()
// /?template=1: an admin designs the viewers' start page
// (docs/archive/PROFILES_PLAN.md, P4) — in edit mode from the start.
const route = useRoute()
// A link to a page this profile may not open ends here with a note (F-070); the address is cleaned up.
const restricted = ref(route.query.restricted === '1')
const router = useRouter()
if (restricted.value) void router.replace({ path: '/', query: {} })
const template = route.query.template === '1' && can('profiles')
const dash = useDashboard(template)
// The "First steps" card asks the box what is still open and goes when nothing is.
const firstSteps = useFirstSteps()
// What the extensions chose to show on the start page: only their widgets
// flagged "tile", and only the extensions that flagged any. Without any,
// the tile is left out (except in edit mode, where it can be moved).
const extensionCards = ref<ExtensionCard[]>([])
async function loadExtensionTiles() {
  try {
    const { extensions } = await api.extensions.list()
    extensionCards.value = extensions
      .map((c) => ({ ...c, widgets: c.widgets.filter((w) => w.tile && w.type !== 'action') }))
      .filter((c) => c.widgets.length > 0)
  } catch {
    extensionCards.value = []
  }
}

// Declarative extensions read their devices only while someone looks, and
// asking is the lease: ask again every 30 s while the page is visible.
let extensionTimer = 0
onMounted(async () => {
  void loadExtensionTiles()
  extensionTimer = window.setInterval(() => {
    if (!document.hidden && extensionCards.value.some((c) => c.declarative)) void loadExtensionTiles()
  }, 30_000)
  await dash.load()
  if (template) dash.editing.value = true
  else if (dash.layout.value.tiles.some((t) => t.type === 'help.firstSteps' && !t.hidden)) void firstSteps.load()
})

onBeforeUnmount(() => window.clearInterval(extensionTimer))

// A viewer who customized can go back to the template — in edit mode only,
// so it isn't tapped by accident.
const canReset = computed(() => dash.editing.value && !template && me.value?.role === 'user' && !dash.layout.value.fromTemplate)

// A viewer's own start page goes; the template comes back.
async function resetToTemplate() {
  try {
    await dash.reset()
    dash.editing.value = false
  } catch {
    // Stays as it was; the button can be tried again.
  }
}

const visibleTiles = computed(() =>
  dash.layout.value.tiles.filter(
    (t) => !t.hidden && !(t.type === 'extensions.tiles' && extensionCards.value.length === 0) && !(t.type === 'help.firstSteps' && !firstSteps.shown.value),
  ),
)
// In edit mode the tiles that are on the dashboard show, and the hidden ones wait
// in the gallery above (a hidden custom view stays dimmed here: it has no card).
const shownTiles = computed(() => (dash.editing.value ? dash.layout.value.tiles.filter((t) => !t.hidden || t.type === 'custom') : visibleTiles.value))

// A widget added from the gallery lands in the grid below it, maybe off the
// screen on a phone: bring it into view.
function onGalleryToggle(tile: DashboardTile) {
  const adding = tile.hidden
  const key = tileKey(tile)
  dash.toggleHidden(key)
  if (adding) void nextTick(() => document.querySelector(`[data-tile="${key}"]`)?.scrollIntoView({ block: 'nearest', behavior: scrollBehavior() }))
}

const draggingKey = ref<string | null>(null)
function onDragStart(key: string, e: DragEvent) {
  draggingKey.value = key
  e.dataTransfer?.setData('text/plain', key)
  if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move'
}
function onDrop(targetKey: string) {
  if (draggingKey.value) dash.reorder(draggingKey.value, targetKey)
  draggingKey.value = null
}

// The custom tile builder: a new tile, or an existing one's criteria.
const builder = reactive<{ open: boolean; tile?: DashboardTile }>({ open: false })
const builderEl = ref<InstanceType<typeof CustomTileBuilder> | null>(null)
let returnFocus: HTMLElement | null = null
function openBuilder(tile?: DashboardTile) {
  returnFocus = document.activeElement as HTMLElement | null
  builder.tile = tile
  builder.open = true
}
function closeBuilder() {
  builder.open = false
  builder.tile = undefined
  void nextTick(() => returnFocus?.focus())
}
async function saveBuilder(custom: CustomTileView) {
  try {
    if (builder.tile) await dash.updateCustom(tileKey(builder.tile), custom)
    else await dash.addCustom(custom)
    closeBuilder()
  } catch {
    builderEl.value?.saveFailed()
  }
}
</script>
