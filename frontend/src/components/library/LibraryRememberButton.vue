<!--
  "Remember" for a title seen outside the library (the guide, a recommendation):
  it goes on the household's watchlist with the ids the source knows, so it joins
  a server's copy as soon as one has it. Nothing on a server or the box changes,
  so there is no preview; pressing again forgets it.
-->
<template>
  <button
    type="button"
    :class="bare ? 'text-[15px] leading-none text-white' : 'rounded-sm px-1.5 py-0.5 text-[12.5px] text-muted hover:bg-tile-2 disabled:opacity-60'"
    :aria-pressed="!!mine"
    :aria-label="label"
    :disabled="busy"
    data-testid="remember-button"
    @click="toggle"
  >
    <span aria-hidden="true">{{ mine ? '♥' : '♡' }}</span><template v-if="!bare"> {{ mine ? t('library.watch.remembered') : t('library.watch.remember') }}</template>
  </button>
  <span v-if="error" class="ms-2 text-[12.5px] text-warn" role="alert">{{ t('library.watch.failed') }}</span>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useWatchlist } from '@/composables/useWatchlist'

const props = defineProps<{
  kind: 'film' | 'series'
  title: string
  year?: number
  /** Ids the source knows, as `tmdb:603`. */
  ids?: string[]
  source: 'guide' | 'recommendation' | 'search'
  /** Only the heart, for a poster. */
  bare?: boolean
}>()
const { t } = useI18n()
const wl = useWatchlist()
const busy = ref(false)
const error = ref(false)

const mine = computed(() => wl.isRememberedTitle(props))
const label = computed(() => t(mine.value ? 'library.watch.forgetTitle' : 'library.watch.rememberTitle', { title: props.title }))

async function toggle() {
  busy.value = true
  error.value = false
  try {
    const m = mine.value
    if (m) await wl.remove(m.titleKey)
    else await wl.add({ kind: props.kind, title: props.title, year: props.year, ids: props.ids, source: props.source })
  } catch {
    error.value = true
  } finally {
    busy.value = false
  }
}
onMounted(() => void wl.load())
</script>
