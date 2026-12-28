<!--
  The channel sheet for an internet entry of the box's channel list
  (docs/IPTV_REWORK.md §4, "Channel list"): the entry is looked up in the
  sources (the stream it plays), that source's list is read for the sheet's
  token, and the same sheet as on the IPTV page opens — Play, Programme,
  Properties — without the star, the folder and "Make a bouquet…", which are
  the IPTV page's own. An entry no readable source holds says so, with the
  one thing that still works: play it on the TV.
-->
<template>
  <IptvChannelDetail
    v-if="row"
    :row="row"
    limited
    :favourite="false"
    :playing="false"
    :busy="busy"
    :can-play="canPlay"
    :can-manage="canManage"
    @close="emit('close')"
    @play="play"
    @bouquet-changed="emit('changed')"
  />
  <div
    v-else
    class="fixed inset-y-0 end-0 z-30 flex w-[26rem] max-w-full flex-col border-s border-line bg-side shadow-lg"
    role="dialog"
    :aria-label="t('iptv.detail.title', { name: entry.name })"
    @keydown.esc.prevent.stop="emit('close')"
  >
    <div class="flex items-start gap-3 border-b border-line px-4 py-3">
      <h2 class="min-w-0 grow truncate text-[16px] font-semibold text-text">{{ entry.name }}</h2>
      <button ref="closeEl" type="button" class="shrink-0 rounded-sm p-1.5 text-muted hover:bg-tile-2" :aria-label="t('iptv.detail.close')" :title="t('iptv.detail.close')" @click="emit('close')"><Icon name="close" :size="16" /></button>
    </div>
    <div class="px-4 py-3">
      <p v-if="!failed" class="text-[13.5px] text-muted" role="status">{{ t('iptv.detail.loading') }}</p>
      <template v-else>
        <!-- A Vavoo entry is made by hand on purpose and is played by the box through its proxy: no source holds it, and that is not a warning. -->
        <p v-if="entry.vavoo" class="text-[13.5px] text-muted" data-test="vavoo-note" role="status">{{ t('channels.stream.vavooOnTv') }}</p>
        <p v-else class="text-[13.5px] text-warn" role="alert">{{ failed }}</p>
        <button v-if="canPlay" type="button" class="mt-3 rounded-sm border border-line px-3 py-1.5 text-[14px] hover:bg-tile-2 disabled:opacity-60" :disabled="busy" @click="playEntry">{{ t('iptv.detail.play') }}</button>
        <p v-if="playError" class="mt-2 text-[13px] text-warn" role="alert">{{ playError }}</p>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/Icon.vue'
import IptvChannelDetail from '@/components/channels/IptvChannelDetail.vue'
import type { NetcastRow } from '@/components/channels/NetcastTile.vue'
import { ApiError, api } from '@/api/client'
import { useAuth } from '@/composables/useAuth'
import { usePlanError } from '@/composables/usePlanError'

const props = defineProps<{ entry: { ref: string; name: string; vavoo?: boolean } }>()
// message: what playing said, for the page's status line.
const emit = defineEmits<{ close: []; changed: []; message: [text: string, failed: boolean] }>()

const { t } = useI18n()
const { can } = useAuth()
const { planErrorMessage } = usePlanError()
const canPlay = computed(() => can('control'))
const canManage = computed(() => can('channels.manage'))

const row = ref<NetcastRow | null>(null)
const failed = ref('')
const busy = ref(false)
const playError = ref('')
const closeEl = ref<HTMLButtonElement | null>(null)

onMounted(async () => {
  try {
    const found = await api.netcast.findChannel(props.entry.ref)
    const sources = await api.netcast.sources()
    const source = sources.sources.find((s) => s.ref === found.provider)
    if (!source) throw new ApiError(404, 'iptv_entry_gone', '')
    const list = await api.netcast.read(source.id)
    const c = list.channels.find((x) => x.ref === found.channel)
    if (!c) throw new ApiError(404, 'iptv_entry_gone', '')
    row.value = { key: `${source.id}:${c.id}`, sid: source.id, provider: found.provider, source: source.name, token: list.token, c }
  } catch (err) {
    failed.value = err instanceof ApiError && err.code === 'iptv_entry_gone' ? t('channels.stream.noSource') : planErrorMessage(err)
    await nextTick()
    closeEl.value?.focus()
  }
})

// The sheet's own Play: the stream of the source the entry was found in.
async function play() {
  const r = row.value
  if (!r?.c.ref) return
  busy.value = true
  try {
    await api.netcast.playStream(r.provider, r.c.ref)
    emit('message', t('channels.stream.playing', { name: r.c.name }), false)
  } catch (err) {
    emit('message', planErrorMessage(err), true)
  } finally {
    busy.value = false
  }
}

// An entry no source holds: the box plays it as it is.
async function playEntry() {
  busy.value = true
  playError.value = ''
  try {
    await api.control.zap(props.entry.ref)
  } catch (err) {
    playError.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}
</script>
