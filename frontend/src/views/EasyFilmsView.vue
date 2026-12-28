<!--
  Simple view → Films (docs/SIMPLEVIEW_PLAN.md, E3): the library in large
  type, only when a library server is connected. It reads the library hub
  (/api/v1/library/…): every connected server's films in one list, no switch.
  What was left half-way (and the next episode of a series) first, then the films; a tap plays on the TV
  from where it stopped (the server keeps that). A server that is off is said
  in a sentence — the last list stays.
-->
<template>
  <div class="mx-auto max-w-2xl px-4 pb-8 pt-4">
    <h1 class="text-[24px] font-semibold">{{ t('easy.films.title') }}</h1>

    <label class="relative mt-3 block">
      <span class="sr-only">{{ t('easy.films.search') }}</span>
      <Icon name="search" :size="22" class="pointer-events-none absolute inset-y-0 start-3 my-auto text-faint" />
      <input v-model="query" type="search" autocomplete="off" :placeholder="t('easy.films.searchPlaceholder')" class="min-h-14 w-full rounded-sm border border-line bg-field pe-3 ps-11 text-[18px] text-text" />
    </label>

    <p v-for="k in offlineKinds" :key="k" class="mt-3 rounded-sm bg-tile px-4 py-3 text-[16px] text-muted" role="status">{{ t(k === 'plex' ? 'easy.films.offline' : 'easy.films.offlineJellyfin') }}</p>
    <p v-if="status" class="mt-3 rounded-sm bg-tile px-4 py-3 text-[17px]" role="status">{{ status }}</p>
    <p v-if="problem" class="mt-3 rounded-sm bg-tile px-4 py-3 text-[17px] text-warn" role="alert">{{ problem }}</p>

    <p v-if="loading" class="mt-6 text-[17px] text-muted">{{ t('common.loading') }}</p>
    <p v-else-if="notSetUp" class="mt-6 text-[17px] text-muted">{{ t('easy.films.notSetUp') }}</p>
    <p v-else-if="failed" class="mt-6 text-[17px] text-muted">
      {{ t('easy.films.failed') }}
      <button type="button" class="btn-secondary ms-2 min-h-12" @click="load">{{ t('easy.tryAgain') }}</button>
    </p>

    <template v-else>
      <section v-if="!query.trim() && favRows.length > 0" class="mt-4" :aria-label="t('easy.favourites.title')">
        <h2 class="text-[18px] font-semibold">{{ t('easy.favourites.title') }}</h2>
        <ul class="mt-1 flex flex-col">
          <li v-for="f in favRows" :key="f.fav.key" class="border-b border-line-soft">
            <button v-if="f.item" type="button" :class="row" :disabled="playing === f.item.id" :aria-label="t('easy.films.play', { title: f.item.label })" @click="play(f.item)">
              <PosterImage v-if="f.item.poster" v-bind="pic(f.item)" :alt="f.item.label" :width="48" :height="68" lazy />
              <span class="min-w-0 flex-1">
                <span class="block truncate text-[19px] text-text">{{ f.fav.title }}</span>
                <span v-if="f.item.episode" class="block truncate text-[15px] text-muted">{{ t('easy.favourites.nextEpisode', { episode: f.item.label }) }}</span>
              </span>
              <Icon name="play" :size="30" class="shrink-0 text-accent" />
            </button>
            <p v-else class="min-h-16 py-3 text-[17px] text-muted">
              <span class="block text-[19px] text-text">{{ f.fav.title }}</span>
              {{ t('easy.favourites.noNewEpisode') }}
            </p>
          </li>
        </ul>
      </section>

      <section v-if="!query.trim() && deck.length > 0" class="mt-4">
        <h2 class="text-[18px] font-semibold">{{ t('easy.films.deck') }}</h2>
        <ul class="mt-1 flex flex-col">
          <li v-for="it in deck" :key="it.id" class="flex items-center border-b border-line-soft">
            <button type="button" :class="rowWithStar" :disabled="playing === it.id" :aria-label="t('easy.films.play', { title: it.label })" @click="play(it)">
              <PosterImage v-if="it.poster" v-bind="pic(it)" :alt="it.label" :width="48" :height="68" lazy />
              <span class="min-w-0 flex-1">
                <span class="block truncate text-[19px] text-text">{{ it.label }}</span>
                <span v-if="it.percent" class="block text-[15px] font-semibold text-accent">{{ t('easy.films.leftAt', { percent: it.percent }) }}</span>
              </span>
              <Icon name="play" :size="30" class="shrink-0 text-accent" />
            </button>
            <button type="button" :class="starClass(it)" :aria-pressed="isFav(it)" :aria-label="t(isFav(it) ? 'easy.favourites.remove' : 'easy.favourites.add', { title: it.favTitle })" @click="star(it)">
              <Icon :name="isFav(it) ? 'star-filled' : 'star'" :size="28" />
            </button>
          </li>
        </ul>
      </section>

      <section class="mt-4">
        <h2 v-if="!query.trim()" class="text-[18px] font-semibold">{{ t('easy.films.all') }}</h2>
        <p v-if="!searching && shown.length === 0" class="mt-2 text-[17px] text-muted">
          {{ query.trim() ? t('easy.films.noMatch', { query: query.trim() }) : t('easy.films.empty') }}
        </p>
        <ul class="mt-1 flex flex-col">
          <li v-for="it in shown" :key="it.id" class="flex items-center border-b border-line-soft">
            <button type="button" :class="rowWithStar" :disabled="playing === it.id" :aria-label="t('easy.films.play', { title: it.label })" @click="play(it)">
              <PosterImage v-if="it.poster" v-bind="pic(it)" :alt="it.label" :width="48" :height="68" lazy />
              <span class="min-w-0 flex-1">
                <span class="block truncate text-[19px] text-text">{{ it.title }}</span>
                <span v-if="it.year" class="block text-[15px] text-muted">{{ it.year }}</span>
              </span>
              <Icon name="play" :size="30" class="shrink-0 text-accent" />
            </button>
            <button type="button" :class="starClass(it)" :aria-pressed="isFav(it)" :aria-label="t(isFav(it) ? 'easy.favourites.remove' : 'easy.favourites.add', { title: it.favTitle })" @click="star(it)">
              <Icon :name="isFav(it) ? 'star-filled' : 'star'" :size="28" />
            </button>
          </li>
        </ul>
        <button v-if="hasMore" type="button" class="btn-secondary mt-3 min-h-14 w-full text-[17px]" @click="more">{{ t('easy.films.more') }}</button>
      </section>
    </template>
  </div>
</template>

<script setup lang="ts">
import { announceTvChange } from '@/lib/tvChange'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import Icon from '@/components/Icon.vue'
import PosterImage from '@/components/enrich/PosterImage.vue'
import { useLibrary } from '@/composables/useLibrary'
import { usePlanError } from '@/composables/usePlanError'
import type { Favourite, LibraryContinueItem, LibraryRow } from '@/api/types'

// What one row shows, whether it came from the films list or from *Continue*.
interface Row {
  id: string
  instance: string
  ref: string
  title: string
  label: string
  year?: number
  poster?: string
  episode: boolean
  percent: number
  /** The favourite's key: "<instance>/<ref>", a series' by its show. */
  favKey: string
  favTitle: string
  showKey?: string
}

const { t } = useI18n()
const { planErrorMessage } = usePlanError()
const lib = useLibrary()

const row = 'flex min-h-16 w-full items-center gap-3 py-3 text-start'
// A row that shares its line with the star: it takes what is left, so a
// long title is cut instead of pushing the star off the screen.
const rowWithStar = 'flex min-h-16 min-w-0 flex-1 items-center gap-3 py-3 text-start'
const PAGE = 40
const deck = ref<Row[]>([])
const films = ref<Row[]>([])
const favs = ref<Favourite[]>([])
const resolved = ref<Row[]>([])
const next = ref('')
const loading = ref(true)
const failed = ref(false)
const searching = ref(false)
const notSetUp = ref(false)
const query = ref('')
const playing = ref('')
const status = ref('')
const problem = ref('')
let timer: ReturnType<typeof setTimeout> | undefined
let seq = 0

// Which kinds of server are off right now: the list is then the index's copy.
const offlineKinds = computed(() => {
  const kinds = new Set<string>()
  for (const i of lib.servers.value) if (!i.online) kinds.add(i.kind === 'plex' ? 'plex' : 'jellyfin')
  return [...kinds]
})
// What PosterImage takes for a small cover.
const pic = (r: Row) => ({ library: { instance: r.instance, kind: 'poster', ref: r.poster ?? '' }, plexWidth: 120 as const })

const shown = computed(() => films.value)
const hasMore = computed(() => next.value !== '')

const pad = (v?: number) => String(v ?? '')
function fromFilm(r: LibraryRow): Row {
  return {
    id: `${r.instance}/${r.ref}`,
    instance: r.instance,
    ref: r.ref,
    title: r.title,
    label: r.title,
    year: r.year,
    poster: r.poster,
    episode: false,
    percent: 0,
    favKey: `${r.instance}/${r.ref}`,
    favTitle: r.title,
  }
}
// An episode reads "Show · S1E2"; a film is its title.
function fromContinue(c: LibraryContinueItem): Row {
  const episode = c.type === 'episode'
  const code = episode && c.parentIndex && c.index ? ` · S${pad(c.parentIndex)}E${pad(c.index)}` : ''
  const name = episode ? (c.showTitle ?? c.title) : c.title
  const showRef = c.showRef ?? c.ref
  return {
    id: `${c.instance}/${c.ref}`,
    instance: c.instance,
    ref: c.ref,
    title: c.title,
    label: `${name}${code}`,
    poster: c.poster?.Ref,
    episode,
    percent: c.viewOffset && c.duration ? Math.min(99, Math.round((c.viewOffset / c.duration) * 100)) : 0,
    favKey: episode ? `${c.instance}/${showRef}` : `${c.instance}/${c.ref}`,
    favTitle: name,
    showKey: episode ? `${c.instance}/${showRef}` : undefined,
  }
}

// --- favourites: a film by its own key, a series by its show (its next episode stands in the row) ---
const isFav = (it: Row) => favs.value.some((f) => f.kind === 'library' && f.key === it.favKey)
const starClass = (it: Row) => ['grid size-12 shrink-0 place-items-center rounded-sm hover:bg-tile', isFav(it) ? 'text-accent' : 'text-faint']
async function star(it: Row) {
  problem.value = ''
  const on = !isFav(it)
  const before = favs.value
  favs.value = on ? [...before, { kind: 'library', key: it.favKey, title: it.favTitle }] : before.filter((f) => !(f.kind === 'library' && f.key === it.favKey))
  try {
    await api.favourites.set('library', it.favKey, it.favTitle, on)
  } catch (err) {
    favs.value = before
    problem.value = planErrorMessage(err)
  }
}
const favRows = computed(() =>
  favs.value
    .filter((f) => f.kind === 'library')
    .map((fav) => ({
      fav,
      item: films.value.find((f) => f.favKey === fav.key) ?? resolved.value.find((f) => f.favKey === fav.key) ?? deck.value.find((d) => d.showKey === fav.key) ?? null,
    })),
)

// A favourite film beyond the first page of the list is read by itself.
async function resolveFavourites() {
  const missing = favs.value.filter((f) => f.kind === 'library' && !films.value.some((r) => r.favKey === f.key) && !deck.value.some((d) => d.favKey === f.key || d.showKey === f.key)).slice(0, 20)
  const found = await Promise.all(
    missing.map(async (f) => {
      const slash = f.key.indexOf('/')
      if (slash < 0) return null
      try {
        const { item } = await api.library.item(f.key.slice(0, slash), f.key.slice(slash + 1))
        if (item.type !== 'movie') return null
        return fromFilm({ instance: item.instance, ref: item.ref, kind: 'film', title: item.title, year: item.year, poster: item.poster?.Ref })
      } catch {
        return null
      }
    }),
  )
  resolved.value = found.filter((r): r is Row => r !== null)
}

async function fetchFilms(reset: boolean) {
  const mine = ++seq
  const q = query.value.trim()
  searching.value = true
  try {
    const page = await api.library.items({ tab: 'films', sort: 'title', limit: PAGE, q, after: reset ? undefined : next.value })
    if (mine !== seq) return
    films.value = reset ? page.items.map(fromFilm) : [...films.value, ...page.items.map(fromFilm)]
    next.value = page.next ?? ''
  } finally {
    if (mine === seq) searching.value = false
  }
}

async function load() {
  loading.value = true
  failed.value = false
  notSetUp.value = false
  try {
    await lib.load()
    if (lib.failed.value) {
      failed.value = true
      return
    }
    if (!lib.hasServers.value) {
      notSetUp.value = true
      return
    }
    const [cont, fl] = await Promise.all([api.library.continue().catch(() => ({ items: [] as LibraryContinueItem[] })), api.library.favourites().catch(() => ({ favourites: [] as Favourite[] }))])
    deck.value = cont.items.filter((c) => c.type === 'movie' || c.type === 'episode').map(fromContinue)
    favs.value = fl.favourites
    await fetchFilms(true)
    await resolveFavourites()
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}
onMounted(() => void load())
onBeforeUnmount(() => clearTimeout(timer))

// The search waits for a pause in the typing; the server folds accents.
watch(query, () => {
  if (loading.value || notSetUp.value || failed.value) return
  clearTimeout(timer)
  timer = setTimeout(() => void fetchFilms(true).catch(() => (failed.value = true)), 250)
})
async function more() {
  try {
    await fetchFilms(false)
  } catch {
    failed.value = true
  }
}

// One tap plays on the TV; the server keeps where a film was left, the backend asks it.
async function play(it: Row) {
  playing.value = it.id
  status.value = ''
  problem.value = ''
  try {
    await api.library.play(it.instance, it.ref)
    announceTvChange()
    status.value = t('easy.films.started', { title: it.label })
  } catch (err) {
    problem.value = t('easy.films.playFailed', { reason: planErrorMessage(err) })
  } finally {
    playing.value = ''
  }
}
</script>
