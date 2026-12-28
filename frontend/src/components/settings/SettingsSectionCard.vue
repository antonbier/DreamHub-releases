<!--
  One or more settings sections as a folding card (SettingsFold.vue): the
  title, a one-line summary of what is set, and the fields. Saving is the
  page's "Save" bar (SettingsView.vue); this card only shows "changed".
  Seldom-changed fields (`advancedKeys`) are folded under "Advanced"; that
  opens by itself when something in it is set, changed or wrong.
-->
<template>
  <SettingsFold :id="sections[0].id" :title="title ?? sectionTitle(sections[0])" :summary="summary ?? autoSummary" :status="status" :tone="tone" :open="open" :dirty="dirty" @toggle="emit('toggle', $event)">
    <p v-if="intro" class="mb-4 text-[13.5px] text-muted">{{ intro }}</p>
    <!-- One block per section; a card that holds several (the title-info sources) names each, with its state and where to get its key. -->
    <div class="flex flex-col" :class="multi ? 'gap-6' : 'gap-4'">
      <div v-for="(part, i) in parts" :id="i > 0 ? part.section.id : undefined" :key="part.section.id" class="scroll-mt-20">
        <div v-if="multi" class="mb-3 flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-line-soft pb-1.5">
          <h3 class="text-[14.5px] font-semibold">{{ sectionTitle(part.section) }}</h3>
          <a v-if="KEY_LINKS[part.section.id]" :href="KEY_LINKS[part.section.id]" target="_blank" rel="noopener noreferrer" class="text-[12.5px] text-accent hover:underline">{{ t('settings.page.getKey') }} ↗</a>
          <span v-if="stateOf(part.section.id)" class="ms-auto flex items-center gap-1.5 text-[12.5px]" :class="stateOf(part.section.id) === 'ok' ? 'text-ok' : stateOf(part.section.id) === 'unreachable' ? 'text-warn' : 'text-muted'">
            <span class="h-1.5 w-1.5 rounded-full" :class="stateOf(part.section.id) === 'ok' ? 'bg-ok' : stateOf(part.section.id) === 'unreachable' ? 'bg-warn' : 'bg-faint'" />{{ t(`settings.connectorState.${stateOf(part.section.id)}`) }}
          </span>
        </div>
        <div class="flex flex-col gap-4">
          <SettingsFieldInput
            v-for="field in part.fields"
            :key="field.key"
            :field="field"
            :model-value="form.drafts[field.key]"
            :original="originalOf(field.key)"
            :error="form.errors[field.key]"
            @update:model-value="form.setValue(field.key, $event)"
            @reset="form.resetField(field.key)"
          />
        </div>
      </div>
    </div>
    <details v-if="advancedFields.length" class="mt-4 border-t border-dashed border-line pt-3" :open="advancedOpen" @toggle="userToggled = ($event.target as HTMLDetailsElement).open">
      <summary class="cursor-pointer text-[13.5px] text-accent">{{ t('settings.page.advanced') }} ({{ advancedFields.length }})</summary>
      <div class="mt-4 flex flex-col gap-4">
        <SettingsFieldInput
          v-for="field in advancedFields"
          :key="field.key"
          :field="field"
          :model-value="form.drafts[field.key]"
          :original="originalOf(field.key)"
          :error="form.errors[field.key]"
          @update:model-value="form.setValue(field.key, $event)"
          @reset="form.resetField(field.key)"
        />
      </div>
    </details>
    <slot name="extra" :dirty="dirty" />
    <!-- Saving is the page's bar; taking back this card's edits is here. -->
    <button v-if="dirty" type="button" class="mt-4 text-[13px] text-muted hover:text-text" data-test="card-discard" @click="props.sections.forEach((s) => props.form.cancelSection(s))">{{ t('settings.page.cancel') }}</button>
  </SettingsFold>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import SettingsFieldInput from './SettingsFieldInput.vue'
import SettingsFold from './SettingsFold.vue'
import { useSettingsText } from '@/composables/useSettingsText'
import type { useSettingsForm } from '@/composables/useSettingsForm'
import type { ConnectorState, SettingField, SettingSection } from '@/api/types'

const props = defineProps<{
  sections: SettingSection[]
  form: ReturnType<typeof useSettingsForm>
  open: boolean
  // Replaces the first section's title (a card that holds several sections).
  title?: string
  // A line of its own instead of the one worked out from the fields (cards that are a panel).
  summary?: string
  // A section's connector state by section id; absent where there is none.
  connectorOf?: (sectionId: string) => ConnectorState['state'] | undefined
  // A paragraph above the fields.
  intro?: string
  // Fields (by key) folded under "Advanced".
  advancedKeys?: ReadonlySet<string>
}>()
const emit = defineEmits<{ toggle: [open: boolean] }>()

const { t } = useI18n()
const { sectionTitle, fieldLabel, optionLabel } = useSettingsText()

// A field that only matters when another is on or filled in is hidden until
// then rather than shown disabled: the time zone in "fixed" mode, the sign-in
// name and password once sign-in is required, a push topic's token and event
// switches once a topic is named. (Saving still sends the stored values.)
function relevant(key: string): boolean {
  const d = props.form.drafts
  if (key === 'general.timezone') return d['general.timezoneMode'] === 'fixed'
  if (key === 'auth.username' || key === 'auth.password') return Boolean(d['auth.enabled'])
  if (key === 'push.token' || key.startsWith('push.events.')) return String(d['push.topic'] ?? '').trim() !== ''
  return true
}
// Choosing "fixed" starts from the browser's own zone, not an empty box that
// can only be refused.
watch(
  () => props.form.drafts['general.timezoneMode'],
  (mode) => {
    if (props.sections.some((s) => s.id === 'general') && mode === 'fixed' && String(props.form.drafts['general.timezone'] ?? '').trim() === '') {
      const own = Intl.DateTimeFormat().resolvedOptions().timeZone
      if (own) props.form.setValue('general.timezone', own)
    }
  },
)
const visibleFields = computed(() => props.sections.flatMap((s) => s.fields).filter((f) => !f.hidden && relevant(f.key)))
const advancedFields = computed(() => visibleFields.value.filter((f) => props.advancedKeys?.has(f.key)))
const parts = computed(() =>
  props.sections.map((section) => ({ section, fields: section.fields.filter((f) => !f.hidden && relevant(f.key) && !props.advancedKeys?.has(f.key)) })),
)
const multi = computed(() => props.sections.length > 1)
// Where a key is had: opened by the person, never by DreamHub.
const KEY_LINKS: Record<string, string> = {
  tmdb: 'https://www.themoviedb.org/settings/api',
  omdb: 'https://www.omdbapi.com/apikey.aspx',
  fanart: 'https://fanart.tv/get-an-api-key/',
}
const stateOf = (id: string) => props.connectorOf?.(id)

const dirty = computed(() => props.sections.some((s) => props.form.sectionDirty(s)))

const userToggled = ref<boolean | null>(null)
const advancedOpen = computed(() => userToggled.value ?? advancedFields.value.some((f) => !f.isDefault || props.form.isDirty(f.key) || Boolean(props.form.errors[f.key])))

function originalOf(key: string) {
  const field = visibleFields.value.find((f) => f.key === key)
  return field?.type === 'password' ? undefined : field?.value
}

// The state next to the title: the connector's, else nothing.
const ownState = computed(() => (multi.value ? undefined : stateOf(props.sections[0].id)))
const status = computed(() => (ownState.value ? t(`settings.connectorState.${ownState.value}`) : undefined))
const tone = computed(() => (ownState.value === 'ok' ? 'ok' : ownState.value === 'unreachable' ? 'warn' : 'plain'))

// What is set, in a line, so a closed card says enough: the values of the
// plain fields, "key set" for secrets, "n of m on" for many switches.
function valueText(f: SettingField): string {
  const v = props.form.drafts[f.key]
  if (f.type === 'enum') return typeof v === 'string' && v !== '' ? optionLabel(f, v) : ''
  if (f.type === 'string' || f.type === 'timezone') return v === undefined || v === null || v === '' ? '' : String(v)
  return ''
}
function partSummary(fields: SettingField[]): string {
  const parts: string[] = []
  const bools = fields.filter((f) => f.type === 'bool')
  if (bools.length >= 3) parts.push(t('settings.page.summary.switches', { on: bools.filter((f) => props.form.drafts[f.key]).length, total: bools.length }))
  else for (const f of bools) parts.push(multi.value && bools.length === 1 ? (props.form.drafts[f.key] ? t('settings.page.summary.on') : t('settings.page.summary.off')) : `${fieldLabel(f)}: ${props.form.drafts[f.key] ? t('settings.page.summary.on') : t('settings.page.summary.off')}`)
  for (const f of fields) {
    const text = valueText(f)
    if (text) parts.push(text)
  }
  const secrets = fields.filter((f) => f.type === 'secret' || f.type === 'password')
  // A connector that already answers needs no key: do not report one missing.
  if (secrets.length) {
    if (secrets.some((f) => f.hasValue)) parts.push(t('settings.page.summary.keySet'))
    else if (ownState.value !== 'ok') parts.push(t('settings.page.summary.keyMissing'))
  }
  return parts.slice(0, 3).join(' · ')
}
// A card of several sections names each: "TMDB: key set · TVmaze: on · OMDb: no key".
const autoSummary = computed(() => {
  if (multi.value) {
    return props.sections
      .map((section) => {
        const text = partSummary(section.fields.filter((f) => !f.hidden && relevant(f.key)))
        return text ? `${sectionTitle(section)}: ${text}` : ''
      })
      .filter(Boolean)
      .join(' · ')
  }
  return partSummary(visibleFields.value) || t('settings.page.summary.notSet')
})
</script>
