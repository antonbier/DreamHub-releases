<!--
  "Change order" of a folder (docs/IPTV_REWORK.md §4): drag a line, or use the
  arrows, or sort A–Z or by the channel number the lists give. The folder's order is the order of the bouquet made from
  it. Every change is kept at once (it is the profile's own order, not a change
  on the box); "Done" ends it.
-->
<template>
  <div class="mb-3 rounded-sm border border-line bg-tile p-2" data-test="folder-order">
    <div class="mb-2 flex flex-wrap items-center gap-2 text-[13px]">
      <span class="text-muted">{{ t(coarsePointer ? 'iptv.order.hintTouch' : 'iptv.order.hint') }}</span>
      <button type="button" class="ms-auto rounded-sm border border-line px-2.5 py-1 hover:bg-tile-2" :disabled="busy" data-test="order-az" @click="sortAz">{{ t('iptv.order.az') }}</button>
      <button type="button" class="rounded-sm border border-line px-2.5 py-1 hover:bg-tile-2 disabled:opacity-40" :disabled="busy || !list.some((i) => i.number)" :title="list.some((i) => i.number) ? undefined : t('iptv.order.noNumbers')" data-test="order-number" @click="sortNumber">{{ t('iptv.order.number') }}</button>
      <button type="button" class="btn-primary px-3 py-1" data-test="order-done" @click="emit('done')">{{ t('iptv.order.done') }}</button>
    </div>
    <p v-if="error" class="mb-1 text-[12.5px] text-warn" role="alert">{{ error }}</p>
    <ol class="divide-y divide-line-soft rounded-sm border border-line-soft bg-bg" :aria-label="t('iptv.order.list', { name })">
      <li
        v-for="(it, i) in list"
        :key="it.provider + '\0' + it.channel"
        class="flex items-center gap-2 px-2 py-1.5 text-[13.5px]"
        :class="over === i ? 'bg-tile-2' : ''"
        draggable="true"
        @dragstart="dragFrom = i"
        @dragend="dragFrom = -1; over = -1"
        @dragover.prevent="over = i"
        @drop.prevent="dropOn(i)"
      >
        <span class="w-7 shrink-0 text-end text-[12px] text-faint">{{ number(i + 1) }}</span>
        <span class="min-w-0 grow truncate text-text">{{ it.name }}</span>
        <span v-if="it.number" class="shrink-0 text-[12px] tabular-nums text-faint" :title="t('iptv.order.numberOf', { n: it.number })">{{ number(it.number) }}</span>
        <span v-if="it.source" class="shrink-0 truncate text-[12px] text-faint below-sm:hidden">{{ it.source }}</span>
        <button type="button" class="rounded-sm p-1.5 text-muted hover:bg-tile-2 disabled:opacity-30" :disabled="i === 0 || busy" :aria-label="t('iptv.order.earlier', { name: it.name })" :title="t('iptv.order.earlier', { name: it.name })" @click="move(i, -1)">‹</button>
        <button type="button" class="rounded-sm p-1.5 text-muted hover:bg-tile-2 disabled:opacity-30" :disabled="i === list.length - 1 || busy" :aria-label="t('iptv.order.later', { name: it.name })" :title="t('iptv.order.later', { name: it.name })" @click="move(i, 1)">›</button>
      </li>
    </ol>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { usePlanError } from '@/composables/usePlanError'
import { byChannelNumber } from '@/lib/iptvChannels'

export interface OrderItem {
  provider: string
  channel: string
  name: string
  source?: string
  // The channel number its list gives (tvg-chno), if any.
  number?: number
}

const props = defineProps<{ folderId: number; name: string; items: OrderItem[] }>()
const emit = defineEmits<{ done: []; saved: [] }>()
const { t, n: formatNumber, locale } = useI18n()
const { planErrorMessage } = usePlanError()

const number = (v: number) => formatNumber(v)
const coarsePointer = typeof window !== 'undefined' && !!window.matchMedia?.('(pointer: coarse)').matches

const list = ref<OrderItem[]>([...props.items])
const busy = ref(false)
const error = ref('')
const dragFrom = ref(-1)
const over = ref(-1)

async function save() {
  busy.value = true
  error.value = ''
  try {
    await api.netcast.orderChannels(props.folderId, list.value.map(({ provider, channel }) => ({ provider, channel })))
    emit('saved')
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

function put(from: number, to: number) {
  if (from === to || from < 0 || to < 0 || to >= list.value.length) return
  const next = [...list.value]
  const [moved] = next.splice(from, 1)
  next.splice(to, 0, moved)
  list.value = next
  void save()
}
const move = (i: number, by: number) => put(i, i + by)
function dropOn(i: number) {
  put(dragFrom.value, i)
  dragFrom.value = over.value = -1
}
function sortNumber() {
  list.value = byChannelNumber(list.value, (i) => i.number)
  void save()
}
function sortAz() {
  const collator = new Intl.Collator(locale.value, { sensitivity: 'base', numeric: true })
  list.value = [...list.value].sort((a, b) => collator.compare(a.name, b.name))
  void save()
}
</script>
