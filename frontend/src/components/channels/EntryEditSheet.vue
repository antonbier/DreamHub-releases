<!--
  Change what an internet entry of a bouquet points to (docs/PLAN_CHANNEL_LIST.md,
  B2): its address, its service type (4097 or 1) and the guide it shows. One
  sheet for the channel list and the IPTV page, for one entry ("edit") or many
  ("guide" with a proposal per entry from its name, "type" for all at once).
  Nothing is written here: the choices go into one plan with one backup
  (POST /api/v1/channels/entries/plan), previewed in words first.

  Locked on purpose: a tuner channel (timers and recordings point to its
  reference) and a Netcast placeholder (Netcast finds the stream by its
  identity). They can be renamed, moved and copied; the sheet says why.
  The address is never shown back with its login; leave the field empty to
  keep it.
-->
<template>
  <div class="mt-3 rounded-sm border border-line bg-tile p-3 text-[13.5px]" role="group" :aria-label="title" data-test="entry-sheet">
    <h3 class="font-semibold text-text">{{ title }}</h3>
    <p v-if="blocked" class="mt-2 text-text" data-test="entry-blocked">{{ t('channels.entry.blocked') }}</p>
    <p v-else-if="status === 'loading'" class="mt-2 text-muted">{{ t('common.loading') }}</p>
    <p v-else-if="status === 'failed'" class="mt-2 text-muted"><ErrorText /></p>
    <template v-else>
      <p v-if="leftOut?.length" class="mt-2 text-muted" data-test="entry-left-out">
        {{ t('channels.entry.leftOut', { names: leftOut.join(', ') }, leftOut.length) }}
      </p>
      <!-- Entries that cannot be changed, and why. -->
      <ul v-if="skipped.length" class="mt-2 flex flex-col gap-1" data-test="entry-locked">
        <li v-for="i in skipped" :key="i.bouquet + i.ref" class="text-muted">
          <span class="text-text">{{ i.name || i.ref }}</span>:
          {{ i.gone ? t('channels.entry.gone') : t(`channels.entry.locked.${i.locked}`) }}
        </li>
      </ul>

      <template v-if="editable.length && !plan">
        <!-- One entry -->
        <form v-if="mode === 'edit'" class="mt-2 flex flex-col gap-3" @submit.prevent="review">
          <p class="text-faint">
            {{ t('channels.entry.current') }}
            <span class="text-text" data-test="entry-address">{{ editable[0].address }}</span>
            <template v-if="editable[0].hasLogin"> · {{ t('channels.entry.hasLogin') }}</template>
            <template v-if="editable[0].vavoo"> · {{ t('channels.entry.vavoo') }}</template>
          </p>
          <label class="flex flex-col gap-0.5">
            <span class="text-faint">{{ t('channels.entry.newAddress') }}</span>
            <input v-model="url" type="text" inputmode="url" autocomplete="off" spellcheck="false" :placeholder="t('channels.entry.keep')" class="w-full rounded-sm border border-line bg-field px-2 py-1.5 text-text" data-test="entry-url" />
          </label>
          <fieldset class="flex flex-wrap items-center gap-3">
            <legend class="mb-0.5 text-faint">{{ t('channels.entry.type') }}</legend>
            <label v-for="ty in TYPES" :key="ty" class="flex items-center gap-1.5">
              <input v-model.number="type" type="radio" name="entry-type" :value="ty" :data-test="`entry-type-${ty}`" />
              <span class="text-text">{{ t(`channels.entry.types.${ty}`) }}</span>
            </label>
          </fieldset>
          <div class="flex flex-col gap-1">
            <span class="text-faint">{{ t('channels.entry.guide') }}</span>
            <p class="text-text" data-test="entry-guide-now">
              {{ editable[0].guide ? editable[0].guide.name : editable[0].guideUnknown ? t('channels.entry.guideUnknown') : t('channels.entry.guideNone') }}
            </p>
            <select v-model="guide[keyOf(editable[0])]" class="max-w-full rounded-sm border border-line bg-field px-2 py-1.5 text-text" :aria-label="t('channels.entry.guide')" data-test="entry-guide">
              <option :value="KEEP">{{ t('channels.entry.guideKeep') }}</option>
              <option :value="NONE">{{ t('channels.entry.guideRemove') }}</option>
              <option v-for="o in optionsFor(editable[0])" :key="o.ref" :value="o.ref">{{ o.name }}</option>
            </select>
            <form class="flex flex-wrap items-end gap-1.5" @submit.prevent="search(editable[0])">
              <label class="flex flex-col gap-0.5">
                <span class="text-faint">{{ t('channels.entry.guideSearch') }}</span>
                <input v-model="query" type="search" maxlength="60" class="w-48 rounded-sm border border-line bg-field px-2 py-1 text-text" data-test="entry-guide-q" />
              </label>
              <button type="submit" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2" :disabled="query.trim().length < 2">{{ t('channels.entry.search') }}</button>
            </form>
          </div>
          <div v-if="editable[0].usedIn.length || editable[0].timers" class="rounded-sm bg-tile-2 p-2" data-test="entry-used">
            <p class="font-semibold text-text">{{ t('channels.entry.usedIn') }}</p>
            <ul class="mt-1">
              <li v-for="u in editable[0].usedIn" :key="u.bouquet" class="text-muted">{{ u.bouquetName }}</li>
            </ul>
            <p v-if="editable[0].timers" class="text-warn">{{ t('channels.entry.timers', { n: editable[0].timers }, editable[0].timers) }}</p>
            <label v-if="editable[0].usedIn.length" class="mt-1 flex items-center gap-2">
              <input v-model="everywhere" type="checkbox" data-test="entry-everywhere" />
              <span class="text-text">{{ t('channels.entry.everywhere', { n: editable[0].usedIn.length }, editable[0].usedIn.length) }}</span>
            </label>
          </div>
          <div class="flex flex-wrap gap-2">
            <button type="submit" class="btn-primary" :disabled="busy || !edits.length" data-test="entry-review">{{ busy ? t('common.loading') : t('channels.entry.review') }}</button>
          </div>
        </form>

        <!-- An identity of its own, for a picture of its own (R5) -->
        <div v-else-if="mode === 'identity'" class="mt-2 flex flex-col gap-2" data-test="entry-identity">
          <p class="text-muted">{{ t('channels.entry.identityNote') }}</p>
          <p v-if="editable[0].identity === 'twin'" class="text-warn" data-test="entry-twin">{{ t('channels.entry.twin') }}</p>
          <div><button type="button" class="btn-primary" :disabled="busy || !edits.length" data-test="entry-review" @click="review">{{ busy ? t('common.loading') : t('channels.entry.review') }}</button></div>
        </div>

        <!-- Guide for many -->
        <div v-else-if="mode === 'guide'" class="mt-2 flex flex-col gap-2">
          <p class="text-faint">{{ t('channels.entry.guideMany') }}</p>
          <ul class="divide-y divide-line-soft">
            <li v-for="i in editable" :key="keyOf(i)" class="flex flex-wrap items-center gap-x-3 gap-y-1 py-1.5" data-test="entry-guide-row">
              <span class="min-w-0 grow basis-40 truncate text-text">{{ i.name }}</span>
              <select v-model="guide[keyOf(i)]" class="max-w-full rounded-sm border border-line bg-field px-2 py-1.5 text-text" :aria-label="t('channels.entry.guide') + ': ' + i.name" data-test="entry-guide">
                <option :value="KEEP">{{ i.guide ? t('channels.entry.guideStays', { name: i.guide.name }) : t('channels.entry.guideKeep') }}</option>
                <option :value="NONE">{{ t('channels.entry.guideRemove') }}</option>
                <option v-for="o in optionsFor(i)" :key="o.ref" :value="o.ref">{{ o.name }}</option>
              </select>
            </li>
          </ul>
          <p class="text-faint">{{ t('channels.entry.proposalNote') }}</p>
          <div><button type="button" class="btn-primary" :disabled="busy || !edits.length" data-test="entry-review" @click="review">{{ busy ? t('common.loading') : t('channels.entry.review') }}</button></div>
        </div>

        <!-- Service type for many -->
        <div v-else class="mt-2 flex flex-col gap-2">
          <fieldset class="flex flex-wrap items-center gap-3">
            <legend class="mb-0.5 text-faint">{{ t('channels.entry.typeMany', { n: editable.length }, editable.length) }}</legend>
            <label v-for="ty in TYPES" :key="ty" class="flex items-center gap-1.5">
              <input v-model.number="type" type="radio" name="entry-type" :value="ty" :data-test="`entry-type-${ty}`" />
              <span class="text-text">{{ t(`channels.entry.types.${ty}`) }}</span>
            </label>
          </fieldset>
          <div><button type="button" class="btn-primary" :disabled="busy || !edits.length" data-test="entry-review" @click="review">{{ busy ? t('common.loading') : t('channels.entry.review') }}</button></div>
        </div>
      </template>

      <PlanPreview v-if="plan" class="mt-3" :plan="plan" :confirm-label="t('channels.entry.confirm')" :busy="busy" :error="error" @confirm="apply" @cancel="plan = null">
        <ul class="flex max-h-[40vh] flex-col gap-0.5 overflow-y-auto" data-test="plan-changes">
          <li v-for="(c, n) in plan.changes" :key="n">{{ describeChange(c) }}</li>
        </ul>
        <p class="mt-2 text-[12.5px] text-faint">{{ t('channels.edit.backupNote') }}</p>
      </PlanPreview>
      <p v-else-if="error" class="mt-2 text-warn" role="alert" data-test="entry-error">{{ error }}</p>
    </template>
    <div v-if="!plan" class="mt-2 flex justify-end">
      <button type="button" class="rounded-sm px-3 py-1.5 text-muted hover:bg-tile-2" data-test="entry-close" @click="emit('close')">{{ t('channels.entry.close') }}</button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import ErrorText from '@/components/ErrorText.vue'
import PlanPreview from '@/components/PlanPreview.vue'
import { api } from '@/api/client'
import { usePlanError } from '@/composables/usePlanError'
import { useChannelChange } from './useChannelChange'
import type { EntryEdit, EntryGuideProposal, EntryInfo, IptvTwin, Plan } from '@/api/types'

const props = defineProps<{
  items: { bouquet: string; ref: string; name: string }[]
  // "edit": one entry, everything; "guide" and "type": many entries, one thing.
  mode: 'edit' | 'guide' | 'type' | 'identity'
  // A draft with changes is open: finish or discard it first.
  blocked?: boolean
  // Names of entries of the selection this change is not for (tuner channels): said, then left out.
  leftOut?: string[]
}>()
const emit = defineEmits<{ close: []; done: [] }>()
const { t } = useI18n()
const { planErrorMessage } = usePlanError()
const { describeChange } = useChannelChange()

const TYPES = [4097, 1] as const
const KEEP = '\u0000keep'
const NONE = '\u0000none'

const status = ref<'loading' | 'failed' | 'ready'>('loading')
const infos = ref<EntryInfo[]>([])
const proposals = ref<Record<string, EntryGuideProposal>>({})
const found = ref<Record<string, IptvTwin[]>>({}) // guides found by hand, per entry
const guide = reactive<Record<string, string>>({})
const url = ref('')
const type = ref<number>(4097)
const everywhere = ref(false)
const query = ref('')
const plan = ref<Plan | null>(null)
const busy = ref(false)
const error = ref('')

const keyOf = (i: { bouquet: string; ref: string }) => i.bouquet + '\u0001' + i.ref
const editable = computed(() => infos.value.filter((i) => !i.gone && i.kind === 'iptv'))
const skipped = computed(() => infos.value.filter((i) => i.gone || i.kind !== 'iptv'))
const title = computed(() => t(`channels.entry.title.${props.mode}`, { n: props.items.length, name: props.items[0]?.name ?? '' }, props.items.length))

// What the box could show for an entry: the proposals from its name, then what was searched for.
function optionsFor(i: EntryInfo): IptvTwin[] {
  const p = proposals.value[keyOf(i)]
  const list: IptvTwin[] = []
  const add = (x?: IptvTwin) => {
    if (x && !list.some((y) => y.ref === x.ref)) list.push(x)
  }
  add(p?.sure)
  p?.candidates.forEach(add)
  ;(found.value[keyOf(i)] ?? []).forEach(add)
  return list
}

const edits = computed<EntryEdit[]>(() => {
  const out: EntryEdit[] = []
  for (const i of editable.value) {
    const e: EntryEdit = { bouquet: i.bouquet, ref: i.ref }
    if (props.mode === 'identity') {
      if (i.identity === 'shared') out.push({ ...e, own: true })
      continue
    }
    if (props.mode === 'edit' && url.value.trim()) e.url = url.value.trim()
    if (props.mode !== 'guide' && type.value !== i.type) e.type = type.value
    const g = guide[keyOf(i)]
    if (props.mode !== 'type' && g !== undefined && g !== KEEP) e.guide = g === NONE ? '' : g
    if (e.url !== undefined || e.type !== undefined || e.guide !== undefined) out.push(e)
  }
  return out
})

onMounted(async () => {
  if (props.blocked) return
  try {
    const refs = props.items.map((i) => ({ bouquet: i.bouquet, ref: i.ref }))
    infos.value = (await api.channels.entryInfo(refs)).entries
    const first = infos.value.find((i) => i.kind === 'iptv' && !i.gone)
    if (first?.type) type.value = first.type
    for (const i of infos.value) guide[keyOf(i)] = KEEP
    if (props.mode !== 'type') {
      // Proposals from the stations' names; a sure one is chosen for a many-at-once guide, never for one entry's sheet.
      const list = (await api.channels.entryGuideProposals(refs)).proposals
      for (const p of list) {
        proposals.value[keyOf(p)] = p
        const info = infos.value.find((i) => keyOf(i) === keyOf(p))
        if (props.mode === 'guide' && p.sure && !info?.guide) guide[keyOf(p)] = p.sure.ref
      }
    }
    status.value = 'ready'
  } catch {
    status.value = 'failed'
  }
})

async function search(i: EntryInfo) {
  try {
    const hits = (await api.channels.searchIptvTwins(query.value.trim())).results
    found.value = { ...found.value, [keyOf(i)]: hits }
    if (hits[0]) guide[keyOf(i)] = hits[0].ref
  } catch (err) {
    error.value = planErrorMessage(err)
  }
}

async function review() {
  busy.value = true
  error.value = ''
  try {
    plan.value = (await api.channels.planEntries(edits.value, props.mode === 'edit' && everywhere.value)).plan
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function apply() {
  if (!plan.value) return
  busy.value = true
  error.value = ''
  try {
    await api.plans.apply(plan.value.id)
    emit('done')
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}
</script>
