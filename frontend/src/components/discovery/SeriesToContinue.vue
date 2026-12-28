<!--
  "Series to continue" (AI Center → Recommendations, UX_PLAN.md U5): the next
  broadcast of every series the user follows or has recordings of, from the
  EPG alone — no AI call, so it works with the provider unset. A row opens
  the same details dialog as a pick (Create timer = plan → apply).
-->
<template>
  <section v-if="items.length" class="mt-8" aria-labelledby="continue-heading">
    <h2 id="continue-heading" class="text-[15.5px] font-semibold text-text">{{ t('discovery.continue.title') }}</h2>
    <p class="mt-1 text-[12.5px] text-faint">{{ t('discovery.continue.explain') }}</p>
    <ul class="mt-2 divide-y divide-line-soft rounded-sm border border-line bg-tile">
      <li v-for="it in items" :key="it.key" class="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2.5">
        <div class="min-w-0 flex-1">
          <p class="truncate text-[14px] font-semibold text-text">{{ it.title }}</p>
          <p class="text-[12.5px] text-muted">{{ it.when }} · {{ it.serviceName }} · {{ t(`discovery.continue.${it.source}`) }}</p>
        </div>
        <span v-if="it.hasTimer" class="flex items-center gap-1.5 text-[12.5px] text-ok"><span class="h-1.5 w-1.5 rounded-full bg-ok" />{{ t('discovery.created') }}</span>
        <button v-else type="button" class="btn-secondary" :aria-label="t('discovery.continue.openFor', { title: it.title })" @click="$emit('open', it.key)">
          {{ t('discovery.continue.open') }}
        </button>
        <button type="button" class="rounded-sm px-1.5 py-0.5 text-[12.5px] text-muted hover:bg-tile-2" :aria-label="t('discovery.notForMeFor', { title: it.title })" @click="$emit('hide', it.title)">
          {{ t('discovery.notForMe') }}
        </button>
      </li>
    </ul>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'

export interface ContinueRow {
  key: string
  title: string
  when: string
  serviceName: string
  source: 'followed' | 'recorded'
  hasTimer: boolean
}

defineProps<{ items: ContinueRow[] }>()
defineEmits<{ open: [key: string]; hide: [title: string] }>()
const { t } = useI18n()
</script>
