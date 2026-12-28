<!--
  Sources & programme (docs/IPTV_REWORK.md §5): the side sheet behind the
  button above the list. Two state cards — do the sources work, how much of a
  source has a programme — then the guide files (Netcast's, with Refresh) and
  "+ Add guide file" (the suggested list, an address, a GitHub repository, and
  into Netcast's file when the box allows), and "Manage all sources →". It
  changes nothing by itself; every write behind it has its own preview. Below
  them the lists remembered by address before bouquets were linked on the page
  itself ("Compare again"), when there are any.
-->
<template>
  <div ref="root" class="fixed inset-y-0 end-0 z-30 flex w-[30rem] max-w-full flex-col border-s border-line bg-side shadow-lg" role="dialog" :aria-label="t('iptv.sourcesSheet.title')">
    <div class="flex items-center gap-3 border-b border-line px-4 py-3">
      <h2 class="min-w-0 grow text-[16px] font-semibold text-text">{{ t('iptv.sourcesSheet.title') }}</h2>
      <button ref="closeEl" type="button" class="shrink-0 rounded-sm p-1.5 text-muted hover:bg-tile-2" :aria-label="t('iptv.detail.close')" @click="emit('close')"><Icon name="close" :size="16" /></button>
    </div>
    <div class="grow overflow-y-auto p-4">
      <!-- card: sources -->
      <section class="rounded-sm border border-line bg-tile p-3" aria-labelledby="sheet-sources">
        <h3 id="sheet-sources" class="text-[14px] font-semibold text-text">{{ t('iptv.sourcesSheet.sources') }}</h3>
        <p class="mt-0.5 text-[20px] font-semibold" :class="problems.length > 0 ? 'text-warn' : 'text-text'" data-test="sources-card">{{ t(unopened > 0 ? 'iptv.sourcesSheet.workKnown' : 'iptv.sourcesSheet.work', { have: number(working), all: number(total) }) }}</p>
        <ul v-if="problems.length > 0" class="mt-2 flex flex-col gap-1.5">
          <li v-for="p in problems" :key="p.id" class="flex flex-wrap items-baseline gap-x-3 gap-y-1 text-[13px]">
            <span class="text-warn" role="alert">{{ p.name }}</span>
            <span class="min-w-0 break-words text-muted">{{ p.message }}</span>
            <span class="ms-auto flex gap-1">
              <button type="button" class="rounded-sm border border-line px-2 py-0.5 hover:bg-tile-2" @click="emit('retry', p.id)">{{ t('common.retry') }}</button>
              <button v-if="canManage" type="button" class="rounded-sm border border-line px-2 py-0.5 hover:bg-tile-2" @click="emit('manage', p.id)">{{ t('iptv.sources.settings') }}</button>
            </span>
          </li>
        </ul>
        <p v-else class="mt-1 text-[12.5px] text-muted" data-test="sources-hint">{{ unopened > 0 ? t('iptv.sourcesSheet.workHintUnopened', { n: number(unopened) }, unopened) : t('iptv.sourcesSheet.workHint') }}</p>
        <button v-if="canManage" type="button" class="mt-2 rounded-sm px-2 py-1 text-[13.5px] text-accent hover:bg-tile-2" data-test="manage-all" @click="emit('manage')">{{ t('iptv.sourcesSheet.manageAll') }}</button>
      </section>

      <!-- card: programme -->
      <section class="mt-3 rounded-sm border border-line bg-tile p-3" aria-labelledby="sheet-programme">
        <h3 id="sheet-programme" class="text-[14px] font-semibold text-text">{{ t('iptv.sourcesSheet.programme') }}</h3>
        <p class="mt-0.5 text-[12.5px] text-muted">{{ t('iptv.sourcesSheet.programmeHint') }}</p>
        <label class="mt-2 flex flex-col gap-0.5 text-[13px]">
          <span class="text-faint">{{ t('iptv.sourcesSheet.pickSource') }}</span>
          <select v-model="picked" class="max-w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text">
            <option v-for="s in sources" :key="s.id" :value="s.id">{{ s.name }}</option>
          </select>
        </label>
        <IptvSourceCoverage v-if="picked" :key="picked" class="mt-2" :source-id="picked" :read-list="readList" />
      </section>

      <!-- guide files -->
      <section class="mt-3 rounded-sm border border-line bg-tile p-3" aria-labelledby="sheet-files">
        <div class="flex flex-wrap items-center gap-2">
          <h3 id="sheet-files" class="min-w-0 grow text-[14px] font-semibold text-text">{{ t('iptv.sourcesSheet.files') }}</h3>
          <button type="button" class="rounded-sm border border-line px-2.5 py-1 text-[13px] text-text hover:bg-tile-2 disabled:opacity-50" :disabled="refreshing" data-test="refresh-guides" @click="refreshGuides">{{ refreshing ? t('iptv.sourcesSheet.refreshing') : t('iptv.sourcesSheet.refresh') }}</button>
        </div>
        <p v-if="refreshNote" class="mt-1 text-[12.5px] text-muted" role="status">{{ refreshNote }}</p>
        <p v-if="files === null" class="mt-1 text-[13px] text-muted">{{ t('common.loading') }}</p>
        <p v-else-if="files.length === 0" class="mt-1 text-[13px] text-muted">{{ t('iptv.sourcesSheet.noFiles') }}</p>
        <ul v-else class="mt-1 divide-y divide-line-soft">
          <li v-for="f in files" :key="f.id ?? f.name" class="py-1.5">
            <span class="text-[14px] text-text">{{ f.name }}</span>
            <span v-if="f.address" class="block truncate text-[12.5px] text-faint">{{ f.address }}</span>
          </li>
        </ul>
        <div class="mt-3"><IptvGuideSources :open="addOpen" /></div>
      </section>

      <!-- bouquets remembered by address before the page linked them itself; only when there are some -->
      <section v-if="canManage" class="mt-3 empty:hidden" data-test="remembered">
        <IptvSources quiet :editor="true" />
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import Icon from '@/components/Icon.vue'
import IptvGuideSources from '@/components/channels/IptvGuideSources.vue'
import IptvSources from '@/components/channels/IptvSources.vue'
import IptvSourceCoverage from '@/components/channels/IptvSourceCoverage.vue'
import { useFocusTrap } from '@/composables/useFocusTrap'
import { usePlanError } from '@/composables/usePlanError'
import type { IptvList, NetcastHubSource, NetcastSource } from '@/api/types'

const props = defineProps<{
  // The sources that can be opened, and what could not be read of them.
  sources: NetcastHubSource[]
  problems: { id: string; name: string; message: string }[]
  // The source "Programme…" was chosen for.
  focus?: string
  canManage: boolean
  readList: (sid: string) => Promise<IptvList | undefined>
}>()
const emit = defineEmits<{ close: []; retry: [sid: string]; manage: [sid?: string] }>()

const { t, n: formatNumber } = useI18n()
const { planErrorMessage } = usePlanError()
const number = (v: number) => formatNumber(v)

const total = computed(() => props.sources.length)
// Sources that were never opened (Netcast has not downloaded the list yet) have not
// shown anything either way: they count neither as working nor as broken.
const failing = (id: string) => props.problems.some((p) => p.id === id)
const unopened = computed(() => props.sources.filter((s) => s.state === 'fetch' && !failing(s.id)).length)
const working = computed(() => props.sources.filter((s) => !failing(s.id) && s.state !== 'fetch').length)
const picked = ref(props.focus && props.sources.some((s) => s.id === props.focus) ? props.focus : (props.sources[0]?.id ?? ''))
const addOpen = ref(false)
const closeEl = ref<HTMLElement | null>(null)
const root = ref<HTMLElement | null>(null)
// Escape and Tab stay in the sheet; closing hands focus back to the button that opened it (F-076).
useFocusTrap(root, { onEscape: () => emit('close') })
const opener = document.activeElement instanceof HTMLElement && document.activeElement !== document.body ? document.activeElement : null
onBeforeUnmount(() => opener?.focus())

// The guide files Netcast has set up: its epg sources, as the box's files say.
const files = ref<NetcastSource[] | null>(null)
const refreshing = ref(false)
const refreshNote = ref('')
async function refreshGuides() {
  refreshing.value = true
  refreshNote.value = ''
  try {
    const res = await api.netcast.refreshGuide()
    refreshNote.value = t(res.loading ? 'iptv.sourcesSheet.refreshStarted' : 'iptv.sourcesSheet.refreshed')
  } catch (err) {
    refreshNote.value = planErrorMessage(err)
  } finally {
    refreshing.value = false
  }
}

onMounted(async () => {
  void nextTick(() => closeEl.value?.focus())
  try {
    const data = await api.channels.netcastSources()
    files.value = data.files.filter((f) => f.kind === 'epg').flatMap((f) => f.sources)
  } catch {
    files.value = []
  }
})
</script>
