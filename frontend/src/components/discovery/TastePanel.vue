<!--
  "Your taste" (AI Center → Recommendations, UX_PLAN.md U5): what DreamHub
  knows from your box (followed series, recordings — read-only, nothing is
  sent from here) and the titles you marked "not for me", each with an undo.
  The EPG has no genre, so taste is by title, not by genre.
-->
<template>
  <section class="mt-8 rounded-sm border border-line bg-tile p-4" aria-labelledby="taste-heading">
    <h2 id="taste-heading" class="text-[15.5px] font-semibold text-text">{{ t('discovery.yourTaste.title') }}</h2>
    <dl class="mt-2 grid grid-cols-[120px_1fr] gap-x-4 gap-y-2 text-[13px] below-sm:grid-cols-1 below-sm:gap-y-0.5">
      <dt class="text-muted below-sm:mt-2">{{ t('discovery.yourTaste.more') }}</dt>
      <dd class="text-text">{{ more.length ? more.join(' · ') : t('discovery.taste.none') }}</dd>
      <dt class="text-muted below-sm:mt-2">{{ t('discovery.yourTaste.less') }}</dt>
      <dd class="text-text">
        <span v-if="!less.length">{{ t('discovery.taste.none') }}</span>
        <ul v-else class="flex flex-wrap gap-2">
          <li v-for="title in less" :key="title" class="flex items-center gap-1 rounded-sm border border-line px-2 py-0.5">
            {{ title }}
            <button type="button" class="text-accent hover:underline" :aria-label="t('discovery.yourTaste.undoFor', { title })" @click="$emit('unhide', title)">
              {{ t('discovery.yourTaste.undo') }}
            </button>
          </li>
        </ul>
      </dd>
    </dl>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'

defineProps<{ more: string[]; less: string[] }>()
defineEmits<{ unhide: [title: string] }>()
const { t } = useI18n()
</script>
