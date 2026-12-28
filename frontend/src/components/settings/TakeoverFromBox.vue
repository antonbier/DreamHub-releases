<!--
  The taking end of "Take over from the box" (docs/archive/PLAN_TAKEOVER.md, T6),
  inside Backup & restore: only when a box is paired with the DreamHub on
  it. It uses the panel's password and ticks; the request waits until an
  administrator on the box confirms it there (with a cancel here), then
  hands the restore plan of the fetched file to the panel, which shows it as
  for an uploaded file.
-->
<template>
  <div v-if="paired.length" class="mt-4 border-t border-line-soft pt-3">
    <h3 class="text-[13px] font-semibold text-muted">{{ t('system.takeover.title') }}</h3>
    <p class="mt-1 text-[12.5px] text-faint">{{ t('system.takeover.body') }}</p>

    <div v-if="!waiting" class="mt-2 flex flex-wrap items-end gap-2">
      <label v-if="paired.length > 1" class="flex flex-col gap-1 text-[12.5px] text-muted">
        {{ t('system.takeover.box') }}
        <select v-model="boxId" class="rounded-sm border border-line bg-field px-2 py-1.5 text-[13px] text-text">
          <option v-for="b in paired" :key="b.id" :value="b.id">{{ b.name }}</option>
        </select>
      </label>
      <button type="button" class="btn-secondary" :disabled="!ready || starting || !chosen" @click="start">
        {{ starting ? t('system.takeover.starting') : t('system.takeover.start', { name: chosen?.name ?? '' }) }}
      </button>
    </div>
    <p v-if="!waiting" class="mt-1.5 text-[12.5px] text-faint">
      {{ password ? t('system.takeover.withPassword') : t('system.takeover.withoutPassword') }}
    </p>

    <div v-else class="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1" aria-live="polite">
      <p class="min-w-0 flex-1 basis-56 text-[12.5px] text-text">
        {{ t('system.takeover.waiting', { name: waitingName, time: formatTime(waiting.expiresAt) }) }}
      </p>
      <button type="button" class="btn-secondary" @click="cancel">{{ t('system.takeover.cancel') }}</button>
    </div>
    <p v-if="error" class="mt-2 text-[12.5px] text-warn">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { usePlanError } from '@/composables/usePlanError'
import { formatMoment } from '@/lib/format'
import type { BackupSecretsChoice, BoxInfo, Plan, TakeoverTicket } from '@/api/types'

const props = defineProps<{
  // The panel's password (empty: a plain file, nothing secret) and whether
  // it is usable; include is its two ticks.
  password: string
  ready: boolean
  include: BackupSecretsChoice
}>()
// The box confirmed: the restore plan of its file, with what is needed to
// plan again from the same file.
const emit = defineEmits<{ planned: [value: { id: string; password: string; plan: Plan }] }>()

const { t, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const { planErrorMessage } = usePlanError()

// How often to ask whether the box has confirmed.
const POLL_MS = 3000

const boxes = ref<BoxInfo[]>([])
const boxId = ref('')
const paired = computed(() => boxes.value.filter((b) => b.paired))
const chosen = computed(() => paired.value.find((b) => b.id === boxId.value) ?? paired.value[0])
const starting = ref(false)
const waiting = ref<TakeoverTicket | null>(null)
const waitingName = computed(() => boxes.value.find((b) => b.id === waiting.value?.box)?.name ?? '')
const error = ref('')
// The password the request was made with: the panel's may change meanwhile.
let requestPassword = ''
let timer: ReturnType<typeof setTimeout> | undefined

function formatTime(iso: string): string {
  return formatMoment(new Date(iso), 'time', locale.value, timeZone.value)
}

onMounted(async () => {
  try {
    boxes.value = (await api.boxes.list()).boxes
  } catch {
    boxes.value = []
  }
})

onBeforeUnmount(() => {
  clearTimeout(timer)
  requestPassword = ''
})

async function start() {
  const box = chosen.value
  if (!box || !props.ready) return
  starting.value = true
  error.value = ''
  try {
    requestPassword = props.password
    waiting.value = await api.system.takeoverStart(box.id, props.password, props.include)
    timer = setTimeout(poll, POLL_MS)
  } catch (err) {
    requestPassword = ''
    error.value = planErrorMessage(err)
  } finally {
    starting.value = false
  }
}

async function poll() {
  const ticket = waiting.value
  if (!ticket) return
  try {
    const res = await api.system.takeoverRestorePlan(ticket.id, { password: requestPassword || undefined })
    if (waiting.value?.id !== ticket.id) return // cancelled meanwhile
    if ('plan' in res) {
      waiting.value = null
      emit('planned', { id: ticket.id, password: requestPassword, plan: res.plan })
      requestPassword = ''
      return
    }
    timer = setTimeout(poll, POLL_MS)
  } catch (err) {
    if (waiting.value?.id !== ticket.id) return
    waiting.value = null
    requestPassword = ''
    error.value = planErrorMessage(err)
  }
}

async function cancel() {
  const ticket = waiting.value
  clearTimeout(timer)
  waiting.value = null
  requestPassword = ''
  if (!ticket) return
  try {
    await api.system.takeoverCancel(ticket.id)
  } catch {
    // Gone on its own after ten minutes anyway.
  }
}
</script>
