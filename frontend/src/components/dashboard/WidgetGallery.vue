<!--
  The widget gallery in dashboard edit mode: every tile the profile may have,
  grouped by what it is for, with a line saying what it shows and one button
  to put it on the dashboard (or take it off). Tabs follow the groups in
  lib/widgetGallery.ts; "Your own" builds a custom view with criteria.
-->
<template>
  <aside class="rounded-sm border border-accent bg-tile p-4" :aria-label="t('dashboard.gallery.title')" data-test="gallery">
    <div class="flex flex-wrap items-center gap-x-4 gap-y-1">
      <h2 class="text-[15.5px] font-semibold">{{ t('dashboard.gallery.title') }}</h2>
      <p class="text-[12.5px] text-faint">{{ t('dashboard.gallery.hint') }}</p>
    </div>
    <div class="mt-3 flex flex-wrap gap-1.5" role="tablist" :aria-label="t('dashboard.gallery.title')">
      <button
        v-for="id in tabs"
        :id="'gallery-tab-' + id"
        :key="id"
        type="button"
        role="tab"
        class="rounded-full border px-3 py-1 text-[13px]"
        :class="tab === id ? 'border-accent text-text' : 'border-line text-muted hover:text-text'"
        :aria-selected="tab === id"
        :tabindex="tab === id ? 0 : -1"
        :aria-controls="'gallery-panel'"
        :data-test="'gallery-tab-' + id"
        @click="tab = id"
        @keydown="onTabKey($event, id)"
      >{{ t('dashboard.gallery.tab.' + id) }} <span class="text-faint">{{ count(id) }}</span></button>
    </div>

    <div id="gallery-panel" role="tabpanel" class="mt-3" :aria-labelledby="'gallery-tab-' + tab">
      <div v-if="tab === 'own'" class="mb-3 rounded-sm border border-dashed border-line p-3">
        <p class="text-[14px] font-semibold text-text">{{ t('dashboard.gallery.custom.title') }}</p>
        <p class="mt-0.5 text-[13px] text-muted">{{ t('dashboard.gallery.custom.text') }}</p>
        <button type="button" class="btn-secondary btn-sm mt-2" data-test="gallery-custom" @click="emit('custom')">{{ t('dashboard.add.custom') }}</button>
      </div>
      <ul class="flex flex-col">
        <li v-for="tile in shown" :key="tile.type" class="flex items-start gap-3 border-b border-line-soft py-3 first:pt-0 last:border-none" :data-test="'gallery-' + tile.type">
          <WidgetPreview :type="tile.type" class="!h-11 w-[72px] shrink-0 !p-1.5" />
          <div class="min-w-0 flex-1">
          <p class="text-[14px] font-semibold text-text">{{ t(tile.label) }}</p>
          <p class="text-[12.5px] text-muted">{{ describe(tile.type) }}</p>
          <div class="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1">
            <button v-if="tile.hidden" type="button" class="btn-secondary btn-sm tap" :aria-label="t('dashboard.gallery.addNamed', { name: t(tile.label) })" @click="emit('toggle', tile)">{{ t('dashboard.gallery.add') }}</button>
            <template v-else>
              <span class="text-[13px] text-ok">{{ t('dashboard.gallery.added') }}</span>
              <button type="button" class="tap rounded-sm px-2 py-1 text-[13px] text-muted hover:bg-tile hover:text-text" :aria-label="t('dashboard.gallery.removeNamed', { name: t(tile.label) })" @click="emit('toggle', tile)">{{ t('dashboard.gallery.remove') }}</button>
            </template>
          </div>
          </div>
        </li>
      </ul>
      <p v-if="shown.length === 0 && tab !== 'own'" class="text-[13px] text-faint">{{ t('dashboard.gallery.empty') }}</p>
    </div>
  </aside>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import WidgetPreview from '@/components/dashboard/WidgetPreview.vue'
import { GALLERY_TABS, tabOf, type GalleryTab } from '@/lib/widgetGallery'
import type { DashboardTile } from '@/api/types'

const props = defineProps<{ tiles: DashboardTile[] }>()
const emit = defineEmits<{ toggle: [tile: DashboardTile]; custom: [] }>()
const { t, te } = useI18n()

// Arrow keys, Home and End move between the tabs (the focus follows, as in the
// ARIA tabs pattern); only the selected tab is in the Tab order.
function onTabKey(e: KeyboardEvent, id: GalleryTab) {
  const i = tabs.value.indexOf(id)
  const next = e.key === 'ArrowRight' ? i + 1 : e.key === 'ArrowLeft' ? i - 1 : e.key === 'Home' ? 0 : e.key === 'End' ? tabs.value.length - 1 : null
  if (next === null) return
  e.preventDefault()
  const to = tabs.value[(next + tabs.value.length) % tabs.value.length]
  tab.value = to
  document.getElementById('gallery-tab-' + to)?.focus()
}
const tab = ref<GalleryTab>('watch')
const builtIn = computed(() => props.tiles.filter((x) => x.type !== 'custom'))
const inTab = (id: GalleryTab) => builtIn.value.filter((x) => tabOf(x.type) === id)
// A group with nothing in it for this profile is not offered (a viewer has no system widgets); "your own" always is.
const tabs = computed(() => GALLERY_TABS.filter((id) => id === 'own' || inTab(id).length > 0))
const shown = computed(() => inTab(tab.value))
const count = (id: GalleryTab) => inTab(id).length || ''
// A dot in a key would be read as a path: `media.unwatched` is `media_unwatched`.
const describe = (type: string) => {
  const key = `dashboard.gallery.desc.${type.replace(/\./g, '_')}`
  return te(key) ? t(key) : ''
}
</script>
