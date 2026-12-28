<!--
  The Watchlist tab: titles the household wants to see, newest first, with where
  each is now (a server, the box, nowhere yet) — derived on every read, so it
  follows the library. The small × takes a title off the list; nothing else changes.
-->
<template>
  <section :aria-label="t('library.tabs.watchlist')" data-testid="watchlist">
    <p v-if="wl.failed.value" class="mt-4 text-[14px] text-warn" role="alert">{{ t('library.watch.loadFailed') }}</p>
    <p v-else-if="wl.loaded.value && wl.entries.value.length === 0" class="mt-4 text-[14px] text-muted" role="status">{{ t('library.watch.empty') }}</p>
    <ul v-else class="mt-3 grid list-none grid-cols-[repeat(auto-fill,minmax(300px,1fr))] gap-3 p-0" data-testid="watch-cards">
      <li v-for="e in wl.entries.value" :key="e.titleKey" class="relative flex gap-3 rounded-lg border border-line bg-tile p-3" :data-testid="`watch-${e.titleKey}`">
        <div class="w-[72px] shrink-0">
          <PosterImage v-if="e.poster && e.sources[0]" :library="{ instance: e.sources[0].instance, kind: 'poster', ref: e.poster }" :plex-width="240" fill lazy class="aspect-[2/3] !h-auto" alt="" />
          <div v-else class="flex aspect-[2/3] items-center justify-center rounded-sm bg-tile-2 text-[22px] text-faint" aria-hidden="true">{{ e.title.slice(0, 1) }}</div>
        </div>
        <span class="min-w-0 flex-1 pe-6">
          <component :is="e.where || e.box ? RouterLink : 'span'" v-bind="e.where || e.box ? { to: target(e) } : {}" class="block truncate text-[14.5px] font-medium text-text" :class="e.where || e.box ? 'hover:underline' : ''">{{ e.title }}</component>
          <span class="block truncate text-[12.5px] text-muted">{{ subline(e) }}</span>
          <span class="block truncate text-[12.5px]" :class="where(e) ? 'text-ok' : 'text-faint'" :data-testid="`watch-where-${e.titleKey}`">{{ where(e) || t('library.watch.nowhere') }}</span>
          <span v-if="requestText(e)" class="block truncate text-[12.5px] text-muted" :data-testid="`watch-request-state-${e.titleKey}`">{{ requestText(e) }}</span>
          <span class="mt-2 flex flex-wrap items-center gap-2">
            <button v-if="canRequest(e)" type="button" class="rounded-md border border-line px-2.5 py-1 text-[13px] hover:bg-tile-2" :data-testid="`watch-request-${e.titleKey}`" :disabled="planning" @click="preview(e)">{{ t('library.request.button') }}</button>
            <RouterLink v-if="!e.where && e.box" :to="target(e)" class="text-[12.5px] text-accent hover:underline" :data-testid="`watch-open-box-${e.titleKey}`">{{ t('library.watch.openOnBox') }}</RouterLink>
            <RouterLink v-if="e.where" :to="target(e)" class="text-[12.5px] text-accent hover:underline" :title="t('library.watch.correctHint')" :data-testid="`watch-correct-${e.titleKey}`">{{ t('library.watch.correct') }}</RouterLink>
          </span>
        </span>
        <button
          type="button"
          class="absolute top-1.5 rounded-sm px-1.5 text-[16px] leading-none text-muted hover:bg-tile-2 hover:text-text"
          style="inset-inline-end: 6px"
          :aria-label="t('library.watch.forgetTitle', { title: e.title })"
          :title="t('library.watch.forget')"
          :data-testid="`watch-forget-${e.titleKey}`"
          @click="forget(e.titleKey)"
        ><span aria-hidden="true">×</span></button>
      </li>
    </ul>
    <p v-if="wl.entries.value.some((e) => e.where)" class="mt-3 max-w-[70ch] text-[12.5px] text-faint" data-testid="watch-hint">{{ t('library.watch.correctHint') }}</p>
    <p v-if="notice" class="mt-2 text-[13.5px] text-ok" role="status" data-testid="request-notice">{{ notice }}</p>
    <div v-if="plan" class="mt-3 max-w-[60ch]" data-testid="request-plan">
      <PlanPreview :plan="plan" :confirm-label="t('library.request.confirm')" :busy="applying" :error="planError" @confirm="apply" @cancel="cancel">
        <p>{{ t('library.request.preview', { title: planTitle }) }}</p>
      </PlanPreview>
    </div>
    <p v-else-if="planError" class="mt-3 text-[13.5px] text-warn" role="alert" data-testid="request-error">{{ planError }}</p>
  </section>
</template>

<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAuth } from '@/composables/useAuth'
import { useLibrary } from '@/composables/useLibrary'
import { api } from '@/api/client'
import type { LibraryInstance, LibraryWatchEntry, Plan } from '@/api/types'
import PlanPreview from '@/components/PlanPreview.vue'
import PosterImage from '@/components/enrich/PosterImage.vue'
import { usePlanError } from '@/composables/usePlanError'
import { requestKey, useRequests } from '@/composables/useRequests'
import { useWatchlist } from '@/composables/useWatchlist'
import { boxPath, filmPath, seriesPath } from '@/lib/libraryLinks'
import { useLibraryBoxes } from '@/composables/useLibraryBoxes'

const props = defineProps<{ instances: LibraryInstance[] }>()
const { t, locale } = useI18n()
const { instanceLabel } = useLibrary()
const { can } = useAuth()
// Two servers with one name carry their kind; a list the page passes in wins when the shared one has not answered.
const nameOf = (id: string) => {
  const l = instanceLabel(id)
  return l !== id ? l : props.instances.find((i) => i.id === id)?.name
}
const wl = useWatchlist()
const req = useRequests()
const { planErrorMessage } = usePlanError()
const plan = ref<Plan | null>(null)
const planTitle = ref('')
const planning = ref(false)
const applying = ref(false)
const planError = ref('')
const notice = ref('')

// A request only makes sense for a title no server has yet, with a TMDB number,
// that the request manager has not got in hand.
function canRequest(e: LibraryWatchEntry): boolean {
  const k = requestKey(e)
  if (!can('library.request') || !k || !req.configured.value || !req.available.value || e.where || e.onBox) return false
  const s = req.states.value[k]
  return s === 'none' || s === 'declined'
}
function requestText(e: LibraryWatchEntry): string {
  const s = req.states.value[requestKey(e)]
  if (req.configured.value && !req.available.value && requestKey(e)) return t('library.request.off')
  return s && s !== 'none' ? t(`library.request.state.${s}`) : ''
}
async function preview(e: LibraryWatchEntry) {
  planning.value = true
  planError.value = ''
  notice.value = ''
  try {
    plan.value = (await api.library.requestPlan({ kind: e.kind, ids: e.ids, title: e.title })).plan
    planTitle.value = e.title
  } catch (err) {
    plan.value = null
    planError.value = planErrorMessage(err)
  } finally {
    planning.value = false
  }
}
function cancel() {
  plan.value = null
  planError.value = ''
}
async function apply() {
  if (!plan.value) return
  applying.value = true
  planError.value = ''
  try {
    await api.plans.apply(plan.value.id)
    plan.value = null
    notice.value = t('library.request.done')
    await req.load(wl.entries.value)
  } catch (err) {
    planError.value = planErrorMessage(err)
  } finally {
    applying.value = false
  }
}

// A server's page when a server has the title, else the box's own recording page.
const boxSources = useLibraryBoxes()
void boxSources.load()
const target = (e: LibraryWatchEntry) => (e.where ? (e.kind === 'film' ? filmPath(e.where.instance, e.where.ref) : seriesPath(e.where.instance, e.where.ref)) : boxPath(e.box!.ref, boxSources.boxIdOf(e.box!.instance)))
function subline(e: LibraryWatchEntry): string {
  const kind = t(e.kind === 'film' ? 'library.kind.film' : 'library.kind.series')
  return e.year ? `${kind} · ${e.year}` : kind
}
// "On Plex Main, Jellyfin" — the servers that have it, then the box.
function where(e: LibraryWatchEntry): string {
  // A server that has two copies (two sections) is named once.
  const names = [...new Set(e.sources.map((s) => nameOf(s.instance)).filter((x): x is string => !!x))]
  if (e.onBox) names.push(t('library.box.name'))
  return names.length ? t('library.watch.on', { where: new Intl.ListFormat(locale.value, { style: 'long', type: 'conjunction' }).format(names) }) : ''
}
async function forget(key: string) {
  try {
    await wl.remove(key)
  } catch {
    /* the entry stays on the list */
  }
}
onMounted(async () => {
  await wl.load(true)
  await req.load(wl.entries.value)
})
watch(
  () => wl.entries.value.length,
  () => void req.load(wl.entries.value),
)
</script>
