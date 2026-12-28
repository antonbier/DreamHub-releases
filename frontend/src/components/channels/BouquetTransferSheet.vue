<!--
  Take a bouquet out of the box as a file, or bring a file in
  (docs/PLAN_CHANNEL_LIST.md, B4).

  Export: the box's own bouquet file, an M3U list or a CSV table. A stream
  address often carries a login, so the file hides what DreamHub recognises of
  it (USER and PASS) unless the person asks for the full version, and the sheet
  says what was hidden and what was left alone. Nothing changes on the box.

  Import: the file stays in the browser until a preview is asked for; the
  preview names the counts (new, already there, unknown to this box, not
  usable) before one plan with one backup writes it through the BouquetEditor.
-->
<template>
  <div class="mt-3 rounded-sm border border-line bg-tile p-3 text-[13.5px]" role="group" :aria-label="title" :data-test="`transfer-${mode}`">
    <h3 class="font-semibold text-text">{{ title }}</h3>

    <!-- Export -->
    <template v-if="mode === 'export'">
      <form class="mt-2 flex flex-col gap-3" @submit.prevent="makeFile">
        <fieldset class="flex flex-col gap-1.5">
          <legend class="mb-0.5 text-faint">{{ t('channels.transfer.format') }}</legend>
          <label v-for="f in FORMATS" :key="f" class="flex items-start gap-2">
            <input v-model="format" type="radio" name="transfer-format" :value="f" :data-test="`format-${f}`" class="mt-1" @change="file = null" />
            <span>
              <span class="text-text">{{ t(`channels.transfer.formats.${f}`) }}</span>
              <span class="block text-[12.5px] text-faint">{{ t(`channels.transfer.formatNote.${f}`) }}</span>
            </span>
          </label>
        </fieldset>
        <label class="flex items-start gap-2">
          <input v-model="full" type="checkbox" class="mt-1" data-test="export-full" @change="file = null" />
          <span>
            <span class="text-text">{{ t('channels.transfer.full') }}</span>
            <span class="block text-[12.5px]" :class="full ? 'text-warn' : 'text-faint'" data-test="export-full-note">
              {{ full ? t('channels.transfer.fullWarn') : t('channels.transfer.maskedNote') }}
            </span>
          </span>
        </label>
        <div v-if="!file" class="flex gap-2">
          <button type="submit" class="btn-primary" :disabled="busy" data-test="export-make">{{ busy ? t('common.loading') : t('channels.transfer.make') }}</button>
        </div>
      </form>
      <div v-if="file" class="mt-3 rounded-sm border border-line-soft bg-bg p-3" data-test="export-result">
        <p class="text-text">{{ t('channels.transfer.ready', { name: file.filename, n: file.entries }, file.entries) }}</p>
        <ul class="mt-1.5 flex flex-col gap-0.5 text-[12.5px] text-muted">
          <li v-if="file.headings">{{ t('channels.transfer.headings', { n: file.headings }, file.headings) }}</li>
          <li v-if="file.masked" data-test="export-masked">{{ t('channels.transfer.masked', { n: file.masked }, file.masked) }}</li>
          <li v-if="file.full && file.streams" class="text-warn" data-test="export-unmasked">{{ t('channels.transfer.unmasked') }}</li>
          <li v-if="!file.full && file.unchecked" data-test="export-unchecked">{{ t('channels.transfer.unchecked', { n: file.unchecked }, file.unchecked) }}</li>
          <li v-if="file.left" data-test="export-left">{{ t('channels.transfer.left', { n: file.left }, file.left) }}</li>
        </ul>
        <div class="mt-3 flex gap-2">
          <button type="button" class="btn-primary" data-test="export-download" @click="download">{{ t('channels.transfer.download') }}</button>
          <button type="button" class="rounded-sm px-3 py-1.5 text-muted hover:bg-tile-2" @click="file = null">{{ t('channels.transfer.again') }}</button>
        </div>
      </div>
    </template>

    <!-- Import -->
    <template v-else>
      <template v-if="!result">
        <form class="mt-2 flex flex-col gap-3" @submit.prevent="review">
          <label class="flex flex-col gap-0.5">
            <span class="text-faint">{{ t('channels.transfer.file') }}</span>
            <input type="file" accept=".tv,.radio,.m3u,.m3u8,.csv,.txt,text/*" class="text-text" data-test="import-file" @change="pick" />
            <span class="text-[12.5px] text-faint">{{ t('channels.transfer.fileNote') }}</span>
          </label>
          <!-- What each file type has to look like, so nobody has to guess. -->
          <details class="rounded-sm border border-line bg-tile px-3 py-2 text-[13px]" data-test="import-formats">
            <summary class="cursor-pointer text-accent">{{ t('channels.transfer.seeFormats') }}</summary>
            <div v-for="f in (['bouquet', 'm3u', 'csv'] as const)" :key="f" class="mt-2">
              <p class="font-semibold text-text">{{ t(`channels.transfer.formats.${f}`) }}</p>
              <p class="text-muted">{{ t(`channels.transfer.shape.${f}`) }}</p>
              <pre class="mt-1 overflow-x-auto rounded-sm bg-field p-2 text-[12px] text-muted" dir="ltr">{{ t(`channels.transfer.example.${f}`) }}</pre>
            </div>
            <p class="mt-2 text-faint">{{ t('channels.transfer.roundTrip') }}</p>
          </details>
          <fieldset class="flex flex-col gap-1.5">
            <legend class="mb-0.5 text-faint">{{ t('channels.transfer.into') }}</legend>
            <label class="flex items-center gap-2">
              <input v-model="target" type="radio" name="transfer-target" value="new" data-test="target-new" />
              <span class="text-text">{{ t('channels.transfer.intoNew') }}</span>
            </label>
            <div v-if="target === 'new'" class="ms-6 flex flex-wrap items-end gap-2">
              <input v-model="newName" type="text" maxlength="60" :aria-label="t('channels.bouquet.name')" class="w-56 rounded-sm border border-line bg-field px-2 py-1.5 text-text" data-test="import-name" />
              <select v-model="kind" :aria-label="t('channels.find.kind')" class="rounded-sm border border-line bg-field px-2 py-1.5 text-text">
                <option value="tv">{{ t('channels.kind.tv') }}</option>
                <option value="radio">{{ t('channels.kind.radio') }}</option>
              </select>
            </div>
            <label class="flex items-center gap-2">
              <input v-model="target" type="radio" name="transfer-target" value="existing" data-test="target-existing" />
              <span class="text-text">{{ t('channels.transfer.intoExisting') }}</span>
            </label>
            <select v-if="target === 'existing'" v-model="existing" :aria-label="t('channels.transfer.intoExisting')" class="ms-6 max-w-full rounded-sm border border-line bg-field px-2 py-1.5 text-text" data-test="import-existing">
              <option v-for="b in bouquets" :key="b.ref" :value="b.ref">{{ b.name }} · {{ t(`channels.kind.${b.kind}`) }}</option>
            </select>
          </fieldset>
          <label class="flex items-start gap-2">
            <input v-model="headings" type="checkbox" class="mt-1" data-test="import-headings" />
            <span>
              <span class="text-text">{{ t('channels.transfer.groups') }}</span>
              <span class="block text-[12.5px] text-faint">{{ t('channels.transfer.groupsNote') }}</span>
            </span>
          </label>
          <div class="flex gap-2">
            <button type="submit" class="btn-primary" :disabled="!ready || busy" data-test="import-review">{{ busy ? t('common.loading') : t('channels.edit.review') }}</button>
          </div>
          <p v-if="note" class="text-muted" role="status" data-test="import-note">{{ note }}</p>
          <p v-if="error" class="text-warn" role="alert" data-test="import-error">{{ error }}</p>
          <ul v-if="emptySkips.length" class="flex flex-col gap-0.5 text-[12.5px] text-muted">
            <li v-for="(s, i) in emptySkips" :key="i">{{ skipText(s) }}</li>
          </ul>
        </form>
      </template>

      <template v-else>
        <p class="mt-2 text-[12.5px] text-faint" data-test="import-detected">{{ t('channels.transfer.detected', { format: t(`channels.transfer.formats.${result.format}`) }) }}</p>
        <p class="mt-1 text-text" data-test="import-counts">{{ countsText }}</p>
        <ul class="mt-1.5 flex flex-col gap-0.5 text-[12.5px] text-muted">
          <li v-if="result.counts.already">{{ t('channels.transfer.count.already', { n: result.counts.already }, result.counts.already) }}</li>
          <li v-if="result.counts.unknown" data-test="import-unknown">{{ t('channels.transfer.count.unknown', { n: result.counts.unknown }, result.counts.unknown) }}</li>
          <li v-if="result.counts.invalid">{{ t('channels.transfer.count.invalid', { n: result.counts.invalid }, result.counts.invalid) }}</li>
          <li v-if="result.counts.twice">{{ t('channels.transfer.count.twice', { n: result.counts.twice }, result.counts.twice) }}</li>
          <li v-if="result.counts.masked" class="text-warn" data-test="import-masked">{{ t('channels.transfer.count.masked', { n: result.counts.masked }, result.counts.masked) }}</li>
        </ul>
        <details v-if="result.skipped.length" class="mt-2 text-[12.5px] text-muted">
          <summary class="cursor-pointer">{{ t('channels.transfer.skippedTitle', { n: result.skipped.length }, result.skipped.length) }}</summary>
          <ul class="mt-1 flex flex-col gap-0.5">
            <li v-for="(s, i) in result.skipped" :key="i">{{ skipText(s) }}</li>
          </ul>
        </details>
        <PlanPreview class="mt-3" :plan="result.plan" :confirm-label="t('channels.transfer.confirm')" :busy="busy" :error="error" @confirm="apply" @cancel="result = null">
          <p v-for="(c, n) in result.plan.changes" :key="n">{{ describeChange(c) }}</p>
          <p class="mt-2 text-[12.5px] text-faint">{{ t('channels.edit.backupNote') }}</p>
        </PlanPreview>
      </template>
    </template>

    <div v-if="!result && !embedded" class="mt-2 flex justify-end">
      <button type="button" class="rounded-sm px-3 py-1.5 text-muted hover:bg-tile-2" @click="emit('close')">{{ t('channels.lockSheet.close') }}</button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import PlanPreview from '@/components/PlanPreview.vue'
import { api, ApiError } from '@/api/client'
import { usePlanError } from '@/composables/usePlanError'
import { useChannelChange } from './useChannelChange'
import type { BouquetExport, ChannelBouquet, ImportPlan, ImportSkip, TransferFormat } from '@/api/types'

const props = defineProps<{ mode: 'export' | 'import'; bouquet?: ChannelBouquet; bouquets: ChannelBouquet[]; embedded?: boolean }>()
const emit = defineEmits<{ close: []; done: [message: string] }>()
const { t } = useI18n()
const { planErrorMessage } = usePlanError()
const { describeChange } = useChannelChange()

const FORMATS: TransferFormat[] = ['bouquet', 'm3u', 'csv']
const title = computed(() => (props.mode === 'export' ? t('channels.transfer.exportTitle', { name: props.bouquet?.name ?? '' }) : t('channels.transfer.importTitle')))
const busy = ref(false)
const error = ref('')
// "Nothing to add" (409) is news, not a failure: the file is fine, it just has nothing new.
const note = ref('')

// --- export ---
const format = ref<TransferFormat>('bouquet')
const full = ref(false)
const file = ref<BouquetExport | null>(null)

async function makeFile() {
  if (!props.bouquet) return
  busy.value = true
  error.value = ''
  try {
    file.value = await api.channels.exportBouquet(props.bouquet.ref, format.value, full.value)
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

function download() {
  if (!file.value) return
  const url = URL.createObjectURL(new Blob([file.value.content], { type: file.value.mime }))
  const a = document.createElement('a')
  a.href = url
  a.download = file.value.filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

// --- import ---
const picked = ref<File | null>(null)
const target = ref<'new' | 'existing'>(props.bouquet ? 'existing' : 'new')
const newName = ref('')
const kind = ref<'tv' | 'radio'>('tv')
const existing = ref(props.bouquet?.ref ?? props.bouquets[0]?.ref ?? '')
// In Tools the bouquets may still be loading when the sheet opens: take the first one when they arrive.
watch(() => props.bouquets, (list) => { if (!existing.value && list.length) existing.value = props.bouquet?.ref ?? list[0].ref })
const headings = ref(false)
const result = ref<ImportPlan | null>(null)
const emptySkips = ref<ImportSkip[]>([])

const ready = computed(() => !!picked.value && (target.value === 'existing' ? !!existing.value : !!newName.value.trim()))

function pick(e: Event) {
  picked.value = (e.target as HTMLInputElement).files?.[0] ?? null
  if (picked.value && !newName.value) newName.value = picked.value.name.replace(/^userbouquet\./, '').replace(/\.(tv|radio|m3u8?|csv|txt)$/i, '').replace(/[_.]+/g, ' ').trim().slice(0, 60)
}

async function review() {
  if (!picked.value) return
  busy.value = true
  error.value = ''
  note.value = ''
  emptySkips.value = []
  try {
    const body = target.value === 'existing' ? { bouquet: existing.value, headings: headings.value } : { newName: newName.value.trim(), kind: kind.value, headings: headings.value }
    result.value = await api.channels.planImport(new Blob([await picked.value.text()], { type: 'text/plain' }), body)
  } catch (err) {
    if (err instanceof ApiError && err.code === 'channels_import_empty') note.value = planErrorMessage(err)
    else error.value = planErrorMessage(err)
    // Nothing could be added: say why, by name.
    const details = err instanceof ApiError ? (err.details as { skipped?: ImportSkip[] } | undefined) : undefined
    emptySkips.value = details?.skipped ?? []
  } finally {
    busy.value = false
  }
}

async function apply() {
  if (!result.value) return
  busy.value = true
  error.value = ''
  try {
    await api.plans.apply(result.value.plan.id)
    emit('done', t('channels.transfer.saved', { n: result.value.counts.new }, result.value.counts.new))
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

const countsText = computed(() => {
  const c = result.value?.counts
  if (!c) return ''
  return t('channels.transfer.count.new', { n: c.new, total: c.total }, c.new)
})

function skipText(s: ImportSkip) {
  return s.name ? t(`channels.transfer.skip.${s.reason}`, { name: s.name }) : t(`channels.transfer.skipLine.${s.reason}`, { line: s.line ?? 0 })
}
</script>
