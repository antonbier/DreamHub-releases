<!--
  Batch rename by the naming scheme (POST /api/v1/media/rename/batch/plan,
  Settings → Recordings): the selected recordings, each before → after,
  plus those left alone and why (already named so, name taken, in use…).
  Every name says where it comes from (recording details, file name, TMDB…)
  and how sure the rules are; a row can take another candidate or a name typed
  by hand (sent as `names`, the preview is worked out again), and "Only
  unclear" narrows the list to the rows the rules could not settle. On a
  narrow screen the rows are cards.
  Optionally the plan ends with Plex being asked to scan its library (R5,
  off by default; the libraries are listed, or why none will be).
  With a TMDB key the names are completed from TMDB (a film's year, an
  episode's title — exact title matches only) and a series' season and
  episode are recognised from TMDB or TVmaze (only an exact or clear match;
  the row says which show it was matched to, and the person can pick another),
  without a key the names come from the recording. For the rows that stay
  unclear, "Ask the AI" asks once for all of them (counted against the daily
  limit); an AI name is shown with the "AI" badge and its reason, the name it
  had before stays a candidate. One confirm renames
  every listed recording, all or nothing. Unlike the single-row forms this
  owns its API calls: it's one self-contained flow over a whole selection.
-->
<template>
  <div class="rounded-sm border border-line-soft bg-bg p-3" role="group" :aria-label="t('media.batch.title')">
    <div class="flex flex-wrap items-center gap-3">
      <p class="text-[12px] text-faint">{{ t('plan.eyebrow') }}</p>
      <label class="flex cursor-pointer items-center gap-2 text-[12.5px] text-text">
        <input v-model="folders" type="checkbox" class="rounded-sm" :disabled="busy" @change="load()" />
        {{ t('media.batch.folders') }}
      </label>
      <span class="text-[12px] text-faint">{{ t('media.batch.foldersHint') }}</span>
    </div>

    <p v-if="busy && !items.length" class="mt-2 text-[13px] text-faint" aria-live="polite">{{ t('common.loading') }}</p>
    <template v-else>
      <p class="mt-2 text-[13.5px] text-text">{{ summary }}</p>
      <label v-if="unclearCount || onlyUnclear" class="mt-2 flex cursor-pointer items-center gap-2 text-[12.5px] text-text">
        <input v-model="onlyUnclear" type="checkbox" class="rounded-sm" />
        {{ t('media.batch.onlyUnclear') }} ({{ unclearCount }})
      </label>
      <p v-if="askable && ai !== false" class="mt-2 flex flex-wrap items-center gap-2 text-[12.5px]">
        <button type="button" class="btn-secondary" :disabled="busy || applying" data-testid="ask-ai" @click="askAI">
          {{ t('media.batch.askAI', { n: askable }, askable) }}
        </button>
        <span class="text-faint">{{ t('media.batch.askAIHint') }}</span>
      </p>
      <p v-if="onlyUnclear && !shown.length" class="mt-2 text-[12.5px] text-faint">{{ t('media.batch.noUnclear') }}</p>
      <div class="mt-2 hidden grid-cols-[minmax(0,1fr)_minmax(0,1fr)_7rem_6rem_auto] gap-2 px-1 text-[11.5px] text-faint sm:grid">
        <span>{{ t('media.batch.colBefore') }}</span>
        <span>{{ t('media.batch.colAfter') }}</span>
        <span>{{ t('media.batch.colSource') }}</span>
        <span>{{ t('media.batch.colConfidence') }}</span>
        <span class="w-16" />
      </div>
      <ul class="mt-2 flex max-h-[360px] flex-col gap-1 overflow-y-auto text-[12.5px]">
        <li
          v-for="it in shown"
          :key="it.path"
          class="grid grid-cols-1 gap-1 rounded-sm border border-line-soft p-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_7rem_6rem_auto] sm:items-start sm:gap-2"
        >
          <span class="break-all font-mono" :class="it.status === 'rename' ? 'text-faint line-through' : 'text-faint'">{{ it.before }}</span>
          <template v-if="it.status === 'rename'">
            <div class="min-w-0">
              <span class="break-all font-mono text-accent"><template v-if="it.folder">{{ it.folder }}/</template>{{ it.after }}</span>
              <p v-if="it.ai && it.source === 'ai'" class="mt-0.5 text-[11.5px] text-faint" data-testid="ai-reason">
                {{ t('media.batch.aiReason', { reason: it.ai.reason }) }}
              </p>
              <p v-if="it.show" class="mt-0.5 text-[11.5px] text-faint" data-testid="show">
                {{ t('media.batch.show', { name: it.show.name, source: t(`media.batch.source.${it.show.source}`) }) }}
                <button type="button" class="ms-1 rounded-sm px-1 text-accent hover:bg-tile-2" :aria-expanded="showEditing === it.path" @click="toggleShow(it)">
                  {{ t('media.batch.changeShow') }}
                </button>
              </p>
              <!-- No show found by itself (none, or two of one name): the person can look for it. -->
              <p v-else-if="findable(it)" class="mt-0.5 text-[11.5px] text-faint" data-testid="find-show">
                {{ t('media.batch.noShowFound') }}
                <button type="button" class="ms-1 rounded-sm px-1 text-accent hover:bg-tile-2" :aria-expanded="showEditing === it.path" @click="toggleShow(it)">
                  {{ t('media.batch.findShow') }}
                </button>
              </p>
            </div>
            <span>
              <span v-if="it.source" class="inline-block rounded-sm bg-tile-2 px-1.5 py-0.5 text-[11.5px] text-muted" data-testid="source">{{
                t(`media.batch.source.${it.source}`)
              }}</span>
            </span>
            <span>
              <span
                v-if="it.confidence"
                class="inline-block rounded-sm px-1.5 py-0.5 text-[11.5px]"
                :class="it.confidence === 'unclear' ? 'bg-warn/15 text-warn' : 'bg-tile-2 text-muted'"
                data-testid="confidence"
                >{{ t(`media.batch.confidence.${it.confidence}`) }}</span
              >
            </span>
            <span class="flex gap-1 sm:justify-end">
              <button type="button" class="rounded-sm px-2 py-0.5 text-accent hover:bg-tile-2" :aria-expanded="editing === it.path" @click="toggleEdit(it)">
                {{ t('media.batch.change') }}
              </button>
              <button v-if="it.path in names" type="button" class="rounded-sm px-2 py-0.5 text-muted hover:bg-tile-2" @click="resetName(it)">
                {{ t('media.batch.reset') }}
              </button>
            </span>
            <div v-if="showEditing === it.path && showTitle(it)" class="col-span-full flex flex-col gap-1 border-t border-line-soft pt-2" data-testid="show-panel">
              <p class="text-faint">{{ t('media.batch.showHint', { title: showTitle(it) }) }}</p>
              <p v-if="showBusy" class="text-faint" aria-live="polite">{{ t('common.loading') }}</p>
              <p v-else-if="!showHits.length" class="text-faint">{{ t('media.batch.noShows') }}</p>
              <button
                v-for="h in showHits"
                :key="`${h.source}-${h.id}`"
                type="button"
                class="flex items-center gap-2 rounded-sm px-2 py-1 text-start hover:bg-tile-2"
                @click="chooseShow(it, h.source, h.id, h.name)"
              >
                <span class="text-text">{{ h.name }}<template v-if="h.year"> ({{ h.year }})</template></span>
                <span class="rounded-sm bg-tile-2 px-1.5 py-0.5 text-[11.5px] text-muted">{{ t(`media.batch.source.${h.source}`) }}</span>
              </button>
              <span v-if="it.show" class="flex flex-wrap gap-2">
                <button type="button" class="rounded-sm px-2 py-0.5 text-muted hover:bg-tile-2" @click="chooseShow(it, it.show.source, 0, '')">
                  {{ t('media.batch.notThisShow', { source: t(`media.batch.source.${it.show.source}`) }) }}
                </button>
                <button v-if="it.show.manual" type="button" class="rounded-sm px-2 py-0.5 text-muted hover:bg-tile-2" @click="forgetShow(it)">
                  {{ t('media.batch.forgetShow') }}
                </button>
              </span>
            </div>
            <div v-if="editing === it.path" class="col-span-full flex flex-col gap-1 border-t border-line-soft pt-2">
              <label
                v-for="c in it.candidates ?? []"
                :key="c.name"
                class="flex cursor-pointer items-center gap-2"
              >
                <input type="radio" :name="`cand-${it.path}`" class="rounded-sm" @change="chooseName(it, c.name)" />
                <span class="break-all font-mono text-text">{{ c.name }}</span>
                <span class="rounded-sm bg-tile-2 px-1.5 py-0.5 text-[11.5px] text-muted">{{ t(`media.batch.source.${c.source}`) }}</span>
              </label>
              <label class="flex flex-col gap-1 text-faint">
                {{ t('media.batch.typeName') }}
                <span class="flex gap-2">
                  <input
                    v-model="typed"
                    type="text"
                    maxlength="200"
                    class="min-w-0 flex-1 rounded-sm border border-line-soft bg-field px-2 py-1 font-mono text-text"
                    :aria-label="t('media.batch.nameLabel', { name: it.before })"
                    @keydown.enter.prevent="chooseName(it, typed)"
                  />
                  <button type="button" class="btn-primary" :disabled="!typed.trim()" @click="chooseName(it, typed)">
                    {{ t('media.batch.useName') }}
                  </button>
                </span>
              </label>
            </div>
          </template>
          <span v-else class="col-span-full text-faint sm:col-span-4">{{ reason(it) }}</span>
        </li>
      </ul>
    </template>
    <div v-if="plex" class="mt-2 text-[12.5px]" data-testid="plex-scan">
      <label class="flex cursor-pointer items-center gap-2 text-text">
        <input v-model="plexScan" type="checkbox" class="rounded-sm" :disabled="busy || applying" data-testid="plex-scan-toggle" @change="load()" />
        {{ t('media.batch.plexScan') }}
      </label>
      <p v-if="!plexScan" class="mt-0.5 text-faint">{{ t('media.batch.plexScanHint') }}</p>
      <p v-else-if="scan?.libraries?.length" class="mt-0.5 text-muted" data-testid="plex-scan-libraries">
        {{ t('media.batch.plexScanLibraries', { names: scan.libraries.map((l) => l.title).join(' · ') }) }}
      </p>
      <p v-else-if="scan?.error" class="mt-0.5 text-warn" data-testid="plex-scan-error">{{ t(`media.batch.plexScanError.${scan.error}`) }}</p>
    </div>
    <div v-if="jellyfin" class="mt-2 text-[12.5px]" data-testid="jellyfin-scan">
      <label class="flex cursor-pointer items-center gap-2 text-text">
        <input v-model="jellyfinScan" type="checkbox" class="rounded-sm" :disabled="busy || applying" data-testid="jellyfin-scan-toggle" @change="load()" />
        {{ t('media.batch.jellyfinScan') }}
      </label>
      <p v-if="!jellyfinScan" class="mt-0.5 text-faint">{{ t('media.batch.jellyfinScanHint') }}</p>
      <p v-else-if="jfScan?.server" class="mt-0.5 text-muted" data-testid="jellyfin-scan-server">
        {{ t('media.batch.jellyfinScanServer', { name: jfScan.server === 'emby' ? 'Emby' : 'Jellyfin' }) }}
      </p>
      <p v-else-if="jfScan?.error" class="mt-0.5 text-warn" data-testid="jellyfin-scan-error">{{ t(`media.batch.jellyfinScanError.${jfScan.error}`) }}</p>
    </div>
    <p v-if="newFolders.length" class="mt-2 text-[12.5px] text-muted">
      {{ t('media.batch.newFolders', { n: newFolders.length }, newFolders.length) }}
      <span class="font-mono text-[12px] text-faint">{{ newFolders.map(shortFolder).join(' · ') }}</span>
    </p>
    <p class="mt-2 text-[12px] text-faint">{{ t('media.batch.schemeHint') }}</p>
    <p v-if="!tmdb" class="mt-1 text-[12px] text-faint">{{ t('media.batch.noTmdb') }}</p>
    <p v-if="ai === false && unclearCount" class="mt-1 text-[12px] text-faint" data-testid="no-ai">{{ t('media.batch.noAi') }}</p>
    <p v-if="error" class="mt-2 text-[12.5px] text-warn">{{ error }}</p>

    <div class="mt-3 flex justify-end gap-2">
      <button type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-field" :disabled="applying" @click="$emit('cancel')">
        {{ t('plan.cancel') }}
      </button>
      <button
        ref="confirmButton"
        type="button"
        class="btn-primary"
        :disabled="!plan || busy || applying"
        @click="confirm"
      >
        {{ applying ? t('plan.applying') : t('media.batch.confirm', { n: renameCount }, renameCount) }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { usePlanError } from '@/composables/usePlanError'
import type { BatchAIAnswer, BatchJellyfinScan, BatchPlexScan, BatchRenameItem, Plan, ShowHit } from '@/api/types'

// plex / jellyfin: such a server is connected, so the plan can end with a library scan.
// ai: false when no AI provider is set up — "Ask the AI" is not offered then.
const props = defineProps<{ paths: string[]; tmdb: boolean; plex?: boolean; jellyfin?: boolean; ai?: boolean }>()
// done: how many were renamed, and how the Plex scan went when it was asked
// for ('done' | 'failed').
// done carries the renamed recordings' new paths, for "Write Kodi files" after it (R6).
const emit = defineEmits<{ cancel: []; done: [count: number, plexScan?: string, paths?: string[], jellyfinScan?: string] }>()

const { t } = useI18n()
const { planErrorMessage } = usePlanError()

// With a TMDB key the names are completed from TMDB (a film's year, an
// episode's title); without one, from the recording's own details.
const source: 'metadata' | 'tmdb' = props.tmdb ? 'tmdb' : 'metadata'
// Also sort into folders by the folder schemes (Settings → Recordings).
const folders = ref(false)
const newFolders = ref<string[]>([])
// A new folder shown from its recording folder down ("…/Staffel 05").
function shortFolder(p: string) {
  const parts = p.split('/').filter(Boolean)
  return parts.slice(-2).join('/')
}
// Names the person chose (a candidate or typed), by path; sent with every
// preview so the plan applies exactly what the rows show.
const names = reactive<Record<string, string>>({})
const editing = ref('')
const typed = ref('')
const onlyUnclear = ref(false)
// The row whose show is being corrected, and the shows found for its title.
const showEditing = ref('')
const showHits = ref<ShowHit[]>([])
const showBusy = ref(false)
// What the AI answered, by path; sent with every preview so it is not asked
// again, and dropped for the rows of a show the person corrects.
const aiAnswers = reactive<Record<string, BatchAIAnswer>>({})
// Ask Plex to scan its library once the files are renamed (off by default),
// and what the last preview said about it.
const plexScan = ref(false)
const scan = ref<BatchPlexScan | null>(null)
// The same for the connected Jellyfin or Emby server.
const jellyfinScan = ref(false)
const jfScan = ref<BatchJellyfinScan | null>(null)
const items = ref<BatchRenameItem[]>([])
const plan = ref<Plan | null>(null)
const busy = ref(false)
const applying = ref(false)
const error = ref('')

const renameCount = computed(() => items.value.filter((i) => i.status === 'rename').length)
const summary = computed(() => {
  const unchanged = items.value.filter((i) => i.status === 'unchanged').length
  const skipped = items.value.filter((i) => i.status === 'skipped').length
  const parts = [t('media.batch.willRename', { n: renameCount.value }, renameCount.value)]
  if (unchanged) parts.push(t('media.batch.unchanged', { n: unchanged }, unchanged))
  if (skipped) parts.push(t('media.batch.skipped', { n: skipped }, skipped))
  return parts.join(' · ')
})

const unclearCount = computed(() => items.value.filter((i) => i.status === 'rename' && i.confidence === 'unclear').length)
// Skipped rows stay listed under the filter only when it is off: they have no
// name to be unsure about.
const shown = computed(() => (onlyUnclear.value ? items.value.filter((i) => i.status === 'rename' && i.confidence === 'unclear') : items.value))

// Unclear rows the AI has not been asked about yet.
const askable = computed(() => items.value.filter((i) => i.status === 'rename' && i.confidence === 'unclear' && !(i.path in aiAnswers) && !(i.path in names)).length)

function askAI() {
  return load(true)
}
function dropAnswers(title: string) {
  for (const it of items.value) if (showTitle(it) === title) delete aiAnswers[it.path]
}

function toggleEdit(it: BatchRenameItem) {
  editing.value = editing.value === it.path ? '' : it.path
  typed.value = it.after ?? ''
}
function chooseName(it: BatchRenameItem, name: string) {
  if (!name.trim()) return
  names[it.path] = name.trim()
  editing.value = ''
  load()
}
// The title a show is remembered for: the matched one, else the row's own.
function showTitle(it: BatchRenameItem): string {
  return it.show?.title ?? it.fields?.title ?? ''
}
// A bare title (no season and episode, no year) TMDB settled no show for.
function findable(it: BatchRenameItem): boolean {
  return props.tmdb && !it.show && !!it.fields?.title && !it.fields.episode && !it.fields.year
}
async function toggleShow(it: BatchRenameItem) {
  if (!showTitle(it) || showEditing.value === it.path) {
    showEditing.value = ''
    return
  }
  showEditing.value = it.path
  showHits.value = []
  showBusy.value = true
  try {
    showHits.value = (await api.media.searchShows(showTitle(it))).results
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    showBusy.value = false
  }
}
// Remember the show a title is (id 0: it is no show on that source), then
// work the preview out again.
async function chooseShow(it: BatchRenameItem, source: 'tmdb' | 'tvmaze', id: number, name: string) {
  const title = showTitle(it)
  if (!title) return
  try {
    await api.media.setShowMatch({ title, source, id, name })
  } catch (err) {
    error.value = planErrorMessage(err)
    return
  }
  showEditing.value = ''
  dropAnswers(title)
  await load()
}
async function forgetShow(it: BatchRenameItem) {
  if (!it.show) return
  try {
    await api.media.setShowMatch({ title: it.show.title, source: it.show.source, forget: true })
  } catch (err) {
    error.value = planErrorMessage(err)
    return
  }
  showEditing.value = ''
  dropAnswers(it.show.title)
  await load()
}
function resetName(it: BatchRenameItem) {
  delete names[it.path]
  load()
}

function reason(it: BatchRenameItem) {
  if (it.status === 'unchanged') return t('media.batch.alreadyNamed')
  const key = `error.media.${it.reason}`
  const text = t(key)
  return text === key ? (it.reason ?? '') : text
}

// Each preview is numbered: an older answer arriving after a newer request
// (two quick choices) is dropped, so the plan applied is always the one for
// the rows on screen.
let loadSeq = 0
async function load(ask = false) {
  const seq = ++loadSeq
  busy.value = true
  error.value = ''
  plan.value = null
  try {
    const res = await api.media.batchRenamePlan(props.paths, source, folders.value, { ...names }, { ask, answers: { ...aiAnswers } }, plexScan.value, jellyfinScan.value)
    if (seq !== loadSeq) return
    for (const it of res.items) if (it.ai) aiAnswers[it.path] = it.ai
    items.value = res.items
    plan.value = res.plan ?? null
    newFolders.value = res.folders ?? []
    scan.value = res.plexScan ?? null
    jfScan.value = res.jellyfinScan ?? null
  } catch (err) {
    if (seq === loadSeq) error.value = planErrorMessage(err)
  } finally {
    if (seq === loadSeq) busy.value = false
  }
}

async function confirm() {
  if (!plan.value) return
  applying.value = true
  error.value = ''
  try {
    const res = await api.plans.apply(plan.value.id)
    const state = res.data?.plexScan
    const renamed = (plan.value.changes ?? []).filter((c) => c.type === 'recording.rename' && c.after).map((c) => c.after as string)
    const jfState = res.data?.jellyfinScan
    emit('done', renameCount.value, typeof state === 'string' ? state : undefined, renamed, typeof jfState === 'string' ? jfState : undefined)
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    applying.value = false
  }
}

const confirmButton = ref<HTMLButtonElement | null>(null)
onMounted(async () => {
  await load()
  confirmButton.value?.focus()
})
</script>
