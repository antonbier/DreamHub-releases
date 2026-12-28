<!--
  Move recordings into another folder (POST /api/v1/media/move/plan). Two steps in one panel: choose the folder from
  every folder of the recording folders (GET /api/v1/media/folders, with a
  filter for long lists), optionally name a new folder inside it; then the
  preview lists each recording and what happens to it (moved with N files,
  already there, or left alone and why) and the folders that will be made.
  One confirm moves everything, all or nothing; the move can be undone for a
  day (the undo banner of MediaHubView). Self-contained like
  SaveCoversPreview; the parent reloads the folder on "done".
-->
<template>
  <div ref="root" class="rounded-sm border border-line-soft bg-bg p-3" role="group" :aria-label="t('media.move.title')">
    <p class="text-[12px] text-faint">{{ t('plan.eyebrow') }}</p>
    <p class="mt-1 text-[13.5px] font-semibold text-text">{{ t('media.move.heading', { n: paths.length }, paths.length) }}</p>

    <!-- Step 1: where to -->
    <template v-if="!result">
      <p v-if="loading" class="mt-2 text-[13px] text-faint" aria-live="polite">{{ t('common.loading') }}</p>
      <template v-else-if="folders.length">
        <label class="mt-2 block text-[12.5px] text-muted" :for="filterId">{{ t('media.move.choose') }}</label>
        <input
          v-if="folders.length > 8"
          :id="filterId"
          v-model="filter"
          type="search"
          class="mt-1 w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[13px] text-text"
          :placeholder="t('media.move.filter')"
        />
        <ul class="mt-2 max-h-[280px] overflow-y-auto rounded-sm border border-line-soft" role="listbox" :aria-label="t('media.move.choose')" data-testid="move-folders">
          <li v-for="f in shown" :key="f">
            <button
              type="button"
              role="option"
              :aria-selected="f === chosen"
              class="flex w-full items-center gap-2 px-2 py-1.5 text-start text-[13px] hover:bg-tile-2"
              :class="f === chosen ? 'bg-tile-2 text-accent' : 'text-text'"
              :style="filter ? undefined : { paddingInlineStart: `${0.5 + depth(f) * 1.1}rem` }"
              @click="chosen = f"
            >
              <Icon name="folder" :size="15" class="shrink-0 text-muted" />
              <span class="min-w-0 flex-1 truncate">{{ filter ? rel(f) : leaf(f) }}</span>
              <span v-if="f === current" class="shrink-0 text-[12px] text-faint">{{ t('media.move.here') }}</span>
            </button>
          </li>
          <li v-if="shown.length === 0" class="px-2 py-1.5 text-[13px] text-faint">{{ t('media.move.noMatch') }}</li>
        </ul>
        <p v-if="!complete" class="mt-1 text-[12px] text-faint">{{ t('media.move.incomplete') }}</p>

        <label class="mt-3 block text-[12.5px] text-muted" :for="newId">{{ t('media.move.newFolder', { folder: rel(chosen) }) }}</label>
        <input
          :id="newId"
          v-model="newName"
          type="text"
          maxlength="200"
          class="mt-1 w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[13px] text-text"
          :placeholder="t('media.move.newFolderHint')"
          data-testid="move-new-folder"
          @keydown.enter.prevent="preview"
        />
        <p v-if="newNameProblem" class="mt-1 text-[12.5px] text-warn">{{ newNameProblem }}</p>
        <p class="mt-2 text-[13px] text-text">
          {{ t('media.move.target') }} <span class="break-all font-mono text-[12.5px] text-accent">{{ rel(target) }}</span>
        </p>
      </template>
    </template>

    <!-- Step 2: the preview -->
    <template v-else>
      <p class="mt-2 text-[13.5px] text-text">{{ summary }}</p>
      <ul class="mt-2 flex max-h-[300px] flex-col gap-1 overflow-y-auto text-[12.5px]" data-testid="move-items">
        <li v-for="it in result.items" :key="it.path" class="flex flex-wrap items-baseline gap-x-2">
          <span :class="it.status === 'move' ? 'text-text' : 'text-faint'" class="break-all">{{ it.name }}</span>
          <span v-if="it.status === 'move'" class="text-faint">{{ t('media.move.files', { n: it.files ?? 0 }, it.files ?? 0) }}</span>
          <span v-else-if="it.status === 'unchanged'" class="text-faint">— {{ t('media.move.alreadyThere') }}</span>
          <span v-else class="text-faint">— {{ reason(it) }}</span>
        </li>
      </ul>
      <p v-if="result.folders?.length" class="mt-2 break-all text-[12.5px] text-muted">
        {{ t('media.move.makes', { list: result.folders.map(rel).join(', ') }) }}
      </p>
      <p class="mt-2 text-[12px] text-faint">{{ t('media.move.hint') }}</p>
    </template>

    <p v-if="error" class="mt-2 text-[12.5px] text-warn">{{ error }}</p>

    <div class="mt-3 flex justify-end gap-2">
      <button type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-field" :disabled="applying" @click="result ? back() : $emit('cancel')">
        {{ result ? t('media.move.back') : t('plan.cancel') }}
      </button>
      <button v-if="!result" type="button" class="btn-primary" :disabled="!chosen || busy || !!newNameProblem" data-testid="move-preview" @click="preview">
        {{ busy ? t('common.loading') : t('media.move.preview') }}
      </button>
      <button v-else ref="confirmButton" type="button" class="btn-primary" :disabled="!result.plan || applying" data-testid="move-confirm" @click="confirm">
        {{ applying ? t('plan.applying') : t('media.move.confirm', { n: moveCount }, moveCount) }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { usePlanError } from '@/composables/usePlanError'
import Icon from '@/components/Icon.vue'
import type { MoveItem, Plan } from '@/api/types'

const props = defineProps<{ paths: string[]; current?: string }>()
const emit = defineEmits<{ cancel: []; done: [count: number, dir: string] }>()

const { t } = useI18n()
const { planErrorMessage } = usePlanError()

const uid = Math.random().toString(36).slice(2)
const filterId = `move-filter-${uid}`
const newId = `move-new-${uid}`

const roots = ref<string[]>([])
const folders = ref<string[]>([])
const complete = ref(true)
const loading = ref(true)
const busy = ref(false)
const applying = ref(false)
const error = ref('')
const filter = ref('')
const chosen = ref('')
const newName = ref('')
const result = ref<{ plan?: Plan; items: MoveItem[]; dir: string; folders?: string[] } | null>(null)

const strip = (p: string) => p.replace(/\/+$/, '')
const current = computed(() => (props.current ? strip(props.current) : ''))

function rootOf(p: string) {
  return roots.value.find((r) => p === r || p.startsWith(r + '/')) ?? ''
}
// A folder as the page's breadcrumbs name it: "Recordings/Serien/Bones". With more than one
// recording folder, each is named by its own folder name so they can be told apart.
function rel(p: string) {
  const r = rootOf(p)
  if (!r) return p
  const name = roots.value.length > 1 ? r.split('/').pop() || r : t('media.rootFolder')
  return p === r ? name : name + p.slice(r.length)
}
function leaf(p: string) {
  return p === rootOf(p) ? rel(p) : (p.split('/').pop() ?? p)
}
function depth(p: string) {
  const r = rootOf(p)
  return r ? p.slice(r.length).split('/').filter(Boolean).length : 0
}

const shown = computed(() => {
  const q = filter.value.trim().toLowerCase()
  return q ? folders.value.filter((f) => rel(f).toLowerCase().includes(q)) : folders.value
})

// The same rules as the server's (recfs.ValidName), so the person sees them before the preview.
const newNameProblem = computed(() => {
  const n = newName.value.trim()
  if (!n) return ''
  if (n.startsWith('.') || n.includes('/') || /[\u0000-\u001f]/.test(n) || new TextEncoder().encode(n).length > 200) return t('media.move.badName')
  return ''
})
const target = computed(() => {
  const n = newName.value.trim()
  return n && !newNameProblem.value ? `${chosen.value}/${n}` : chosen.value
})

const moveCount = computed(() => result.value?.items.filter((i) => i.status === 'move').length ?? 0)
const summary = computed(() => {
  const items = result.value?.items ?? []
  const there = items.filter((i) => i.status === 'unchanged').length
  const skipped = items.filter((i) => i.status === 'skipped').length
  const parts = [t('media.move.willMove', { n: moveCount.value, folder: rel(result.value?.dir ?? '') }, moveCount.value)]
  if (there) parts.push(t('media.move.thereAlready', { n: there }, there))
  if (skipped) parts.push(t('media.batch.skipped', { n: skipped }, skipped))
  return parts.join(' · ')
})

function reason(it: MoveItem) {
  const key = `error.media.${it.reason}`
  const text = t(key)
  return text === key ? (it.reason ?? '') : text
}

async function load() {
  loading.value = true
  try {
    const res = await api.media.folders()
    roots.value = res.roots.map(strip)
    folders.value = res.folders.map(strip)
    complete.value = res.complete
    chosen.value = folders.value.includes(current.value) ? current.value : (folders.value[0] ?? '')
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    loading.value = false
  }
}

const confirmButton = ref<HTMLButtonElement | null>(null)
async function preview() {
  if (!chosen.value || busy.value || newNameProblem.value) return
  busy.value = true
  error.value = ''
  try {
    result.value = await api.media.movePlan(props.paths, target.value)
    await nextTick()
    confirmButton.value?.focus()
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

function back() {
  result.value = null
  error.value = ''
}

async function confirm() {
  const plan = result.value?.plan
  if (!plan) return
  applying.value = true
  error.value = ''
  try {
    await api.plans.apply(plan.id)
    emit('done', moveCount.value, result.value?.dir ?? target.value)
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    applying.value = false
  }
}

const root = ref<HTMLElement | null>(null)
onMounted(async () => {
  // Opened from a row far down the list: bring the panel into view.
  root.value?.scrollIntoView?.({ block: 'nearest' })
  await load()
})
</script>
