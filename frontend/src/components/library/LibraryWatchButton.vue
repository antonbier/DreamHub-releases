<!--
  The heart of the watchlist: remember a title, or forget it. It is the one
  "keep this in mind" button of a title page: on a page of one item (mirror)
  it also stars or unstars that item, so the simple view's favourites follow
  the heart, and a favourite that was never remembered is put on the list
  when the page opens (docs/archive/PLAN_LIBRARY_UX2.md, D2). It changes
  nothing on a server or the box (only the household's list), so it has no
  preview; pressing it again undoes it. Either a library entry (instance and
  ref; the title key is read from the library) or a card of the grid (the key
  is known).
-->
<template>
  <button
    type="button"
    :class="bare ? 'text-[15px] leading-none text-white' : 'rounded-md border border-line px-3 py-1.5 text-[14px] hover:bg-tile-2 disabled:opacity-60'"
    :aria-pressed="!!mine"
    :aria-label="bare ? label : undefined"
    :disabled="busy"
    :title="label"
    data-testid="watch-button"
    @click.prevent.stop="toggle"
  >
    <span aria-hidden="true">{{ mine ? '♥' : '♡' }}</span>
    <span v-if="!bare" class="ms-1">{{ label }}</span>
  </button>
  <p v-if="error" class="mt-1 text-[13px] text-warn" role="alert">{{ t('library.watch.failed') }}</p>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { useWatchlist } from '@/composables/useWatchlist'

const props = defineProps<{
  instance: string
  itemRef: string
  titleKey?: string
  /** The other server entries of the same title (a merged card). */
  also?: { instance: string; ref: string }[]
  /** Only the heart, for a poster. */
  bare?: boolean
  /** On a title page: the heart also keeps the item's favourite in step. */
  mirror?: boolean
  title?: string
}>()
const { t } = useI18n()
const wl = useWatchlist()
const busy = ref(false)
const error = ref(false)

const mine = computed(() => wl.isRemembered(props.titleKey, [{ instance: props.instance, ref: props.itemRef }, ...(props.also ?? [])]))
const label = computed(() => (mine.value ? t('library.watch.forget') : t('library.watch.remember')))

const favKey = computed(() => `${props.instance}/${props.itemRef}`)

async function toggle() {
  busy.value = true
  error.value = false
  try {
    const was = mine.value
    if (was) await wl.remove(was.titleKey)
    else await wl.add({ instance: props.instance, ref: props.itemRef, source: 'library' })
    if (props.mirror) await api.favourites.set('library', favKey.value, props.title || props.itemRef, !was)
  } catch {
    error.value = true
  } finally {
    busy.value = false
  }
}
// A favourite of this item that is not on the list yet joins it.
async function heal() {
  if (!props.mirror) return
  try {
    const r = await api.library.favourites()
    if (r.favourites.some((x) => x.kind === 'library' && x.key === favKey.value) && !mine.value) {
      await wl.add({ instance: props.instance, ref: props.itemRef, source: 'favourite' })
    }
  } catch {
    /* the heart stays as the list says */
  }
}
onMounted(() => void wl.load().then(heal))
</script>
