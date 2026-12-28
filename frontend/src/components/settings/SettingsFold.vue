<!--
  One settings card that folds (DESIGN.md, "Settings"): a header with the
  title, a one-line summary and a state, a body that is only there while the
  card is open. The panels that bring their own tile and heading (backup,
  profiles, tokens …) sit in the body; their outer tile and their heading
  (marked data-fold-title) are hidden, the header says it already.
-->
<template>
  <section :id="id" class="scroll-mt-20 rounded-sm border border-line bg-tile" :data-open="open ? 'true' : 'false'">
    <h2 class="m-0">
      <button type="button" class="flex w-full items-center gap-3 px-4 py-3 text-start" :aria-expanded="open" :aria-controls="`${id}-body`" @click="emit('toggle', !open)">
        <span class="min-w-0 flex-1">
          <span class="flex items-center gap-2">
            <span class="text-[15.5px] font-semibold">{{ title }}</span>
          </span>
          <span v-if="summary" class="block truncate text-[13px] font-normal text-muted">{{ summary }}</span>
        </span>
        <span v-if="dirty" class="flex shrink-0 items-center gap-1.5 text-[12.5px] font-normal text-accent">
          <span class="h-1.5 w-1.5 rounded-full bg-accent" />{{ t('settings.page.changed') }}
        </span>
        <span v-else-if="status" class="flex shrink-0 items-center gap-1.5 text-[12.5px] font-normal" :class="tone === 'ok' ? 'text-ok' : tone === 'warn' ? 'text-warn' : 'text-muted'">
          <span class="h-1.5 w-1.5 rounded-full" :class="tone === 'ok' ? 'bg-ok' : tone === 'warn' ? 'bg-warn' : 'bg-faint'" />{{ status }}
        </span>
        <span aria-hidden="true" class="shrink-0 text-faint transition-transform rtl:-scale-x-100" :class="open ? 'rotate-90' : ''">›</span>
      </button>
    </h2>
    <div v-if="open" :id="`${id}-body`" class="fold-body border-t border-line px-4 pb-4 pt-4">
      <slot />
    </div>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'

defineProps<{
  id: string
  title: string
  summary?: string
  status?: string
  tone?: 'ok' | 'warn' | 'plain'
  open: boolean
  dirty?: boolean
}>()
const emit = defineEmits<{ toggle: [open: boolean] }>()
const { t } = useI18n()
</script>

<style scoped>
/* A panel's own tile and heading are the card's: stripped. A second panel in the same card keeps its heading, set off by a rule. */
.fold-body :deep(> section),
.fold-body :deep(> .settings-panel) {
  border: 0;
  background: transparent;
  padding: 0;
  border-radius: 0;
}
.fold-body :deep(> section + section),
.fold-body :deep(> * + section) {
  margin-top: 1.25rem;
  padding-top: 1.25rem;
  border-top: 1px solid var(--color-line);
}
.fold-body :deep(> section:first-child [data-fold-title]),
.fold-body :deep([data-fold-title='always']) {
  display: none;
}
</style>
