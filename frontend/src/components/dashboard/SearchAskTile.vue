<!--
  Start page tile "Search & ask": the search of the top bar (Ctrl+K), where the
  start page can be seen — for the phone and for people who do not know where
  in the menu something is. It opens the same palette; it shows nothing of its
  own and changes nothing.
-->
<template>
  <button
    type="button"
    class="flex w-full items-center gap-3 rounded-sm border border-line bg-field px-3.5 py-2.5 text-start text-[14.5px] text-muted hover:text-text"
    data-test="search-ask"
    @click="ui.openSearch()"
  >
    <Icon name="search" :size="18" class="shrink-0" />
    <span class="min-w-0 flex-1 truncate">{{ t('dashboard.searchAsk.placeholder') }}</span>
    <kbd class="shrink-0 text-[12px] text-faint below-sm:hidden">Ctrl+K</kbd>
  </button>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/Icon.vue'
import { useUiStore } from '@/stores/ui'

const { t } = useI18n()
const ui = useUiStore()
</script>
