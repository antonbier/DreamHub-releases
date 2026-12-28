<!--
  Start page tile "Internet & Live TV": the TV channels to start in the browser
  and the profile's favourite internet channels behind one switch.
-->
<template>
  <div>
    <TileSwitch v-model="view" :options="options" :label="t('dashboard.watchOnline.switch')" />
    <LiveTvTile v-if="view === 'tv'" />
    <IptvFavouritesTile v-else />
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import IptvFavouritesTile from './IptvFavouritesTile.vue'
import LiveTvTile from './LiveTvTile.vue'
import TileSwitch from './TileSwitch.vue'

const { t } = useI18n()
const view = ref('tv')
const options = [
  { id: 'tv', label: t('dashboard.watchOnline.tv') },
  { id: 'iptv', label: t('dashboard.watchOnline.iptv') },
]
</script>
