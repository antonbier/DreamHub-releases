<!--
  A series in the programme (docs/PLAN_LIBRARY.md, stage 5, "recording from
  the page"): the coming broadcasts of this series on the selected box's
  guide, each with *Record?*. Recording is the guide's own two-step — a
  preview from POST /api/v1/timers/plan, applied only when confirmed — so the
  tuner-conflict check and the change log are the same everywhere. Nothing
  here writes by itself. A box that cannot be asked is a normal state and the
  section says so in one line.
-->
<template>
  <details v-if="state !== 'loading'" class="mt-6" :open="fold.open.value" :aria-label="t('library.programme.title')" data-testid="library-programme" @toggle="fold.onToggle">
    <summary class="cursor-pointer text-[16px] font-semibold" data-testid="programme-summary">
      {{ t('library.programme.title') }}
      <span v-if="state === 'ready'" class="ms-1 text-[13px] font-normal text-muted" data-testid="programme-count">{{ t('library.programme.count', { n: events.length }, events.length) }}</span>
    </summary>
    <p v-if="state === 'offline'" class="mt-2 text-[13.5px] text-muted" data-testid="programme-offline">{{ t('library.programme.offline') }}</p>
    <p v-else-if="events.length === 0" class="mt-2 text-[13.5px] text-muted" data-testid="programme-empty">{{ t('library.programme.none') }}</p>
    <ul v-else class="mt-2 grid list-none gap-2 p-0">
      <li
        v-for="e in events"
        :key="`${e.serviceReference}/${e.begin}`"
        class="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-lg border border-line bg-tile px-3 py-2"
        data-testid="programme-row"
      >
        <span class="min-w-[9ch] text-[13px] tabular-nums text-muted">{{ when(e.begin) }}</span>
        <span class="min-w-0 flex-1 text-[14px]">
          <span v-if="e.season && e.episode" class="me-1.5 text-[12.5px] font-semibold tabular-nums text-muted" data-testid="programme-code">S{{ String(e.season).padStart(2, '0') }}E{{ String(e.episode).padStart(2, '0') }}</span>
          <span class="font-medium">{{ e.title }}</span> <span class="text-muted">· {{ e.serviceName }}</span>
          <span v-if="e.overview || e.description" class="mt-0.5 block text-[12.5px] text-muted" data-testid="programme-text">{{ clip(e.overview || e.description || '') }}</span>
        </span>
        <span v-if="e.timer === 'planned'" class="text-[13px] text-ok" data-testid="programme-planned">{{ t('library.programme.planned') }}</span>
        <button
          v-else
          type="button"
          class="rounded-md border border-line px-3 py-1 text-[13.5px] hover:bg-tile-2 disabled:opacity-60"
          :disabled="!!plan || planning"
          data-testid="programme-record"
          @click="preview(e)"
        >{{ t('library.programme.record') }}</button>
      </li>
    </ul>

    <p v-if="notice" class="mt-2 text-[13.5px] text-ok" role="status" data-testid="programme-notice">{{ notice }}</p>
    <div v-if="plan" class="mt-3 max-w-[60ch]" data-testid="programme-plan">
      <PlanPreview :plan="plan" :confirm-label="t('library.programme.confirm')" :busy="applying" :error="planError" @confirm="apply" @cancel="cancel">
        <p>{{ t('library.programme.previewHint') }}</p>
      </PlanPreview>
    </div>
    <p v-else-if="planError" class="mt-3 text-[13.5px] text-warn" role="alert" data-testid="programme-error">{{ planError }}</p>
  </details>
</template>

<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useFold } from '@/composables/useFold'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import type { LibraryProgrammeEvent, Plan } from '@/api/types'
import PlanPreview from '@/components/PlanPreview.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { usePlanError } from '@/composables/usePlanError'
import { formatWhen } from '@/lib/format'

const props = defineProps<{ instance: string; itemRef: string }>()
const { t, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const { planErrorMessage } = usePlanError()

const fold = useFold('programme', true)
// The guide's short text, as far as it is short.
const clip = (t: string) => (t.length > 220 ? `${t.slice(0, 217)}…` : t)
const state = ref<'loading' | 'ready' | 'offline'>('loading')
const events = ref<LibraryProgrammeEvent[]>([])
const plan = ref<Plan | null>(null)
const planning = ref(false)
const applying = ref(false)
const planError = ref('')
const notice = ref('')
let ask = 0

function when(unix: number): string {
  return formatWhen(unix, locale.value, timeZone.value)
}

async function read() {
  const mine = ++ask
  state.value = 'loading'
  plan.value = null
  planError.value = ''
  try {
    const res = await api.library.programme(props.instance, props.itemRef)
    if (mine !== ask) return
    events.value = res.events
    state.value = res.available ? 'ready' : 'offline'
  } catch {
    if (mine !== ask) return
    events.value = []
    state.value = 'offline'
  }
}

async function preview(e: LibraryProgrammeEvent) {
  planning.value = true
  planError.value = ''
  notice.value = ''
  try {
    plan.value = (await api.timerPlan({ serviceReference: e.serviceReference, serviceName: e.serviceName, name: e.title, description: e.description, begin: e.begin, end: e.end, eventId: e.eventId })).plan
  } catch (err) {
    planError.value = planErrorMessage(err)
  } finally {
    planning.value = false
  }
}

function cancel() {
  plan.value = null
  planError.value = ''
}

async function apply() {
  if (!plan.value) return
  applying.value = true
  planError.value = ''
  try {
    await api.plans.apply(plan.value.id)
    plan.value = null
    notice.value = t('library.programme.recorded')
    await read()
  } catch (err) {
    planError.value = planErrorMessage(err)
  } finally {
    applying.value = false
  }
}

onMounted(read)
watch(() => [props.instance, props.itemRef], read)
</script>
