<!--
  SerienRecorder's marker for this series (docs/PLAN_LIBRARY.md, stage 5).
  Pause, resume and remove are previews first (PlanPreview), applied only on
  confirm, through the plugin's own web API (the backend reads the markers
  first, toggles only when the state differs, and verifies). A box without
  SerienRecorder shows nothing; a plugin version DreamHub does not know shows
  the marker read-only. Creating a marker needs the plugin's own series id
  (fsid) from its search, which DreamHub does not read yet, so there is no
  button for it here (the route supports it).
-->
<template>
  <section v-if="state === 'ready'" class="mt-6" :aria-label="t('library.marker.title')" data-testid="library-marker">
    <h2 class="text-[16px] font-semibold">{{ t('library.marker.title') }}</h2>
    <p class="mt-2 text-[13.5px] text-muted" data-testid="marker-state">
      {{ !answer?.marker ? t('library.marker.none') : answer.marker.active ? t('library.marker.recording') : t('library.marker.paused') }}
    </p>
    <p v-if="answer?.marker?.id" class="mt-1 text-[13.5px]">
      <RouterLink :to="`/timers/series/${answer.marker.id}`" class="text-accent hover:underline" data-testid="marker-rules-link">{{ t('library.marker.rules') }}</RouterLink>
    </p>
    <p v-else-if="!answer?.marker && answer?.writable" class="mt-1 text-[13.5px]">
      <RouterLink :to="{ path: '/timers', query: { tab: 'series', q: title } }" class="text-accent hover:underline" data-testid="marker-setup-link">{{ t('library.marker.setup') }}</RouterLink>
    </p>
    <p v-if="answer?.marker && !answer.writable" class="mt-1 text-[13px] text-muted" data-testid="marker-readonly">{{ t('library.marker.readOnly') }}</p>
    <div v-if="answer?.marker && answer.writable && !plan" class="mt-2 flex flex-wrap items-center gap-3">
      <button
        type="button"
        class="rounded-md border border-line px-3 py-1 text-[13.5px] hover:bg-tile-2 disabled:opacity-60"
        :disabled="planning"
        data-testid="marker-toggle"
        @click="preview(answer.marker.active ? 'pause' : 'resume')"
      >{{ answer.marker.active ? t('library.marker.pause') : t('library.marker.resume') }}</button>
      <button
        type="button"
        class="rounded-md border border-line px-3 py-1 text-[13.5px] hover:bg-tile-2 disabled:opacity-60"
        :disabled="planning"
        data-testid="marker-remove"
        @click="preview('remove')"
      >{{ t('library.marker.remove') }}</button>
      <label class="flex items-center gap-2 text-[13px] text-muted">
        <input v-model="removeTimer" type="checkbox" data-testid="marker-remove-timers" />
        {{ t('library.marker.removeTimers') }}
      </label>
    </div>

    <p v-if="notice" class="mt-2 text-[13.5px] text-ok" role="status" data-testid="marker-notice">{{ notice }}</p>
    <div v-if="plan" class="mt-3 max-w-[60ch]" data-testid="marker-plan">
      <PlanPreview :plan="plan" :confirm-label="confirmLabel" :danger="action === 'remove'" :busy="applying" :error="planError" @confirm="apply" @cancel="cancel">
        <p>{{ previewText }}</p>
      </PlanPreview>
    </div>
    <p v-else-if="planError" class="mt-3 text-[13.5px] text-warn" role="alert" data-testid="marker-error">{{ planError }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import type { LibraryMarker, LibraryMarkerAction, Plan } from '@/api/types'
import PlanPreview from '@/components/PlanPreview.vue'
import { usePlanError } from '@/composables/usePlanError'

const props = defineProps<{ instance: string; itemRef: string; title?: string }>()
const { t } = useI18n()
const { planErrorMessage } = usePlanError()

const state = ref<'loading' | 'ready' | 'absent'>('loading')
const answer = ref<LibraryMarker | null>(null)
const plan = ref<Plan | null>(null)
const action = ref<LibraryMarkerAction>('pause')
const removeTimer = ref(false)
const planning = ref(false)
const applying = ref(false)
const planError = ref('')
const notice = ref('')
let ask = 0

const name = computed(() => answer.value?.marker?.name ?? '')
const confirmLabel = computed(() => t(`library.marker.confirm${action.value === 'pause' ? 'Pause' : action.value === 'resume' ? 'Resume' : 'Remove'}`))
const previewText = computed(() => {
  if (action.value === 'pause') return t('library.marker.previewPause', { name: name.value })
  if (action.value === 'resume') return t('library.marker.previewResume', { name: name.value })
  return t(removeTimer.value ? 'library.marker.previewRemoveTimers' : 'library.marker.previewRemove', { name: name.value })
})

async function read() {
  const mine = ++ask
  state.value = 'loading'
  plan.value = null
  planError.value = ''
  try {
    const res = await api.library.marker(props.instance, props.itemRef)
    if (mine !== ask) return
    answer.value = res
    state.value = res.available ? 'ready' : 'absent'
  } catch {
    if (mine !== ask) return
    answer.value = null
    state.value = 'absent'
  }
}

async function preview(a: LibraryMarkerAction) {
  planning.value = true
  planError.value = ''
  notice.value = ''
  try {
    const body = a === 'remove' ? { action: a, removeTimer: removeTimer.value } : { action: a }
    plan.value = (await api.library.markerPlan(props.instance, props.itemRef, body)).plan
    action.value = a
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
    notice.value = t('library.marker.done')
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
