<!--
  What a folder says about the bouquet it was made into (docs/IPTV_REWORK.md
  §4): "in line", or what differs — and "Bring in line…", the comparison with
  a preview before the box changes, and "Forget the link", which leaves the
  bouquet as it is. The same note serves a whole source or one of its groups
  (`source`, in the list header). A folder that was never made into a bouquet
  shows nothing here. A source that is not open is not "removed": the line says it
  does not know and offers to open it.
-->
<template>
  <div v-if="link?.linked || loadFailed" class="mb-2 rounded-sm border border-line-soft bg-tile px-3 py-2 text-[13px]" data-test="folder-link">
    <!-- A failed status request is not "never linked": it says so and can be tried again; a link that was loaded stays (F-052). -->
    <p v-if="loadFailed" class="flex flex-wrap items-center gap-x-3 text-warn" role="status" data-test="folder-link-failed">
      <span>{{ link?.linked ? t('iptv.link.refreshFailed') : t('iptv.link.loadFailed') }}</span>
      <button type="button" class="rounded-sm px-2 py-0.5 text-accent hover:bg-tile-2" data-test="folder-link-retry" @click="load">{{ t('iptv.link.retry') }}</button>
    </p>
    <template v-if="link?.linked">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
      <p class="min-w-0 grow" :class="link.state === 'in_line' ? 'text-muted' : 'text-text'" role="status" data-test="folder-link-state">{{ statusText }}</p>
      <button v-if="link.state === 'unknown'" type="button" class="rounded-sm px-2 py-0.5 text-accent hover:bg-tile-2" :disabled="busy" @click="openSources">{{ t('iptv.link.openSources') }}</button>
      <button v-if="link.state === 'differs'" type="button" class="btn-primary px-3 py-0.5" :disabled="busy" data-test="bring-in-line" @click="compare">{{ comparing ? t('common.loading') : t('iptv.link.bring') }}</button>
      <template v-if="forgetting">
        <span class="text-text">{{ t(props.source ? 'iptv.link.forgetAskSource' : 'iptv.link.forgetAsk') }}</span>
        <button type="button" class="rounded-sm px-2 py-0.5 text-onair hover:bg-tile-2" :disabled="busy" data-test="forget-yes" @click="forget">{{ t('iptv.link.forgetYes') }}</button>
        <button type="button" class="rounded-sm px-2 py-0.5 text-muted hover:bg-tile-2" @click="forgetting = false">{{ t('plan.cancel') }}</button>
      </template>
      <button v-else type="button" class="rounded-sm px-2 py-0.5 text-muted hover:bg-tile-2" :disabled="busy" data-test="forget-link" @click="forgetting = true">{{ t('iptv.link.forget') }}</button>
    </div>
    <p v-if="error" class="mt-1 text-warn" role="alert">{{ error }}</p>
    <p v-if="saved" class="mt-1 text-ok" role="status">{{ saved }}</p>
    </template>

    <div v-if="open" class="mt-2 border-t border-line-soft pt-2" data-test="bring-panel">
      <template v-if="!plan">
        <section v-for="a in ACTIONS" :key="a" v-show="itemsOf(a).length > 0" class="mb-2">
          <h3 class="text-[13.5px] font-semibold text-text">{{ t(`channels.iptv.sources.action.${a}`) }} ({{ number(itemsOf(a).length) }})</h3>
          <p class="text-[12.5px] text-faint">{{ t(`channels.iptv.sources.hint.${a}`) }}</p>
          <ul class="mt-1 divide-y divide-line-soft rounded-sm border border-line bg-bg">
            <li v-for="it in itemsOf(a)" :key="it.id">
              <label class="flex cursor-pointer items-center gap-3 px-3 py-1.5 text-[13.5px] hover:bg-tile-2">
                <input type="checkbox" class="h-4 w-4 shrink-0" :checked="picked.has(it.id)" @change="toggle(it.id)" />
                <span class="min-w-0 grow truncate text-text">{{ it.oldName ?? it.name }}</span>
              </label>
            </li>
          </ul>
        </section>
        <label v-if="link?.reorder && !props.source" class="mb-2 flex cursor-pointer items-start gap-2 text-[13.5px]">
          <input v-model="applyOrder" type="checkbox" class="mt-0.5 h-4 w-4 shrink-0" data-test="bring-order" />
          <span>{{ t('iptv.link.applyOrder') }}<span class="block text-[12px] text-faint">{{ t('iptv.link.applyOrderHint') }}</span></span>
        </label>
        <div class="flex flex-wrap items-center gap-2">
          <button type="button" class="btn-primary" :disabled="busy || (picked.size === 0 && !orderOn)" data-test="bring-review" @click="review">{{ t('channels.iptv.sources.review') }}</button>
          <button type="button" class="rounded-sm px-3 py-1.5 text-muted hover:bg-tile-2" @click="close">{{ t('channels.iptv.sources.close') }}</button>
          <span class="ms-auto text-text" aria-live="polite">{{ t('channels.iptv.selected', { n: number(picked.size) }, picked.size) }}</span>
        </div>
      </template>
      <PlanPreview v-else :plan="plan" :confirm-label="t('channels.iptv.sources.confirm')" :busy="busy" :error="error" @confirm="apply" @cancel="plan = null">
        <div class="max-h-[40vh] overflow-y-auto" data-test="plan-changes">
          <p v-for="(c, n) in plan.changes" :key="n">{{ describeChange(c) }}</p>
        </div>
        <p class="mt-2 text-[12.5px] text-faint">{{ t('channels.iptv.backupNote') }}</p>
      </PlanPreview>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import PlanPreview from '@/components/PlanPreview.vue'
import { useChannelChange } from '@/components/channels/useChannelChange'
import { usePlanError } from '@/composables/usePlanError'
import type { IptvCompare, IptvCompareItem, IptvFolderLink, Plan } from '@/api/types'

const props = defineProps<{
  // What the bouquet was made from: a folder, or a source (group empty) or a group of it.
  folderId?: number
  source?: { provider: string; group?: string }
  // Opens the lists the folder's channels come from (the page knows how); true when it opened any.
  reopen: (providers: string[]) => Promise<boolean>
  // A number that changes whenever the folder or the bouquet may have changed.
  version?: number
}>()
const emit = defineEmits<{ changed: [] }>()
const { t, n: formatNumber } = useI18n()
const { planErrorMessage } = usePlanError()
const { describeChange } = useChannelChange()

const ACTIONS = ['update', 'gone', 'new'] as const
const number = (v: number) => formatNumber(v)

const link = ref<IptvFolderLink | null>(null)
const busy = ref(false)
const comparing = ref(false)
const forgetting = ref(false)
const error = ref('')
const saved = ref('')
const open = ref<IptvCompare | null>(null)
const picked = ref(new Set<number>())
const plan = ref<Plan | null>(null)
const applyOrder = ref(true)
const orderOn = computed(() => !!link.value?.reorder && applyOrder.value)

const statusText = computed(() => {
  const l = link.value
  if (!l) return ''
  const name = l.bouquet ?? ''
  switch (l.state) {
    case 'in_line':
      return t('iptv.link.inLine', { name })
    case 'differs': {
      const parts = [
        l.new > 0 ? t('iptv.link.new', { n: number(l.new) }, l.new) : '',
        l.removed > 0 ? t('iptv.link.removed', { n: number(l.removed) }, l.removed) : '',
        l.changed > 0 ? t('iptv.link.changed', { n: number(l.changed) }, l.changed) : '',
        l.reorder ? t('iptv.link.order') : '',
      ].filter(Boolean)
      return t('iptv.link.differs', { name, changes: parts.join(', ') })
    }
    case 'unknown':
      return props.source ? t('iptv.link.unknownSource', { name }) : t('iptv.link.unknown', { name, n: number(l.missing?.length ?? 0) }, l.missing?.length ?? 0)
    case 'bouquet_gone':
      return t('iptv.link.gone', { name })
    default:
      return ''
  }
})

const itemsOf = (a: IptvCompareItem['action']) => open.value?.items.filter((i) => i.action === a) ?? []

const loadFailed = ref(false)
async function load() {
  try {
    link.value = await (props.source ? api.netcast.sourceBouquet(props.source.provider, props.source.group) : api.netcast.folderBouquet(props.folderId ?? 0))
    loadFailed.value = false
  } catch {
    // Not "never linked": keep what was loaded and say the status is not current.
    loadFailed.value = true
  }
}

function toggle(id: number) {
  const next = new Set(picked.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  picked.value = next
}

function close() {
  open.value = null
  plan.value = null
  error.value = ''
}

async function openSources() {
  busy.value = true
  try {
    await props.reopen(link.value?.missingProviders ?? [])
  } finally {
    busy.value = false
  }
  await load()
}

async function compare() {
  busy.value = comparing.value = true
  error.value = ''
  saved.value = ''
  try {
    const res = await (props.source ? api.netcast.compareSourceBouquet(props.source.provider, props.source.group) : api.netcast.compareFolderBouquet(props.folderId ?? 0))
    open.value = res
    plan.value = null
    // a changed address is the point of comparing: ticked; the rest is up to the person
    picked.value = new Set(res.items.filter((i) => i.action === 'update').map((i) => i.id))
    applyOrder.value = true
    if (res.items.length === 0 && !link.value?.reorder) {
      saved.value = t('iptv.link.nothing')
      close()
      await load()
    }
  } catch (err) {
    error.value = err instanceof ApiError && err.code === 'iptv_source_not_open' ? t(props.source ? 'iptv.link.notOpenSource' : 'iptv.link.notOpen') : planErrorMessage(err)
  } finally {
    busy.value = comparing.value = false
  }
}

async function review() {
  const o = open.value
  if (!o) return
  busy.value = true
  error.value = ''
  try {
    plan.value = (await api.channels.planIptvCompare(o.source.id, o.token, [...picked.value].sort((a, b) => a - b), false, orderOn.value)).plan
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function apply() {
  const p = plan.value
  if (!p) return
  busy.value = true
  error.value = ''
  try {
    await api.plans.apply(p.id)
    saved.value = t(props.source ? 'iptv.link.savedSource' : 'iptv.link.saved')
    close()
    emit('changed')
    await load()
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function forget() {
  busy.value = true
  error.value = ''
  try {
    await (props.source ? api.netcast.forgetSourceBouquet(props.source.provider, props.source.group) : api.netcast.forgetFolderBouquet(props.folderId ?? 0))
    forgetting.value = false
    close()
    await load()
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

// Another folder or source: what was loaded belongs to the old one.
watch(() => [props.folderId, props.source?.provider, props.source?.group], () => {
  link.value = null
  loadFailed.value = false
})
watch(() => [props.folderId, props.source?.provider, props.source?.group, props.version], () => {
  close()
  void load()
})
onMounted(load)
</script>
