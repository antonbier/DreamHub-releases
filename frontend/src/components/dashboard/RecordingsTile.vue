<!--
  Start page tile "Recordings": the newest recordings, the ones not watched yet
  and the biggest ones (to tidy up) behind one switch — three tiles before.
  "Biggest" is offered only to whoever may manage recordings.
-->
<template>
  <div>
    <TileSwitch v-model="view" :options="options" :label="t('dashboard.recordingsTile.switch')" />
    <RecentRecordingsTile v-if="view === 'recent'" />
    <ViewListTile v-else-if="view === 'unwatched'" source="media.recordings" :query="{ unwatched: true, sort: 'newest', limit: 6 }" empty="dashboard.viewTile.noUnwatched" fallback="/media" />
    <ViewListTile v-else source="media.recordings" :query="{ sort: 'largest', limit: 5 }" empty="dashboard.viewTile.noLargest" fallback="/media" size />
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuth } from '@/composables/useAuth'
import RecentRecordingsTile from './RecentRecordingsTile.vue'
import TileSwitch from './TileSwitch.vue'
import ViewListTile from './ViewListTile.vue'

const { t } = useI18n()
const { can } = useAuth()
const view = ref('recent')
const options = computed(() => [
  { id: 'recent', label: t('dashboard.recordingsTile.recent') },
  { id: 'unwatched', label: t('dashboard.recordingsTile.unwatched') },
  ...(can('recordings.manage') ? [{ id: 'largest', label: t('dashboard.recordingsTile.largest') }] : []),
])
</script>
