<!--
  Dashboard tile: what the installed extensions chose to show here — the
  widgets they flag with "tile" (docs/archive/EXTENSIONHUB_PLAN.md, schema 3). One
  small block per extension; an extension that flags nothing has no block.
  Read-only: switching stays on the Apps page, with its preview.
  The same renderer as the Extensions tab (components/extensions).
-->
<template>
  <p v-if="cards.length === 0" class="text-[13px] text-faint">{{ t('dashboard.extensionsTile.empty') }}</p>
  <div v-else class="flex flex-col gap-4">
    <section v-for="card in cards" :key="card.id">
      <h3 class="mb-1.5 text-[12.5px] font-semibold text-faint">{{ card.name }}</h3>
      <ExtensionWidgets :widgets="card.widgets" :columns="card.columns" readonly :time-zone="timeZone" />
    </section>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import ExtensionWidgets from '@/components/extensions/ExtensionWidgets.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import type { ExtensionCard } from '@/api/types'

defineProps<{ cards: ExtensionCard[] }>()
const { t } = useI18n()
const { timeZone } = useDisplayTimeZone()
</script>
