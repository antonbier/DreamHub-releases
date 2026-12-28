<!--
  One timer in TimerHub's list — DESIGN.md's three-column Row: time range
  (leading), name plus channel (main), then only what differs from normal
  (docs/PLAN_TIMERS_UX.md, D5): recording (red dot), switched off (grey, the
  switch), a likely conflict (warn), repeating, the source as a small icon.
  One on/off switch and a "more" menu (Edit, Delete). Disable/enable
  and delete preview in place below the row (PlanPreview); Edit opens
  TimerEdit there (docs/PLAN_TIMERS_UX.md, T2).
-->
<template>
  <li class="border-b border-line-soft last:border-none" data-test="timer-row">
    <div class="group flex items-center gap-3 py-2 hover:bg-tile-2 below-sm:flex-wrap">
      <span
        class="min-w-36 shrink-0 whitespace-nowrap font-mono text-[12.5px] tabular-nums below-sm:w-auto below-sm:basis-full"
        :class="conflict ? 'text-warn' : 'text-faint'"
      >
        {{ timeRange }}
      </span>
      <span class="min-w-0 flex-1">
        <span class="flex items-center gap-1.5 text-[14px]" :class="timer.disabled ? 'text-muted' : 'text-text'">
          <span v-if="timer.source === 'serienrecorder'" class="shrink-0 text-faint" :title="t('timers.source.serienrecorder')" data-test="timer-series-icon">
            <Icon name="series" :size="14" />
            <span class="sr-only">{{ t('timers.source.serienrecorder') }}</span>
          </span>
          <span class="wrap-break-word">{{ timer.name }}</span>
        </span>
        <!-- Only what differs from normal (DESIGN.md: a row shows exceptions). -->
        <span class="block wrap-break-word text-[12.5px] text-muted">
          {{ timer.serviceName }}
          <template v-if="timer.source === 'autotimer'"> · {{ t('timers.source.autotimer') }}</template>
          <template v-if="timer.justPlay"> · {{ t('timers.zap') }}</template>
          <template v-if="timer.repeated"> · {{ t('timers.repeating') }}</template>
          <span v-if="conflict" class="text-warn" data-test="timer-conflict"> · {{ conflictText }}</span>
        </span>
      </span>
      <span v-if="stateKey === 'recording' || stateKey === 'preparing'" class="flex shrink-0 items-center gap-1.5 text-[12.5px]" :class="stateKey === 'recording' ? 'text-onair' : 'text-muted'" data-test="timer-state">
        <span class="h-1.5 w-1.5 rounded-full" :class="stateKey === 'recording' ? 'bg-onair' : 'bg-warn'" />
        <span>{{ t(`timers.state.${stateKey}`) }}</span>
      </span>
      <template v-if="timer.mayChange">
        <button
          v-if="toggleable"
          type="button"
          role="switch"
          :aria-checked="!timer.disabled"
          :aria-label="`${actionLabel} – ${timer.name}`"
          class="relative h-5 w-9 shrink-0 rounded-full transition-colors disabled:opacity-60"
          :class="[timer.disabled ? 'bg-field ring-1 ring-inset ring-line' : 'bg-accent', { invisible: deleting || editing }]"
          :disabled="!!deleting || !!editing"
          data-test="timer-switch"
          @click="emit('toggle')"
        >
          <span class="absolute top-0.5 h-4 w-4 rounded-full transition-all" :class="timer.disabled ? 'start-0.5 bg-muted' : 'start-[18px] bg-bg'" />
        </button>
        <DropdownMenu :class="{ invisible: deleting || editing }">
          <template #trigger="{ open }">
            <button
              type="button"
              class="tap flex h-7 w-7 shrink-0 items-center justify-center rounded-sm text-muted hover:bg-tile hover:text-text"
              :class="{ 'bg-tile': open }"
              :aria-label="`${t('timers.more')} – ${timer.name}`"
              :disabled="!!deleting || !!editing"
            >
              <Icon name="more" :size="16" />
            </button>
          </template>
          <template #panel="{ close }">
            <button v-if="editable" type="button" class="block w-full px-3 py-2 text-start text-[13.5px] text-text hover:bg-tile-2" :aria-label="`${t('timers.edit')} – ${timer.name}`" data-test="timer-edit" @click="close(); emit('edit')">
              {{ t('timers.edit') }}
            </button>
            <button type="button" class="block w-full px-3 py-2 text-start text-[13.5px] text-onair hover:bg-tile-2" :aria-label="`${t('timers.delete')} – ${timer.name}`" @click="close(); emit('delete')">
              {{ t('timers.delete') }}
            </button>
          </template>
        </DropdownMenu>
      </template>
    </div>
    <TimerEdit
      v-if="editing"
      :timer="timer"
      :locations="locations ?? []"
      :time-zone="timeZone"
      :state="editing"
      @preview="(c) => emit('preview-edit', c)"
      @confirm="emit('confirm-edit')"
      @cancel="emit('cancel-edit')"
      @back="emit('back-edit')"
    />
    <div v-if="deleting" class="pb-3">
      <p v-if="deleting.busy && !deleting.plan" class="text-[13px] text-faint">{{ t('common.loading') }}</p>
      <PlanPreview
        v-else-if="deleting.plan"
        :plan="deleting.plan"
        :confirm-label="t(`timers.confirm.${deleting.kind}`)"
        :busy="deleting.busy"
        :error="deleting.error"
        :danger="deleting.kind === 'delete'"
        @confirm="emit('confirm')"
        @cancel="emit('cancel')"
      >
        {{ t(`timers.preview.${deleting.kind}`, { name: timer.name, channel: timer.serviceName, when: timeRange }) }}
      </PlanPreview>
      <div v-else-if="deleting.error" class="flex items-center gap-3 text-[12.5px] text-warn">
        {{ deleting.error }}
        <button type="button" class="text-accent hover:underline" @click="emit('cancel')">{{ t('plan.close') }}</button>
      </div>
    </div>
  </li>
</template>

<script setup lang="ts">
import { formatMoment, type MomentKind } from '@/lib/format'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import PlanPreview from '@/components/PlanPreview.vue'
import DropdownMenu from '@/components/DropdownMenu.vue'
import Icon from '@/components/Icon.vue'
import TimerEdit from './TimerEdit.vue'
import type { DeleteState, EditState } from './types'
import type { Timer, TimerChange } from '@/api/types'

const props = defineProps<{
  timer: Timer
  timeZone: string | undefined
  deleting: DeleteState | null
  // The edit form of this row, when open, and the folders it offers.
  editing?: EditState | null
  locations?: string[]
  // Finished timers span several days; show the date too.
  showDate?: boolean
}>()
const emit = defineEmits<{
  delete: []
  toggle: []
  confirm: []
  cancel: []
  edit: []
  'preview-edit': [change: TimerChange]
  'confirm-edit': []
  'cancel-edit': []
  'back-edit': []
}>()

const { t, locale } = useI18n()

const timeRange = computed(() => {
  const at = (unix: number, kind: MomentKind) => formatMoment(unix * 1000, kind, locale.value, props.timeZone)
  const range = `${at(props.timer.begin, 'time')}–${at(props.timer.end, 'time')}`
  return props.showDate ? `${at(props.timer.begin, 'dayChip')} ${range}` : range
})

// Enigma2 states (webcontrol.Timer.State): 0 waiting, 1 about to start,
// 2 recording, 3 ended. Disabled wins over whatever the state says.
const stateKey = computed(() => {
  if (props.timer.disabled) return 'disabled'
  switch (props.timer.state) {
    case 1:
      return 'preparing'
    case 2:
      return 'recording'
    case 3:
      return 'done'
    default:
      return 'scheduled'
  }
})
// Disable/enable: not while it records (taking it out would stop the
// recording), and enabling only while its time is still ahead.
// Over: nothing left to switch off, and no tuner left to clash over — even
// if the box still reports it as waiting.
const over = computed(() => props.timer.end <= Date.now() / 1000)
const toggleable = computed(() => {
  if (stateKey.value === 'recording' || stateKey.value === 'preparing' || over.value) return false
  if (props.timer.disabled) return true
  return stateKey.value === 'scheduled'
})
// A timer that has run (or whose time is over) can't be edited.
const editable = computed(() => !over.value && !(props.timer.state === 3 && !props.timer.disabled))
const actionLabel = computed(() => (props.timer.disabled ? t('timers.enable') : t('timers.disable')))
const conflict = computed(() => props.timer.conflict && !over.value)
// R3-2-03: with what it clashes, when the box's list tells.
const conflictText = computed(() => {
  const w = props.timer.conflictWith ?? []
  return w.length ? t('timers.likelyConflictWith', { names: new Intl.ListFormat(locale.value, { type: 'conjunction' }).format(w) }) : t('timers.likelyConflict')
})
</script>
