<!--
  Manage sources (docs/IPTV_REWORK.md §5): where sources are set up. The list
  of every source, Live TV and Radio apart, Netcast's unfolded, problems in
  red, hidden ones marked; beside it (on a narrow screen instead of it) the
  chosen source with Settings · Programme · Channels. Place, shown and who
  sees it are the page's own settings and are kept at once (nothing on the box
  changes, a switch undoes it); the address, the login and Remove change what
  a source is, so Remove asks first and says what goes, and a change in
  Netcast's file is a plan with a preview. A login is never shown.
-->
<template>
  <div class="fixed inset-y-0 end-0 z-30 flex w-[56rem] max-w-full flex-col border-s border-line bg-side shadow-lg" role="dialog" :aria-label="t('iptv.manage.title')" @keydown.esc.prevent.stop="onEsc">
    <div class="flex items-center gap-3 border-b border-line px-4 py-3">
      <button v-if="chosen" type="button" class="hidden shrink-0 rounded-sm px-2 py-1 text-[13.5px] text-accent hover:bg-tile-2 below-md:block" @click="chosen = ''">‹ {{ t('iptv.manage.list') }}</button>
      <h2 class="min-w-0 grow text-[16px] font-semibold text-text">{{ t('iptv.manage.title') }}</h2>
      <button type="button" class="shrink-0 rounded-sm px-2.5 py-1.5 text-[13.5px] text-accent hover:bg-tile-2" data-test="manage-add" @click="emit('add')">{{ t('iptv.sources.add') }}</button>
      <button ref="closeEl" type="button" class="shrink-0 rounded-sm p-1.5 text-muted hover:bg-tile-2" :aria-label="t('iptv.detail.close')" @click="emit('close')"><Icon name="close" :size="16" /></button>
    </div>

    <p v-if="loading" class="px-4 py-3 text-[13.5px] text-muted">{{ t('common.loading') }}</p>
    <p v-else-if="failed" class="px-4 py-3 text-[13.5px] text-muted"><ErrorText /></p>
    <div v-else class="flex min-h-0 grow below-md:flex-col">
      <!-- the list -->
      <nav class="w-72 shrink-0 overflow-y-auto border-e border-line p-2 below-md:w-auto below-md:border-e-0" :class="chosen ? 'below-md:hidden' : ''" :aria-label="t('iptv.manage.list')">
        <template v-for="g in groups" :key="g.id">
          <h3 class="px-2 pb-1 pt-2 text-[11.5px] font-semibold uppercase tracking-wide text-faint">{{ t(`iptv.manage.group_${g.id}`) }}</h3>
          <ul class="mb-1">
            <li v-for="s in g.rows" :key="s.ref">
              <button type="button" class="flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-start text-[14px]" :class="chosen === s.ref ? 'bg-tile-2 text-text' : 'text-muted hover:bg-tile'" :aria-current="chosen === s.ref ? 'true' : undefined" data-test="manage-row" @click="choose(s.ref)">
                <span class="h-2 w-2 shrink-0 rounded-full" :class="problems[s.id] ? 'bg-onair' : s.hidden ? 'bg-faint' : 'bg-ok'" aria-hidden="true" />
                <span class="min-w-0 grow">
                  <span class="block truncate" :class="problems[s.id] ? 'text-onair' : ''">{{ s.name }}</span>
                  <span class="block truncate text-[12px] text-faint">{{ kindLabel(s) }}<template v-if="counts[s.id] !== undefined"> · {{ t('iptv.manage.channels', { n: number(counts[s.id]!) }, counts[s.id]!) }}</template><template v-if="s.hidden"> · {{ t('iptv.manage.hiddenMark') }}</template></span>
                </span>
              </button>
            </li>
          </ul>
        </template>
        <details v-if="unavailable.length > 0" class="px-2 pt-2 text-[12.5px] text-muted">
          <summary class="cursor-pointer">{{ t('iptv.manage.unavailable', { n: unavailable.length }) }}</summary>
          <ul class="mt-1 space-y-0.5">
            <li v-for="s in unavailable" :key="s.ref"><span class="text-text">{{ s.name }}</span> — {{ t(s.state === 'waiting' ? 'netcast.reasonWaiting' : 'netcast.reasonUnsupported') }}</li>
          </ul>
        </details>
      </nav>

      <!-- the chosen source -->
      <section class="min-w-0 grow overflow-y-auto p-4" :class="chosen ? '' : 'below-md:hidden'" :aria-label="current?.name ?? t('iptv.manage.pick')">
        <p v-if="!current" class="text-[13.5px] text-muted">{{ t('iptv.manage.pick') }}</p>
        <template v-else>
          <h3 class="text-[16px] font-semibold text-text">{{ current.name }}</h3>
          <p class="text-[12.5px] text-faint">{{ kindLabel(current) }}<template v-if="current.host"> · {{ current.host }}</template><template v-if="current.hasLogin"> · {{ t('iptv.providers.withLogin') }}</template></p>
          <p v-if="problems[current.id]" class="mt-2 rounded-sm border border-onair px-3 py-2 text-[13px] text-onair" role="alert">{{ problems[current.id] }}</p>

          <div class="mt-3 flex border-b border-line" role="tablist" :aria-label="t('iptv.manage.tabs')">
            <button v-for="x in TABS" :id="`manage-tab-${x}`" :key="x" type="button" role="tab" class="px-3 py-1.5 text-[14px]" :class="tab === x ? 'border-b-2 border-accent font-semibold text-text' : 'text-muted hover:text-text'" :aria-selected="tab === x" :aria-controls="`manage-panel-${x}`" :tabindex="tab === x ? 0 : -1" @click="tab = x" @keydown.right.prevent="tab = TABS[(TABS.indexOf(tab) + 1) % TABS.length]" @keydown.left.prevent="tab = TABS[(TABS.indexOf(tab) + TABS.length - 1) % TABS.length]">{{ t(`iptv.manage.tab_${x}`) }}</button>
          </div>

          <!-- Settings -->
          <div v-if="tab === 'settings'" id="manage-panel-settings" role="tabpanel" aria-labelledby="manage-tab-settings" class="mt-3 flex flex-col gap-4">
            <p v-if="saveError" class="text-[13px] text-warn" role="alert">{{ saveError }}</p>

            <!-- name and address -->
            <form v-if="current.kind !== 'netcast'" class="flex flex-col gap-2" @submit.prevent="saveProvider">
              <label class="flex flex-col gap-0.5 text-[13px]">
                <span class="text-faint">{{ t('iptv.providers.name') }}</span>
                <input v-model="edit.name" type="text" maxlength="80" autocomplete="off" class="w-full max-w-md rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" />
              </label>
              <p v-if="provider" class="truncate text-[12.5px] text-faint">{{ provider.address }}</p>
              <div v-if="current.kind === 'file'" class="flex flex-col gap-1 text-[13px]" data-test="file-replace">
                <span class="font-semibold text-text">{{ t('iptv.manage.fileTitle') }}</span>
                <span class="text-[12.5px] text-faint">{{ t('iptv.manage.fileHint') }}</span>
                <div>
                  <input ref="replaceInput" type="file" class="sr-only" accept=".m3u,.m3u8,.gz,text/plain,audio/x-mpegurl,application/vnd.apple.mpegurl" tabindex="-1" :aria-label="t('iptv.manage.fileReplace')" @change="replaceFile" />
                  <button type="button" class="rounded-sm border border-line px-3 py-1.5 text-[13.5px] text-text hover:bg-tile-2 disabled:opacity-50" :disabled="busy" data-test="file-replace-choose" @click="replaceInput?.click()">{{ t('iptv.manage.fileReplace') }}</button>
                </div>
              </div>
              <label v-else-if="current.kind === 'playlist'" class="flex flex-col gap-0.5 text-[13px]">
                <span class="text-faint">{{ t('iptv.providers.address') }} · {{ t('iptv.providers.keepAddress') }}</span>
                <input v-model="edit.url" type="url" inputmode="url" autocomplete="off" spellcheck="false" placeholder="https://" class="w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" />
              </label>
              <template v-else>
                <label class="flex flex-col gap-0.5 text-[13px]"><span class="text-faint">{{ t('iptv.providers.host') }} · {{ t('iptv.providers.keepField') }}</span><input v-model="edit.host" type="url" autocomplete="off" spellcheck="false" placeholder="http://" class="w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" /></label>
                <label class="flex flex-col gap-0.5 text-[13px]"><span class="text-faint">{{ t('iptv.providers.username') }} · {{ t('iptv.providers.keepField') }}</span><input v-model="edit.username" type="text" autocomplete="off" spellcheck="false" class="w-full max-w-md rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" /></label>
                <label class="flex flex-col gap-0.5 text-[13px]"><span class="text-faint">{{ t('iptv.providers.password') }} · {{ t('iptv.providers.keepPassword') }}</span><input v-model="edit.password" type="password" autocomplete="new-password" class="w-full max-w-md rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" /></label>
                <label class="flex items-start gap-2 text-[13px]"><input v-model="edit.xmltv" type="checkbox" class="mt-0.5" /><span>{{ t('iptv.providers.xmltv') }}<span class="block text-[12.5px] text-faint">{{ t('iptv.providers.xmltvHint') }}</span></span></label>
              </template>
              <div class="flex flex-wrap items-center gap-2">
                <button type="submit" class="btn-primary" :disabled="busy || !dirty" data-test="save-provider">{{ busy ? t('iptv.providers.saving') : t('iptv.providers.save') }}</button>
                <button type="button" class="rounded-sm border border-line px-3 py-1.5 text-[13.5px] text-text hover:bg-tile-2 disabled:opacity-50" :disabled="busy" data-test="check-provider" @click="checkProvider">{{ t('iptv.providers.check') }}</button>
                <span v-if="note" class="text-[13px] text-muted" role="status">{{ note }}</span>
              </div>
            </form>
            <template v-else>
              <p class="text-[13px] text-muted">{{ t('iptv.manage.netcastNote') }}</p>
              <form v-if="netcastEntry" class="flex flex-col gap-2" @submit.prevent="planNetcastChange('update')">
                <label class="flex flex-col gap-0.5 text-[13px]"><span class="text-faint">{{ t('iptv.providers.name') }}</span><input v-model="edit.name" type="text" maxlength="80" class="w-full max-w-md rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" /></label>
                <label class="flex flex-col gap-0.5 text-[13px]"><span class="text-faint">{{ t('channels.netcast.newAddress') }}</span><input v-model="edit.url" type="url" autocomplete="off" spellcheck="false" placeholder="https://" class="w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" /></label>
                <div><button type="submit" class="btn-primary" :disabled="busy || (!edit.url.trim() && edit.name.trim() === current.name)" data-test="netcast-review">{{ t('channels.netcast.review') }}</button></div>
              </form>
              <p v-else-if="netcastReadOnly" class="text-[12.5px] text-faint">{{ t('channels.netcast.readOnly') }}</p>
            </template>

            <PlanPreview v-if="plan" :plan="plan" :confirm-label="t('channels.netcast.confirm')" :busy="busy" :error="saveError" :danger="planAction === 'remove'" @confirm="applyPlan" @cancel="plan = null">
              <p>{{ t(planAction === 'remove' ? 'iptv.manage.netcastRemovePlan' : 'iptv.manage.netcastChangePlan', { name: current.name }) }}</p>
              <p class="mt-1 text-[12.5px] text-muted">{{ t('channels.netcast.backupNote') }}</p>
            </PlanPreview>

            <!-- place, shown, who sees it -->
            <fieldset class="flex flex-col gap-2">
              <legend class="mb-1 text-[13px] font-semibold text-text">{{ t('iptv.manage.place') }}</legend>
              <div class="flex items-center gap-2">
                <button type="button" class="rounded-sm border border-line px-2.5 py-1 text-[13.5px] hover:bg-tile-2 disabled:text-faint" :disabled="busy || index === 0" :aria-label="t('iptv.manage.up', { name: current.name })" data-test="place-up" @click="move(-1)">↑</button>
                <button type="button" class="rounded-sm border border-line px-2.5 py-1 text-[13.5px] hover:bg-tile-2 disabled:text-faint" :disabled="busy || index === order.length - 1" :aria-label="t('iptv.manage.down', { name: current.name })" data-test="place-down" @click="move(1)">↓</button>
                <span class="text-[12.5px] text-faint">{{ t('iptv.manage.placeOf', { n: index + 1, all: order.length }) }}</span>
              </div>
              <label class="flex items-start gap-2 text-[13.5px]">
                <input type="checkbox" class="mt-0.5" :checked="!current.hidden" :disabled="busy" data-test="show-nav" @change="setHidden(!($event.target as HTMLInputElement).checked)" />
                <span>{{ t('iptv.manage.show') }}<span class="block text-[12.5px] text-faint">{{ t('iptv.manage.showHint') }}</span></span>
              </label>
              <div class="flex flex-col gap-1 text-[13.5px]" role="group" :aria-label="t('iptv.manage.who')">
                <span class="text-[13px] text-text">{{ t('iptv.manage.who') }}</span>
                <label class="flex items-center gap-2"><input type="radio" name="who" :checked="forEveryone(current)" :disabled="busy" data-test="who-all" @change="setProfiles([])" /> {{ t('iptv.manage.whoAll') }}</label>
                <label class="flex items-center gap-2"><input type="radio" name="who" :checked="!forEveryone(current)" :disabled="busy || profiles.length === 0" @change="setProfiles(profiles.slice(0, 1).map((p) => p.id))" /> {{ t('iptv.manage.whoSome') }}</label>
                <ul v-if="!forEveryone(current)" class="ms-6 flex flex-wrap gap-x-4 gap-y-1">
                  <li v-for="p in profiles" :key="p.id"><label class="flex items-center gap-1.5"><input type="checkbox" :checked="current.profiles?.includes(p.id)" :disabled="busy || (current.profiles?.length === 1 && current.profiles[0] === p.id)" @change="toggleProfile(p.id, ($event.target as HTMLInputElement).checked)" /> {{ p.name }}</label></li>
                </ul>
              </div>
            </fieldset>

            <!-- remove -->
            <div class="border-t border-line pt-3">
              <template v-if="removing">
                <p class="text-[13.5px] text-text">{{ t('iptv.manage.removeAsk', { name: current.name }) }}</p>
                <ul class="mt-1 list-disc ps-5 text-[13px] text-muted">
                  <li v-for="k in current.kind === 'netcast' ? ['netcast'] : ['source', 'favourites', 'bouquets']" :key="k">{{ t(`iptv.manage.removeGoes_${k}`) }}</li>
                </ul>
                <div class="mt-2 flex gap-2">
                  <button type="button" class="rounded-sm border border-onair px-3 py-1.5 text-[13.5px] text-onair hover:bg-tile-2" :disabled="busy" data-test="remove-confirm" @click="remove">{{ current.kind === 'netcast' ? t('iptv.manage.removeReview') : t('iptv.manage.removeYes') }}</button>
                  <button type="button" class="rounded-sm px-3 py-1.5 text-[13.5px] text-muted hover:bg-tile-2" @click="removing = false">{{ t('iptv.providers.cancel') }}</button>
                </div>
              </template>
              <button v-else-if="current.kind !== 'netcast' || netcastEntry" type="button" class="rounded-sm px-3 py-1.5 text-[13.5px] text-muted hover:bg-tile-2" :disabled="busy" data-test="remove" @click="removing = true">{{ t('iptv.manage.remove') }}</button>
            </div>
          </div>

          <!-- Programme -->
          <div v-else-if="tab === 'programme'" id="manage-panel-programme" role="tabpanel" aria-labelledby="manage-tab-programme" class="mt-3">
            <p class="mb-2 text-[13px] text-muted">{{ current.kind === 'xtream' ? t('iptv.manage.programmeXtream') : t('iptv.manage.programmeHint') }}</p>
            <IptvSourceCoverage :key="current.id" :source-id="current.id" :read-list="readList" />
            <button type="button" class="mt-3 rounded-sm px-2 py-1 text-[13.5px] text-accent hover:bg-tile-2" @click="emit('guides')">{{ t('iptv.manage.toGuides') }}</button>
          </div>

          <!-- Channels -->
          <div v-else id="manage-panel-channels" role="tabpanel" aria-labelledby="manage-tab-channels" class="mt-3">
            <p v-if="previewBusy" class="text-[13.5px] text-muted">{{ t('common.loading') }}</p>
            <p v-else-if="preview.length === 0" class="text-[13.5px] text-muted">{{ t('iptv.manage.noChannels') }}</p>
            <template v-else>
              <p class="text-[13px] text-muted">{{ t('iptv.manage.channels', { n: number(counts[current.id] ?? preview.length) }, counts[current.id] ?? preview.length) }}</p>
              <ul class="mt-1 grid grid-cols-2 gap-x-4 below-sm:grid-cols-1">
                <li v-for="n in preview" :key="n" class="truncate text-[13.5px] text-text">{{ n }}</li>
              </ul>
            </template>
            <button type="button" class="btn-primary mt-3" :disabled="!openable(current)" data-test="open-all" @click="emit('open', current.id)">{{ t('iptv.manage.openAll') }}</button>
          </div>
        </template>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import ErrorText from '@/components/ErrorText.vue'
import Icon from '@/components/Icon.vue'
import PlanPreview from '@/components/PlanPreview.vue'
import IptvSourceCoverage from '@/components/channels/IptvSourceCoverage.vue'
import { usePlanError } from '@/composables/usePlanError'
import { forEveryone, isRadio, moveSource, openable, settingOf } from '@/lib/iptvSources'
import type { IptvList, IptvManagedSource, IptvProvider, NetcastFile, NetcastSource, Plan } from '@/api/types'

const TABS = ['settings', 'programme', 'channels'] as const
type Tab = (typeof TABS)[number]

const props = defineProps<{
  // The source to open at (its id), or none.
  initial?: string
  counts: Record<string, number | undefined>
  problems: Record<string, string>
  readList: (sid: string) => Promise<IptvList | undefined>
}>()
const emit = defineEmits<{ close: []; changed: []; open: [sid: string]; add: []; guides: [] }>()

const { t, n: formatNumber } = useI18n()
const { planErrorMessage } = usePlanError()
const number = (v: number) => formatNumber(v)

const loading = ref(true)
const failed = ref(false)
const busy = ref(false)
const saveError = ref('')
const note = ref('')
const sources = ref<IptvManagedSource[]>([])
const profiles = ref<{ id: number; name: string }[]>([])
const chosen = ref('')
const tab = ref<Tab>('settings')
const removing = ref(false)
const closeEl = ref<HTMLElement | null>(null)
const edit = reactive({ name: '', url: '', host: '', username: '', password: '', xmltv: false })

const current = computed(() => sources.value.find((s) => s.ref === chosen.value))
const order = computed(() => sources.value)
const index = computed(() => sources.value.findIndex((s) => s.ref === chosen.value))
const kindLabel = (s: IptvManagedSource) => t(`iptv.manage.kind_${s.kind === 'netcast' ? 'netcast' : s.kind}`)
const usable = computed(() => sources.value.filter(openable))
const unavailable = computed(() => sources.value.filter((s) => !openable(s)))
const groups = computed(() => {
  const tv = usable.value.filter((s) => !isRadio(s))
  const radio = usable.value.filter(isRadio)
  const out = [
    { id: 'tv', rows: tv },
    { id: 'radio', rows: radio },
  ]
  return out.filter((g) => g.rows.length > 0)
})

async function load() {
  try {
    const res = await api.netcast.sourceSettings()
    sources.value = res.sources
    profiles.value = res.profiles
    failed.value = false
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}

// --- the stored provider behind a source (name, address, login) ---------------------------

const provider = ref<IptvProvider | null>(null)
async function loadProvider() {
  provider.value = null
  const c = current.value
  if (!c || c.kind === 'netcast') return
  try {
    provider.value = (await api.channels.iptvProviders()).providers.find((p) => p.ref === c.ref) ?? null
  } catch {
    provider.value = null
  }
}
const dirty = computed(() => {
  const c = current.value
  if (!c) return false
  return edit.name.trim() !== c.name || !!edit.url.trim() || !!edit.host.trim() || !!edit.username.trim() || !!edit.password || (c.kind === 'xtream' && edit.xmltv !== (provider.value?.xmltv ?? false))
})

function choose(ref_: string) {
  chosen.value = ref_
}
watch(chosen, () => {
  tab.value = 'settings'
  removing.value = false
  plan.value = null
  saveError.value = ''
  note.value = ''
  const c = current.value
  Object.assign(edit, { name: c?.name ?? '', url: '', host: '', username: '', password: '', xmltv: false })
  void loadProvider().then(() => {
    edit.xmltv = provider.value?.xmltv ?? false
  })
  void loadNetcastEntry()
  void loadPreview()
})
watch(tab, (v) => {
  if (v === 'channels') void loadPreview()
})

async function saveProvider() {
  const c = current.value
  const p = provider.value
  if (!c || !p || p.id === undefined) return
  busy.value = true
  saveError.value = ''
  note.value = ''
  try {
    const body: { name?: string; url?: string; host?: string; username?: string; password?: string; xmltv?: boolean } = { name: edit.name.trim() }
    if (c.kind === 'xtream') {
      if (edit.host.trim()) body.host = edit.host.trim()
      if (edit.username.trim()) body.username = edit.username.trim()
      if (edit.password) body.password = edit.password
      body.xmltv = edit.xmltv
    } else if (edit.url.trim()) body.url = edit.url.trim()
    const res = await api.channels.editIptvProvider(p.id, body)
    note.value = t('iptv.providers.saved', { name: res.name })
    Object.assign(edit, { url: '', host: '', username: '', password: '' })
    await load()
    await loadProvider()
    emit('changed')
  } catch (err) {
    saveError.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}
// A source from a file: a newer file replaces the list (DreamHub's own copy; nothing on the box changes).
const replaceInput = ref<HTMLInputElement | null>(null)
async function replaceFile() {
  const p = provider.value
  const f = replaceInput.value?.files?.[0]
  if (!p || p.id === undefined || !f) return
  busy.value = true
  saveError.value = ''
  note.value = ''
  try {
    const res = await api.channels.replaceIptvFile(p.id, f)
    note.value = t('iptv.manage.fileReplaced', { n: formatNumber(res.channels ?? 0) }, res.channels ?? 0)
    await load()
    emit('changed')
  } catch (err) {
    saveError.value = planErrorMessage(err)
  } finally {
    busy.value = false
    if (replaceInput.value) replaceInput.value.value = ''
  }
}
async function checkProvider() {
  const p = provider.value
  if (!p || p.id === undefined) return
  busy.value = true
  saveError.value = ''
  note.value = ''
  try {
    const res = await api.channels.checkIptvProvider(p.id)
    note.value = t('iptv.providers.checkOk', { n: formatNumber(res.channels) }, res.channels)
  } catch (err) {
    saveError.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

// --- Netcast's file: a change is a plan -------------------------------------------------------

const netcastFiles = ref<NetcastFile[]>([])
const netcastReadOnly = ref(false)
const netcastEntry = ref<{ file: NetcastFile; source: NetcastSource } | null>(null)
const plan = ref<Plan | null>(null)
const planAction = ref<'update' | 'remove'>('update')
async function loadNetcastEntry() {
  netcastEntry.value = null
  const c = current.value
  if (!c || c.kind !== 'netcast') return
  try {
    const data = await api.channels.netcastSources()
    netcastFiles.value = data.files
    netcastReadOnly.value = !data.writable
    const id = c.id
    for (const f of data.files) {
      const s = f.kind === 'server' ? f.sources.find((x) => x.id === id) : undefined
      if (s && data.writable) netcastEntry.value = { file: f, source: s }
    }
  } catch {
    netcastReadOnly.value = false
  }
}
async function planNetcastChange(action: 'update' | 'remove') {
  const e = netcastEntry.value
  if (!e) return
  busy.value = true
  saveError.value = ''
  try {
    plan.value = (
      await api.channels.planNetcast({
        action,
        kind: 'server',
        file: e.file.name,
        id: e.source.id,
        name: action === 'remove' ? e.source.name : edit.name.trim(),
        ...(action === 'update' ? { address: edit.url.trim(), mediaType: e.source.mediaType, desc: e.source.desc } : {}),
      })
    ).plan
    planAction.value = action
    removing.value = false
  } catch (err) {
    saveError.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}
async function applyPlan() {
  const p = plan.value
  if (!p) return
  busy.value = true
  saveError.value = ''
  try {
    await api.plans.apply(p.id)
    plan.value = null
    note.value = t('channels.netcast.saved')
    if (planAction.value === 'remove') chosen.value = ''
    await load()
    emit('changed')
  } catch (err) {
    saveError.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

// --- the page's own switches ---------------------------------------------------------------------

async function keep(next: IptvManagedSource[]) {
  busy.value = true
  saveError.value = ''
  const before = sources.value
  sources.value = next
  try {
    await api.netcast.saveSourceSettings(next.map(settingOf))
    emit('changed')
  } catch (err) {
    sources.value = before
    saveError.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}
const move = (by: -1 | 1) => keep(moveSource(sources.value, chosen.value, by))
const setHidden = (hidden: boolean) => keep(sources.value.map((s) => (s.ref === chosen.value ? { ...s, hidden: hidden || undefined } : s)))
const setProfiles = (ids: number[]) => keep(sources.value.map((s) => (s.ref === chosen.value ? { ...s, profiles: ids } : s)))
function toggleProfile(id: number, on: boolean) {
  const have = current.value?.profiles ?? []
  void setProfiles(on ? [...have, id] : have.filter((x) => x !== id))
}

async function remove() {
  const c = current.value
  if (!c) return
  if (c.kind === 'netcast') return planNetcastChange('remove')
  const p = provider.value
  if (!p || p.id === undefined) return
  busy.value = true
  saveError.value = ''
  try {
    await api.channels.removeIptvProvider(p.id)
    removing.value = false
    chosen.value = ''
    await load()
    emit('changed')
  } catch (err) {
    saveError.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

// --- a look at the channels ---------------------------------------------------------------------

const preview = ref<string[]>([])
const previewBusy = ref(false)
async function loadPreview() {
  preview.value = []
  const c = current.value
  if (!c || tab.value !== 'channels' || !openable(c)) return
  previewBusy.value = true
  try {
    const l = await props.readList(c.id)
    preview.value = (l?.channels ?? []).filter((x) => !x.adult).slice(0, 12).map((x) => x.name)
  } finally {
    previewBusy.value = false
  }
}

function onEsc() {
  if (plan.value) plan.value = null
  else if (removing.value) removing.value = false
  else emit('close')
}

onMounted(async () => {
  await load()
  const first = sources.value.find((s) => s.id === props.initial)
  if (first) chosen.value = first.ref
  await nextTick()
  closeEl.value?.focus()
})
</script>
