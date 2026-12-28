<!--
  Start page tile "Tonight": long broadcasts from 20:15 in the first bouquet
  (films and big shows), and — for whoever sees the AI Center — today's picks
  behind a switch.
-->
<template>
  <div>
    <TileSwitch v-if="withPicks" v-model="view" :options="options" :label="t('dashboard.tonightTile.switch')" />
    <ViewListTile v-if="view === 'films' || !withPicks" source="guide.broadcasts" :query="{ fromTime: '20:15', minDuration: 70, withinDays: 1, sort: 'soonest', limit: 6 }" empty="dashboard.viewTile.noTonight" fallback="/guide" />
    <ViewListTile v-else source="discovery.picks" :query="{ limit: 5 }" empty="dashboard.viewTile.noPicks" fallback="/discovery" />
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuth } from '@/composables/useAuth'
import TileSwitch from './TileSwitch.vue'
import ViewListTile from './ViewListTile.vue'

const { t } = useI18n()
const { can } = useAuth()
const view = ref('films')
const withPicks = computed(() => can('discovery'))
const options = computed(() => [
  { id: 'films', label: t('dashboard.tonightTile.films') },
  { id: 'picks', label: t('dashboard.tonightTile.picks') },
])
</script>
