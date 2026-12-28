<!--
  "First steps": what is still open to set up, as one line (how far, what is
  next) that opens into a list which ticks itself (docs/archive/PLAN_AFTER_0.11.md, H3).
  Each line says in a few words what it brings and takes you there; the bar goes
  by itself when everything is done, or when you put it away. Reading the guide
  is a line of its own.
-->
<template>
  <div>
    <!-- One line: how far, what comes next; the list opens from it. -->
    <div class="flex flex-wrap items-center gap-x-4 gap-y-1" data-test="steps-bar">
      <span v-if="!editing" class="text-[14.5px] font-semibold">{{ t('dashboard.tile.firstSteps') }}</span>
      <span class="text-[13px] text-muted">{{ t('firstSteps.progress', { done: fs.doneCount.value, total: fs.steps.value.length }) }}</span>
      <span v-if="next" class="min-w-0 flex-1 truncate text-[13.5px] text-muted">{{ t('firstSteps.next', { title: t(`firstSteps.items.${next.id}.title`) }) }}</span>
      <span v-else class="flex-1" />
      <button type="button" class="tap rounded-sm px-2 py-1 text-[13px] text-accent hover:bg-tile-2" :aria-expanded="open" data-test="steps-toggle" @click="open = !open">{{ open ? t('firstSteps.close') : t('firstSteps.openAll') }}</button>
      <button type="button" class="rounded-sm px-2 py-1 text-[13px] text-muted hover:bg-tile-2 hover:text-text" @click="fs.hide()">{{ t('firstSteps.hide') }}</button>
    </div>
    <div v-if="open" class="mt-3">
      <p class="mb-3 text-[13px] text-muted">{{ t('firstSteps.intro') }}</p>
      <ul class="flex flex-col">
        <li v-for="s in visible" :key="s.id" class="flex items-start gap-3 border-b border-line-soft py-2.5 last:border-none" :data-step="s.id" :data-done="s.done">
          <span class="mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded-full border" :class="s.done ? 'border-ok bg-ok text-bg' : 'border-line text-transparent'" aria-hidden="true">
            <Icon name="check" :size="12" />
          </span>
          <div class="min-w-0 flex-1">
            <p class="text-[14px] font-semibold" :class="s.done ? 'text-muted' : 'text-text'">
              {{ t(`firstSteps.items.${s.id}.title`) }}
              <span class="sr-only">{{ s.done ? t('firstSteps.done') : t('firstSteps.open') }}</span>
            </p>
            <p class="text-[12.5px] text-muted">{{ t(`firstSteps.items.${s.id}.text`) }}</p>
          </div>
          <template v-if="!s.done">
            <RouterLink v-if="s.to" :to="s.to" class="shrink-0 rounded-sm px-2 py-1 text-[13px] text-accent hover:bg-tile-2" :aria-label="t(`firstSteps.items.${s.id}.title`)">{{ t('firstSteps.go') }}</RouterLink>
            <button v-else type="button" class="shrink-0 rounded-sm px-2 py-1 text-[13px] text-accent hover:bg-tile-2" @click="help.open('first-steps')">{{ t('firstSteps.go') }}</button>
          </template>
        </li>
      </ul>
      <button
        v-if="extra.length"
        type="button"
        class="tap mt-1 rounded-sm px-2 py-1 text-[13px] text-accent hover:bg-tile-2"
        :aria-expanded="expanded"
        data-test="steps-more"
        @click="expanded = !expanded"
      >{{ expanded ? t('firstSteps.less') : t('firstSteps.more', { n: extra.length }) }}</button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, inject, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/Icon.vue'
import { useFirstSteps } from '@/composables/useFirstSteps'
import { useHelp } from '@/composables/useHelp'

const { t } = useI18n()
const fs = useFirstSteps()
// In edit mode the frame already shows the heading.
const editing = inject('tileEditing', ref(false))
const help = useHelp()
// The card shows the few steps most people want and keeps the optional ones
// behind one button, so the tiles below it stay in view.
const OPTIONAL = new Set(['boxes', 'ai', 'automation', 'iptv', 'library'])
const expanded = ref(false)
// The list is folded into the one line until asked for.
const open = ref(false)
const extra = computed(() => fs.steps.value.filter((s) => OPTIONAL.has(s.id)))
// The next open step, the few most people want first.
const next = computed(() => fs.steps.value.find((s) => !s.done && !OPTIONAL.has(s.id)) ?? fs.steps.value.find((s) => !s.done))
const visible = computed(() => fs.steps.value.filter((s) => expanded.value || !OPTIONAL.has(s.id)))
</script>
