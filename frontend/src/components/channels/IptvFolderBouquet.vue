<!--
  "Make a bouquet…" (docs/IPTV_REWORK.md §4), on the page where the channels are:
  from a folder, a selection, one channel, or a whole source or group. The
  list is the person's own pick, so all of it starts ticked; a channel that
  could not be taken in is listed with the reason; a bouquet made from a
  folder stays linked to it; the panel asks only what is left to decide — which
  channels, the name (checked against the bouquets that exist), TV or radio,
  a new or an existing bouquet — shows the preview, and only "Add channels"
  changes the box (PRINCIPLES.md, "Preview and confirm"). The Bouquets tab
  stays for lists that come from an address or a file.
-->
<template>
  <aside
    class="fixed inset-y-0 end-0 z-30 flex w-[28rem] max-w-full flex-col border-s border-line bg-side shadow-lg"
    role="dialog"
    :aria-label="t('iptv.bouquetPanel.title', { name: folderName })"
    data-test="bouquet-panel"
    @keydown.esc.prevent.stop="emit('close')"
  >
    <header class="flex items-start gap-3 border-b border-line px-4 py-3">
      <div class="min-w-0 grow">
        <h2 class="text-[16px] font-semibold text-text">{{ t('iptv.bouquetPanel.title', { name: folderName }) }}</h2>
        <p class="text-[12.5px] text-faint">{{ t('iptv.bouquetPanel.nothing') }}</p>
      </div>
      <button ref="closeEl" type="button" class="shrink-0 rounded-sm p-1.5 text-muted hover:bg-tile-2" :aria-label="t('iptv.detail.close')" :title="t('iptv.detail.close')" @click="emit('close')"><Icon name="close" :size="16" /></button>
    </header>

    <div class="min-h-0 grow overflow-y-auto px-4 py-3">
      <!-- done -->
      <div v-if="saved" class="flex flex-col gap-3 text-[13.5px]" role="status" data-test="bouquet-saved">
        <p class="text-text">{{ saved }}</p>
        <div class="flex flex-wrap gap-3">
          <RouterLink to="/channels" class="btn-primary">{{ t('channels.iptv.openChannelList') }}</RouterLink>
          <button type="button" class="rounded-sm border border-line px-3 py-1.5 hover:bg-tile-2" @click="emit('close')">{{ t('iptv.bouquetPanel.close') }}</button>
        </div>
      </div>

      <template v-else>
        <!-- the list expired -->
        <div v-if="gone" class="flex flex-wrap items-center gap-3 rounded-sm border border-warn px-3 py-2 text-[13.5px]" role="alert" data-test="bouquet-gone">
          <span>{{ t('channels.iptv.folder.gone') }}</span>
          <button type="button" class="btn-primary" :disabled="busy" @click="emit('reread')">{{ t('channels.iptv.folder.reread') }}</button>
        </div>

        <template v-else-if="!result">
          <template v-if="list.leftOut">
            <div v-if="list.leftOut.length > 0" class="mb-2 text-[12.5px] text-faint" data-test="panel-left-out">
              <p class="text-warn" role="status">{{ t('iptv.bouquetPanel.leftOut', { n: number(list.leftOut.length) }, list.leftOut.length) }}</p>
              <ul class="mt-0.5 max-h-24 overflow-y-auto">
                <li v-for="(x, i) in list.leftOut" :key="i" class="truncate">{{ x.name }} · {{ t(`iptv.bouquetPanel.reason.${x.reason}`) }}</li>
              </ul>
            </div>
          </template>
          <template v-else>
            <p v-if="(list.missing?.length ?? 0) > 0" class="mb-2 text-[13px] text-warn" role="status">
              {{ t('channels.iptv.folder.missing', { n: number(list.missing.length), names: list.missing.join(', ') }, list.missing.length) }}
            </p>
            <p v-if="(list.held ?? 0) > 0" class="mb-2 text-[12.5px] text-faint">{{ t('channels.iptv.folder.held', { n: number(list.held!) }, list.held!) }}</p>
          </template>
          <p v-if="(list.duplicates?.length ?? 0) > 0" class="mb-2 text-[12.5px] text-warn" data-test="panel-duplicates">
            {{ t('channels.iptv.folder.duplicates', { names: list.duplicates!.slice(0, 5).join(', '), n: number(list.duplicates!.length) }, list.duplicates!.length) }}
          </p>

          <div class="flex items-center gap-3 text-[13px]">
            <span class="font-semibold text-text" aria-live="polite">{{ t('iptv.bouquetPanel.ticked', { n: number(ticked.size), total: number(list.channels.length) }) }}</span>
            <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2" @click="ticked = new Set(list.channels.map((c) => c.id))">{{ t('iptv.bouquetPanel.all') }}</button>
            <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2" @click="ticked = new Set()">{{ t('iptv.bouquetPanel.none') }}</button>
          </div>
          <ul class="mt-2 max-h-64 overflow-y-auto rounded-sm border border-line-soft" :aria-label="t('iptv.bouquetPanel.channels')">
            <li v-for="c in list.channels" :key="c.id" class="border-b border-line-soft last:border-b-0">
              <label class="flex cursor-pointer items-center gap-2 px-2 py-1.5 text-[13.5px] hover:bg-tile-2">
                <input type="checkbox" class="h-4 w-4 shrink-0" :checked="ticked.has(c.id)" @change="toggle(c.id)" />
                <span class="min-w-0 grow truncate text-text">{{ c.name }}</span>
                <span class="shrink-0 truncate text-[12px] text-faint">{{ [c.group, c.radio ? t('channels.iptv.radio') : ''].filter(Boolean).join(' · ') }}</span>
                <span
                  v-if="probe[c.id] && probe[c.id] !== 'unchecked' && probe[c.id] !== 'unknown'"
                  class="shrink-0 rounded-sm border px-1 text-[11px]"
                  :class="probe[c.id] === 'ok' ? 'border-ok text-ok' : 'border-warn text-warn'"
                  data-test="panel-probe-badge"
                >{{ t(`channels.iptv.test.result.${probe[c.id]}`) }}</span>
              </label>
            </li>
          </ul>

          <!-- stream test, guide twins and guide source for the ticked channels -->
          <div v-if="ticked.size > 0" class="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-[13px]" data-test="panel-test">
            <button type="button" class="rounded-sm border border-line px-3 py-1.5 text-[13.5px] text-text hover:bg-tile-2 disabled:opacity-50" :disabled="testing || busy" @click="runTest">
              {{ testing ? t('channels.iptv.test.running', { done: number(testDone), total: number(testTotal) }) : t('channels.iptv.test.button') }}
            </button>
            <button v-if="testing" type="button" class="rounded-sm px-2 py-1 text-muted hover:bg-tile-2" @click="stopTest = true">{{ t('channels.iptv.test.stop') }}</button>
            <span v-if="!testing && probeCounts.tested > 0" class="text-muted" role="status">{{ t('channels.iptv.test.summary', { ok: number(probeCounts.ok), bad: number(probeCounts.bad) }, probeCounts.bad) }}</span>
            <button v-if="!testing && probeCounts.bad > 0" type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2" data-test="panel-untick-bad" @click="untickBad">{{ t('channels.iptv.test.untick') }}</button>
            <span v-if="probeCounts.tested === 0 && !testing" class="text-[12px] text-faint">{{ t('channels.iptv.test.hint') }}</span>
          </div>
          <IptvGuidePicker v-if="ticked.size > 0" v-model="twinPicks" class="mt-3" :token="list.token" :channels="list.channels" :ids="ids" />
          <IptvGuideSources v-if="ticked.size > 0" class="mt-3" :token="list.token" :ids="ids" :total="list.channels.length" />

          <form class="mt-4 flex flex-col gap-3" @submit.prevent="review">
            <fieldset class="flex flex-col gap-1 text-[13.5px]">
              <legend class="mb-1 text-[13px] text-faint">{{ t('channels.iptv.target') }}</legend>
              <label class="flex items-center gap-2"><input v-model="mode" type="radio" value="new" /> {{ t('channels.iptv.newBouquet') }}</label>
              <label class="flex items-center gap-2"><input v-model="mode" type="radio" value="existing" :disabled="bouquets.length === 0" /> {{ t('channels.iptv.existingBouquet') }}</label>
            </fieldset>
            <template v-if="mode === 'new'">
              <label class="flex flex-col gap-0.5 text-[13px]">
                <span class="text-faint">{{ t('channels.iptv.name') }}</span>
                <input v-model="name" type="text" maxlength="60" class="w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" data-test="panel-name" />
              </label>
              <label class="flex flex-col gap-0.5 text-[13px]">
                <span class="text-faint">{{ t('channels.iptv.kind') }}</span>
                <select v-model="kind" class="rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text">
                  <option value="tv">{{ t('channels.kind.tv') }}</option>
                  <option value="radio">{{ t('channels.kind.radio') }}</option>
                </select>
              </label>
            </template>
            <label v-else class="flex flex-col gap-0.5 text-[13px]">
              <span class="text-faint">{{ t('channels.iptv.bouquet') }}</span>
              <select v-model="existing" class="rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text">
                <option v-for="b in bouquets" :key="b.ref" :value="b.ref">{{ b.name }} ({{ t(`channels.kind.${b.kind}`) }})</option>
              </select>
            </label>
            <p v-if="mixedKinds" class="text-[12.5px] text-warn" role="status">{{ t('channels.iptv.mixedKinds') }}</p>
            <p v-if="list.folderId" class="text-[12.5px] text-faint" data-test="panel-link-note">{{ t('iptv.bouquetPanel.linkNote') }}</p>
            <label v-if="haveLogos" class="flex items-start gap-2 text-[13.5px]">
              <input v-model="logos" type="checkbox" class="mt-0.5 h-4 w-4 shrink-0" />
              <span>{{ t('channels.iptv.logos.option') }}<span class="block text-[12px] text-faint">{{ t('channels.iptv.logos.hint') }}</span></span>
            </label>
            <div class="flex flex-wrap items-center gap-3">
              <button type="submit" class="btn-primary" :disabled="!canReview" data-test="panel-review">{{ busy ? t('common.loading') : t('channels.iptv.review') }}</button>
              <p v-if="ticked.size === 0" class="text-[12.5px] text-faint">{{ t('channels.iptv.pickFirst') }}</p>
              <p v-else-if="mode === 'new' && !name.trim()" class="text-[12.5px] text-faint">{{ t('channels.iptv.nameFirst') }}</p>
              <p v-else-if="clash" class="text-[12.5px] text-warn" role="status">{{ t('channels.iptv.nameTaken') }}</p>
            </div>
            <p v-if="error" class="text-[13px] text-warn" role="alert">{{ error }}</p>
          </form>
        </template>

        <PlanPreview v-else :plan="result.plan" :confirm-label="t('channels.iptv.confirm')" :busy="busy" :error="error" @confirm="apply" @cancel="cancelReview">
          <div class="max-h-[40vh] overflow-y-auto" data-test="plan-changes">
            <p v-for="(c, n) in result.plan.changes" :key="n">{{ describeChange(c) }}</p>
          </div>
          <p v-if="result.logos && result.logos.count > 0" class="mt-2 text-[12.5px] text-muted">{{ t('channels.iptv.logos.preview', { n: number(result.logos.count), hosts: (result.logos.hosts ?? []).join(', ') }, result.logos.count) }}</p>
          <p v-if="twinCount > 0" class="mt-2 text-[12.5px] text-muted">{{ t('channels.iptv.guide.summary', { n: number(twinCount) }, twinCount) }}</p>
          <p v-if="(result.skipped?.length ?? 0) > 0" class="mt-2 text-[12.5px] text-muted">{{ t('channels.iptv.leftOut', { n: number(result.skipped.length) }, result.skipped.length) }}</p>
          <p class="mt-2 text-[12.5px] text-faint">{{ t('channels.iptv.backupNote') }}</p>
          <p v-if="planUntil" class="mt-1 text-[12.5px] text-faint">{{ t('channels.iptv.planValid', { time: planUntil }) }}</p>
        </PlanPreview>
      </template>
    </div>
  </aside>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import Icon from '@/components/Icon.vue'
import PlanPreview from '@/components/PlanPreview.vue'
import IptvGuidePicker from '@/components/channels/IptvGuidePicker.vue'
import IptvGuideSources from '@/components/channels/IptvGuideSources.vue'
import { useChannelChange } from '@/components/channels/useChannelChange'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { usePlanError } from '@/composables/usePlanError'
import { formatMoment } from '@/lib/format'
import { bouquetNameClash, kindOf } from '@/lib/iptvBouquet'
import type { ChannelBouquet, IptvFolderList, IptvPlanResult, IptvProbe, IptvTwin } from '@/api/types'

const props = defineProps<{ list: IptvFolderList; folderName: string; bouquets: ChannelBouquet[]; editor: boolean }>()
const emit = defineEmits<{ close: []; reread: []; done: [] }>()
const { t, n: formatNumber, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const { planErrorMessage } = usePlanError()
const { describeChange } = useChannelChange()

const number = (v: number) => formatNumber(v)

const closeEl = ref<HTMLElement | null>(null)
const ticked = ref(new Set(props.list.channels.map((c) => c.id)))
const mode = ref<'new' | 'existing'>('new')
const name = ref(props.folderName)
const kind = ref<'tv' | 'radio'>(kindOf(props.list.channels))
const existing = ref(props.bouquets[0]?.ref ?? '')
const logos = ref(true)
const busy = ref(false)
const error = ref('')
const gone = ref(false)
const result = ref<IptvPlanResult | null>(null)
const saved = ref('')
const twinPicks = ref<Record<number, IptvTwin>>({})
const probe = ref<Record<number, IptvProbe>>({})
const testing = ref(false)
const stopTest = ref(false)
const testDone = ref(0)
const testTotal = ref(0)

const toggle = (id: number) => {
  const s = new Set(ticked.value)
  if (s.has(id)) s.delete(id)
  else s.add(id)
  ticked.value = s
}
const ids = computed(() => [...ticked.value].sort((a, b) => a - b))
const mixedKinds = computed(() => {
  const r = props.list.channels.filter((c) => ticked.value.has(c.id) && c.radio).length
  return r > 0 && r < ticked.value.size
})
const twinCount = computed(() => ids.value.filter((id) => twinPicks.value[id]).length)
const BAD: IptvProbe[] = ['gone', 'unreachable', 'error']
const probeCounts = computed(() => {
  let tested = 0
  let ok = 0
  let bad = 0
  for (const id of ids.value) {
    const r = probe.value[id]
    if (!r || r === 'unchecked' || r === 'unknown') continue
    tested++
    if (r === 'ok') ok++
    else if (BAD.includes(r)) bad++
  }
  return { tested, ok, bad }
})
const haveLogos = computed(() => props.list.channels.some((c) => ticked.value.has(c.id) && c.hasLogo))
const clash = computed(() => mode.value === 'new' && bouquetNameClash(props.bouquets, name.value, kind.value))
const canReview = computed(() => !busy.value && props.editor && ticked.value.size > 0 && (mode.value === 'new' ? !!name.value.trim() && !clash.value : !!existing.value))
const planUntil = computed(() => (result.value?.plan.expiresAt ? formatMoment(new Date(result.value.plan.expiresAt), 'time', locale.value, timeZone.value) : ''))

const TEST_BATCH = 25

// Opens the ticked streams for a moment, a batch at a time so it can be stopped.
async function runTest() {
  const all = ids.value
  testing.value = true
  stopTest.value = false
  testDone.value = 0
  testTotal.value = all.length
  error.value = ''
  try {
    for (let i = 0; i < all.length && !stopTest.value; i += TEST_BATCH) {
      const res = await api.channels.testIptv(props.list.token, all.slice(i, i + TEST_BATCH))
      const next = { ...probe.value }
      for (const r of res.results) next[r.id] = r.result
      probe.value = next
      testDone.value = Math.min(all.length, i + TEST_BATCH)
    }
  } catch (err) {
    if (err instanceof ApiError && err.code === 'iptv_session_gone') gone.value = true
    else error.value = planErrorMessage(err)
  } finally {
    testing.value = false
  }
}

function untickBad() {
  const s = new Set(ticked.value)
  for (const id of ticked.value) if (BAD.includes(probe.value[id])) s.delete(id)
  ticked.value = s
}

function cancelReview() {
  result.value = null
  error.value = ''
}

async function review() {
  if (!canReview.value) return
  busy.value = true
  error.value = ''
  try {
    const twins = ids.value.filter((id) => twinPicks.value[id]).map((id) => ({ id, service: twinPicks.value[id].ref }))
    const base = { token: props.list.token, ids: ids.value, logos: logos.value && haveLogos.value, ...(twins.length > 0 ? { twins } : {}) }
    result.value = await api.channels.planIptv(mode.value === 'new' ? { ...base, newName: name.value.trim(), kind: kind.value } : { ...base, bouquet: existing.value })
  } catch (err) {
    if (err instanceof ApiError && err.code === 'iptv_session_gone') gone.value = true
    else error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function apply() {
  const r = result.value
  if (!r) return
  busy.value = true
  error.value = ''
  try {
    await api.plans.apply(r.plan.id)
    const added = r.plan.changes.filter((c) => c.type === 'channel.add').length
    // a new bouquet is shown under the name the box gives it ("Kids (TV)")
    const made = r.plan.changes.find((c) => c.type === 'bouquet.create')?.after as { name?: string } | undefined
    const target = mode.value === 'new' ? (made?.name ?? name.value.trim()) : (props.bouquets.find((b) => b.ref === existing.value)?.name ?? '')
    saved.value = t('channels.iptv.saved', { n: number(added), bouquet: target }, added)
    result.value = null
    emit('done')
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

// The focus goes in with the panel and back to what opened it.
let opener: HTMLElement | null = null
onMounted(async () => {
  opener = document.activeElement instanceof HTMLElement ? document.activeElement : null
  await nextTick()
  closeEl.value?.focus()
})
onBeforeUnmount(() => {
  if (opener && document.contains(opener)) opener.focus()
})
</script>
