<!--
  "Where it is" in the channel sheet (docs/IPTV_REWORK.md §3): the bouquets of
  the box that hold this channel, each entry with its name, its picon and the
  stream it plays. Renaming an entry and "Use this one" (the entry plays
  another source's stream) are plans on that one entry: a preview, a backup and
  a check afterwards, nothing before the person confirms (PRINCIPLES.md,
  "Preview and confirm"). The picon is the box's own for the entry; choosing it
  is the logo picker's.
-->
<template>
  <section :aria-label="t('iptv.sheet.bouquets')" data-test="sheet-bouquets">
    <h3 class="text-[12.5px] font-semibold uppercase tracking-wide text-muted">{{ t('iptv.sheet.bouquets') }}</h3>
    <p v-if="loading" class="mt-2 text-[13px] text-muted" role="status">{{ t('iptv.sheet.bouquetsLoading') }}</p>
    <p v-else-if="loadError" class="mt-2 text-[12.5px] text-warn" role="alert">{{ loadError }}</p>
    <template v-else>
      <p v-if="entries.length === 0" class="mt-2 text-[13px] text-muted">{{ t('iptv.sheet.bouquetsNone') }}</p>
      <p v-if="use" class="mt-2 flex flex-wrap items-center gap-2 rounded-sm border border-accent px-3 py-2 text-[13px] text-text" role="status" data-test="use-banner">
        <span class="min-w-0 grow">{{ t('iptv.sheet.useWhere', { source: use.providerName }) }}</span>
        <button type="button" class="rounded-sm px-2 py-0.5 text-muted hover:bg-tile-2" @click="emit('cancelUse')">{{ t('plan.cancel') }}</button>
      </p>

      <ul v-if="entries.length > 0" class="mt-2 divide-y divide-line-soft rounded-sm border border-line">
        <li v-for="e in entries" :key="e.bouquet + '|' + e.ref" class="space-y-1.5 px-3 py-2.5" data-test="bouquet-entry">
          <p class="truncate text-[14px] font-semibold text-text">{{ e.bouquetName }} <span class="text-[12px] font-normal text-faint">· {{ t(`channels.kind.${e.kind}`) }}</span></p>
          <p class="truncate text-[12.5px] text-muted">{{ e.name }} · {{ t('iptv.sheet.playsFrom', { source: e.source }) }}</p>

          <form v-if="renaming === keyOf(e)" class="flex flex-wrap items-end gap-2" @submit.prevent="reviewRename(e)">
            <label class="flex min-w-0 grow flex-col gap-0.5 text-[13px]">
              <span class="text-faint">{{ t('iptv.sheet.entryName') }}</span>
              <input v-model="newName" type="text" maxlength="100" class="w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" data-test="entry-name" />
            </label>
            <button type="submit" class="btn-primary" :disabled="busy || !newName.trim() || newName.trim() === e.name">{{ t('channels.iptv.review') }}</button>
            <button type="button" class="rounded-sm px-2 py-1.5 text-muted hover:bg-tile-2" @click="renaming = ''">{{ t('plan.cancel') }}</button>
          </form>

          <div v-else class="flex flex-wrap gap-2">
            <button v-if="use && canUse(e)" type="button" class="btn-primary px-2.5 py-1 text-[13px]" :disabled="busy" data-test="use-here" @click="reviewUse(e)">{{ t('iptv.sheet.useHere') }}</button>
            <p v-else-if="use" class="text-[12.5px] text-faint">{{ t('iptv.sheet.useAlready') }}</p>
            <template v-if="!use && canManage">
              <button type="button" class="rounded-sm border border-line px-2.5 py-1 text-[13px] hover:bg-tile-2" data-test="entry-rename" @click="startRename(e)">{{ t('iptv.sheet.rename') }}</button>
              <button type="button" class="rounded-sm border border-line px-2.5 py-1 text-[13px] hover:bg-tile-2" :aria-expanded="editing === keyOf(e)" data-test="entry-edit" @click="editing = editing === keyOf(e) ? '' : keyOf(e)">{{ t('channels.entry.editThis') }}</button>
              <button type="button" class="rounded-sm border border-line px-2.5 py-1 text-[13px] hover:bg-tile-2" :aria-expanded="piconFor === keyOf(e)" data-test="entry-picon" @click="piconFor = piconFor === keyOf(e) ? '' : keyOf(e)">{{ t('iptv.sheet.picon') }}</button>
            </template>
          </div>
          <EntryEditSheet v-if="editing === keyOf(e)" :items="[{ bouquet: e.bouquet, ref: e.ref, name: e.name }]" mode="edit" @close="editing = ''" @done="entryEdited" />
          <ChannelLogoPicker v-if="piconFor === keyOf(e)" :channel="{ ref: e.ref, name: e.name }" class="mt-2" @close="piconFor = ''" />
        </li>
      </ul>
      <p v-if="entries.length > 0 && !use" class="mt-1 text-[12.5px] text-faint">{{ t('iptv.sheet.bouquetsNote') }}</p>

      <PlanPreview v-if="plan" class="mt-3" :plan="plan" :confirm-label="t('channels.iptv.confirm')" :busy="busy" :error="error" @confirm="apply" @cancel="cancel">
        <div class="max-h-[40vh] overflow-y-auto" data-test="plan-changes">
          <p v-for="(c, n) in plan.changes" :key="n">{{ describeChange(c) }}</p>
        </div>
        <p class="mt-2 text-[12.5px] text-faint">{{ t('channels.iptv.backupNote') }}</p>
      </PlanPreview>
      <p v-else-if="error" class="mt-2 text-[12.5px] text-warn" role="alert">{{ error }}</p>
      <p v-if="saved" class="mt-2 text-[13px] text-ok" role="status">{{ saved }}</p>

      <button v-if="canManage && canMake !== false && !use" type="button" class="mt-3 rounded-sm border border-line px-3 py-1.5 text-[13.5px] hover:bg-tile-2" data-test="sheet-make-bouquet" @click="emit('make')">{{ t('iptv.channels.makeBouquet') }}</button>
    </template>
  </section>
</template>

<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import ChannelLogoPicker from '@/components/channels/ChannelLogoPicker.vue'
import EntryEditSheet from '@/components/channels/EntryEditSheet.vue'
import PlanPreview from '@/components/PlanPreview.vue'
import { useChannelChange } from '@/components/channels/useChannelChange'
import { usePlanError } from '@/composables/usePlanError'
import type { IptvChannelBouquet, IptvChannelSource, Plan } from '@/api/types'

const props = defineProps<{
  provider: string
  channel: string
  canManage: boolean
  // "Make a bouquet…" belongs to the IPTV page; off where the sheet is opened from the channel list.
  canMake?: boolean
  // The stream the person chose with "Use this one", waiting for the entry to take it.
  use: IptvChannelSource | null
}>()
const emit = defineEmits<{ make: []; cancelUse: []; count: [n: number]; changed: [] }>()

const { t } = useI18n()
const { planErrorMessage } = usePlanError()
const { describeChange } = useChannelChange()

const entries = ref<IptvChannelBouquet[]>([])
const loading = ref(true)
const loadError = ref('')
const busy = ref(false)
const error = ref('')
const saved = ref('')
const plan = ref<Plan | null>(null)
const renaming = ref('')
const newName = ref('')
const piconFor = ref('')
const editing = ref('')

const keyOf = (e: IptvChannelBouquet) => e.bouquet + '|' + e.ref
// An entry already playing the chosen source's stream has nothing to change.
const canUse = (e: IptvChannelBouquet) => !!props.use && !(e.provider === props.use.provider && e.channel === props.use.channel && !e.variant)

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    entries.value = (await api.netcast.channelBouquets(props.provider, props.channel)).bouquets
  } catch (err) {
    entries.value = []
    loadError.value = planErrorMessage(err)
  } finally {
    loading.value = false
    emit('count', entries.value.length)
  }
}

function startRename(e: IptvChannelBouquet) {
  renaming.value = keyOf(e)
  newName.value = e.name
  error.value = saved.value = ''
}

async function review(body: Parameters<typeof api.netcast.planChannelEntry>[0]) {
  busy.value = true
  error.value = saved.value = ''
  try {
    plan.value = (await api.netcast.planChannelEntry(body)).plan
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

const reviewRename = (e: IptvChannelBouquet) => review({ bouquet: e.bouquet, ref: e.ref, name: newName.value.trim() })
const reviewUse = (e: IptvChannelBouquet) => {
  const u = props.use
  if (u) review({ bouquet: e.bouquet, ref: e.ref, use: { provider: u.provider, channel: u.channel } })
}

// The shared edit sheet (the channel list uses the same one): after it the entry is a different one, so the list is read again.
async function entryEdited() {
  editing.value = ''
  saved.value = t('iptv.sheet.entrySaved')
  emit('changed')
  await load()
}

function cancel() {
  plan.value = null
  error.value = ''
}

async function apply() {
  const p = plan.value
  if (!p) return
  busy.value = true
  error.value = ''
  try {
    await api.plans.apply(p.id)
    plan.value = null
    renaming.value = ''
    saved.value = t('iptv.sheet.entrySaved')
    emit('cancelUse')
    emit('changed')
    await load()
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

watch(() => [props.provider, props.channel], load)
onMounted(load)
</script>
