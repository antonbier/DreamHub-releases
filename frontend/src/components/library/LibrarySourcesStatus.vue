<!--
  Where the library's pictures and texts for the box's recordings come from, apart from the recordings
  themselves: the plugins on the receiver (EventDataManager, DreamMediaInfo) and what went out to TMDB. Counts
  only, never a title (docs/PLAN_METADATA_SOURCES.md). The file's age is the age of the plugin's file, not of
  any title's data. A source that is off, absent or busy says so in words.
-->
<template>
  <details class="mt-2 max-w-[70ch] text-[13px] text-muted" data-testid="library-sources">
    <summary class="cursor-pointer text-accent hover:underline">{{ t('library.sourcesStatus.title') }}</summary>
    <div class="mt-1.5 flex flex-col gap-2">
      <p v-if="!box.plugin && !box.outside" data-testid="sources-none">{{ t('library.sourcesStatus.none') }}</p>

      <section v-if="box.plugin" data-testid="sources-edm">
        <h3 class="font-semibold text-text">{{ t('library.sourcesStatus.edm') }}</h3>
        <p data-testid="sources-edm-state">{{ edmState }}</p>
        <p v-if="box.plugin.enabled && box.plugin.state === 'ok'" data-testid="sources-edm-counts">
          {{ t('library.sourcesStatus.counts', { asked: box.plugin.asked, found: box.plugin.found, ambiguous: box.plugin.ambiguous }) }}
        </p>
        <p v-if="box.plugin.fileModified" data-testid="sources-edm-age">{{ t('library.sourcesStatus.fileAge', { when: when(box.plugin.fileModified) }) }}</p>
        <p v-if="box.plugin.denied" data-testid="sources-edm-denied">{{ t('library.sourcesStatus.denied', { n: box.plugin.denied }, box.plugin.denied) }}</p>
      </section>

      <section v-if="box.plugin?.dreamMediaInfo" data-testid="sources-dmi">
        <h3 class="font-semibold text-text">{{ t('library.sourcesStatus.dmi') }}</h3>
        <p>{{ box.plugin.dreamMediaInfo.available ? t('library.sourcesStatus.dmiOn') : t('library.sourcesStatus.dmiAbsent') }}</p>
        <p v-if="box.plugin.dreamMediaInfo.fileModified" data-testid="sources-dmi-age">{{ t('library.sourcesStatus.fileAge', { when: when(box.plugin.dreamMediaInfo.fileModified) }) }}</p>
      </section>

      <section v-if="box.outside" data-testid="sources-outside">
        <h3 class="font-semibold text-text">{{ t('library.sourcesStatus.outside') }}</h3>
        <p>{{ t('library.sourcesStatus.outsideCounts', { ...box.outside }) }}</p>
      </section>
    </div>
  </details>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { LibraryBoxView } from '@/api/types'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { formatWhen } from '@/lib/format'

const props = defineProps<{ box: LibraryBoxView }>()
const { t, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const when = (unix: number) => formatWhen(unix, locale.value, timeZone.value)

// The state in words: off by the person's choice, not on this receiver, locked by the plugin, another layout, or fine.
const edmState = computed(() => {
  const p = props.box.plugin
  if (!p) return ''
  if (!p.enabled) return t('library.sourcesStatus.state.off')
  if (p.state === 'ok' && p.denied > 0 && p.asked === 0) return t('library.sourcesStatus.state.notHere')
  return t(`library.sourcesStatus.state.${p.state}`)
})
</script>
