<!--
  The history of changes (docs/PLAN_CHANNEL_LIST.md, B6): every change made
  through DreamHub is one entry, with the backup taken just before it and a
  way back. The box's backups sit in its /tmp, a RAM file system, so a restart
  takes them; for the last ten changes DreamHub keeps its own copy of the
  bouquets (R4), which restores through the draft machinery with a preview of
  what moves. An entry with neither says so and offers no restore.
-->
<template>
  <div>
    <p class="text-[13.5px] text-muted">{{ t('channels.history.explain') }}</p>
    <p class="mt-1 text-[12.5px] text-faint" data-test="history-tmp-note">{{ t('channels.history.tmpNote', { dir }) }}</p>
    <p v-if="!editor" class="mt-3 text-[13.5px] text-muted">{{ t('channels.noEditor') }}</p>
    <p v-else-if="loading" class="mt-3 text-[13.5px] text-muted">{{ t('common.loading') }}</p>
    <p v-else-if="failed" class="mt-3 text-[13.5px] text-muted"><ErrorText /></p>
    <p v-else-if="backups.length === 0" class="mt-3 text-[13.5px] text-muted">{{ t('channels.history.none') }}</p>
    <ul v-else class="mt-3 flex flex-col" data-test="history-list">
      <li v-for="b in backups" :key="b.filename" class="border-b border-line-soft py-2 last:border-none">
        <div class="flex items-center gap-3">
          <span class="min-w-0 flex-1">
            <span class="block text-[13.5px] text-text">{{ dateTime(b.createdAt) }}</span>
            <span class="block truncate text-[12.5px] text-muted">{{ historyNote(b.summary, t) }}</span>
          </span>
          <span v-if="b.available === false && !b.hasCopy" class="shrink-0 rounded-sm border border-line px-1.5 text-[12px] text-warn" data-test="history-gone">
            {{ t('channels.history.gone') }}
          </span>
          <button
            v-else
            type="button"
            class="shrink-0 rounded-sm px-2 py-1 text-[13px] text-accent hover:bg-tile-2"
            @click="review(b.filename)"
          >
            {{ t('channels.backups.restore') }}
          </button>
        </div>
        <PlanPreview
          v-if="restore?.filename === b.filename && restore.plan"
          class="mt-2"
          :plan="restore.plan"
          :confirm-label="t('channels.backups.restore')"
          :busy="restore.busy"
          :error="restore.error"
          @confirm="apply"
          @cancel="restore = null"
        >
          <!-- What is said follows the plan the box returned: a restore of the whole list (the box's backup file, also as the fallback of a row with a copy) loses everything changed since; a restore from DreamHub's copy lists what moves. -->
          <span data-test="restore-ask">{{ isWholeList(restore.plan) ? t('channels.backups.restoreAsk', { date: dateTime(b.createdAt) }) : t('channels.backups.restoreAskCopy', { date: dateTime(b.createdAt) }) }}</span>
          <ul v-if="!isWholeList(restore.plan)" class="mt-1 flex flex-col gap-0.5" data-test="restore-changes">
            <li v-for="(c, n) in restore.plan.changes" :key="n">{{ describeChange(c) }}</li>
          </ul>
          <p class="mt-2 text-[12.5px] text-faint">{{ t('channels.edit.backupNote') }}</p>
        </PlanPreview>
        <p v-else-if="restore?.filename === b.filename && restore.error" class="mt-1 text-[13px] text-warn">{{ restore.error }}</p>
      </li>
    </ul>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { historyNote } from '@/lib/historyNote'
import ErrorText from '@/components/ErrorText.vue'
import PlanPreview from '@/components/PlanPreview.vue'
import { api } from '@/api/client'
import { usePlanError } from '@/composables/usePlanError'
import { useChannelChange } from './useChannelChange'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { formatMoment } from '@/lib/format'
import type { ChannelBackup, Plan } from '@/api/types'

const props = defineProps<{ editor: boolean }>()
const emit = defineEmits<{ done: [message: string] }>()

const { t, locale } = useI18n()
const { planErrorMessage } = usePlanError()
const { describeChange } = useChannelChange()
const isWholeList = (plan: Plan) => plan.changes.some((c) => c.type === 'channels.restore')
const { timeZone } = useDisplayTimeZone()

const backups = ref<ChannelBackup[]>([])
const dir = ref('/tmp')
const loading = ref(true)
const failed = ref(false)
const restore = ref<{ filename: string; plan?: Plan; busy: boolean; error: string } | null>(null)

function dateTime(iso: string) {
  return formatMoment(new Date(iso), 'dateTime', locale.value, timeZone.value)
}

async function load() {
  loading.value = true
  failed.value = false
  try {
    const res = await api.channels.backups()
    backups.value = res.backups
    if (res.dir) dir.value = res.dir
  } catch {
    backups.value = []
    failed.value = true
  } finally {
    loading.value = false
  }
}

async function review(filename: string) {
  restore.value = { filename, busy: true, error: '' }
  try {
    restore.value.plan = (await api.channels.planRestore(filename)).plan
  } catch (err) {
    restore.value.error = planErrorMessage(err)
  } finally {
    if (restore.value) restore.value.busy = false
  }
}

async function apply() {
  const r = restore.value
  if (!r?.plan) return
  r.busy = true
  r.error = ''
  try {
    await api.plans.apply(r.plan.id)
    restore.value = null
    emit('done', t('channels.backups.restored'))
    void load()
  } catch (err) {
    r.error = planErrorMessage(err)
    r.busy = false
  }
}

onMounted(() => {
  if (props.editor) void load()
  else loading.value = false
})
// The bouquets, and with them whether the plugin is there, may arrive after the tab.
watch(
  () => props.editor,
  (on) => {
    if (on && backups.value.length === 0) void load()
  },
)
</script>
