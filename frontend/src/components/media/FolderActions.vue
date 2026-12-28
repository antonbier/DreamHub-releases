<!--
  Folders of the recordings: make an empty one, rename one, delete some
  (POST /api/v1/media/folders/{create,rename,delete}/plan). One panel, three modes. Make and rename ask for a name,
  then show the preview (PlanPreview's eyebrow, nothing is changed before the
  confirm). Delete goes straight to the preview, which names everything that
  goes: per folder its recordings, files, sub-folders and size. Deleting is
  for good (no trash, no undo), the panel says so in a warning.
-->
<template>
  <div class="rounded-sm border border-line-soft bg-bg p-3" role="group" :aria-label="t(`media.folders.${mode}.title`)" data-testid="folder-actions">
    <p class="text-[12px] text-faint">{{ t('plan.eyebrow') }}</p>
    <p class="mt-1 text-[13.5px] font-semibold text-text">{{ heading }}</p>

    <!-- make / rename: the name -->
    <template v-if="mode !== 'delete'">
      <label class="mt-2 block text-[12.5px] text-muted" :for="nameId">{{ t(mode === 'create' ? 'media.folders.create.label' : 'media.folders.rename.label') }}</label>
      <input
        :id="nameId"
        v-model="name"
        type="text"
        maxlength="200"
        class="mt-1 w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[13px] text-text"
        data-testid="folder-name"
        @keydown.enter.prevent="preview"
        @input="resetPreview"
      />
      <p v-if="nameProblem" class="mt-1 text-[12.5px] text-warn">{{ nameProblem }}</p>
      <p v-if="made" class="mt-2 text-[13px] text-text">
        {{ mode === 'create' ? t('media.folders.create.willMake', { dir: made.dir }) : t('media.folders.rename.willRename', { from: dirs[0] ? last(dirs[0]) : '', to: name.trim(), files: made.files, n: made.recordings }, made.recordings) }}
      </p>
    </template>

    <!-- delete: what goes -->
    <template v-else>
      <p v-if="busy && !contents.length" class="mt-2 text-[13px] text-faint" aria-live="polite">{{ t('common.loading') }}</p>
      <template v-else>
        <p class="mt-2 text-[13px] text-warn" data-testid="folder-delete-warning">{{ t('media.folders.delete.warning') }}</p>
        <ul class="mt-2 flex max-h-[360px] flex-col gap-3 overflow-y-auto text-[12.5px]" data-testid="folder-delete-list">
          <li v-for="c in contents" :key="c.path">
            <p class="flex flex-wrap items-baseline gap-x-2">
              <Icon name="folder" :size="14" class="shrink-0 text-muted" />
              <span class="break-all font-semibold text-text">{{ c.name }}</span>
              <span class="text-faint">{{ counts(c) }}</span>
            </p>
            <ul v-if="c.recordings.length" class="mt-1 list-disc ps-8 text-muted">
              <li v-for="r in c.recordings" :key="r" class="break-all">{{ r }}</li>
              <li v-if="c.recordingCount > c.recordings.length" class="list-none text-faint">{{ t('media.folders.delete.more', { n: c.recordingCount - c.recordings.length }, c.recordingCount - c.recordings.length) }}</li>
            </ul>
            <p v-else-if="!c.files && !c.folders" class="ps-6 text-faint">{{ t('media.folders.delete.empty') }}</p>
          </li>
        </ul>
        <!-- Recordings go for good: one more tick, only then -->
        <label v-if="totalRecordings > 0" class="mt-3 flex items-start gap-2 text-[13px] text-text">
          <input v-model="understood" type="checkbox" class="tap mt-0.5 h-4 w-4 shrink-0 accent-(--dh-accent)" data-testid="folder-delete-ack" />
          <span>{{ t('media.folders.delete.ack', { n: totalRecordings }, totalRecordings) }}</span>
        </label>
      </template>
    </template>

    <p v-if="error" class="mt-2 text-[12.5px] text-warn">{{ error }}</p>

    <div class="mt-3 flex justify-end gap-2">
      <button type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-field" :disabled="applying" @click="$emit('cancel')">{{ t('plan.cancel') }}</button>
      <button v-if="mode !== 'delete' && !planId" type="button" class="btn-primary" :disabled="busy || !name.trim() || !!nameProblem" data-testid="folder-preview" @click="preview">
        {{ busy ? t('common.loading') : t('media.folders.preview') }}
      </button>
      <button v-else type="button" :class="mode === 'delete' ? 'rounded-sm bg-onair px-3 py-1.5 text-[13px] font-semibold text-bg disabled:opacity-60' : 'btn-primary'" :disabled="!planId || applying || (mode === 'delete' && totalRecordings > 0 && !understood)" data-testid="folder-confirm" @click="confirm">
        {{ applying ? t('plan.applying') : t(`media.folders.${mode}.confirm`, { n: dirs.length }, dirs.length) }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { usePlanError } from '@/composables/usePlanError'
import { formatBytes } from '@/lib/format'
import Icon from '@/components/Icon.vue'
import type { FolderContents } from '@/api/types'

const props = defineProps<{
  mode: 'create' | 'rename' | 'delete'
  // create: the folder the new one goes into (one entry); rename / delete: the selected folders
  dirs: string[]
}>()
const emit = defineEmits<{ cancel: []; done: [mode: 'create' | 'rename' | 'delete', count: number] }>()

const { t, locale } = useI18n()
const { planErrorMessage } = usePlanError()

const nameId = `folder-name-${Math.random().toString(36).slice(2)}`
const strip = (p: string) => p.replace(/\/+$/, '')
const last = (p: string) => strip(p).split('/').pop() ?? p

const name = ref(props.mode === 'rename' && props.dirs[0] ? last(props.dirs[0]) : '')
const planId = ref('')
const made = ref<{ dir: string; files: number; recordings: number } | null>(null)
const contents = ref<FolderContents[]>([])
const busy = ref(false)
const understood = ref(false)
const totalRecordings = computed(() => contents.value.reduce((n, c) => n + c.recordingCount, 0))
const applying = ref(false)
const error = ref('')

const heading = computed(() =>
  props.mode === 'create'
    ? t('media.folders.create.heading', { dir: last(props.dirs[0] ?? '') })
    : props.mode === 'rename'
      ? t('media.folders.rename.heading', { name: last(props.dirs[0] ?? '') })
      : t('media.folders.delete.heading', { n: props.dirs.length }, props.dirs.length),
)

// The server's rule for a name (recfs.ValidName), shown before asking.
const nameProblem = computed(() => {
  const n = name.value.trim()
  if (!n) return ''
  if (n.startsWith('.') || n.includes('/') || /[\u0000-\u001f]/.test(n) || new TextEncoder().encode(n).length > 200) return t('media.move.badName')
  if (props.mode === 'rename' && n === last(props.dirs[0] ?? '')) return t('media.folders.rename.same')
  return ''
})

function counts(c: FolderContents) {
  const parts = [t('media.folders.delete.recordings', { n: c.recordingCount }, c.recordingCount), t('media.folders.delete.files', { n: c.files }, c.files)]
  if (c.folders) parts.push(t('media.folders.delete.subfolders', { n: c.folders }, c.folders))
  parts.push(formatBytes(c.bytes, locale.value))
  return parts.join(' · ')
}

function resetPreview() {
  planId.value = ''
  made.value = null
  error.value = ''
}

async function preview() {
  if (busy.value || !name.value.trim() || nameProblem.value) return
  busy.value = true
  error.value = ''
  try {
    if (props.mode === 'create') {
      const res = await api.media.folderCreatePlan(props.dirs[0], name.value.trim())
      planId.value = res.plan.id
      made.value = { dir: res.dir, files: 0, recordings: 0 }
    } else {
      const res = await api.media.folderRenamePlan(props.dirs[0], name.value.trim())
      planId.value = res.plan.id
      made.value = { dir: res.dir, files: res.files, recordings: res.recordings }
    }
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function loadDelete() {
  busy.value = true
  try {
    const res = await api.media.folderDeletePlan(props.dirs)
    planId.value = res.plan.id
    contents.value = res.folders
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function confirm() {
  if (!planId.value) return
  applying.value = true
  error.value = ''
  try {
    await api.plans.apply(planId.value)
    emit('done', props.mode, props.mode === 'delete' ? contents.value.length : 1)
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    applying.value = false
  }
}

onMounted(() => {
  if (props.mode === 'delete') void loadDelete()
})
</script>
