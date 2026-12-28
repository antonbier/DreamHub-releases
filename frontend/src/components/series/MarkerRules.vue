<!--
  "Recording rules" on a series page (docs/PLAN_TIMERS_UX.md, T4): where it is
  recorded, when, how often, which channels and seasons, and under "Advanced"
  the rest of SerienRecorder's per-series settings. Each value is "Standard"
  (the plugin's global setting) or "Own". Nothing is sent until the preview is
  confirmed; the backend reads the whole set, changes the named rules, sends it
  all back and reads it again (the plugin replaces every column on a write).
  A change here applies to the timers SerienRecorder makes from its next
  search on; timers it already made stay as they are.
-->
<template>
  <section class="mt-6" data-test="marker-rules">
    <h2 class="text-[15.5px] font-semibold text-text">{{ t('series.rules.title') }}</h2>
    <p v-if="loading" class="mt-2 text-[13.5px] text-muted">{{ t('common.loading') }}</p>
    <p v-else-if="failed" class="mt-2 text-[13.5px] text-muted" data-test="rules-failed">{{ t('series.rules.failed') }}</p>
    <template v-else-if="rules && draft">
      <p class="mt-1 text-[12.5px] text-muted">{{ t('series.rules.intro') }}</p>
      <p v-if="notice" class="mt-2 text-[13.5px] text-ok" role="status" data-test="rules-notice">{{ notice }}</p>

      <div class="mt-3 flex flex-wrap items-center gap-3">
        <span class="flex items-center gap-1.5 text-[13.5px]" :class="rules.marker.active ? 'text-text' : 'text-faint'">
          <span class="h-1.5 w-1.5 rounded-full" :class="rules.marker.active ? 'bg-ok' : 'bg-faint'" />
          {{ rules.marker.active ? t('series.rules.recording') : t('series.rules.paused') }}
        </span>
        <button v-if="canEdit" type="button" class="btn-secondary" :disabled="busy" data-test="rules-pause" @click="previewPause">
          {{ rules.marker.active ? t('series.rules.pause') : t('series.rules.resume') }}
        </button>
      </div>

      <fieldset :disabled="!canEdit" class="mt-4 flex flex-col gap-5">
        <div>
          <h3 class="text-[13.5px] font-semibold text-text">{{ t('series.rules.where') }}</h3>
          <RuleRow v-for="f in fields('where')" :key="f.key" :field="f" :model="draft[f.key]" :settings="draft" @update="(v) => (draft![f.key] = v)" />
          <label v-if="draft.recordDir?.enabled" class="mt-2 flex items-center gap-2 text-[13.5px] text-text">
            {{ t('series.rules.seasonDir') }}
            <select :value="String(draft.seasonDir?.value ?? -1)" class="rounded-sm border border-line bg-bg px-2 py-1 text-[13.5px]" data-test="rule-seasonDir" @change="draft!.seasonDir = { ...draft!.seasonDir, value: Number(($event.target as HTMLSelectElement).value) }">
              <option value="-1">{{ t('series.rules.standard') }}</option>
              <option value="1">{{ t('series.rules.yes') }}</option>
              <option value="0">{{ t('series.rules.no') }}</option>
            </select>
          </label>
        </div>
        <div>
          <h3 class="text-[13.5px] font-semibold text-text">{{ t('series.rules.when') }}</h3>
          <RuleRow v-for="f in fields('when')" :key="f.key" :field="f" :model="draft[f.key]" :settings="draft" @update="(v) => (draft![f.key] = v)" />
        </div>
        <div>
          <h3 class="text-[13.5px] font-semibold text-text">{{ t('series.rules.often') }}</h3>
          <RuleRow v-for="f in fields('often')" :key="f.key" :field="f" :model="draft[f.key]" :settings="draft" @update="(v) => (draft![f.key] = v)" />
        </div>
        <div class="flex flex-col gap-4">
          <h3 class="text-[13.5px] font-semibold text-text">{{ t('series.rules.what') }}</h3>
          <SeasonPicker v-model="seasons" />
          <ChannelPicker v-model="channels" :channels="channelNames" />
        </div>

        <div>
          <button type="button" class="flex items-center gap-1.5 text-[13px] text-accent hover:underline" :aria-expanded="advanced" data-test="rules-advanced" @click="advanced = !advanced">
            <Icon name="chevron-down" :size="14" class="transition-transform" :class="{ '-rotate-90 rtl:rotate-90': !advanced }" />
            {{ t('series.rules.advanced') }}
          </button>
          <div v-if="advanced" class="mt-2 flex flex-col gap-1" data-test="rules-advanced-body">
            <template v-for="f in fields('advanced')" :key="f.key">
              <RuleRow v-if="ruleAvailable(draft, f.key)" :field="f" :model="draft[f.key]" :settings="draft" @update="(v) => (draft![f.key] = v)" />
            </template>
            <label class="mt-2 flex items-center gap-2 text-[13.5px] text-text">
              {{ t('series.rules.preferredChannel') }}
              <select :value="String(draft.preferredChannel)" class="rounded-sm border border-line bg-bg px-2 py-1 text-[13.5px]" data-test="rule-preferredChannel" @change="draft!.preferredChannel = Number(($event.target as HTMLSelectElement).value)">
                <option value="1">{{ t('series.rules.channelsStandard') }}</option>
                <option value="0">{{ t('series.rules.channelsAlternative') }}</option>
              </select>
            </label>
            <label class="flex items-center gap-2 text-[13.5px] text-text">
              {{ t('series.rules.useAlternative') }}
              <select :value="String(draft.useAlternativeChannel?.value ?? -1)" class="rounded-sm border border-line bg-bg px-2 py-1 text-[13.5px]" data-test="rule-useAlternativeChannel" @change="draft!.useAlternativeChannel = { ...draft!.useAlternativeChannel, value: Number(($event.target as HTMLSelectElement).value) }">
                <option value="-1">{{ t('series.rules.standard') }}</option>
                <option value="1">{{ t('series.rules.yes') }}</option>
                <option value="0">{{ t('series.rules.no') }}</option>
              </select>
            </label>
            <label class="flex items-center gap-2 text-[13.5px] text-text">
              <input v-model="draft.addToDatabase" type="checkbox" class="size-4 accent-accent" data-test="rule-addToDatabase" />
              {{ t('series.rules.addToDatabase') }}
            </label>
            <fieldset v-if="(draft.allTags ?? []).length" class="mt-1">
              <legend class="text-[12.5px] text-muted">{{ t('series.rules.tags') }}</legend>
              <div class="mt-1 flex flex-wrap gap-x-3 gap-y-1">
                <label v-for="tg in draft.allTags" :key="tg" class="flex items-center gap-1.5 text-[13px] text-text">
                  <input type="checkbox" :checked="(draft.tags ?? []).includes(tg)" class="size-4 accent-accent" @change="toggleTag(tg)" />
                  {{ tg }}
                </label>
              </div>
            </fieldset>
          </div>
        </div>
      </fieldset>

      <p v-if="error" class="mt-3 text-[13.5px] text-warn" role="alert" data-test="rules-error">{{ error }}</p>
      <div v-if="canEdit && !plan" class="mt-4 flex gap-2">
        <button type="button" class="rounded-sm bg-accent px-3 py-1.5 text-[13px] font-semibold text-bg disabled:opacity-60" :disabled="busy || !change" data-test="rules-preview" @click="previewChange">
          {{ t('series.rules.preview') }}
        </button>
      </div>
      <PlanPreview v-if="plan" class="mt-4 max-w-[70ch]" :plan="plan" :confirm-label="t('series.rules.confirm')" :busy="applying" :error="applyError" @confirm="apply" @cancel="plan = null">
        <p>{{ t('series.rules.previewText', { name: rules.marker.name }) }}</p>
        <ul class="mt-2 flex flex-col gap-1" data-test="rules-diff">
          <li v-for="row in diff" :key="row.label" class="text-[13px]">
            <span class="text-muted">{{ row.label }}:</span>
            <span class="text-faint line-through"> {{ row.before }}</span>
            <span class="inline-block rtl:-scale-x-100" aria-hidden="true">→</span><span class="sr-only">{{ t('timers.editor.becomes') }}</span>
            <span class="font-semibold"> {{ row.after }}</span>
          </li>
        </ul>
        <p class="mt-2 text-[12.5px] text-muted">{{ t('series.rules.futureOnly') }}</p>
      </PlanPreview>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import Icon from '@/components/Icon.vue'
import PlanPreview from '@/components/PlanPreview.vue'
import SeasonPicker from './SeasonPicker.vue'
import ChannelPicker from './ChannelPicker.vue'
import RuleRow from './RuleRow.vue'
import { useAuth } from '@/composables/useAuth'
import { usePlanError } from '@/composables/usePlanError'
import { RULE_FIELDS, ruleAvailable, rulePatch, type RuleField } from '@/lib/markerRules'
import type { MarkerRules, MarkerRulesChange, Plan, SeasonChoice } from '@/api/types'

const props = defineProps<{ fsid: string }>()
const emit = defineEmits<{ changed: [] }>()
const { t, locale } = useI18n()
const { can } = useAuth()
const { planErrorMessage } = usePlanError()

const rules = ref<MarkerRules | null>(null)
const draft = ref<Record<string, any> | null>(null)
const seasons = ref<SeasonChoice>({ mode: 'all' })
const channels = ref<string[]>([])
const channelNames = ref<string[]>([])
const loading = ref(true)
const failed = ref(false)
const advanced = ref(false)
const busy = ref(false)
const error = ref('')
const notice = ref('')
const plan = ref<Plan | null>(null)
const applying = ref(false)
const applyError = ref('')

const canEdit = computed(() => can('timers.plan') && !!rules.value?.writable)
const fields = (g: RuleField['group']) => RULE_FIELDS.filter((f) => f.group === g)

function toggleTag(tag: string) {
  const cur: string[] = draft.value?.tags ?? []
  draft.value!.tags = cur.includes(tag) ? cur.filter((x) => x !== tag) : [...cur, tag]
}

async function load() {
  try {
    const r = await api.library.markerRules(props.fsid)
    rules.value = r
    draft.value = JSON.parse(JSON.stringify(r.settings))
    seasons.value = JSON.parse(JSON.stringify(r.seasons))
    channels.value = [...r.channels]
    failed.value = false
    if (channelNames.value.length === 0) channelNames.value = (await api.library.markerChannels()).channels
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}
onMounted(load)

// What the form changes against what the plugin has.
const change = computed<MarkerRulesChange | null>(() => {
  if (!rules.value || !draft.value) return null
  const c: MarkerRulesChange = {}
  const patch = rulePatch(rules.value.settings, draft.value)
  if (Object.keys(patch).length) c.settings = patch
  const s = seasons.value
  const o = rules.value.seasons
  if (s.mode !== 'manual' && (s.mode !== o.mode || (s.mode === 'from' && (s.from !== o.from || (s.episode ?? 0) !== (o.episode ?? 0))))) c.seasons = s
  if ([...channels.value].sort().join('|') !== [...rules.value.channels].sort().join('|')) c.channels = channels.value
  return Object.keys(c).length ? c : null
})

async function send(c: MarkerRulesChange) {
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    plan.value = (await api.library.markerRulesPlan(props.fsid, c)).plan
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}
const previewChange = () => change.value && send(change.value)
const previewPause = () => send({ active: !rules.value?.marker.active })

async function apply() {
  if (!plan.value) return
  applying.value = true
  applyError.value = ''
  try {
    await api.plans.apply(plan.value.id)
    plan.value = null
    notice.value = t('series.rules.done')
    await load()
    emit('changed')
  } catch (err) {
    // A failed or stale plan is used up: say why and read the marker again.
    applyError.value = planErrorMessage(err)
    await load()
  } finally {
    applying.value = false
  }
}

// --- the preview: Before → After for each changed rule ------------------

function show(key: string, v: any): string {
  if (v && typeof v === 'object' && 'enabled' in v) {
    if (!v.enabled) return t('series.rules.standard')
    const val = v.value
    if (Array.isArray(val)) return val.length ? val.map((d: string) => weekdayName(d)).join(', ') : '–'
    if (typeof val === 'boolean') return val ? t('series.rules.yes') : t('series.rules.no')
    return key.endsWith('Time') && key.startsWith('record') ? String(val).replace(/:00$/, '') : String(val === '' ? '–' : val)
  }
  if (Array.isArray(v)) return v.length ? v.join(', ') : '–'
  if (typeof v === 'boolean') return v ? t('series.rules.yes') : t('series.rules.no')
  return String(v)
}
function weekdayName(plugin: string): string {
  const i = ['Montag', 'Dienstag', 'Mittwoch', 'Donnerstag', 'Freitag', 'Samstag', 'Sonntag'].indexOf(plugin)
  return i < 0 ? plugin : new Intl.DateTimeFormat(locale.value, { weekday: 'short', timeZone: 'UTC' }).format(Date.UTC(2024, 0, 1 + i))
}
const seasonLabel = (s: SeasonChoice) => (s.mode === 'from' ? (s.episode ? t('series.seasons.summaryFromEpisode', { n: s.from, e: s.episode }) : t('series.seasons.summaryFrom', { n: s.from })) : t(`series.seasons.${s.mode}`))

const diff = computed(() => {
  const ch = plan.value?.changes[0] as { before?: Record<string, any>; after?: Record<string, any> } | undefined
  const b = ch?.before ?? {}
  const a = ch?.after ?? {}
  const rows: { label: string; before: string; after: string }[] = []
  for (const k of Object.keys(a.settings ?? {})) rows.push({ label: t(`series.rules.field.${k}`), before: show(k, b.settings?.[k]), after: show(k, a.settings[k]) })
  if (a.seasons) rows.push({ label: t('series.seasons.label'), before: seasonLabel(b.seasons), after: seasonLabel(a.seasons) })
  if (a.channels) rows.push({ label: t('series.channels.label'), before: b.channels?.length ? b.channels.join(', ') : t('series.channels.all'), after: a.channels.length ? a.channels.join(', ') : t('series.channels.all') })
  if ('active' in a) rows.push({ label: t('series.rules.state'), before: b.active ? t('series.rules.recording') : t('series.rules.paused'), after: a.active ? t('series.rules.recording') : t('series.rules.paused') })
  return rows
})
</script>
