<!--
  The side sheet of one channel (docs/CHANNEL_PROGRESS.md, R2): from the right on a desktop, from
  below on a phone. It replaces the panel that used to open under the row. Tapping a name opens
  it: chips, play on the TV, the bouquets it is in, its picture, its name and place, the stream
  (internet entries only), parental control, the technical details (folded) and, for an
  internet entry, "Open in IPTV". Nothing is written here: a name, a place and a removal go
  into the editor's draft, and stream and parental control open the editor's own dialogs (each
  a plan with a backup), so the sheet closes first.
-->
<template>
  <div class="fixed inset-0 z-30 flex justify-end below-md:items-end" data-test="side-sheet-backdrop" @click.self="emit('close')">
    <div
      class="flex h-full w-[26rem] max-w-full flex-col border-s border-line bg-side shadow-lg below-md:h-auto below-md:max-h-[88vh] below-md:w-full below-md:rounded-t-lg below-md:border-s-0 below-md:border-t"
      role="dialog"
      aria-modal="true"
      :aria-label="t('channels.sheet.title', { name: row.name })"
      ref="dialogEl"
      data-test="side-sheet"
      @keydown.esc.prevent.stop="emit('close')"
      @keydown.tab="trapTab"
    >
      <div class="flex items-start gap-3 border-b border-line px-4 py-3">
        <span class="flex w-11 shrink-0 justify-center pt-0.5"><ChannelLogo source="channels" :service-reference="row.ref" :service-name="row.name" :height="26" /></span>
        <div class="min-w-0 grow">
          <h2 class="truncate text-[16px] font-semibold text-text">{{ row.name }}</h2>
          <p class="mt-1 flex flex-wrap items-center gap-1.5" data-test="sheet-chips">
            <span v-if="row.quality && row.quality !== 'sd'" class="rounded-sm bg-tile-2 px-1 text-[11px] uppercase text-muted">{{ row.quality }}</span>
            <StreamBadge :stream="row.stream" :source="row.source" :vavoo="row.vavoo" />
            <AccessBadges :pay="row.pay" :locked="row.locked" />
            <span v-if="!row.stream" class="text-[12px] text-faint">{{ t('channels.sheet.tuner') }}</span>
          </p>
        </div>
        <button ref="closeEl" type="button" class="shrink-0 rounded-sm p-1.5 text-muted hover:bg-tile-2" :aria-label="t('channels.sheet.close')" data-test="sheet-close" @click="emit('close')"><Icon name="close" :size="16" /></button>
      </div>

      <div class="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 py-3 text-[13.5px]">
        <section>
          <button type="button" class="btn-secondary" :disabled="playing" data-test="sheet-play" @click="play">{{ t('channels.sheet.play') }}</button>
          <p v-if="playMsg" class="mt-1.5" :class="playFailed ? 'text-warn' : 'text-ok'" role="status">{{ playMsg }}</p>
        </section>

        <section data-test="sheet-bouquets">
          <h3 class="font-semibold text-text">{{ t('channels.sheet.inBouquets') }}</h3>
          <p class="mt-1 text-muted">{{ where === null ? t('common.loading') : where.length ? where.join(', ') : t('channels.sheet.nowhere') }}</p>
        </section>

        <section v-if="row.ref">
          <h3 class="font-semibold text-text">{{ t('channels.sheet.picture') }}</h3>
          <button type="button" class="mt-1 flex items-center gap-2 rounded-sm border border-line px-3 py-1.5 hover:bg-tile-2" :aria-expanded="pictureOpen" data-test="sheet-picture" @click="pictureOpen = !pictureOpen">
            <ChannelLogo source="channels" :service-reference="row.ref" :service-name="row.name" :height="20" />
            <span class="text-accent">{{ t('channels.sheet.pictureChange') }}</span>
          </button>
          <ChannelLogoPicker v-if="pictureOpen" class="mt-2" :channel="{ ref: row.ref, name: row.name }" @close="pictureOpen = false" @identity="emit('identity')" />
        </section>

        <section v-if="!readonly">
          <h3 class="font-semibold text-text">{{ t('channels.sheet.name') }}</h3>
          <form class="mt-1 flex items-end gap-1.5" @submit.prevent="emit('rename', newName.trim())">
            <input v-model="newName" type="text" maxlength="100" :aria-label="t('channels.edit.name')" class="min-w-0 flex-1 rounded-sm border border-line bg-field px-2 py-1.5 text-text" data-test="sheet-name" />
            <button type="submit" class="btn-secondary" :disabled="!newName.trim() || newName.trim() === row.name" data-test="sheet-rename">{{ t('channels.edit.rename') }}</button>
          </form>
        </section>

        <section v-if="!row.marker && !readonly">
          <h3 class="font-semibold text-text">{{ t('channels.sheet.place') }}</h3>
          <form class="mt-1 flex items-end gap-1.5" @submit.prevent="emit('number', target as number)">
            <input v-model.number="target" type="number" min="1" :max="count" inputmode="numeric" :placeholder="String(number)" :aria-label="t('channels.edit.toNumber')" class="w-24 rounded-sm border border-line bg-field px-2 py-1.5 text-text" data-test="sheet-number" />
            <button type="submit" class="btn-secondary" :disabled="!target" data-test="sheet-move">{{ t('channels.edit.move') }}</button>
          </form>
        </section>

        <!-- Only an internet entry has a stream of its own. -->
        <section v-if="!row.marker && row.ref" data-test="sheet-stream">
          <h3 class="font-semibold text-text">{{ t('channels.sheet.stream') }}</h3>
          <template v-if="row.stream === 'iptv'">
            <p v-if="row.vavoo" class="mt-1 text-muted" data-test="vavoo-note">{{ t('channels.stream.vavooOnTv') }}</p>
            <button type="button" class="btn-secondary mt-1.5" data-test="sheet-stream-edit" @click="emit('stream')">{{ t('channels.entry.editThis') }}</button>
          </template>
          <p v-else-if="row.stream === 'netcast'" class="mt-1 text-muted">{{ t('channels.entry.locked.netcast') }}</p>
          <p v-else class="mt-1 text-muted">{{ t('channels.sheet.noStream') }}</p>
        </section>

        <section v-if="!row.marker && row.ref">
          <h3 class="font-semibold text-text">{{ t('channels.sheet.parental') }}</h3>
          <button type="button" class="btn-secondary mt-1.5" data-test="sheet-lock" @click="emit('lock')">{{ t(row.locked ? 'channels.edit.unlockThis' : 'channels.edit.lockThis') }}</button>
        </section>

        <details v-if="!row.marker" class="rounded-sm border border-line-soft" data-test="sheet-tech" @toggle="techOpened">
          <summary class="cursor-pointer px-3 py-2 font-semibold text-text">{{ t('channels.sheet.technical') }}</summary>
          <dl class="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 px-3 pb-3 text-muted">
            <dt class="text-faint">{{ t('channels.sheet.techRef') }}</dt>
            <dd class="break-all text-text" data-test="tech-ref">{{ row.ref }}</dd>
            <dt class="text-faint">{{ t('channels.sheet.techType') }}</dt>
            <dd class="text-text" data-test="tech-type">{{ serviceType }}</dd>
            <template v-if="info?.provider">
              <dt class="text-faint">{{ t('channels.find.provider') }}</dt>
              <dd class="text-text">{{ info.provider }}</dd>
            </template>
            <template v-if="info?.satellite">
              <dt class="text-faint">{{ t('channels.find.satellite') }}</dt>
              <dd class="text-text">{{ satelliteLabel(info.satellite) }}</dd>
            </template>
            <template v-if="row.stream === 'iptv'">
              <dt class="text-faint">{{ t('channels.sheet.techAddress') }}</dt>
              <dd class="break-all text-text" data-test="tech-address">{{ address ?? t('common.loading') }}<template v-if="hasLogin"> · {{ t('channels.entry.hasLogin') }}</template></dd>
            </template>
          </dl>
        </details>

        <p v-if="readonly" class="mt-auto text-[12.5px] text-faint" data-test="sheet-readonly-note">{{ t('channels.sheet.readonlyNote') }}</p>
        <section class="flex flex-wrap items-center gap-2 border-t border-line-soft pt-3" :class="readonly ? '' : 'mt-auto'">
          <button v-if="row.stream === 'iptv'" type="button" class="btn-secondary" data-test="sheet-iptv" @click="openIptv">{{ t('channels.sheet.openIptv') }}</button>
          <button v-if="!readonly" type="button" class="ms-auto rounded-sm px-3 py-1.5 text-onair hover:bg-tile-2" data-test="sheet-remove" @click="emit('remove')">{{ t('channels.edit.remove') }}</button>
          <button v-else type="button" class="ms-auto btn-secondary" data-test="sheet-edit" @click="emit('edit')">{{ t('channels.sheet.editBouquet') }}</button>
        </section>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/Icon.vue'
import ChannelLogo from '@/components/guide/ChannelLogo.vue'
import ChannelLogoPicker from './ChannelLogoPicker.vue'
import StreamBadge from './StreamBadge.vue'
import AccessBadges from './AccessBadges.vue'
import { useSatelliteLabel } from '@/composables/useSatelliteLabel'
import { useFriendlyError } from '@/composables/useFriendlyError'
import { serviceKey } from '@/lib/serviceList'
import { api } from '@/api/client'
import type { ChannelInfo } from '@/api/types'
import type { DraftRow } from '@/lib/bouquetDraft'

// readonly: the sheet of the reading mode. Name, place and removal belong to the draft, so they are not here; what changes
// the bouquet (stream, parental control, an identity) asks the page to go into edit mode.
const props = defineProps<{ row: DraftRow; number: number; count: number; bouquetRef: string; readonly?: boolean }>()
const emit = defineEmits<{ close: []; rename: [name: string]; number: [n: number]; remove: []; stream: []; lock: []; identity: []; edit: [] }>()
const { t } = useI18n()
const router = useRouter()
const satelliteLabel = useSatelliteLabel()
const { friendly } = useFriendlyError()

const closeEl = ref<HTMLElement | null>(null)
const dialogEl = ref<HTMLElement | null>(null)
// A modal sheet keeps the keyboard inside: Tab wraps round, and Escape closes it wherever the focus is.
function trapTab(e: KeyboardEvent) {
  const nodes = [...(dialogEl.value?.querySelectorAll<HTMLElement>('button, a[href], input, select, textarea, summary, [tabindex]:not([tabindex="-1"])') ?? [])].filter((n) => !n.hasAttribute('disabled') && n.offsetParent !== null)
  if (!nodes.length) return
  const first = nodes[0]
  const last = nodes[nodes.length - 1]
  const at = document.activeElement
  if (e.shiftKey && (at === first || !dialogEl.value?.contains(at))) {
    e.preventDefault()
    last.focus()
  } else if (!e.shiftKey && (at === last || !dialogEl.value?.contains(at))) {
    e.preventDefault()
    first.focus()
  }
}
function escAnywhere(e: KeyboardEvent) {
  if (e.key === 'Escape') emit('close')
}
onMounted(() => {
  closeEl.value?.focus()
  document.addEventListener('keydown', escAnywhere)
})
onBeforeUnmount(() => document.removeEventListener('keydown', escAnywhere))

const newName = ref(props.row.name)
const target = ref<number | null>(null)
const pictureOpen = ref(false)

// --- on the TV ---------------------------------------------------------------------
const playing = ref(false)
const playMsg = ref('')
const playFailed = ref(false)
async function play() {
  playing.value = true
  playMsg.value = ''
  try {
    await api.control.zap(props.row.ref)
    playFailed.value = false
    playMsg.value = t('channels.stream.playing', { name: props.row.name })
  } catch (err) {
    playFailed.value = true
    playMsg.value = friendly(err).text
  } finally {
    playing.value = false
  }
}

// --- where it is, and what the box says about it -----------------------------------------
const info = ref<ChannelInfo | null>(null)
const where = ref<string[] | null>(null)
onMounted(async () => {
  if (!props.row.ref || props.row.marker) {
    where.value = []
    return
  }
  try {
    const key = serviceKey(props.row.ref)
    info.value = (await api.channels.all()).channels.find((c) => serviceKey(c.ref) === key) ?? null
    where.value = info.value?.bouquets ?? []
  } catch {
    where.value = []
  }
})

// --- technical details (folded) -------------------------------------------------------
const address = ref<string | null>(null)
const hasLogin = ref(false)
const typeNo = ref<number | null>(null)
const serviceType = computed(() => {
  if (!props.row.stream) return t('channels.sheet.techDvb') as string // a channel of a tuner: the type of its reference is the box's own
  const n = typeNo.value ?? Number(props.row.ref.split(':')[0])
  return t(`channels.entry.types.${n}`, String(n)) as string
})
async function techOpened(e: Event) {
  if (!(e.target as HTMLDetailsElement).open || props.row.stream !== 'iptv' || address.value !== null) return
  try {
    const i = (await api.channels.entryInfo([{ bouquet: props.bouquetRef, ref: props.row.ref }])).entries[0]
    address.value = i?.address ?? '–'
    hasLogin.value = !!i?.hasLogin
    if (i?.type) typeNo.value = i.type
  } catch {
    address.value = '–'
  }
}

function openIptv() {
  void router.push({ path: '/iptv', query: { q: props.row.name } })
}
</script>
