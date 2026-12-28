<!--
  Opt-in tile "Internet favourites": the profile's starred internet channels
  as the same tiles as on the IPTV page (docs/IPTV_REWORK.md §6) — a tap plays
  the channel on the TV; the streams, folders and the rest are one link away
  in IPTV.
-->
<template>
  <IptvFavouriteTiles :limit="12" />
</template>

<script setup lang="ts">
import IptvFavouriteTiles from '@/components/channels/IptvFavouriteTiles.vue'
</script>
