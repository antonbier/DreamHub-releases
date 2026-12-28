<!--
  + Add source (docs/IPTV_REWORK.md §5): "What do you have?" — a list (an
  address, or a file in a GitHub repository), an account (Xtream), a device
  on the network (Tvheadend, HDHomeRun, SAT>IP) or something Netcast already
  knows, or a single stream made by hand (name, address, group; "Advanced": the
  type and the guide of a channel of the box, with the reference that will be
  stored shown live). The address or account is read once before it is kept, and the answer
  says how many channels it has. A list can also go into Netcast's file on the
  box ("also in Netcast"): that is a plan with a preview of its own, after the
  source is kept. A login is kept by the backend and never shown again.
-->
<template>
  <div class="fixed inset-0 z-40 grid place-items-center bg-black/50 p-4" @mousedown.self="emit('close')">
    <div ref="box" class="max-h-full w-full max-w-xl overflow-y-auto rounded-sm border border-line bg-side p-4 shadow-lg" role="dialog" aria-modal="true" aria-labelledby="iptv-add-title" @keydown.esc.prevent.stop="back">
      <div class="flex items-start gap-3">
        <h2 id="iptv-add-title" class="min-w-0 grow text-[16px] font-semibold text-text">{{ intent ? t(`iptv.add.intent_${intent}`) : t('iptv.add.title') }}</h2>
        <button type="button" class="shrink-0 rounded-sm p-1.5 text-muted hover:bg-tile-2" :aria-label="t('iptv.add.close')" @click="emit('close')"><Icon name="close" :size="16" /></button>
      </div>

      <!-- the added source, and what is left to do -->
      <div v-if="done" class="mt-3" role="status">
        <p class="rounded-sm border border-ok bg-tile px-3 py-2 text-[13.5px] text-text">{{ done }}</p>
        <PlanPreview v-if="plan" class="mt-3" :plan="plan" :confirm-label="t('iptv.add.netcastConfirm')" :busy="busy" :error="error" @confirm="applyNetcast" @cancel="plan = null">
          <p>{{ t('iptv.add.netcastPlan', { name: addedName }) }}</p>
          <p class="mt-1 text-[12.5px] text-muted">{{ t('channels.netcast.backupNote') }}</p>
        </PlanPreview>
        <p v-else-if="error" class="mt-2 text-[13px] text-warn" role="alert">{{ error }}</p>
        <div v-if="streamRef" class="mt-3 text-[13px]" data-test="stream-saved">
          <p class="text-muted">{{ t('iptv.stream.next') }}</p>
          <code class="mt-1 block break-all rounded-sm bg-tile px-2 py-1 text-[12.5px] text-text" data-test="stream-saved-ref">{{ streamRef }}</code>
        </div>
        <div class="mt-3 flex flex-wrap justify-end gap-2">
          <button v-if="streamRef" type="button" class="rounded-sm px-3 py-1.5 text-[13.5px] text-accent hover:bg-tile-2" data-test="stream-another" @click="another">{{ t('iptv.stream.another') }}</button>
          <button v-if="streamRef && router" type="button" class="rounded-sm border border-line px-3 py-1.5 text-[13.5px] text-text hover:bg-tile-2" data-test="stream-to-list" @click="toChannelList">{{ t('iptv.stream.toList') }}</button>
          <button type="button" class="btn-primary" @click="emit('close')">{{ t('iptv.add.done') }}</button>
        </div>
      </div>

      <!-- 1 · what do you have? -->
      <div v-else-if="!intent" class="mt-3">
        <ul class="grid grid-cols-2 gap-2 below-sm:grid-cols-1">
          <li v-for="i in intents" :key="i">
            <button type="button" class="flex h-full w-full flex-col items-start gap-0.5 rounded-sm border border-line bg-tile p-3 text-start hover:bg-tile-2" :data-test="`intent-${i}`" @click="choose(i)">
              <span class="text-[14.5px] font-semibold text-text">{{ t(`iptv.add.intent_${i}`) }}</span>
              <span class="text-[12.5px] text-muted">{{ t(`iptv.add.intentHint_${i}`) }}</span>
            </button>
          </li>
        </ul>
      </div>

      <!-- 2 · a single stream -->
      <form v-else-if="intent === 'stream'" class="mt-3 flex flex-col gap-2" data-test="stream-form" @submit.prevent="addStream">
        <label class="flex flex-col gap-0.5 text-[13px]">
          <span class="text-faint">{{ t('iptv.stream.name') }}</span>
          <input v-model="stream.name" type="text" maxlength="100" autocomplete="off" class="w-full max-w-md rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" data-test="stream-name" />
        </label>
        <label class="flex flex-col gap-0.5 text-[13px]">
          <span class="text-faint">{{ t('iptv.stream.address') }}</span>
          <input v-model="stream.url" type="text" inputmode="url" autocomplete="off" spellcheck="false" placeholder="rtsp://192.168.1.20/stream1" class="w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" data-test="stream-url" />
        </label>
        <label class="flex flex-col gap-0.5 text-[13px]">
          <span class="text-faint">{{ t('iptv.stream.group') }}</span>
          <input v-model="stream.group" type="text" maxlength="60" autocomplete="off" class="w-full max-w-md rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" data-test="stream-group" />
        </label>
        <details class="rounded-sm border border-line bg-tile p-3" data-test="stream-advanced">
          <summary class="cursor-pointer text-[13.5px] font-semibold text-text">{{ t('iptv.stream.advanced') }}</summary>
          <div class="mt-2 flex flex-col gap-2">
            <label class="flex flex-col gap-0.5 text-[13px]">
              <span class="text-faint">{{ t('iptv.stream.type') }}</span>
              <select v-model.number="stream.type" class="w-full max-w-md rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" data-test="stream-type">
                <option v-for="ty in streamTypes" :key="ty" :value="ty">{{ t(`iptv.stream.type_${ty}`) }}</option>
              </select>
            </label>
            <div class="flex flex-col gap-1 text-[13px]">
              <span class="text-faint">{{ t('iptv.stream.guide') }}</span>
              <div v-if="guide" class="flex flex-wrap items-center gap-2" data-test="stream-guide-chosen">
                <span class="text-text">{{ guide.name }}</span>
                <button type="button" class="rounded-sm px-2 py-1 text-muted hover:bg-tile-2" data-test="stream-guide-clear" @click="guide = null">{{ t('iptv.stream.guideClear') }}</button>
              </div>
              <template v-else>
                <input v-model="guideQuery" type="search" autocomplete="off" :placeholder="t('iptv.stream.guideSearch')" :aria-label="t('iptv.stream.guide')" class="w-full max-w-md rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" data-test="stream-guide-search" @input="searchGuide" />
                <ul v-if="guideHits.length" class="max-w-md divide-y divide-line-soft rounded-sm border border-line bg-field">
                  <li v-for="g in guideHits" :key="g.ref">
                    <button type="button" class="w-full px-2 py-1.5 text-start text-[13.5px] text-text hover:bg-tile-2" data-test="stream-guide-hit" @click="pickGuide(g)">{{ g.name }}</button>
                  </li>
                </ul>
                <p v-else-if="guideQuery.trim().length >= 2 && !guideBusy" class="text-[12.5px] text-faint">{{ t('iptv.stream.guideNone') }}</p>
              </template>
              <span class="text-[12.5px] text-faint">{{ t('iptv.stream.guideHint') }}</span>
            </div>
            <div class="flex flex-col gap-0.5 text-[13px]">
              <span class="text-faint">{{ t('iptv.stream.reference') }}</span>
              <code class="block break-all rounded-sm bg-field px-2 py-1.5 text-[12.5px] text-text" data-test="stream-reference">{{ reference }}</code>
            </div>
            <p class="text-[12.5px] text-faint">{{ t('iptv.stream.netcastNote') }}</p>
          </div>
        </details>
        <p class="text-[12.5px] text-faint">{{ t('iptv.stream.checkNote') }}</p>
        <p v-if="error" class="text-[13px] text-warn" role="alert">{{ error }}</p>
        <p v-if="!canStream" class="text-[12.5px] text-faint">{{ t('iptv.stream.need') }}</p>
        <div class="flex flex-wrap items-center gap-2">
          <button type="submit" class="btn-primary" :disabled="busy || !canStream" data-test="stream-save">{{ busy ? t('iptv.providers.adding') : t('iptv.stream.save') }}</button>
          <button type="button" class="rounded-sm px-3 py-1.5 text-[13.5px] text-muted hover:bg-tile-2" :disabled="busy" @click="back">{{ t('iptv.add.back') }}</button>
        </div>
      </form>

      <!-- 2 · a list, an account, a device -->
      <form v-else-if="intent !== 'netcast'" class="mt-3 flex flex-col gap-2" @submit.prevent="add">
        <label class="flex flex-col gap-0.5 text-[13px]">
          <span class="text-faint">{{ t('iptv.providers.name') }} · {{ t('iptv.providers.nameHint') }}</span>
          <input v-model="form.name" type="text" maxlength="80" autocomplete="off" class="w-full max-w-md rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" />
        </label>
        <template v-if="intent === 'device'">
          <div class="flex flex-wrap items-end gap-2 text-[13px]">
            <label class="flex flex-col gap-0.5">
              <span class="text-faint">{{ t('iptv.providers.preset') }}</span>
              <select v-model="preset" class="rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text">
                <option value="">{{ t('iptv.providers.presetNone') }}</option>
                <option v-for="k in presetKinds" :key="k" :value="k">{{ t(`iptv.providers.preset_${k}`) }}</option>
              </select>
            </label>
            <label v-if="preset" class="flex flex-col gap-0.5">
              <span class="text-faint">{{ t('iptv.providers.presetHost') }}</span>
              <input v-model="presetHost" type="text" autocomplete="off" spellcheck="false" class="w-64 max-w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" />
            </label>
          </div>
          <p class="text-[12.5px] text-faint">{{ preset ? t(`iptv.providers.presetHint_${preset}`) : t('iptv.providers.presetSatip') }}</p>
        </template>
        <template v-if="intent === 'list' || intent === 'device'">
          <label class="flex flex-col gap-0.5 text-[13px]">
            <span class="text-faint">{{ t('iptv.providers.address') }}</span>
            <input v-model="form.url" type="url" inputmode="url" autocomplete="off" spellcheck="false" placeholder="https://example.org/list.m3u" :disabled="!!file" class="w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" />
          </label>
          <p class="text-[12.5px] text-faint">{{ t('iptv.providers.playlistHint') }}</p>
          <IptvRepoPicker v-if="intent === 'list'" @pick="(u) => { form.url = u; clearFile() }" />
          <div v-if="intent === 'list'" class="flex flex-col gap-1 text-[13px]" data-test="file-pick">
            <span class="text-faint">{{ t('iptv.add.fileLabel') }}</span>
            <div class="flex flex-wrap items-center gap-2">
              <input ref="fileInput" type="file" class="sr-only" accept=".m3u,.m3u8,.gz,text/plain,audio/x-mpegurl,application/vnd.apple.mpegurl" tabindex="-1" :aria-label="t('iptv.add.fileLabel')" @change="pickFile" />
              <button type="button" class="rounded-sm border border-line px-3 py-1.5 text-[13.5px] text-text hover:bg-tile-2" :disabled="busy" data-test="file-choose" @click="fileInput?.click()">{{ t('iptv.add.fileChoose') }}</button>
              <template v-if="file">
                <span class="min-w-0 truncate text-text" data-test="file-name">{{ file.name }}</span>
                <button type="button" class="rounded-sm px-2 py-1 text-muted hover:bg-tile-2" @click="clearFile">{{ t('iptv.add.fileClear') }}</button>
              </template>
            </div>
            <span class="text-[12.5px] text-faint">{{ t('iptv.add.fileHint') }}</span>
          </div>
          <label v-if="intent === 'list' && netcastWritable && !file" class="flex items-start gap-2 text-[13px]">
            <input v-model="alsoNetcast" type="checkbox" class="mt-0.5" data-test="also-netcast" />
            <span>{{ t('iptv.add.alsoNetcast') }}<span class="block text-[12.5px] text-faint">{{ t('iptv.add.alsoNetcastHint') }}</span></span>
          </label>
        </template>
        <template v-else>
          <label class="flex flex-col gap-0.5 text-[13px]">
            <span class="text-faint">{{ t('iptv.providers.host') }}</span>
            <input v-model="form.host" type="url" inputmode="url" autocomplete="off" spellcheck="false" placeholder="http://" class="w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" />
          </label>
          <label class="flex flex-col gap-0.5 text-[13px]">
            <span class="text-faint">{{ t('iptv.providers.username') }}</span>
            <input v-model="form.username" type="text" autocomplete="off" spellcheck="false" class="w-full max-w-md rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" />
          </label>
          <label class="flex flex-col gap-0.5 text-[13px]">
            <span class="text-faint">{{ t('iptv.providers.password') }}</span>
            <input v-model="form.password" type="password" autocomplete="new-password" class="w-full max-w-md rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" />
          </label>
          <label class="flex items-start gap-2 text-[13px]">
            <input v-model="form.xmltv" type="checkbox" class="mt-0.5" />
            <span>{{ t('iptv.providers.xmltv') }}<span class="block text-[12.5px] text-faint">{{ t('iptv.providers.xmltvHint') }}</span></span>
          </label>
          <p class="text-[12.5px] text-faint">{{ t('iptv.providers.xtreamHint') }}</p>
        </template>
        <p v-if="error" class="text-[13px] text-warn" role="alert">{{ error }}</p>
        <p v-if="!canAdd" class="text-[12.5px] text-faint">{{ t(intent === 'account' ? 'iptv.add.needAccount' : 'iptv.add.needAddress') }}</p>
        <div class="flex flex-wrap items-center gap-2">
          <button type="submit" class="btn-primary" :disabled="busy || !canAdd" data-test="add-confirm">{{ busy ? t('iptv.providers.adding') : t('iptv.add.read') }}</button>
          <button type="button" class="rounded-sm px-3 py-1.5 text-[13.5px] text-muted hover:bg-tile-2" :disabled="busy" @click="back">{{ t('iptv.add.back') }}</button>
        </div>
      </form>

      <!-- 2 · something Netcast already knows -->
      <div v-else class="mt-3">
        <p class="text-[13.5px] text-muted">{{ t('iptv.add.netcastIntro') }}</p>
        <p v-if="loadingNetcast" class="mt-2 text-[13.5px] text-muted">{{ t('common.loading') }}</p>
        <p v-else-if="netcastSources.length === 0" class="mt-2 text-[13.5px] text-muted">{{ t('iptv.add.netcastNone') }}</p>
        <ul v-else class="mt-2 divide-y divide-line-soft rounded-sm border border-line bg-tile">
          <li v-for="s in netcastSources" :key="s.ref" class="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2">
            <span class="min-w-0 grow basis-40 truncate text-[14px] text-text">{{ s.name }}</span>
            <span class="text-[12.5px] text-faint">{{ t(s.hidden ? 'iptv.add.netcastHidden' : s.state === 'waiting' ? 'netcast.reasonWaiting' : 'netcast.reasonUnsupported') }}</span>
            <button v-if="s.hidden" type="button" class="rounded-sm px-2 py-1 text-[13px] text-accent hover:bg-tile-2" :disabled="busy" @click="showAgain(s)">{{ t('iptv.add.netcastShow') }}</button>
          </li>
        </ul>
        <p v-if="error" class="mt-2 text-[13px] text-warn" role="alert">{{ error }}</p>
        <div class="mt-3"><button type="button" class="rounded-sm px-3 py-1.5 text-[13.5px] text-muted hover:bg-tile-2" @click="back">{{ t('iptv.add.back') }}</button></div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, inject, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { routerKey } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import Icon from '@/components/Icon.vue'
import PlanPreview from '@/components/PlanPreview.vue'
import IptvRepoPicker from '@/components/channels/IptvRepoPicker.vue'
import { usePlanError } from '@/composables/usePlanError'
import { presetAddress, presetKinds, type PresetKind } from '@/lib/iptvPresets'
import { settingOf } from '@/lib/iptvSources'
import { streamReference, streamTypes, type StreamType } from '@/lib/streamRef'
import type { IptvManagedSource, IptvTwin, Plan } from '@/api/types'

type Intent = 'list' | 'account' | 'device' | 'netcast' | 'stream'

const props = defineProps<{ netcastInstalled: boolean }>()
const emit = defineEmits<{ close: []; added: [] }>()

const { t, n: formatNumber } = useI18n()
const { planErrorMessage } = usePlanError()
const router = inject(routerKey, null)

const intents = computed<Intent[]>(() => (props.netcastInstalled ? ['list', 'account', 'device', 'netcast', 'stream'] : ['list', 'account', 'device', 'stream']))
const intent = ref<Intent | null>(null)
const form = reactive({ name: '', url: '', host: '', username: '', password: '', xmltv: false })
const preset = ref<PresetKind | ''>('')
const presetHost = ref('')
const alsoNetcast = ref(false)
const netcastWritable = ref(false)
const busy = ref(false)
const error = ref('')
const done = ref('')
const addedName = ref('')
const plan = ref<Plan | null>(null)
const box = ref<HTMLElement | null>(null)

// A device preset only fills the address; the field stays editable and is what is sent.
watch([preset, presetHost], () => {
  if (preset.value) form.url = presetAddress(preset.value, presetHost.value)
})

// A list given as a file: the file is kept as a source of its own (no address to read it from).
const file = ref<File | null>(null)
const fileInput = ref<HTMLInputElement | null>(null)
function pickFile() {
  file.value = fileInput.value?.files?.[0] ?? null
  if (file.value) form.url = ''
}
function clearFile() {
  file.value = null
  if (fileInput.value) fileInput.value.value = ''
}

const canAdd = computed(() => (intent.value === 'account' ? !!(form.host.trim() && form.username.trim() && form.password) : !!form.url.trim() || (intent.value === 'list' && !!file.value)))

function choose(i: Intent) {
  intent.value = i
  error.value = ''
  clearFile()
  if (i === 'netcast') void loadNetcast()
  void nextTick(() => box.value?.querySelector<HTMLElement>('input, select, button[data-test]')?.focus())
}
// Escape steps back first, then closes.
function back() {
  error.value = ''
  if (done.value || !intent.value) emit('close')
  else intent.value = null
}

async function add() {
  busy.value = true
  error.value = ''
  try {
    const f = intent.value === 'list' ? file.value : null
    const p = f
      ? await api.channels.addIptvFileProvider(f, form.name.trim() || f.name.replace(/\.(m3u8?|gz)+$/i, ''))
      : await api.channels.addIptvProvider(
          intent.value === 'account'
            ? { kind: 'xtream', name: form.name.trim(), host: form.host.trim(), username: form.username.trim(), password: form.password, xmltv: form.xmltv }
            : { kind: 'playlist', name: form.name.trim(), url: form.url.trim() },
        )
    done.value = t('iptv.providers.added', { name: p.name, n: formatNumber(p.channels ?? 0) }, p.channels ?? 0)
    addedName.value = p.name
    emit('added')
    if (intent.value === 'list' && alsoNetcast.value && !f) await planInNetcast(p.name, form.url.trim())
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

// The source is kept; now Netcast's file gets it too, as a plan with a preview.
async function planInNetcast(name: string, address: string) {
  try {
    plan.value = (await api.channels.planNetcast({ action: 'add', kind: 'server', name, address, mediaType: 'playlist_live' })).plan
  } catch (err) {
    error.value = t('iptv.add.netcastFailed', { reason: planErrorMessage(err) })
  }
}
async function applyNetcast() {
  const p = plan.value
  if (!p) return
  busy.value = true
  error.value = ''
  try {
    await api.plans.apply(p.id)
    plan.value = null
    done.value = `${done.value} ${t('iptv.add.netcastDone')}`
    emit('added')
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

// A single stream (docs/PLAN_CHANNEL_LIST.md, B3): "My streams". The address is
// sent once, on Save; the backend asks it once and keeps it whatever it says.
const stream = reactive<{ name: string; url: string; group: string; type: StreamType }>({ name: '', url: '', group: '', type: 4097 })
const guide = ref<IptvTwin | null>(null)
const guideQuery = ref('')
const guideHits = ref<IptvTwin[]>([])
const guideBusy = ref(false)
const streamRef = ref('')
const reference = computed(() => streamReference(stream.type, guide.value?.ref ?? '', stream.url.trim(), stream.name.trim()))
const canStream = computed(() => !!stream.name.trim() && !!stream.url.trim())

let guideTimer: ReturnType<typeof setTimeout> | undefined
function searchGuide() {
  clearTimeout(guideTimer)
  guideHits.value = []
  if (guideQuery.value.trim().length < 2) return
  guideTimer = setTimeout(async () => {
    guideBusy.value = true
    try {
      guideHits.value = (await api.channels.searchIptvTwins(guideQuery.value.trim())).results
    } catch {
      guideHits.value = []
    } finally {
      guideBusy.value = false
    }
  }, 250)
}
function pickGuide(g: IptvTwin) {
  guide.value = g
  guideQuery.value = ''
  guideHits.value = []
}
async function addStream() {
  busy.value = true
  error.value = ''
  try {
    const res = await api.channels.addIptvStream({
      source: t('iptv.stream.sourceName'),
      name: stream.name.trim(),
      url: stream.url.trim(),
      group: stream.group.trim() || undefined,
      type: stream.type,
      guide: guide.value?.ref,
    })
    done.value = t('iptv.stream.saved', { name: stream.name.trim(), source: res.provider.name, n: formatNumber(res.streams) }, res.streams) + (res.check === 'gone' || res.check === 'unreachable' || res.check === 'login' ? ' ' + t(`iptv.stream.check_${res.check}`) : '')
    streamRef.value = res.reference
    emit('added')
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}
function another() {
  done.value = ''
  streamRef.value = ''
  Object.assign(stream, { name: '', url: '', group: '', type: 4097 })
  guide.value = null
  error.value = ''
}
function toChannelList() {
  emit('close')
  void router?.push('/channels')
}

// Netcast's own sources that are not on the page: switched off here, or not downloaded by Netcast yet.
const netcastSources = ref<IptvManagedSource[]>([])
const loadingNetcast = ref(false)
let all: IptvManagedSource[] = []
async function loadNetcast() {
  loadingNetcast.value = true
  try {
    const res = await api.netcast.sourceSettings()
    all = res.sources
    netcastSources.value = all.filter((s) => s.kind === 'netcast' && (s.hidden || s.state === 'waiting'))
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    loadingNetcast.value = false
  }
}
async function showAgain(s: IptvManagedSource) {
  busy.value = true
  error.value = ''
  try {
    await api.netcast.saveSourceSettings(all.map((x) => (x.ref === s.ref ? { ...settingOf(x), hidden: undefined } : settingOf(x))))
    emit('added')
    await loadNetcast()
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

onMounted(async () => {
  void nextTick(() => box.value?.querySelector<HTMLElement>('button[data-test]')?.focus())
  if (!props.netcastInstalled) return
  try {
    netcastWritable.value = (await api.channels.netcastSources()).writable
  } catch {
    netcastWritable.value = false
  }
})
</script>
