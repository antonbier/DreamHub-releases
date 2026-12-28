<!--
  A title of the box's own recordings (docs/archive/PLAN_LIBRARY_UX2.md, U1): a film
  with its copies, or a series with its recordings by season and episode, as
  far as the guide text names them (the rest are loose recordings). It stays
  inside the library: the recordings folder is one link away (*Show in
  Recordings*), and a title a server has too links to that server's page.
  Nothing here changes anything; Play starts the recording on the TV.
-->
<template>
  <div class="mx-auto max-w-content p-6 below-md:p-4">
    <RouterLink to="/library" class="text-[13.5px] text-accent hover:underline"><span class="inline-block rtl:-scale-x-100" aria-hidden="true">←</span> {{ hubTitle('library', 'hub.library') }}</RouterLink>

    <p v-if="state === 'loading'" class="mt-4 text-[14px] text-muted" role="status">{{ t('library.loading') }}</p>
    <p v-else-if="state === 'missing'" class="mt-4 text-[14px] text-warn" role="alert">{{ t('library.boxPage.missing') }}</p>
    <p v-else-if="state === 'failed'" class="mt-4 text-[14px] text-warn" role="alert">{{ t('library.boxPage.failed') }}</p>

    <article v-else-if="page" class="mt-3" data-testid="library-box-page">
      <div class="flex gap-5 below-sm:flex-col">
        <div v-if="page.item.poster" class="w-[150px] shrink-0 below-sm:w-[110px]">
          <PosterImage :library="{ instance: page.item.instance, kind: 'poster', ref: page.item.poster }" :plex-width="360" fill class="aspect-[2/3] !h-auto" alt="" />
        </div>
        <div class="min-w-0 flex-1 pt-2">
          <h1 class="text-[26px] font-bold leading-tight">{{ page.item.title }}</h1>
          <p class="mt-1 text-[14px] text-muted" data-testid="box-facts">
            {{ facts }}
          </p>
          <p class="mt-1 text-[13px] text-muted">{{ t('library.boxPage.probable') }}</p>
          <p v-if="summary" class="mt-3 max-w-[75ch] whitespace-pre-line text-[14.5px]">{{ summary }}</p>

          <div class="mt-4 flex flex-wrap items-center gap-2">
            <RouterLink
              v-if="!otherBox"
              :to="folderLink"
              class="rounded-md border border-line px-3 py-1.5 text-[14px] hover:bg-tile-2"
              data-testid="box-show-recordings"
            >{{ t('library.boxPage.showRecordings') }}</RouterLink>
            <a v-else :href="otherMedia" class="rounded-md border border-line px-3 py-1.5 text-[14px] hover:bg-tile-2" data-testid="box-open-on-box">{{ t('library.boxPage.openOnBox', { name: otherName }) }}</a>
            <LibraryWatchButton :instance="page.item.instance" :item-ref="page.item.ref" :title="page.item.title" />
          </div>
          <p v-if="otherBox" class="mt-2 text-[13px] text-muted" data-testid="box-other-note">{{ t('library.boxPage.otherBox', { name: otherName }) }}</p>
          <p v-if="notice" class="mt-2 text-[13.5px]" :class="noticeBad ? 'text-warn' : 'text-ok'" role="status">{{ notice }}</p>

          <section v-if="page.also.length" class="mt-4" data-testid="box-also">
            <h2 class="text-[14px] font-semibold">{{ t('library.boxPage.also') }}</h2>
            <ul class="mt-1 flex list-none flex-wrap gap-2 p-0">
              <li v-for="s in page.also" :key="s.instance + s.ref">
                <RouterLink :to="serverPage(s)" class="rounded-md border border-line px-2.5 py-1 text-[13.5px] hover:bg-tile-2">{{ s.name || s.instance }}</RouterLink>
              </li>
            </ul>
          </section>
        </div>
      </div>

      <!-- A film: its copies. -->
      <section v-if="page.item.kind === 'film'" class="mt-8" data-testid="box-copies">
        <h2 class="text-[16px] font-semibold">{{ t('library.boxPage.copies') }}</h2>
        <ul class="mt-2 grid list-none gap-1.5 p-0">
          <li v-for="r in page.recordings" :key="r.path" class="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-lg border border-line bg-tile px-3 py-2">
            <span class="min-w-0 flex-1">
              <span class="block truncate text-[14.5px] font-medium">{{ r.title }}</span>
              <span class="block text-[12.5px] text-muted">{{ recMeta(r) }}</span>
            </span>
            <button v-if="!otherBox" type="button" class="rounded-md border border-line px-2.5 py-1 text-[13.5px] hover:bg-tile-2 disabled:opacity-60" :disabled="playing === r.path" data-testid="box-play" @click="play(r)">{{ t('library.boxPage.playTv') }}</button>
              <button type="button" class="rounded-md border border-line px-2.5 py-1 text-[13.5px] hover:bg-tile-2" data-testid="box-seen-toggle" @click="toggleSeen(r)">{{ r.seen ? t('library.film.markUnwatched') : t('library.film.markWatched') }}</button>
            <RouterLink v-if="!otherBox" :to="{ path: '/stream', query: { recording: r.path, title: r.title } }" class="rounded-md border border-line px-2.5 py-1 text-[13.5px] hover:bg-tile-2" data-testid="box-play-web">{{ t('library.webPlay.button') }}</RouterLink>
          </li>
        </ul>
      </section>

      <!-- A series: the recordings by season; it opens on the series, every season folded. -->
      <section v-else class="mt-8" data-testid="box-seasons">
        <h2 class="text-[16px] font-semibold">{{ t('library.boxPage.recordings', { n: page.recordings.length }, page.recordings.length) }}</h2>
        <details v-for="g in groups" :key="g.season" class="mt-2 rounded-lg border border-line bg-tile" :open="groups.length === 1" :data-testid="`box-season-${g.season}`">
          <summary class="cursor-pointer px-3 py-2 text-[14.5px] font-medium">
            {{ g.season > 0 ? t('library.series.season', { n: g.season }) : t('library.boxPage.loose') }}
            <span class="ms-1 text-[12.5px] font-normal text-muted">{{ t('library.boxPage.count', { n: g.recs.length }, g.recs.length) }}</span>
          </summary>
          <ul class="m-0 grid list-none gap-1.5 p-2">
            <li v-for="r in g.recs" :key="r.path" class="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md px-1 py-1">
              <span class="w-[3.6em] shrink-0 text-[13px] tabular-nums text-muted">{{ code(r) }}</span>
              <span class="min-w-0 flex-1">
                <span class="block truncate text-[14.5px]">{{ r.title }} <span v-if="r.seen" class="ms-1 text-[12.5px] text-ok" data-testid="box-seen">{{ t('library.film.watched') }}</span><span v-else-if="r.started" class="ms-1 text-[12.5px] text-muted" data-testid="box-started">{{ t('library.film.startedAt', { minutes: Math.round(r.started / 60) }) }}</span></span>
                <span class="block text-[12.5px] text-muted">{{ recMeta(r) }}</span>
              </span>
              <button v-if="!otherBox" type="button" class="rounded-md border border-line px-2.5 py-1 text-[13.5px] hover:bg-tile-2 disabled:opacity-60" :disabled="playing === r.path" data-testid="box-play" @click="play(r)">{{ t('library.boxPage.playTv') }}</button>
              <button type="button" class="rounded-md border border-line px-2.5 py-1 text-[13.5px] hover:bg-tile-2" data-testid="box-seen-toggle" @click="toggleSeen(r)">{{ r.seen ? t('library.film.markUnwatched') : t('library.film.markWatched') }}</button>
            <RouterLink v-if="!otherBox" :to="{ path: '/stream', query: { recording: r.path, title: r.title } }" class="rounded-md border border-line px-2.5 py-1 text-[13.5px] hover:bg-tile-2" data-testid="box-play-web">{{ t('library.webPlay.button') }}</RouterLink>
            </li>
          </ul>
        </details>
      </section>
    </article>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { api, ApiError } from '@/api/client'
import type { LibraryBoxPage, LibraryBoxRec } from '@/api/types'
import PosterImage from '@/components/enrich/PosterImage.vue'
import LibraryWatchButton from '@/components/library/LibraryWatchButton.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { useHubLabel } from '@/composables/useHubLabel'
import { usePlanError } from '@/composables/usePlanError'
import { formatBytes, formatWhen } from '@/lib/format'
import { useLibraryBoxes } from '@/composables/useLibraryBoxes'
import { boxUrl } from '@/lib/box'
import { filmPath, seriesPath } from '@/lib/libraryLinks'

const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const { hubTitle } = useHubLabel()
const { timeZone } = useDisplayTimeZone()
const { planErrorMessage } = usePlanError()
const { boxes, selected, load: loadBoxes } = useLibraryBoxes()

const ref_ = computed(() => String(route.params.ref ?? ''))
// A recording of a box that is not the selected one: its id is in the address (?box=).
// The selected box named in the address is not another box (a copied link): play stays on.
const otherBox = computed(() => {
  const id = typeof route.query.box === 'string' ? route.query.box : ''
  return id && id !== selected.value?.id ? id : ''
})
const otherName = computed(() => boxes.value.find((b) => b.id === otherBox.value)?.name ?? otherBox.value)
const otherMedia = computed(() => boxUrl(otherBox.value, '/media'))
const state = ref<'loading' | 'ready' | 'missing' | 'failed'>('loading')
const page = ref<LibraryBoxPage | null>(null)
const playing = ref('')
const notice = ref('')
const noticeBad = ref(false)

const facts = computed(() => {
  const it = page.value?.item
  if (!it) return ''
  return [it.kind === 'film' ? t('library.kind.film') : t('library.kind.series'), it.year ? String(it.year) : ''].filter(Boolean).join(' · ')
})
// The newest recording's guide text stands in for a summary (the box has no other).
const summary = computed(() => page.value?.recordings.find((r) => r.text)?.text ?? '')
const folderLink = computed(() => {
  const dir = page.value?.item.box?.folder
  return dir ? { path: '/media', query: { dir } } : { path: '/media' }
})
const serverPage = (s: { instance: string; ref: string; kind: string }) => (page.value?.item.kind === 'film' ? filmPath(s.instance, s.ref) : seriesPath(s.instance, s.ref))

const groups = computed(() => {
  const by = new Map<number, LibraryBoxRec[]>()
  for (const r of page.value?.recordings ?? []) {
    const s = (r.season ?? 0) > 0 && (r.episode ?? 0) > 0 ? (r.season as number) : 0
    by.set(s, [...(by.get(s) ?? []), r])
  }
  const out = [...by.entries()].map(([season, recs]) => ({
    season,
    recs: [...recs].sort((a, b) => (a.episode ?? 0) - (b.episode ?? 0) || b.time - a.time),
  }))
  // Numbered seasons first, the loose recordings last.
  return out.sort((a, b) => (a.season || 9999) - (b.season || 9999))
})

const code = (r: LibraryBoxRec) => ((r.season ?? 0) > 0 && (r.episode ?? 0) > 0 ? `S${String(r.season).padStart(2, '0')}E${String(r.episode).padStart(2, '0')}` : '')
function recMeta(r: LibraryBoxRec): string {
  return [
    // A box that does not know the time says so with 0 or less: no date then, not 1 January.
    r.time > 0 ? formatWhen(r.time, locale.value, timeZone.value) : '',
    r.duration ? t('library.film.minutes', { n: Math.round(r.duration / 60) }) : '',
    r.size ? formatBytes(r.size, locale.value) : '',
  ]
    .filter(Boolean)
    .join(' · ')
}

// Which recording page a late answer belongs to: the whole address (recording and
// box) counts, and only the one on screen may write, redirect or fail (W32).
let loadSeq = 0
async function load() {
  const mine = ++loadSeq
  state.value = 'loading'
  page.value = null
  try {
    const res = await api.library.boxPage(ref_.value, otherBox.value || undefined)
    if (mine !== loadSeq) return
    page.value = res
    state.value = 'ready'
    // A title a server has too is one title: its page (with the box among its
    // sources and in the episode boxes) is the page, not this one.
    if (res.also.length) await router.replace(serverPage(res.also[0]))
  } catch (err) {
    if (mine !== loadSeq) return
    state.value = err instanceof ApiError && err.status === 404 ? 'missing' : 'failed'
  }
}

async function toggleSeen(r: LibraryBoxRec) {
  try {
    await api.library.boxSeen(r.path, !r.seen, otherBox.value || undefined)
    r.seen = !r.seen
  } catch (err) {
    notice.value = planErrorMessage(err)
    noticeBad.value = true
  }
}

async function play(r: LibraryBoxRec) {
  playing.value = r.path
  notice.value = ''
  try {
    await api.media.playOnTv(r.path, r.title)
    notice.value = t('library.boxPage.playing', { title: r.title })
    noticeBad.value = false
  } catch (err) {
    notice.value = planErrorMessage(err)
    noticeBad.value = true
  } finally {
    playing.value = ''
  }
}

onMounted(async () => {
  // Which box is the selected one decides whether ?box= names another (play and open-on-box differ).
  await loadBoxes()
  await load()
})
// Navigation only (the selected box becoming known does not ask again).
watch([ref_, () => route.query.box], load)
</script>
