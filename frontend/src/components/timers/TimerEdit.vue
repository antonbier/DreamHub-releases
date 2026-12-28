<!--
  Editing a timer (docs/PLAN_TIMERS_UX.md, T2): a small form under the row —
  start, end (with ±5 minute buttons), name, what the box does afterwards,
  on/off — and under "More" the description, the folder, the tags and the
  repeat days. "Preview" turns the changed fields into a plan; the preview
  shows Before → After for each field that changes, and nothing is sent to
  the box until it is confirmed (PRINCIPLES.md). The channel can be changed
  by the API but is not offered here yet.
-->
<template>
  <div class="pb-3" data-test="timer-edit">
    <template v-if="!state?.plan">
      <form class="rounded-sm border border-line-soft bg-field p-3" @submit.prevent="submit" @keydown.esc.stop="emit('cancel')">
        <div class="grid grid-cols-2 gap-3 below-sm:grid-cols-1">
          <div>
            <label class="block text-[12.5px] text-muted" :for="`${uid}-begin`">{{ t('timers.editor.start') }}</label>
            <div class="mt-1 flex items-center gap-1">
              <input :id="`${uid}-begin`" v-model="begin" type="datetime-local" class="min-w-0 flex-1 rounded-sm border border-line bg-bg px-2 py-1.5 text-[13.5px] text-text" :disabled="startLocked || repeatingTimes" data-test="edit-begin" />
              <button type="button" class="tap rounded-sm px-1.5 py-1 text-[12.5px] text-accent hover:bg-tile-2 disabled:opacity-40" :disabled="startLocked || repeatingTimes" :aria-label="t('timers.editor.earlier', { name: t('timers.editor.start') })" @click="shift('begin', -5)">−5</button>
              <button type="button" class="tap rounded-sm px-1.5 py-1 text-[12.5px] text-accent hover:bg-tile-2 disabled:opacity-40" :disabled="startLocked || repeatingTimes" :aria-label="t('timers.editor.later', { name: t('timers.editor.start') })" @click="shift('begin', 5)">+5</button>
            </div>
          </div>
          <div>
            <label class="block text-[12.5px] text-muted" :for="`${uid}-end`">{{ t('timers.editor.end') }}</label>
            <div class="mt-1 flex items-center gap-1">
              <input :id="`${uid}-end`" v-model="end" type="datetime-local" class="min-w-0 flex-1 rounded-sm border border-line bg-bg px-2 py-1.5 text-[13.5px] text-text" :disabled="repeatingTimes" data-test="edit-end" />
              <button type="button" class="tap rounded-sm px-1.5 py-1 text-[12.5px] text-accent hover:bg-tile-2 disabled:opacity-40" :disabled="repeatingTimes" :aria-label="t('timers.editor.earlier', { name: t('timers.editor.end') })" @click="shift('end', -5)">−5</button>
              <button type="button" class="tap rounded-sm px-1.5 py-1 text-[12.5px] text-accent hover:bg-tile-2 disabled:opacity-40" :disabled="repeatingTimes" :aria-label="t('timers.editor.later', { name: t('timers.editor.end') })" @click="shift('end', 5)">+5</button>
            </div>
          </div>
        </div>
        <p class="mt-1 text-[12px] text-faint">{{ startLocked ? t('timers.editor.runningHint') : repeatingTimes ? t('timers.editor.repeatHint') : t('timers.editor.marginHint') }}</p>

        <label class="mt-3 block text-[12.5px] text-muted" :for="`${uid}-name`">{{ t('timers.editor.name') }}</label>
        <input :id="`${uid}-name`" v-model="name" type="text" maxlength="200" class="mt-1 w-full rounded-sm border border-line bg-bg px-2.5 py-1.5 text-[13.5px] text-text" data-test="edit-name" />

        <label class="mt-3 block text-[12.5px] text-muted" :for="`${uid}-after`">{{ t('timers.editor.after') }}</label>
        <select :id="`${uid}-after`" v-model="afterEvent" class="mt-1 w-full rounded-sm border border-line bg-bg px-2.5 py-1.5 text-[13.5px] text-text" data-test="edit-after">
          <option v-for="a in AFTER" :key="a" :value="a">{{ t(`timers.editor.afterEvent.${a}`) }}</option>
        </select>

        <label v-if="timer.state !== 2" class="mt-3 flex items-center gap-2 text-[13.5px] text-text">
          <input v-model="enabled" type="checkbox" class="size-4 accent-accent" data-test="edit-enabled" />
          {{ t('timers.editor.enabled') }}
        </label>

        <button type="button" class="mt-3 flex items-center gap-1.5 text-[13px] text-accent hover:underline" :aria-expanded="more" data-test="edit-more" @click="more = !more">
          <Icon name="chevron-down" :size="14" class="transition-transform" :class="{ '-rotate-90 rtl:rotate-90': !more }" />
          {{ t('timers.editor.more') }}
        </button>
        <div v-if="more" class="mt-2">
          <label class="block text-[12.5px] text-muted" :for="`${uid}-desc`">{{ t('timers.editor.description') }}</label>
          <textarea :id="`${uid}-desc`" v-model="description" rows="2" maxlength="1000" class="mt-1 w-full rounded-sm border border-line bg-bg px-2.5 py-1.5 text-[13.5px] text-text" data-test="edit-description" />

          <label class="mt-3 block text-[12.5px] text-muted" :for="`${uid}-folder`">{{ t('timers.editor.folder') }}</label>
          <select :id="`${uid}-folder`" v-model="location" class="mt-1 w-full rounded-sm border border-line bg-bg px-2.5 py-1.5 text-[13.5px] text-text" data-test="edit-folder">
            <option value="">{{ t('timers.editor.folderDefault') }}</option>
            <option v-for="l in folderChoices" :key="l" :value="l">{{ l }}</option>
          </select>

          <label class="mt-3 block text-[12.5px] text-muted" :for="`${uid}-tags`">{{ t('timers.editor.tags') }}</label>
          <input :id="`${uid}-tags`" v-model="tags" type="text" maxlength="200" class="mt-1 w-full rounded-sm border border-line bg-bg px-2.5 py-1.5 text-[13.5px] text-text" data-test="edit-tags" />

          <fieldset class="mt-3">
            <legend class="text-[12.5px] text-muted">{{ t('timers.editor.repeat') }}</legend>
            <div class="mt-1 flex flex-wrap gap-x-3 gap-y-1">
              <label v-for="(label, i) in weekdays" :key="i" class="flex items-center gap-1.5 text-[13px] text-text">
                <input v-model="days" type="checkbox" :value="i" class="size-4 accent-accent" :data-test="`edit-day-${i}`" />
                {{ label }}
              </label>
            </div>
          </fieldset>
        </div>

        <p v-if="problem" class="mt-3 text-[12.5px] text-warn" role="alert" data-test="edit-problem">{{ problem }}</p>
        <p v-if="state?.error" class="mt-3 text-[12.5px] text-warn" role="alert">{{ state.error }}</p>
        <div class="mt-3 flex justify-end gap-2">
          <button type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-bg" @click="emit('cancel')">{{ t('plan.cancel') }}</button>
          <button type="submit" class="rounded-sm bg-accent px-3 py-1.5 text-[13px] font-semibold text-bg disabled:opacity-60" :disabled="!!problem || !change || !!state?.busy" data-test="edit-preview">
            {{ state?.busy ? t('common.loading') : t('timers.editor.preview') }}
          </button>
        </div>
      </form>
    </template>

    <PlanPreview
      v-else
      :plan="state.plan"
      :confirm-label="t('timers.confirm.change')"
      :busy="state.busy"
      :error="state.error"
      @confirm="emit('confirm')"
      @cancel="emit('back')"
    >
      <p>{{ t('timers.preview.change', { name: timer.name, channel: timer.serviceName }) }}</p>
      <ul class="mt-2 flex flex-col gap-1" data-test="edit-diff">
        <li v-for="row in diff" :key="row.label" class="text-[13px]">
          <span class="text-muted">{{ row.label }}:</span>
          <span class="text-faint line-through"> {{ row.before }}</span>
          <span class="inline-block rtl:-scale-x-100" aria-hidden="true">→</span><span class="sr-only">{{ t('timers.editor.becomes') }}</span>
          <span class="font-semibold">{{ row.after }}</span>
        </li>
      </ul>
    </PlanPreview>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import PlanPreview from '@/components/PlanPreview.vue'
import Icon from '@/components/Icon.vue'
import { formatMoment } from '@/lib/format'
import { localInputToUnix, unixToLocalInput } from '@/lib/zonedTime'
import type { EditState } from './types'
import type { Timer, TimerChange } from '@/api/types'

const props = defineProps<{
  timer: Timer
  locations: string[]
  timeZone: string | undefined
  state: EditState | null
}>()
const emit = defineEmits<{ preview: [change: TimerChange]; confirm: []; cancel: []; back: [] }>()

const { t, locale } = useI18n()
const uid = `edit-${Math.random().toString(36).slice(2, 8)}`
const AFTER = ['0', '1', '2', '3'] as const

const norm = (s: string | undefined) => (s === undefined || s === 'None' ? '' : s.trim())
const afterOf = (x: Timer) => (x.afterEvent && ['0', '1', '2', '3'].includes(x.afterEvent) ? x.afterEvent : '3')
const tagsOf = (s: string) => s.split(/\s+/).filter(Boolean).join(' ')

const begin = ref(unixToLocalInput(props.timer.begin, props.timeZone))
const end = ref(unixToLocalInput(props.timer.end, props.timeZone))
const name = ref(props.timer.name)
const description = ref(props.timer.description ?? '')
const location = ref(norm(props.timer.location))
const tags = ref(props.timer.tags ?? '')
const afterEvent = ref(afterOf(props.timer))
const enabled = ref(!props.timer.disabled)
const days = ref<number[]>([0, 1, 2, 3, 4, 5, 6].filter((i) => (props.timer.repeated & (1 << i)) !== 0))
const more = ref(false)

// A running timer keeps its start; a repeating one its times (the box shifts them itself).
const startLocked = computed(() => props.timer.state === 2)
const repeatingTimes = computed(() => props.timer.repeated !== 0 || days.value.length > 0)

const folderChoices = computed(() => {
  const l = norm(props.timer.location)
  return l && !props.locations.includes(l) ? [...props.locations, l] : props.locations
})

// Monday first (bit 0 of the box's mask is Monday).
const weekdays = computed(() => [0, 1, 2, 3, 4, 5, 6].map((i) => new Intl.DateTimeFormat(locale.value, { weekday: 'short', timeZone: 'UTC' }).format(Date.UTC(2024, 0, 1 + i))))

function shift(which: 'begin' | 'end', minutes: number) {
  const ref_ = which === 'begin' ? begin : end
  const u = localInputToUnix(ref_.value, props.timeZone)
  if (Number.isFinite(u)) ref_.value = unixToLocalInput(u + minutes * 60, props.timeZone)
}

const beginUnix = computed(() => localInputToUnix(begin.value, props.timeZone))
const endUnix = computed(() => localInputToUnix(end.value, props.timeZone))
const mask = computed(() => days.value.reduce((m, i) => m | (1 << i), 0))

const problem = computed(() => {
  if (!name.value.trim()) return t('timers.editor.needName')
  if (!Number.isFinite(beginUnix.value) || !Number.isFinite(endUnix.value)) return t('timers.editor.needTimes')
  if (endUnix.value <= beginUnix.value) return t('timers.editor.endBeforeStart')
  return ''
})

// Only what differs from the timer as listed.
const change = computed<TimerChange | null>(() => {
  const c: TimerChange = {}
  if (Number.isFinite(beginUnix.value) && beginUnix.value !== props.timer.begin) c.begin = beginUnix.value
  if (Number.isFinite(endUnix.value) && endUnix.value !== props.timer.end) c.end = endUnix.value
  if (name.value.trim() !== props.timer.name) c.name = name.value.trim()
  if (description.value !== (props.timer.description ?? '')) c.description = description.value
  if (location.value !== norm(props.timer.location)) c.location = location.value
  if (tagsOf(tags.value) !== tagsOf(props.timer.tags ?? '')) c.tags = tagsOf(tags.value)
  if (afterEvent.value !== afterOf(props.timer)) c.afterEvent = afterEvent.value
  if (mask.value !== props.timer.repeated) c.repeated = mask.value
  if (enabled.value === props.timer.disabled) c.disabled = !enabled.value
  return Object.keys(c).length > 0 ? c : null
})

function submit() {
  if (change.value && !problem.value) emit('preview', change.value)
}

// --- the preview: Before → After for each changed field ------------------

const diff = computed(() => {
  const plan = props.state?.plan
  const before = plan?.changes[0]?.before as Timer | undefined
  const after = plan?.changes[0]?.after as Timer | undefined
  if (!before || !after) return []
  const at = (u: number) => formatMoment(u * 1000, 'dateTimeShort', locale.value, props.timeZone)
  const days_ = (m: number) => (m === 0 ? t('timers.editor.once') : weekdays.value.filter((_, i) => (m & (1 << i)) !== 0).join(' '))
  const rows: { label: string; before: string; after: string }[] = []
  const add = (label: string, b: string, a: string) => {
    if (b !== a) rows.push({ label, before: b || '–', after: a || '–' })
  }
  add(t('timers.editor.name'), before.name, after.name)
  add(t('timers.editor.start'), at(before.begin), at(after.begin))
  add(t('timers.editor.end'), at(before.end), at(after.end))
  add(t('timers.editor.after'), t(`timers.editor.afterEvent.${afterOf(before)}`), t(`timers.editor.afterEvent.${afterOf(after)}`))
  add(t('timers.editor.enabled'), before.disabled ? t('timers.editor.no') : t('timers.editor.yes'), after.disabled ? t('timers.editor.no') : t('timers.editor.yes'))
  add(t('timers.editor.description'), before.description ?? '', after.description ?? '')
  add(t('timers.editor.folder'), norm(before.location) || t('timers.editor.folderDefault'), norm(after.location) || t('timers.editor.folderDefault'))
  add(t('timers.editor.tags'), tagsOf(before.tags ?? ''), tagsOf(after.tags ?? ''))
  add(t('timers.editor.repeat'), days_(before.repeated), days_(after.repeated))
  return rows
})
</script>
