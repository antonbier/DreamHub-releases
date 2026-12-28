<!--
  Simple view → Recordings (docs/SIMPLEVIEW_PLAN.md, E1): every finished
  recording in one list, newest first, no folders and no file names. What was
  left half-way stands first; a tap on a recording plays it on the TV (from
  where it stopped, if it did). Large type and large targets throughout; every
  failure is a sentence and one button.
-->
<template>
  <div class="mx-auto max-w-2xl px-4 pb-8 pt-4">
    <h1 class="text-[24px] font-semibold">{{ t('easy.recordings.title') }}</h1>

    <label class="relative mt-3 block">
      <span class="sr-only">{{ t('easy.recordings.search') }}</span>
      <Icon name="search" :size="22" class="pointer-events-none absolute inset-y-0 start-3 my-auto text-faint" />
      <input
        ref="searchEl"
        v-model="query"
        type="search"
        enterkeyhint="search"
        autocomplete="off"
        :placeholder="t('easy.recordings.searchPlaceholder')"
        class="min-h-14 w-full rounded-sm border border-line bg-field pe-3 ps-11 text-[18px] text-text"
      />
    </label>

    <p v-if="status" class="mt-3 rounded-sm bg-tile px-4 py-3 text-[17px]" role="status">{{ status }}</p>
    <p v-if="problem" class="mt-3 rounded-sm bg-tile px-4 py-3 text-[17px] text-warn" role="alert">{{ problem }}</p>

    <ContinueWatching v-if="!query.trim()" large :stream-on="false" />

    <section v-if="!query.trim() && favRows.length > 0" class="mt-4" :aria-label="t('easy.favourites.title')">
      <h2 class="text-[18px] font-semibold">{{ t('easy.favourites.title') }}</h2>
      <ul class="mt-1 flex flex-col">
        <li v-for="f in favRows" :key="f.fav.key" class="border-b border-line-soft">
          <button
            v-if="f.rec"
            type="button"
            class="flex min-h-16 w-full items-center gap-3 py-3 text-start"
            :aria-label="t('easy.recordings.play', { title: shown(f.rec) })"
            @click="play(f.rec, f.rec.resume)"
          >
            <span class="min-w-0 flex-1">
              <span class="line-clamp-2 block break-words hyphens-auto text-[19px] text-text">{{ f.fav.title }}</span>
              <span class="block truncate text-[15px] text-muted">{{ t('easy.favourites.newest', { when: when(f.rec) }) }}</span>
            </span>
            <Icon name="play" :size="30" class="shrink-0 text-accent" />
          </button>
          <p v-else class="min-h-16 py-3 text-[17px] text-muted">
            <span class="block text-[19px] text-text">{{ f.fav.title }}</span>
            {{ t('easy.favourites.none') }}
          </p>
        </li>
      </ul>
    </section>

    <p v-if="loading && items.length === 0" class="mt-6 text-[17px] text-muted">{{ t('common.loading') }}</p>
    <p v-else-if="failed" class="mt-6 text-[17px] text-muted">
      {{ t('easy.recordings.failed') }}
      <button type="button" class="btn-secondary ms-2 min-h-12" @click="load(true)">{{ t('easy.tryAgain') }}</button>
    </p>
    <p v-else-if="!available" class="mt-6 text-[17px] text-muted">{{ t('easy.recordings.unavailable') }}</p>
    <p v-else-if="items.length === 0" class="mt-6 text-[17px] text-muted">
      {{ query.trim() ? t('easy.recordings.noMatch', { query: query.trim() }) : t('easy.recordings.empty') }}
    </p>

    <ul v-else class="mt-4 flex flex-col">
      <li v-for="r in items" :key="r.path" class="border-b border-line-soft">
        <div class="flex items-center gap-3 py-3">
          <button
            type="button"
            class="flex min-h-16 min-w-0 flex-1 items-center gap-3 text-start"
            :disabled="playing === r.path"
            :aria-label="t('easy.recordings.play', { title: shown(r) })"
            @click="play(r, r.resume)"
          >
            <PosterImage v-if="r.cover" :recording="r.path" :alt="shown(r)" :width="48" :height="68" lazy />
            <span class="min-w-0 flex-1">
              <span class="line-clamp-2 block break-words hyphens-auto text-[19px] text-text">{{ shown(r) }}</span>
              <span class="block text-[15px] text-muted">{{ when(r) }}</span>
              <span v-if="r.resume" class="block text-[15px] font-semibold text-accent">{{ t('easy.recordings.continueAt', { at: formatPosition(r.resume) }) }}</span>
              <span v-if="r.marked" class="block text-[14px] text-faint">{{ t('easy.recordings.adsSkipped') }}</span>
            </span>
            <Icon name="play" :size="30" class="shrink-0 text-accent" />
          </button>
          <button v-if="r.resume" type="button" class="btn-secondary min-h-12 shrink-0 text-[15px]" :disabled="playing === r.path" @click="play(r, 0)">
            {{ t('easy.recordings.fromStart') }}
          </button>
          <button
            type="button"
            class="grid size-12 shrink-0 place-items-center rounded-sm hover:bg-tile"
            :class="isFav(r) ? 'text-accent' : 'text-faint'"
            :aria-pressed="isFav(r)"
            :aria-label="t(isFav(r) ? 'easy.favourites.remove' : 'easy.favourites.add', { title: seriesKey(shown(r)) })"
            @click="star(r)"
          >
            <Icon :name="isFav(r) ? 'star-filled' : 'star'" :size="28" />
          </button>
        </div>
      </li>
    </ul>

    <button v-if="items.length < total" type="button" class="btn-secondary mt-4 min-h-14 w-full text-[17px]" :disabled="loading" @click="more">
      {{ t('easy.recordings.more') }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { announceTvChange } from '@/lib/tvChange'
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import Icon from '@/components/Icon.vue'
import PosterImage from '@/components/enrich/PosterImage.vue'
import ContinueWatching from '@/components/media/ContinueWatching.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { foldTitle, seriesKey, useFavourites } from '@/composables/useFavourites'
import { usePlanError } from '@/composables/usePlanError'
import { formatMoment, formatPosition } from '@/lib/format'
import { titleFromFileName } from '@/lib/titles'
import type { RecentRecording } from '@/api/types'

const PAGE = 30
// What the screen shows and a screen reader says: the title, not Enigma2's file name.
const shown = (r: RecentRecording) => titleFromFileName(r.title)
const { t, locale } = useI18n()
const { planErrorMessage } = usePlanError()
const { timeZone } = useDisplayTimeZone()

const items = ref<RecentRecording[]>([])
const total = ref(0)
const available = ref(true)
const loading = ref(true)
const failed = ref(false)
const query = ref('')
const searchEl = ref<HTMLInputElement | null>(null)
const playing = ref('')
const status = ref('')
const problem = ref('')

// The newest answer wins: typing fast must not show an older search.
let seq = 0
async function load(reset: boolean) {
  const mine = ++seq
  loading.value = true
  failed.value = false
  try {
    const res = await api.media.recent(query.value.trim(), reset ? 0 : items.value.length, PAGE)
    if (mine !== seq) return
    available.value = res.available
    total.value = res.total
    items.value = reset ? res.items : [...items.value, ...res.items]
  } catch {
    if (mine === seq) failed.value = true
  } finally {
    if (mine === seq) loading.value = false
  }
}
const more = () => load(false)

let timer: ReturnType<typeof setTimeout> | undefined
watch(query, () => {
  clearTimeout(timer)
  // The rows on screen answer the previous text: drop them and any answer
  // still on its way, so only a current match can be started (W04).
  seq++
  items.value = []
  total.value = 0
  failed.value = false
  loading.value = true
  timer = setTimeout(() => void load(true), 250)
})
// Leaving the page: no queued search starts, and no answer is applied (report L05).
onBeforeUnmount(() => {
  clearTimeout(timer)
  seq++
})

// --- favourites: a star on a series; the newest recording of each stands in the row above ---
const favs = useFavourites()
const isFav = (r: RecentRecording) => favs.has('recording', seriesKey(shown(r)))
const favRows = ref<{ fav: { key: string; title: string }; rec: RecentRecording | null }[]>([])
async function resolveFavs() {
  const mine = ++favSeq
  const wanted = favs.favourites.value.filter((f) => f.kind === 'recording').slice(0, 8)
  const rows = await Promise.all(
    wanted.map(async (fav) => {
      try {
        const res = await api.media.recent(fav.key, 0, 20)
        const rec = res.items.find((i) => foldTitle(seriesKey(shown(i))) === foldTitle(fav.key)) ?? null
        return { fav, rec }
      } catch {
        return { fav, rec: null }
      }
    }),
  )
  if (mine === favSeq) favRows.value = rows
}
let favSeq = 0
watch(() => favs.favourites.value, resolveFavs, { deep: true })
async function star(r: RecentRecording) {
  problem.value = ''
  try {
    await favs.toggle('recording', seriesKey(shown(r)), seriesKey(shown(r)))
  } catch (err) {
    problem.value = planErrorMessage(err)
  }
}

onMounted(() => {
  void favs.load().then(resolveFavs)
  void load(true)
  // With a mouse, typing can start at once; on a phone the focus would pop
  // the keyboard up over the list on every visit.
  if (window.matchMedia?.('(pointer: fine)').matches) searchEl.value?.focus({ preventScroll: true })
})

const when = (r: RecentRecording) => (r.time > 0 ? formatMoment(r.time * 1000, 'dateTime', locale.value, timeZone.value) : '')

// One tap: the recording plays on the TV — from where it stopped when it did.
async function play(r: RecentRecording, startSec?: number) {
  playing.value = r.path
  status.value = ''
  problem.value = ''
  try {
    await api.media.playOnTv(r.path, r.title, startSec || undefined)
    announceTvChange()
    status.value = t('easy.recordings.started', { title: shown(r) })
  } catch (err) {
    problem.value = t('easy.recordings.playFailed', { reason: planErrorMessage(err) })
  } finally {
    playing.value = ''
  }
}
</script>
