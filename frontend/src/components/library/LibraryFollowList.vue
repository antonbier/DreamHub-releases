<!--
  The series the household follows (GET /api/v1/library/follows): title, the
  chosen level, the servers and the notes DreamHub derives from what it knows
  now (episodes not watched yet, a daily series the recorder has not recorded
  for days, an entry that left the library). Notes are read-only facts; a
  paused or *Remember* follow has none. Shown on the Series page (only when
  something is followed) and as the start-page tile (with an empty line).
-->
<template>
  <section v-if="state === 'ready' && (follows.length > 0 || showEmpty)" :aria-label="t('library.follows.title')" data-testid="follow-list">
    <h2 v-if="!compact" class="mt-5 text-[15px] font-semibold text-text">{{ t('library.follows.title') }}</h2>
    <p v-if="follows.length === 0" class="text-[13px] text-faint">{{ t('library.follows.empty') }}</p>
    <ul v-else class="mt-2 flex flex-col">
      <li v-for="f in follows" :key="f.titleKey" class="border-b border-line-soft last:border-none" :data-testid="`follow-${f.ref}`">
        <RouterLink :to="seriesPath(f.instance, f.ref)" class="-mx-2 flex items-center gap-3 rounded-sm px-2 py-2.5 hover:bg-tile-2">
          <span class="min-w-0 flex-1">
            <span class="block truncate text-[14px] text-text">{{ f.title }}</span>
            <span class="block truncate text-[12.5px] text-muted">
              {{ t(`library.follow.levels.${f.level}`) }}<template v-if="f.daily"> · {{ t('library.follows.daily') }}</template><template v-if="f.paused"> · {{ t('library.follow.paused') }}</template>
            </span>
            <span v-for="n in f.notes" :key="n.code" class="block text-[12.5px] text-warn" :data-testid="`note-${n.code}`">{{ noteText(n) }}</span>
            <span v-if="open[f.ref]" class="block text-[12.5px] text-accent" :data-testid="`suggest-${f.ref}`">{{ t('library.follows.suggest', { n: open[f.ref] }, open[f.ref]) }}</span>
          </span>
          <Icon name="chevron-right" :size="16" class="shrink-0 text-faint rtl:rotate-180" />
        </RouterLink>
      </li>
    </ul>
  </section>
  <p v-else-if="state === 'failed' && showEmpty" class="text-[13px] text-faint">{{ t('library.follows.failed') }}</p>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { seriesPath } from '@/lib/libraryLinks'
import type { LibraryFollowView } from '@/api/types'
import Icon from '@/components/Icon.vue'

const props = defineProps<{ compact?: boolean; showEmpty?: boolean }>()
const { t } = useI18n()
const follows = ref<LibraryFollowView[]>([])
const state = ref<'loading' | 'ready' | 'failed'>('loading')
// Level *Suggest*: how many coming broadcasts of the series have no timer yet
// (asked of the box one series at a time, only on the Series page). A box that
// cannot be asked leaves the line out; nothing is recorded from here — the
// series page's *Record?* shows the preview.
const open = ref<Record<string, number>>({})
const SUGGEST_MAX = 12

async function suggest(list: LibraryFollowView[]) {
  const mine = list.filter((f) => f.level === 'suggest' && !f.paused).slice(0, SUGGEST_MAX)
  await Promise.all(
    mine.map(async (f) => {
      try {
        const p = await api.library.programme(f.instance, f.ref)
        const n = p.available ? p.events.filter((e) => e.timer !== 'planned').length : 0
        if (n > 0) open.value = { ...open.value, [f.ref]: n }
      } catch {
        /* the line is only a hint */
      }
    }),
  )
}

function noteText(n: { code: string; n?: number }): string {
  return t(`library.follows.note.${n.code}`, { n: n.n ?? 0 }, n.n ?? 0)
}

onMounted(async () => {
  try {
    follows.value = (await api.library.follows()).follows
    state.value = 'ready'
    if (!props.compact) void suggest(follows.value)
  } catch {
    state.value = 'failed'
  }
})
</script>
