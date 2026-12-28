<!--
  The recordings of the box that are in no library entry (U2): name, date and
  why (no sign of a film or series, a film without a year, a short copy, no
  title). Tick some (or all) to rename them in one go by the naming scheme —
  the batch preview first, one confirm (BatchRenamePreview); only on a box
  DreamHub runs on. To get one into the library its name has to say what
  it is: *Rename in Recordings* opens the recording's folder, where the
  name suggestions and the rename preview are; the next read of the box
  matches the renamed recording.
-->
<template>
  <div class="mx-auto max-w-content p-6 below-md:p-4">
    <RouterLink to="/library" class="text-[13.5px] text-accent hover:underline"><span class="inline-block rtl:-scale-x-100" aria-hidden="true">←</span> {{ hubTitle('library', 'hub.library') }}</RouterLink>
    <h1 class="mt-3 text-[22px] font-bold">{{ t('library.unmatched.title') }}</h1>
    <p class="mt-1 max-w-[70ch] text-[13.5px] text-muted">{{ t('library.unmatched.lead') }}</p>

    <details class="mt-2 max-w-[70ch] text-[13px] text-muted" data-testid="unmatched-technical">
      <summary class="cursor-pointer text-accent hover:underline">{{ t('library.box.whyTitle') }}</summary>
      <ul class="mt-1 list-disc ps-5">
        <li v-for="id in (['unknown', 'film_open', 'stub', 'no_title'] as const)" :key="id">{{ t(`library.unmatched.technical.${id}`) }}</li>
      </ul>
    </details>

    <LibrarySourcesStatus v-if="boxInfo" :box="boxInfo" />

    <div class="mt-3 flex flex-wrap items-center gap-2" role="group" :aria-label="t('library.unmatched.filter')">
      <button
        v-for="r in reasons"
        :key="r.id"
        type="button"
        class="rounded-full border px-3 py-1 text-[13px]"
        :class="reason === r.id ? 'border-accent bg-accent text-bg' : 'border-line hover:bg-tile-2'"
        :aria-pressed="reason === r.id"
        :data-testid="`unmatched-filter-${r.id || 'all'}`"
        @click="setReason(r.id)"
      >{{ r.label }}</button>
    </div>

    <label class="mt-3 block max-w-[28rem]">
      <span class="sr-only">{{ t('library.unmatched.search') }}</span>
      <input v-model="q" type="search" :placeholder="t('library.unmatched.search')" class="w-full rounded-md border border-line bg-field px-3 py-1.5 text-[14px] text-text" data-testid="unmatched-search" />
    </label>

    <p v-if="state === 'loading'" class="mt-4 text-[14px] text-muted" role="status">{{ t('library.loading') }}</p>
    <p v-else-if="state === 'failed'" class="mt-4 text-[14px] text-warn" role="alert">{{ t('library.unmatched.failed') }}</p>
    <p v-else-if="items.length === 0" class="mt-4 text-[14px] text-muted" role="status">{{ t('library.unmatched.none') }}</p>
    <p v-else-if="shown.length === 0" class="mt-4 text-[14px] text-muted" role="status" data-testid="unmatched-nomatch">{{ t('library.unmatched.noMatch', { query: q.trim() }) }}</p>
    <template v-else>
      <div class="mt-3 flex flex-wrap items-center gap-x-4 gap-y-2">
        <p class="text-[13px] text-muted" data-testid="unmatched-count">{{ t('library.unmatched.count', { shown: items.length, total }, total) }}</p>
        <template v-if="canRename">
          <label class="flex items-center gap-1.5 text-[13px] text-text">
            <input type="checkbox" class="size-4 accent-accent" :checked="allSelected" data-testid="unmatched-select-all" @change="toggleAll" />
            {{ t('library.unmatched.selectAll') }}
          </label>
          <button type="button" class="btn-secondary" :disabled="selection.size === 0 || batchOpen" data-testid="unmatched-batch" @click="batchOpen = true">
            {{ t('library.unmatched.batch', { n: selection.size }, selection.size) }}
          </button>
        </template>
      </div>
      <BatchRenamePreview v-if="batchOpen" class="mt-3" :paths="[...selection]" :tmdb="tmdbOn" :ai="aiOn" @cancel="batchOpen = false" @done="onBatchDone" />
      <ul class="mt-2 grid list-none gap-1.5 p-0" data-testid="unmatched-list">
        <li v-for="l in shown" :key="l.path" class="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-lg border border-line bg-tile px-3 py-2">
          <input v-if="canRename" type="checkbox" class="size-4 shrink-0 accent-accent" :checked="selection.has(l.path)" :aria-label="l.title || l.path" data-testid="unmatched-check" @change="toggle(l.path)" />
          <span class="min-w-0 flex-1">
            <span class="block truncate text-[14.5px] font-medium">{{ l.title || l.path }}</span>
            <span class="block text-[12.5px] text-muted">{{ l.time > 0 ? `${when(l.time)} · ` : '' }}{{ t(`library.unmatched.reason.${l.reason}`) }}</span>
          </span>
          <RouterLink :to="{ path: '/media', query: { dir: l.folder, open: l.path } }" class="rounded-md border border-line px-2.5 py-1 text-[13.5px] hover:bg-tile-2" data-testid="unmatched-rename">{{ t('library.unmatched.rename') }}</RouterLink>
        </li>
      </ul>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRoute } from 'vue-router'
import { api } from '@/api/client'
import type { LibraryBoxLeft, LibraryBoxView } from '@/api/types'
import LibrarySourcesStatus from '@/components/library/LibrarySourcesStatus.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { useHubLabel } from '@/composables/useHubLabel'
import { formatWhen } from '@/lib/format'
import BatchRenamePreview from '@/components/media/BatchRenamePreview.vue'
import { useBoxesStore } from '@/stores/boxes'
import { useAuth } from '@/composables/useAuth'

const { t, locale } = useI18n()
const { hubTitle } = useHubLabel()
const { timeZone } = useDisplayTimeZone()
const boxInfo = ref<LibraryBoxView | null>(null)
const items = ref<LibraryBoxLeft[]>([])
const total = ref(0)
const state = ref<'loading' | 'ready' | 'failed'>('loading')
// A title typed here (or carried over from the library's search, ?q=) narrows the list.
const route = useRoute()
const q = ref(typeof route.query.q === 'string' ? route.query.q : '')
const shown = computed(() => {
  const needle = q.value.trim().toLocaleLowerCase(locale.value)
  return needle ? items.value.filter((l) => (l.title || l.path).toLocaleLowerCase(locale.value).includes(needle)) : items.value
})
const reason = ref('')

// Batch rename of the ticked recordings by the naming scheme (always a preview first).
// Only on a box DreamHub runs on: a Basic box has no file access, hence no rename.
const boxes = useBoxesStore()
const { can } = useAuth()
const canRename = computed(() => !!boxes.active?.full && can('recordings.manage'))
const selection = ref(new Set<string>())
// Only what is on screen can be selected: when the list changes (another reason, a
// typed title, a reload), the ticks of rows that are gone are dropped (W33).
watch(shown, (list) => {
  const visible = new Set(list.map((l) => l.path))
  if ([...selection.value].some((p) => !visible.has(p))) selection.value = new Set([...selection.value].filter((p) => visible.has(p)))
})
const batchOpen = ref(false)
const tmdbOn = ref(false)
const aiOn = ref(false)
const allSelected = computed(() => shown.value.length > 0 && shown.value.every((l) => selection.value.has(l.path)))
function toggle(path: string) {
  const next = new Set(selection.value)
  if (!next.delete(path)) next.add(path)
  selection.value = next
}
function toggleAll() {
  selection.value = allSelected.value ? new Set() : new Set(shown.value.map((l) => l.path))
}
async function onBatchDone() {
  batchOpen.value = false
  selection.value = new Set()
  await load()
}

// How many recordings each reason holds (from the box's summary); a reason with none has no chip.
const byReason = ref<Record<string, number>>({})
const reasons = computed(() => [
  { id: '', label: t('library.unmatched.all') },
  ...(['unknown', 'film_open', 'stub', 'no_title'] as const)
    .filter((id) => !Object.keys(byReason.value).length || (byReason.value[id] ?? 0) > 0 || reason.value === id)
    .map((id) => ({ id: id as string, label: t(`library.unmatched.reason.${id}`) })),
])
const when = (unix: number) => formatWhen(unix, locale.value, timeZone.value)

// Only the newest request may set the list, the count and the state: a slow answer to
// an earlier filter must not replace what the pressed filter says (W34).
let loadSeq = 0
async function load() {
  const mine = ++loadSeq
  state.value = 'loading'
  try {
    const r = await api.library.boxUnmatched(reason.value || undefined)
    if (mine !== loadSeq) return
    items.value = r.items
    total.value = r.total
    state.value = 'ready'
  } catch {
    if (mine === loadSeq) state.value = 'failed'
  }
}
function setReason(id: string) {
  reason.value = id
  // The rows of the previous filter go at once: they are not this filter's.
  items.value = []
  total.value = 0
  void load()
}
onMounted(async () => {
  void api.library.box().then((b) => {
    byReason.value = b.unmatchedBy ?? {}
    boxInfo.value = b
  }).catch(() => {})
  if (can('settings.global')) {
    void api.connectors().then((res) => {
      const ok = (id: string) => res.connectors.some((c) => c.id === id && c.state === 'ok')
      tmdbOn.value = ok('tmdb')
      aiOn.value = ok('openai')
    }).catch(() => {})
  }
  await load()
})
</script>
