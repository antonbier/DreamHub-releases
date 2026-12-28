<!--
  The Requests tab (docs/archive/PLAN_LIBRARY_UX4.md, X1): what the request manager
  (Jellyseerr / Seerr) knows of every request, newest change first — made in
  DreamHub or in the manager's own app. One plain sentence per row says where
  it stands; a title that has arrived links to its page. The filter keeps what
  was asked for through DreamHub (one key cannot say whose a request is, so
  DreamHub notes its own). Read only: asking is the preview under *Not in your
  library*, and withdrawing a request is not built. When the manager does not
  answer, the last list is shown and says so.
-->
<template>
  <section :aria-label="t('library.tabs.requests')" data-testid="requests">
    <div class="mt-3 flex flex-wrap items-center gap-x-4 gap-y-2">
      <label class="flex items-center gap-2 text-[13.5px] text-muted">
        <input v-model="mineOnly" type="checkbox" data-testid="requests-filter" @change="changeFilter" />
        {{ t('library.requests.filter') }}
      </label>
      <button type="button" class="rounded-md border border-line px-2.5 py-1 text-[13px] hover:bg-tile-2 disabled:opacity-60" :disabled="loading" data-testid="requests-refresh" @click="load(1)">{{ t('library.requests.refresh') }}</button>
    </div>
    <p v-if="switching" class="mt-3 text-[14px] text-muted" role="status" data-testid="requests-loading">{{ t('library.requests.loading') }}</p>
    <p v-else-if="stale" class="mt-2 text-[12.5px] text-faint" role="status" data-testid="requests-stale">{{ t('library.requests.stale') }}</p>
    <p v-else-if="offline" class="mt-3 text-[14px] text-muted" role="status" data-testid="requests-off">{{ rejected ? t('library.requests.rejected') : t('library.requests.off') }}</p>
    <p v-else-if="failed" class="mt-3 text-[14px] text-warn" role="alert" data-testid="requests-failed">{{ t('library.requests.failed') }}</p>
    <p v-else-if="done && !switching && items.length === 0" class="mt-3 text-[14px] text-muted" role="status" data-testid="requests-none">{{ mineOnly ? t('library.requests.noneMine') : t('library.requests.none') }}</p>
    <ul v-if="items.length" class="mt-3 grid list-none grid-cols-[repeat(auto-fill,minmax(300px,1fr))] gap-3 p-0" data-testid="request-cards">
      <li v-for="r in items" :key="r.id" class="flex gap-3 rounded-lg border border-line bg-tile p-3" :data-testid="`request-${r.id}`">
        <div class="w-[72px] shrink-0">
          <PosterImage v-if="r.poster" :library="{ instance: 'tmdb', kind: 'poster', ref: r.poster }" :plex-width="240" fill lazy class="aspect-[2/3] !h-auto" alt="" />
          <div v-else class="flex aspect-[2/3] items-center justify-center rounded-sm bg-tile-2 text-[22px] text-faint" aria-hidden="true">{{ name(r).slice(0, 1) }}</div>
        </div>
        <span class="min-w-0 flex-1">
          <component :is="r.library ? RouterLink : 'span'" v-bind="r.library ? { to: target(r) } : {}" class="block line-clamp-2 break-words text-[14.5px] font-medium text-text" :class="r.library ? 'hover:underline' : ''" :title="name(r)" :data-testid="`request-title-${r.id}`">{{ name(r) }}</component>
          <span class="block truncate text-[12.5px] text-muted">{{ subline(r) }}</span>
          <span class="block break-words text-[12.5px]" :class="tone(r)" :data-testid="`request-state-${r.id}`">{{ sentence(r) }}</span>
          <span class="block truncate text-[12px] text-faint">
            {{ t('library.requests.changed', { when: when(r.at) }) }}<template v-if="r.viaDreamHub"> · {{ t('library.requests.via') }}</template>
          </span>
          <RouterLink v-if="r.library" :to="target(r)" class="text-[12.5px] text-accent hover:underline" :data-testid="`request-open-${r.id}`">{{ t('library.requests.open') }}</RouterLink>
        </span>
      </li>
    </ul>
    <div v-if="more" class="mt-4 text-center">
      <button type="button" class="rounded-md border border-line px-4 py-2 text-[14px] font-medium hover:bg-tile-2 disabled:opacity-60" :disabled="loading" data-testid="requests-more" @click="load(page + 1)">
        {{ t('library.grid.more') }}
      </button>
    </div>
    <p class="mt-4 max-w-[70ch] text-[12.5px] text-faint" data-testid="requests-hint">{{ t('library.requests.hint') }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import type { LibraryRequestRow } from '@/api/types'
import PosterImage from '@/components/enrich/PosterImage.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { formatWhen } from '@/lib/format'
import { useLibraryBoxes } from '@/composables/useLibraryBoxes'
import { itemTarget } from '@/lib/libraryLinks'

const { t, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()

const all = ref<LibraryRequestRow[]>([])
const page = ref(1)
const totalPages = ref(1)
const mineOnly = ref(false)
const stale = ref(false)
const offline = ref(false)
const rejected = ref(false)
const failed = ref(false)
const done = ref(false)
const loading = ref(false)
// True while a changed filter waits for its first answer: the old cards belong to the other filter.
const switching = ref(false)
let seq = 0

const items = computed(() => (switching.value ? [] : all.value))
const more = computed(() => done.value && page.value < totalPages.value)

function changeFilter() {
  switching.value = true
  void load(1)
}

async function load(p: number) {
  const mine = ++seq
  loading.value = true
  try {
    const r = await api.library.requestList(p, mineOnly.value ? 'dreamhub' : 'all')
    if (mine !== seq) return
    failed.value = false
    stale.value = r.stale
    rejected.value = !!r.rejected
    offline.value = r.configured && !r.available && !r.stale
    page.value = r.page
    totalPages.value = r.totalPages
    all.value = p > 1 ? [...all.value, ...r.items] : r.items
  } catch {
    if (mine !== seq) return
    failed.value = true
    offline.value = stale.value = false
    if (p === 1) {
      // A failed first page of a filter leaves nothing to continue from: no next page
      // of the old position (W36). A failed append keeps what is shown.
      all.value = []
      page.value = 1
      totalPages.value = 1
    }
  } finally {
    if (mine === seq) {
      loading.value = false
      switching.value = false
      done.value = true
    }
  }
}

const boxSources = useLibraryBoxes()
void boxSources.load()
const when = (at: number) => formatWhen(at, locale.value, timeZone.value)
const name = (r: LibraryRequestRow) => r.title || t('library.requests.untitled', { kind: t(r.kind === 'film' ? 'library.kind.film' : 'library.kind.series'), id: r.tmdb })
const target = (r: LibraryRequestRow) => itemTarget(undefined, r.library?.instance ?? '', r.library?.ref ?? '', r.kind, undefined, boxSources.boxIdOf(r.library?.instance ?? ''))

function subline(r: LibraryRequestRow): string {
  const kind = t(r.kind === 'film' ? 'library.kind.film' : 'library.kind.series')
  const base = r.year ? `${kind} · ${r.year}` : kind
  return r.seasons?.length ? `${base} · ${t('library.requests.seasons', { list: new Intl.ListFormat(locale.value, { style: 'narrow', type: 'unit' }).format(r.seasons.map(String)) }, r.seasons.length)}` : base
}
// One plain sentence per row; a declined one says why when the manager did.
function sentence(r: LibraryRequestRow): string {
  if (r.state === 'declined' && r.reason) return t('library.requests.state.declinedWhy', { reason: r.reason })
  return t(`library.requests.state.${r.state}`)
}
const tone = (r: LibraryRequestRow) => (r.state === 'available' ? 'text-ok' : r.state === 'declined' || r.state === 'failed' ? 'text-warn' : 'text-muted')

onMounted(() => void load(1))
onBeforeUnmount(() => {
  seq++
})
</script>
